package http

import (
	"errors"
	"net/http"

	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
)

// handleNamingHallDialogue returns NPC @マリナン dialogue and pricing information.
func (h *Handler) handleNamingHallDialogue(w http.ResponseWriter, r *http.Request) {
	if h.characters == nil {
		writeError(w, http.StatusNotImplemented, errors.New("character service not configured"))
		return
	}

	dialogue := h.characters.GetNamingHallDialogue()
	writeJSON(w, http.StatusOK, dialogue)
}

// handleChangeCharacterName handles character renaming at the Naming Hall.
func (h *Handler) handleChangeCharacterName(w http.ResponseWriter, r *http.Request) {
	charID := r.PathValue("id")
	if charID == "" {
		writeError(w, http.StatusBadRequest, errors.New("character id is required"))
		return
	}

	h.withAuthenticatedCharacter(w, r, charID, func(player coreplayer.Player, char corecharacter.Character) {
		var req struct {
			Name string `json:"name"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}

		updated, err := h.characters.ChangeName(r.Context(), charID, req.Name)
		if err != nil {
			switch {
			case errors.Is(err, character.ErrNameAlreadyTaken):
				writeError(w, http.StatusConflict, err)
			case errors.Is(err, character.ErrInvalidName),
				errors.Is(err, character.ErrSameName),
				errors.Is(err, character.ErrInsufficientGold),
				errors.Is(err, character.ErrInGuildDisallowed),
				errors.Is(err, character.ErrActiveMarketDisallowed),
				errors.Is(err, character.ErrExileInvolvedDisallowed):
				writeError(w, http.StatusBadRequest, err)
			case errors.Is(err, corecharacter.ErrNotFound):
				writeError(w, http.StatusNotFound, corecharacter.ErrNotFound)
			default:
				writeError(w, http.StatusInternalServerError, err)
			}
			return
		}

		writeJSON(w, http.StatusOK, toCharacterResponse(updated))
	})
}

// handleChangeCharacterGender handles character gender change at the Naming Hall.
func (h *Handler) handleChangeCharacterGender(w http.ResponseWriter, r *http.Request) {
	charID := r.PathValue("id")
	if charID == "" {
		writeError(w, http.StatusBadRequest, errors.New("character id is required"))
		return
	}

	h.withAuthenticatedCharacter(w, r, charID, func(player coreplayer.Player, char corecharacter.Character) {
		var req struct {
			Gender string `json:"gender"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}

		updated, err := h.characters.ChangeGender(r.Context(), charID, req.Gender)
		if err != nil {
			switch {
			case errors.Is(err, character.ErrInvalidGender),
				errors.Is(err, character.ErrSameGender),
				errors.Is(err, character.ErrInsufficientGold),
				errors.Is(err, character.ErrGenderIncompatibleWithJob):
				writeError(w, http.StatusBadRequest, err)
			case errors.Is(err, corecharacter.ErrNotFound):
				writeError(w, http.StatusNotFound, corecharacter.ErrNotFound)
			default:
				writeError(w, http.StatusInternalServerError, err)
			}
			return
		}

		writeJSON(w, http.StatusOK, toCharacterResponse(updated))
	})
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
