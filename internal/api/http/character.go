package http

import (
	"cmp"
	"context"
	"errors"
	"net/http"

	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
)

// CharacterService defines the character operations exposed over HTTP.
type CharacterService interface {
	CreateWithOptions(ctx context.Context, playerID string, name string, options character.CreationOptions) (corecharacter.Character, error)
	Get(ctx context.Context, id string) (corecharacter.Character, error)
	GetForPlayer(ctx context.Context, playerID string) (corecharacter.Character, error)
	ChangeName(ctx context.Context, characterID, newName string) (corecharacter.Character, error)
	ChangeGender(ctx context.Context, characterID, newGender string) (corecharacter.Character, error)
	GetProfile(ctx context.Context, characterID string) (character.ProfileView, error)
	UpdateProfile(ctx context.Context, characterID string, bio map[string]string) (character.Profile, error)
	Trajectory(ctx context.Context, characterID string) ([]character.Memory, error)
	Delete(ctx context.Context, playerID, characterID string) error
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
		writeError(w, http.StatusBadRequest, errors.New("character id is required"))
		return
	}

	profileView, err := h.characters.GetProfile(r.Context(), charID)
	if err != nil {
		if errors.Is(err, corecharacter.ErrNotFound) {
			writeError(w, http.StatusNotFound, corecharacter.ErrNotFound)
			return
		}
		writeError(w, http.StatusInternalServerError, err)
		return
	}

	var response characterProfileResponse
	response.Character.Name = profileView.Character.Name
	response.Profile.AvatarURL = profileView.Profile.AvatarURL
	response.Profile.AuraEffect = profileView.Profile.AuraEffect
	response.Profile.BioData = profileView.Profile.BioData
	writeJSON(w, http.StatusOK, response)
}

type createCharacterRequest struct {
	ReferrerCharacterID string `json:"referrer_character_id"`
	Name                string `json:"name"`
	JobID               string `json:"job_id"`
	Job                 string `json:"job"`
	Gender              string `json:"gender"`
	Sex                 string `json:"sex"`
}

type characterResponse struct {
	ID         string        `json:"id"`
	PlayerID   string        `json:"player_id"`
	Name       string        `json:"name"`
	JobID      string        `json:"job_id"`
	Gender     string        `json:"gender"`
	Level      int           `json:"level"`
	Experience int           `json:"experience"`
	Money      int           `json:"money"`
	SP         int           `json:"sp"`
	Stats      statsResponse `json:"stats"`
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

func (h *Handler) handleCreateCharacter(w http.ResponseWriter, r *http.Request) {
	player, ok := h.authenticatePlayer(w, r)
	if !ok {
		return
	}
	var req createCharacterRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	char, err := h.characters.CreateWithOptions(r.Context(), player.ID, req.Name, character.CreationOptions{
		JobID:               cmp.Or(req.JobID, req.Job),
		Gender:              cmp.Or(req.Gender, req.Sex),
		ReferrerCharacterID: req.ReferrerCharacterID,
	})
	if err != nil {
		if errors.Is(err, character.ErrNameAlreadyTaken) {
			writeError(w, http.StatusConflict, err)
			return
		}
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusCreated, toCharacterResponse(char))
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
		writeError(w, http.StatusNotFound, character.ErrNotFound)
	case errors.Is(err, character.ErrMultipleCharacters):
		writeError(w, http.StatusConflict, character.ErrMultipleCharacters)
	case errors.Is(err, character.ErrForbidden):
		writeError(w, http.StatusForbidden, character.ErrForbidden)
	default:
		writeError(w, http.StatusInternalServerError, err)
	}
}

func (h *Handler) handleGetCharacter(w http.ResponseWriter, r *http.Request) {
	h.withAuthenticatedCharacter(w, r, r.PathValue("id"), func(_ coreplayer.Player, char corecharacter.Character) {
		writeJSON(w, http.StatusOK, toCharacterResponse(char))
	})
}

func (h *Handler) handleDeleteCharacter(w http.ResponseWriter, r *http.Request) {
	h.withAuthenticatedCharacter(w, r, r.PathValue("id"), func(player coreplayer.Player, char corecharacter.Character) {
		if err := h.characters.Delete(r.Context(), player.ID, char.ID); err != nil {
			if errors.Is(err, corecharacter.ErrNotFound) {
				writeError(w, http.StatusNotFound, err)
				return
			}
			writeDeletionError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"deleted":      true,
			"character_id": char.ID,
		})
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
