package main

import (
	"context"
	"errors"
	"time"

	"github.com/witchcraze/party2re/internal/api/http"
	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/validation"
)

// characterCardAdapter copies only the public card facts (my.cgi:14-65) out of their
// owning features. Every source is a required read.
type characterCardAdapter struct {
	profiles interface {
		GetProfile(ctx context.Context, characterID string) (character.ProfileView, error)
	}
	players interface {
		FindByID(ctx context.Context, id string) (coreplayer.Player, error)
	}
	equipment interface {
		Inspect(ctx context.Context, inspectorID, targetID, targetName string) (character.InspectResult, error)
	}
	presence interface {
		State(ctx context.Context, characterID string) (character.PresenceState, error)
	}
	activity character.ActivityReader
	now      func() time.Time
}

func (a characterCardAdapter) CharacterCard(ctx context.Context, characterID string) (http.CharacterCard, error) {
	view, err := a.profiles.GetProfile(ctx, characterID)
	if err != nil {
		return http.CharacterCard{}, err
	}
	c := view.Character
	owner, err := a.players.FindByID(ctx, c.PlayerID)
	if errors.Is(err, coreplayer.ErrPlayerNotFound) || err == nil && owner.IsBanned() {
		return http.CharacterCard{}, corecharacter.ErrNotFound
	}
	if err != nil {
		return http.CharacterCard{}, err
	}
	if err := validation.ValidateVerbatimLine(c.Name, 32); err != nil || c.Name == "" {
		return http.CharacterCard{}, character.ErrUnsafePresenceData
	}
	worn, err := a.equipment.Inspect(ctx, "", characterID, "")
	if err != nil {
		return http.CharacterCard{}, err
	}
	state, err := a.presence.State(ctx, characterID)
	if err != nil {
		return http.CharacterCard{}, err
	}
	saved, err := a.activity.LastSave(ctx, characterID)
	if err != nil {
		return http.CharacterCard{}, err
	}
	card := http.CharacterCard{
		CharacterID: c.ID, Name: c.Name, Gender: c.Gender, JobID: c.JobID, Level: c.Level,
		Weapon: catalogName(worn.Weapon), Armor: catalogName(worn.Armor), Item: catalogName(worn.Accessory),
		Attack: c.Stats.Attack, Defense: c.Stats.Defense, Agility: c.Stats.Agility, SP: c.SP,
		MaxHP: c.Stats.MaxHP, MaxMP: c.Stats.MaxMP, Experience: c.Experience, Money: c.Money,
		LoginMessage: state.LoginMessage, LastSavedAt: saved,
		// Unlike the public list, equality is already offline (my.cgi:22-24).
		Online: !state.SampledAt.IsZero() && a.now().Before(state.SampledAt.Add(character.PresenceWindowSeconds*time.Second)),
	}
	if character.IsSafePresenceIcon(view.Profile.AvatarURL) {
		card.IconURL = view.Profile.AvatarURL
	}
	return card, nil
}

func catalogName(item *character.EquippedItemInfo) string {
	if item == nil {
		return ""
	}
	return item.Name
}
