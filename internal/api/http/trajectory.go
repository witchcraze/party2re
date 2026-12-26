package http

import (
	"errors"
	"net/http"
	"time"

	"github.com/witchcraze/party2re/internal/collection"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
)

type trajectoryMemory struct {
	Kind      corecharacter.MemoryKind `json:"kind"`
	Content   string                   `json:"content"`
	Name      string                   `json:"name"`
	GuildName string                   `json:"guild_name"`
	Color     string                   `json:"color"`
	Level     int                      `json:"level"`
	JobID     string                   `json:"job_id"`
	Gender    string                   `json:"gender"`
	SP        int                      `json:"sp"`
	CreatedAt time.Time                `json:"created_at"`
}

type trajectoryEntry struct {
	trajectoryMemory
	JobName string `json:"job_name"`
}

type trajectoryResponse struct {
	Name            string `json:"name"`
	CompletionRates struct {
		Weapon  int `json:"weapon"`
		Armor   int `json:"armor"`
		Item    int `json:"item"`
		Alchemy int `json:"alchemy"`
	} `json:"completion_rates"`
	Memories []trajectoryEntry `json:"memories"`
}

// handleGetCharacterTrajectory returns the public milestone log and collection
// completion rates of a character (legacy player.cgi).
func (h *Handler) handleGetCharacterTrajectory(w http.ResponseWriter, r *http.Request) {
	ctx, charID := r.Context(), r.PathValue("id")
	char, err := h.characters.Get(ctx, charID)
	var res trajectoryResponse
	if err == nil {
		res.Name = char.Name
		err = h.fillTrajectory(r, charID, &res)
	}
	if errors.Is(err, corecharacter.ErrNotFound) {
		writeAppError(w, http.StatusNotFound, "CHARACTER_NOT_FOUND", "Character not found.")
		return
	}
	if err != nil {
		writeServerError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handler) fillTrajectory(r *http.Request, charID string, res *trajectoryResponse) error {
	ctx := r.Context()
	memories, err := h.characters.Trajectory(ctx, charID)
	if err != nil {
		return err
	}
	res.Memories = make([]trajectoryEntry, len(memories))
	jobNames := map[string]string{} // up to 999 entries share a few jobs
	for i, m := range memories {
		name, known := jobNames[m.JobID]
		if !known {
			name = h.jobName(m.JobID)
			jobNames[m.JobID] = name
		}
		res.Memories[i] = trajectoryEntry{trajectoryMemory: trajectoryMemory(m), JobName: name}
	}
	_, weapon, err := h.collections.GetWeaponCollection(ctx, charID)
	if err != nil {
		return err
	}
	_, armor, err := h.collections.GetArmorCollection(ctx, charID)
	if err != nil {
		return err
	}
	_, item, err := h.collections.GetItemCollection(ctx, charID, "item")
	if err != nil {
		return err
	}
	compendium, err := h.alchemy.GetCompendium(ctx, charID)
	if err != nil {
		return err
	}
	// Whole percent, rounded down and capped at 100 as in legacy.
	res.CompletionRates.Weapon = min(int(weapon.CompletionPercentage), 100)
	res.CompletionRates.Armor = min(int(armor.CompletionPercentage), 100)
	res.CompletionRates.Item = min(int(item.CompletionPercentage), 100)
	res.CompletionRates.Alchemy = min(compendium.CompletionPercentage, 100)
	return nil
}

type characterMonsterBookResponse struct {
	Name     string                        `json:"name"`
	Entries  []collection.MonsterBookEntry `json:"entries"`
	Progress collection.CompletionProgress `json:"progress"`
}

// handleGetCharacterMonsterBook returns a character's public monster book
// (legacy monster_book.html).
func (h *Handler) handleGetCharacterMonsterBook(w http.ResponseWriter, r *http.Request) {
	ctx, charID := r.Context(), r.PathValue("id")
	var res characterMonsterBookResponse
	owner, err := h.characters.GetProfile(ctx, charID) // unlike Get, reports a banned character as not found
	if err == nil {
		res.Name = owner.Character.Name
		res.Entries, res.Progress, err = h.collections.GetMonsterBook(ctx, charID)
	}
	if errors.Is(err, corecharacter.ErrNotFound) {
		writeAppError(w, http.StatusNotFound, "CHARACTER_NOT_FOUND", "Character not found.")
		return
	}
	if err != nil {
		writeServerError(w, http.StatusInternalServerError, err)
		return
	}
	if res.Entries == nil {
		res.Entries = []collection.MonsterBookEntry{}
	}
	writeJSON(w, http.StatusOK, res)
}
