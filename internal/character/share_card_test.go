package character

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/placelog"
)

type cardSources struct {
	view      ProfileView
	owner     coreplayer.Player
	sampled   time.Time
	saved     time.Time
	worn      InspectResult
	residents []string
	phrase    string
	rows      []placelog.Member
	fail      string
	err       error
}

func (s cardSources) read(name string) error {
	if s.fail == name {
		return s.err
	}
	return nil
}

func (s cardSources) GetProfile(context.Context, string) (ProfileView, error) {
	return s.view, s.read("profile")
}

func (s cardSources) FindByID(context.Context, string) (coreplayer.Player, error) {
	return s.owner, s.read("player")
}

func (s cardSources) Inspect(context.Context, string, string, string) (InspectResult, error) {
	return s.worn, s.read("equipment")
}

func (s cardSources) State(context.Context, string) (PresenceState, error) {
	return PresenceState{SampledAt: s.sampled}, s.read("presence")
}

func (s cardSources) LastSave(context.Context, string) (time.Time, error) {
	return s.saved, s.read("activity")
}

func (s cardSources) HomeCardData(context.Context, string) ([]string, string, error) {
	return s.residents, s.phrase, s.read("home")
}

func (s cardSources) Stored(context.Context, placelog.Place) ([]placelog.Member, error) {
	return s.rows, s.read("members")
}

func TestShareCardService(t *testing.T) {
	t.Parallel()
	now := time.Unix(1_700_000_000, 0)
	service := func(s cardSources) ShareCardService {
		return ShareCardService{
			Profiles: s, Players: s, Equipment: s, Presence: s, Activity: s, Homes: s, Members: s,
			Now: func() time.Time { return now },
		}
	}
	sources := func() cardSources {
		return cardSources{
			view: ProfileView{Character: corecharacter.Character{ID: "hero", Name: "Hero"}},
			worn: InspectResult{Weapon: &EquippedItemInfo{Name: "銅の剣", CustomName: "private"}, Accessory: &EquippedItemInfo{Name: "やくそう"}},
		}
	}
	for _, tc := range []struct {
		sampled time.Time
		online  bool
	}{
		{time.Time{}, false},
		{now.Add(-899 * time.Second), true},
		{now.Add(-900 * time.Second), false},
	} {
		s := sources()
		s.sampled = tc.sampled
		card, err := service(s).CharacterCard(t.Context(), "hero")
		if err != nil || card.Online != tc.online || card.Weapon != "銅の剣" || card.Armor != "" || card.Item != "やくそう" || !card.LastSavedAt.IsZero() {
			t.Errorf("sampled %v: %+v, %v", tc.sampled, card, err)
		}
	}

	s := sources()
	s.view.Profile.AvatarURL = "https://i.imgur.com/abcde.gif"
	if card, err := service(s).CharacterCard(t.Context(), "hero"); err != nil || card.IconURL != "https://i.imgur.com/abcde.gif" {
		t.Errorf("safe avatar: %+v, %v", card, err)
	}
	s = sources()
	s.view.Profile.AvatarURL = "javascript:alert(1)"
	if card, err := service(s).CharacterCard(t.Context(), "hero"); err != nil || card.IconURL != "" {
		t.Errorf("unsafe avatar: %+v, %v", card, err)
	}
	for _, badName := range []string{"", "a\u202eb", strings.Repeat("あ", 33)} {
		s = sources()
		s.view.Character.Name = badName
		if _, err := service(s).CharacterCard(t.Context(), "hero"); !errors.Is(err, ErrUnsafePresenceData) {
			t.Errorf("unsafe name %q: %v", badName, err)
		}
	}
	s = sources()
	s.owner.BannedAt = &now
	if _, err := service(s).CharacterCard(t.Context(), "hero"); !errors.Is(err, corecharacter.ErrNotFound) {
		t.Errorf("banned: %v", err)
	}
	s = sources()
	s.fail, s.err = "player", coreplayer.ErrPlayerNotFound
	if _, err := service(s).CharacterCard(t.Context(), "hero"); !errors.Is(err, corecharacter.ErrNotFound) {
		t.Errorf("deleted owner: %v", err)
	}
	for _, fail := range []string{"profile", "player", "equipment", "presence", "activity"} {
		s := sources()
		s.fail, s.err = fail, errors.New("store down")
		if _, err := service(s).CharacterCard(t.Context(), "hero"); !errors.Is(err, s.err) {
			t.Errorf("%s failure: %v", fail, err)
		}
	}

	s = sources()
	s.phrase = "やあ"
	s.residents = []string{"スラ", "ドラ"}
	s.rows = []placelog.Member{
		{CharacterID: "guest", Name: "Guest", Color: "#ffffff", IconURL: "javascript:x"},
		{Name: "Fourth"},
	}
	card, err := service(s).HomeCard(t.Context(), "hero")
	want := []HomeCardMember{{Name: "スラ"}, {Name: "ドラ"}, {Name: "Guest", Color: "#ffffff"}}
	if err != nil || card.Phrase != "やあ" || !slices.Equal(card.Members, want) {
		t.Errorf("home card: %+v, %v", card, err)
	}
	s.residents, s.rows = nil, nil
	if card, err := service(s).HomeCard(t.Context(), "hero"); err != nil || card.Phrase != "やあ" || len(card.Members) != 0 {
		t.Errorf("phrase without members: %+v, %v", card, err)
	}
	for _, row := range []placelog.Member{{Name: "a\u202eb", Color: "#ffffff"}, {Name: "Guest", Color: "red;x"}} {
		s := sources()
		s.rows = []placelog.Member{row}
		if _, err := service(s).HomeCard(t.Context(), "hero"); !errors.Is(err, ErrUnsafePresenceData) {
			t.Errorf("unsafe member %+v: %v", row, err)
		}
	}
	for _, tc := range []struct {
		fail string
		err  error
	}{
		{"home", corecharacter.ErrNotFound},
		{"home", ErrUnsafePresenceData},
		{"profile", errors.New("store down")},
		{"player", errors.New("store down")},
		{"presence", errors.New("store down")},
		{"activity", errors.New("store down")},
		{"home", errors.New("store down")},
		{"members", errors.New("store down")},
	} {
		s := sources()
		s.fail, s.err = tc.fail, tc.err
		if _, err := service(s).HomeCard(t.Context(), "hero"); !errors.Is(err, tc.err) {
			t.Errorf("%s failure: got %v, want %v", tc.fail, err, tc.err)
		}
	}

	for name, drop := range map[string]func(*ShareCardService){
		"profiles":  func(s *ShareCardService) { s.Profiles = nil },
		"players":   func(s *ShareCardService) { s.Players = nil },
		"equipment": func(s *ShareCardService) { s.Equipment = nil },
		"presence":  func(s *ShareCardService) { s.Presence = nil },
		"activity":  func(s *ShareCardService) { s.Activity = nil },
		"homes":     func(s *ShareCardService) { s.Homes = nil },
		"members":   func(s *ShareCardService) { s.Members = nil },
	} {
		missing := service(sources())
		if _, err := NewShareCardService(missing); err != nil {
			t.Fatal(err)
		}
		drop(&missing)
		if _, err := NewShareCardService(missing); !errors.Is(err, ErrMissingDependency) {
			t.Errorf("without %s: err = %v", name, err)
		}
	}
}
