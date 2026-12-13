package main

import (
	"context"
	"errors"
	"time"

	"github.com/witchcraze/party2re/internal/api/http"
	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/home"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/validation"
)

// shareCardAdapter copies only the public card facts (my.cgi, my2.cgi) out of their
// owning features. Every source is a required read.
type shareCardAdapter struct {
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
	homes    interface {
		GetHomeView(ctx context.Context, homeCharacterID, visitorCharacterID, playerID string) (home.HomeView, error)
		RandomPhrase(ctx context.Context, characterID string) (string, error)
	}
	members interface {
		Stored(ctx context.Context, p placelog.Place) ([]placelog.Member, error)
	}
	now func() time.Time
}

// owner reads the identity both cards publish, hiding missing and banned ones alike.
func (a shareCardAdapter) owner(ctx context.Context, characterID string) (character.ProfileView, http.ShareOwner, error) {
	fail := func(err error) (character.ProfileView, http.ShareOwner, error) {
		return character.ProfileView{}, http.ShareOwner{}, err
	}
	view, err := a.profiles.GetProfile(ctx, characterID)
	if err != nil {
		return fail(err)
	}
	player, err := a.players.FindByID(ctx, view.Character.PlayerID)
	if errors.Is(err, coreplayer.ErrPlayerNotFound) || err == nil && player.IsBanned() {
		return fail(corecharacter.ErrNotFound)
	}
	if err != nil {
		return fail(err)
	}
	if !safeCardName(view.Character.Name) {
		return fail(character.ErrUnsafePresenceData)
	}
	state, err := a.presence.State(ctx, characterID)
	if err != nil {
		return fail(err)
	}
	saved, err := a.activity.LastSave(ctx, characterID)
	if err != nil {
		return fail(err)
	}
	return view, http.ShareOwner{
		CharacterID: view.Character.ID, Name: view.Character.Name, LoginMessage: state.LoginMessage, LastSavedAt: saved,
		// Unlike the public list, equality is already offline (my.cgi, my2.cgi).
		Online: !state.SampledAt.IsZero() && a.now().Before(state.SampledAt.Add(character.PresenceWindowSeconds*time.Second)),
	}, nil
}

func (a shareCardAdapter) CharacterCard(ctx context.Context, characterID string) (http.CharacterCard, error) {
	view, owner, err := a.owner(ctx, characterID)
	if err != nil {
		return http.CharacterCard{}, err
	}
	worn, err := a.equipment.Inspect(ctx, "", characterID, "")
	if err != nil {
		return http.CharacterCard{}, err
	}
	c := view.Character
	return http.CharacterCard{
		ShareOwner: owner, Gender: c.Gender, JobID: c.JobID, Level: c.Level, IconURL: safeCardIcon(view.Profile.AvatarURL),
		Weapon: catalogName(worn.Weapon), Armor: catalogName(worn.Armor), Item: catalogName(worn.Accessory),
		Attack: c.Stats.Attack, Defense: c.Stats.Defense, Agility: c.Stats.Agility, SP: c.SP,
		MaxHP: c.Stats.MaxHP, MaxMP: c.Stats.MaxMP, Experience: c.Experience, Money: c.Money,
	}, nil
}

// homeCardMembers is how many leading member rows my2.cgi prints.
const homeCardMembers = 3

func (a shareCardAdapter) HomeCard(ctx context.Context, characterID string) (http.HomeCard, error) {
	_, owner, err := a.owner(ctx, characterID)
	if err != nil {
		return http.HomeCard{}, err
	}
	view, err := a.homes.GetHomeView(ctx, characterID, "", "")
	if errors.Is(err, home.ErrCharacterNotFound) {
		return http.HomeCard{}, corecharacter.ErrNotFound
	}
	if err != nil {
		return http.HomeCard{}, err
	}
	visitors, err := a.members.Stored(ctx, placelog.Place{Kind: "home", ID: characterID})
	if err != nil {
		return http.HomeCard{}, err
	}
	phrase, err := a.homes.RandomPhrase(ctx, characterID)
	if err != nil {
		return http.HomeCard{}, err
	}
	if phrase != "" && home.ValidatePhrase(phrase) != nil {
		return http.HomeCard{}, character.ErrUnsafePresenceData
	}
	members := make([]http.HomeCardMember, 0, len(view.ResidentPets)+len(visitors))
	for _, pet := range view.ResidentPets {
		members = append(members, http.HomeCardMember{Name: pet.DisplayName()})
	}
	for _, m := range visitors {
		members = append(members, http.HomeCardMember{Name: m.Name, Color: m.Color, IconURL: safeCardIcon(m.IconURL)})
	}
	members = members[:min(len(members), homeCardMembers)]
	for _, m := range members {
		if !safeCardName(m.Name) || m.Color != "" && !character.IsSafePresenceColor(m.Color) {
			return http.HomeCard{}, character.ErrUnsafePresenceData
		}
	}
	return http.HomeCard{ShareOwner: owner, Phrase: phrase, Members: members}, nil
}

func safeCardName(name string) bool {
	return name != "" && validation.ValidateVerbatimLine(name, 32) == nil
}

// safeCardIcon drops an avatar outside the stored contract; HTTP shows its placeholder.
func safeCardIcon(icon string) string {
	if !character.IsSafePresenceIcon(icon) {
		return ""
	}
	return icon
}

func catalogName(item *character.EquippedItemInfo) string {
	if item == nil {
		return ""
	}
	return item.Name
}
