package http

import (
	"errors"
	"net/http"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
)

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
