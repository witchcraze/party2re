package http

import (
	"context"
	"errors"
	"net/http"

	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
)

// CharacterService defines the character operations exposed over HTTP.
type CharacterService interface {
	Get(ctx context.Context, id string) (corecharacter.Character, error)
	GetForPlayer(ctx context.Context, playerID string) (corecharacter.Character, error)
	ChangeName(ctx context.Context, characterID, newName string) (corecharacter.Character, error)
	ChangeGender(ctx context.Context, characterID string, newGender corecharacter.Gender) (corecharacter.Character, error)
	GetProfile(ctx context.Context, characterID string) (character.ProfileView, error)
	GetPresentations(ctx context.Context, characterIDs []string) (map[string]character.Presentation, error)
	UpdateProfile(ctx context.Context, characterID string, bio map[string]string) (character.Profile, error)
	Trajectory(ctx context.Context, characterID string) ([]character.Memory, error)
}

type characterProfileResponse struct {
	Character struct {
		Name string `json:"name"`
	} `json:"character"`
	Profile struct {
		AvatarURL  string            `json:"avatar_url"`
		AuraEffect int               `json:"aura_effect"`
		BioData    map[string]string `json:"bio_data,omitempty"`
	} `json:"profile"`
}

// handleGetCharacterProfile returns public profile information for a character.
func (h *Handler) handleGetCharacterProfile(w http.ResponseWriter, r *http.Request) {
	charID := r.PathValue("id")
	if charID == "" {
		writeAppError(w, http.StatusBadRequest, "CHARACTER_ID_REQUIRED", "Character ID is required.")
		return
	}

	profileView, err := h.characters.GetProfile(r.Context(), charID)
	if err != nil {
		if errors.Is(err, corecharacter.ErrNotFound) {
			writeAppError(w, http.StatusNotFound, "CHARACTER_NOT_FOUND", "Character not found.")
			return
		}
		writeServerError(w, http.StatusInternalServerError, err)
		return
	}

	var response characterProfileResponse
	response.Character.Name = profileView.Character.Name
	response.Profile.AvatarURL = profileView.Profile.AvatarURL
	response.Profile.AuraEffect = profileView.Profile.AuraEffect
	response.Profile.BioData = profileView.Profile.BioData
	writeJSON(w, http.StatusOK, response)
}

type characterResponse struct {
	ID         string               `json:"id"`
	PlayerID   string               `json:"player_id"`
	Name       string               `json:"name"`
	JobID      string               `json:"job_id"`
	Gender     corecharacter.Gender `json:"gender"`
	Level      int                  `json:"level"`
	Experience int                  `json:"experience"`
	Money      int                  `json:"money"`
	SP         int                  `json:"sp"`
	Stats      statsResponse        `json:"stats"`
}

type statsResponse struct {
	MaxHP   int `json:"max_hp"`
	MaxMP   int `json:"max_mp"`
	HP      int `json:"hp"`
	MP      int `json:"mp"`
	Attack  int `json:"attack"`
	Defense int `json:"defense"`
	Agility int `json:"agility"`
}

func (h *Handler) handleGetMyCharacter(w http.ResponseWriter, r *http.Request) {
	player, ok := h.authenticatePlayer(w, r)
	if !ok {
		return
	}
	char, err := h.characters.GetForPlayer(r.Context(), player.ID)
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, toCharacterResponse(char))
	case errors.Is(err, character.ErrNotFound):
		writeAppError(w, http.StatusNotFound, "CHARACTER_NOT_FOUND", "Character not found.")
	case errors.Is(err, character.ErrForbidden):
		writeAppError(w, http.StatusForbidden, "CHARACTER_FORBIDDEN", "Character does not belong to authenticated player.")
	default:
		writeServerError(w, http.StatusInternalServerError, err)
	}
}

func (h *Handler) handleGetCharacter(w http.ResponseWriter, r *http.Request) {
	h.withAuthenticatedCharacter(w, r, r.PathValue("id"), func(_ coreplayer.Player, char corecharacter.Character) {
		writeJSON(w, http.StatusOK, toCharacterResponse(char))
	})
}

func toCharacterResponse(char corecharacter.Character) characterResponse {
	return characterResponse{
		ID:         char.ID,
		PlayerID:   char.PlayerID,
		Name:       char.Name,
		JobID:      char.JobID,
		Gender:     char.Gender,
		Level:      char.Level,
		Experience: char.Experience,
		Money:      char.Money,
		SP:         char.SP,
		Stats: statsResponse{
			MaxHP:   char.Stats.MaxHP,
			MaxMP:   char.Stats.MaxMP,
			HP:      char.Stats.HP,
			MP:      char.Stats.MP,
			Attack:  char.Stats.Attack,
			Defense: char.Stats.Defense,
			Agility: char.Stats.Agility,
		},
	}
}
