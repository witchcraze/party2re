package character

import (
	"context"
	"errors"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/validation"
)

// homeCardMembers is how many leading member rows my2.cgi prints.
const homeCardMembers = 3

// ShareOwner is what both anonymous share cards may show about their character.
type ShareOwner struct {
	CharacterID, Name, LoginMessage string
	Online                          bool
	// LastSavedAt is zero when no gameplay save is known.
	LastSavedAt time.Time
}

// CharacterCard is the complete set of facts the character card may show.
type CharacterCard struct {
	ShareOwner
	Gender                              corecharacter.Gender
	JobID, IconURL                      string
	Weapon, Armor, Item                 string
	Level, Attack, Defense, Agility, SP int
	MaxHP, MaxMP, Experience, Money     int
}

// HomeCard is the complete set of facts the Home card may show.
type HomeCard struct {
	ShareOwner
	// Phrase is empty when none is taught.
	Phrase  string
	Members []HomeCardMember
}

// HomeCardMember is one local member; a resident has no color of its own.
type HomeCardMember struct{ Name, Color, IconURL string }

// HomeCardSource supplies the Home-owned residents and validated phrase for HomeCard.
type HomeCardSource interface {
	HomeCardData(ctx context.Context, characterID string) (residents []string, phrase string, err error)
}

// ShareCardService assembles the anonymous public character and Home share cards
// (my.cgi, my2.cgi). Every source is a required read.
type ShareCardService struct {
	Profiles interface {
		GetProfile(ctx context.Context, characterID string) (ProfileView, error)
	}
	Players interface {
		FindByID(ctx context.Context, id string) (coreplayer.Player, error)
	}
	Equipment interface {
		Inspect(ctx context.Context, inspectorID, targetID, targetName string) (InspectResult, error)
	}
	Presence interface {
		State(ctx context.Context, characterID string) (PresenceState, error)
	}
	Activity ActivityReader
	Homes    HomeCardSource
	Members  interface {
		Stored(ctx context.Context, p placelog.Place) ([]placelog.Member, error)
	}
	Now func() time.Time
}

func (s ShareCardService) currentTime() time.Time {
	if s.Now == nil {
		return time.Now()
	}
	return s.Now()
}

// owner reads the identity both cards publish, hiding missing and banned ones alike.
func (s ShareCardService) owner(ctx context.Context, characterID string) (ProfileView, ShareOwner, error) {
	fail := func(err error) (ProfileView, ShareOwner, error) {
		return ProfileView{}, ShareOwner{}, err
	}
	if s.Profiles == nil || s.Players == nil || s.Presence == nil || s.Activity == nil {
		return fail(errors.New("share card owner dependencies are required"))
	}
	view, err := s.Profiles.GetProfile(ctx, characterID)
	if err != nil {
		return fail(err)
	}
	player, err := s.Players.FindByID(ctx, view.Character.PlayerID)
	if errors.Is(err, coreplayer.ErrPlayerNotFound) || err == nil && player.IsBanned() {
		return fail(corecharacter.ErrNotFound)
	}
	if err != nil {
		return fail(err)
	}
	if !safeCardName(view.Character.Name) {
		return fail(ErrUnsafePresenceData)
	}
	state, err := s.Presence.State(ctx, characterID)
	if err != nil {
		return fail(err)
	}
	saved, err := s.Activity.LastSave(ctx, characterID)
	if err != nil {
		return fail(err)
	}
	return view, ShareOwner{
		CharacterID:  view.Character.ID,
		Name:         view.Character.Name,
		LoginMessage: state.LoginMessage,
		LastSavedAt:  saved,
		Online:       state.ShareCardOnline(s.currentTime()),
	}, nil
}

// CharacterCard returns the public facts for my.cgi.
func (s ShareCardService) CharacterCard(ctx context.Context, characterID string) (CharacterCard, error) {
	if s.Equipment == nil {
		return CharacterCard{}, errors.New("character share card dependencies are required")
	}
	view, owner, err := s.owner(ctx, characterID)
	if err != nil {
		return CharacterCard{}, err
	}
	worn, err := s.Equipment.Inspect(ctx, "", characterID, "")
	if err != nil {
		return CharacterCard{}, err
	}
	c := view.Character
	return CharacterCard{
		ShareOwner: owner,
		Gender:     c.Gender,
		JobID:      c.JobID,
		Level:      c.Level,
		IconURL:    safeCardIcon(view.Profile.AvatarURL),
		Weapon:     catalogName(worn.Weapon),
		Armor:      catalogName(worn.Armor),
		Item:       catalogName(worn.Accessory),
		Attack:     c.Stats.Attack,
		Defense:    c.Stats.Defense,
		Agility:    c.Stats.Agility,
		SP:         c.SP,
		MaxHP:      c.Stats.MaxHP,
		MaxMP:      c.Stats.MaxMP,
		Experience: c.Experience,
		Money:      c.Money,
	}, nil
}

// HomeCard returns the public facts for my2.cgi.
func (s ShareCardService) HomeCard(ctx context.Context, characterID string) (HomeCard, error) {
	if s.Homes == nil || s.Members == nil {
		return HomeCard{}, errors.New("home share card dependencies are required")
	}
	_, owner, err := s.owner(ctx, characterID)
	if err != nil {
		return HomeCard{}, err
	}
	residents, phrase, err := s.Homes.HomeCardData(ctx, characterID)
	if err != nil {
		return HomeCard{}, err
	}
	visitors, err := s.Members.Stored(ctx, placelog.Place{Kind: "home", ID: characterID})
	if err != nil {
		return HomeCard{}, err
	}
	members := make([]HomeCardMember, 0, len(residents)+len(visitors))
	for _, name := range residents {
		members = append(members, HomeCardMember{Name: name})
	}
	for _, m := range visitors {
		members = append(members, HomeCardMember{Name: m.Name, Color: m.Color, IconURL: safeCardIcon(m.IconURL)})
	}
	members = members[:min(len(members), homeCardMembers)]
	for _, m := range members {
		if !safeCardName(m.Name) || m.Color != "" && !IsSafePresenceColor(m.Color) {
			return HomeCard{}, ErrUnsafePresenceData
		}
	}
	return HomeCard{ShareOwner: owner, Phrase: phrase, Members: members}, nil
}

func safeCardName(name string) bool {
	return name != "" && validation.ValidateVerbatimLine(name, 32) == nil
}

// safeCardIcon drops an avatar outside the stored contract; HTTP shows its placeholder.
func safeCardIcon(icon string) string {
	if !IsSafePresenceIcon(icon) {
		return ""
	}
	return icon
}

func catalogName(item *EquippedItemInfo) string {
	if item == nil {
		return ""
	}
	return item.Name
}
