package main

import (
	"context"
	"errors"
	nethttp "net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/api/http"
	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/home"
	"github.com/witchcraze/party2re/internal/placelog"
)

// cardSources fakes every owning feature; fail names the read that breaks.
type cardSources struct {
	view    character.ProfileView
	owner   coreplayer.Player
	sampled time.Time
	pets    []home.HomePet
	rows    []placelog.Member
	phrase  string
	fail    string
	err     error
}

func (s cardSources) GetHomeView(context.Context, string, string, string) (home.HomeView, error) {
	return home.HomeView{ResidentPets: s.pets}, s.read("home")
}

func (s cardSources) RandomPhrase(context.Context, string) (string, error) {
	return s.phrase, s.read("phrase")
}

func (s cardSources) Stored(context.Context, placelog.Place) ([]placelog.Member, error) {
	return s.rows, s.read("members")
}

func (s cardSources) read(name string) error {
	if s.fail == name {
		return s.err
	}
	return nil
}

func (s cardSources) GetProfile(context.Context, string) (character.ProfileView, error) {
	return s.view, s.read("profile")
}

func (s cardSources) FindByID(context.Context, string) (coreplayer.Player, error) {
	return s.owner, s.read("player")
}

func (s cardSources) Inspect(context.Context, string, string, string) (character.InspectResult, error) {
	return character.InspectResult{Weapon: &character.EquippedItemInfo{Name: "銅の剣", CustomName: "private"}}, s.read("equipment")
}

func (s cardSources) State(context.Context, string) (character.PresenceState, error) {
	return character.PresenceState{SampledAt: s.sampled}, s.read("presence")
}

func (s cardSources) LastSave(context.Context, string) (time.Time, error) {
	return time.Time{}, s.read("activity")
}

func TestShareCardAdapter(t *testing.T) {
	t.Parallel()
	now := time.Unix(1_700_000_000, 0)
	adapter := func(s cardSources) shareCardAdapter {
		return shareCardAdapter{profiles: s, players: s, equipment: s, presence: s, activity: s, homes: s, members: s, now: func() time.Time { return now }}
	}
	sources := func() cardSources {
		return cardSources{view: character.ProfileView{Character: corecharacter.Character{ID: "hero", Name: "Hero"}}}
	}
	for _, tc := range []struct {
		sampled time.Time
		online  bool
	}{{time.Time{}, false}, {now.Add(-899 * time.Second), true}, {now.Add(-900 * time.Second), false}} {
		s := sources()
		s.sampled = tc.sampled
		card, err := adapter(s).CharacterCard(t.Context(), "hero")
		if err != nil || card.Online != tc.online || card.Weapon != "銅の剣" || !card.LastSavedAt.IsZero() {
			t.Errorf("sampled %v: %+v, %v", tc.sampled, card, err)
		}
	}

	s := sources()
	s.view.Profile.AvatarURL = "javascript:alert(1)"
	if card, err := adapter(s).CharacterCard(t.Context(), "hero"); err != nil || card.IconURL != "" {
		t.Errorf("unsafe avatar: %+v, %v", card, err)
	}
	s = sources()
	s.view.Character.Name = "a‮b"
	if _, err := adapter(s).CharacterCard(t.Context(), "hero"); !errors.Is(err, character.ErrUnsafePresenceData) {
		t.Errorf("unsafe name: %v", err)
	}
	s = sources()
	s.owner.BannedAt = &now
	if _, err := adapter(s).CharacterCard(t.Context(), "hero"); !errors.Is(err, corecharacter.ErrNotFound) {
		t.Errorf("banned: %v", err)
	}
	s = sources()
	s.fail, s.err = "player", coreplayer.ErrPlayerNotFound
	if _, err := adapter(s).CharacterCard(t.Context(), "hero"); !errors.Is(err, corecharacter.ErrNotFound) {
		t.Errorf("deleted owner: %v", err)
	}
	for _, fail := range []string{"profile", "player", "equipment", "presence", "activity"} {
		s := sources()
		s.fail, s.err = fail, errors.New("store down")
		if _, err := adapter(s).CharacterCard(t.Context(), "hero"); !errors.Is(err, s.err) {
			t.Errorf("%s failure: %v", fail, err)
		}
	}

	s = sources()
	s.phrase = "やあ"
	s.pets = []home.HomePet{{CustomName: "スラ"}, {CustomName: "ドラ"}}
	s.rows = []placelog.Member{{CharacterID: "guest", Name: "Guest", Color: "#ffffff", IconURL: "javascript:x"}, {Name: "Fourth"}}
	card, err := adapter(s).HomeCard(t.Context(), "hero")
	want := []http.HomeCardMember{{Name: "スラ"}, {Name: "ドラ"}, {Name: "Guest", Color: "#ffffff"}}
	if err != nil || card.Phrase != "やあ" || !slices.Equal(card.Members, want) {
		t.Errorf("home card: %+v, %v", card, err)
	}
	s.pets, s.rows = nil, nil
	if card, err := adapter(s).HomeCard(t.Context(), "hero"); err != nil || card.Phrase != "やあ" || len(card.Members) != 0 {
		t.Errorf("phrase without members: %+v, %v", card, err)
	}
	for _, row := range []placelog.Member{{Name: "a\u202eb", Color: "#ffffff"}, {Name: "Guest", Color: "red;x"}} {
		s := sources()
		s.rows = []placelog.Member{row}
		if _, err := adapter(s).HomeCard(t.Context(), "hero"); !errors.Is(err, character.ErrUnsafePresenceData) {
			t.Errorf("unsafe member %+v: %v", row, err)
		}
	}
	for _, fail := range []string{"profile", "player", "presence", "activity", "home", "members", "phrase"} {
		s := sources()
		s.fail, s.err = fail, errors.New("store down")
		if _, err := adapter(s).HomeCard(t.Context(), "hero"); !errors.Is(err, s.err) {
			t.Errorf("%s failure: %v", fail, err)
		}
	}
}

func TestCharacterShareCardProductionWiring(t *testing.T) {
	t.Parallel()
	a := newScenarioApp(t)
	playerID, _, token, hero := a.registerAccountViaHTTP(true)
	get := func(token, characterID string) (int, string) {
		t.Helper()
		r := httptest.NewRequest(nethttp.MethodGet, "/share/characters/"+characterID, nil)
		r.RemoteAddr = a.remoteAddr
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		a.router.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	clocks := func() (saved, sampled int64) {
		t.Helper()
		if err := a.db.QueryRowContext(t.Context(), `SELECT last_gameplay_at, COALESCE(presence_sampled_at, 0) FROM character_activity WHERE character_id = ?`, hero).Scan(&saved, &sampled); err != nil {
			t.Fatal(err)
		}
		return saved, sampled
	}
	enter := func() {
		t.Helper()
		a.call(token, nethttp.MethodPost, "/api/v1/characters/"+hero+"/actions", `{"action":"presence_enter","params":{"login_message":"<i>hi</i>"}}`, nethttp.StatusOK, nil)
	}

	a.forgetPresence(hero)
	saved, _ := clocks()
	status, body := get("", hero)
	if status != nethttp.StatusOK || !strings.Contains(body, "最終更新日") {
		t.Fatalf("offline card: %d %s", status, body)
	}
	if _, owned := get(token, hero); owned != body {
		t.Error("a session changed the card")
	}
	if after, sampled := clocks(); after != saved || sampled != 0 {
		t.Error("reading the card recorded activity")
	}

	// Entry is a save: it starts an expired sampled clock (login.cgi write_user) but
	// never moves one that is still running.
	enter()
	if status, body = get("", hero); status != nethttp.StatusOK || !strings.Contains(body, "ログイン中") || !strings.Contains(body, "&lt;i&gt;hi&lt;/i&gt;") {
		t.Fatalf("online card: %d %s", status, body)
	}
	if strings.Contains(body, playerID) || strings.Contains(body, token) {
		t.Error("card leaks account data")
	}
	running := time.Now().Unix() - 600
	if _, err := a.db.ExecContext(t.Context(), `UPDATE character_activity SET presence_sampled_at = ? WHERE character_id = ?`, running, hero); err != nil {
		t.Fatal(err)
	}
	enter()
	if _, sampled := clocks(); sampled != running {
		t.Errorf("entry moved a running clock from %d to %d", running, sampled)
	}

	_, missing := get("", "no-such-character")
	ban := func(value string) {
		if _, err := a.db.Exec(`UPDATE players SET banned_at = `+value+` WHERE id = ?`, playerID); err != nil {
			t.Error(err)
		}
	}
	ban("NOW()")
	status, body = get("", hero)
	ban("NULL") // account cleanup needs the player's session
	if status != nethttp.StatusNotFound || body != missing {
		t.Errorf("banned card differs from a missing one: %d %s", status, body)
	}
}

func TestHomeShareCardProductionWiring(t *testing.T) {
	t.Parallel()
	a := newIsolatedScenarioApp(t)
	a.adminKey = "share-card-test"
	a.restart()
	_, _, _, owner := a.registerAccount(false)
	_, guestName, guestToken, guest := a.registerAccount(false)
	get := func() string {
		t.Helper()
		r := httptest.NewRequest(nethttp.MethodGet, "/share/homes/"+owner, nil)
		r.RemoteAddr = a.remoteAddr
		w := httptest.NewRecorder()
		a.router.ServeHTTP(w, r)
		if w.Code != nethttp.StatusOK {
			t.Fatalf("home card: %d %s", w.Code, w.Body)
		}
		return w.Body.String()
	}
	if strings.Contains(get(), guestName) {
		t.Fatal("guest listed before visiting")
	}
	a.command(guestToken, guest, "scene_enter", map[string]any{"destination": "home"}, nethttp.StatusOK)
	a.command(guestToken, guest, "scene_select", map[string]any{"target_kind": "home", "target_id": owner}, nethttp.StatusOK)
	a.command(guestToken, guest, "presence_refresh", map[string]any{}, nethttp.StatusOK)
	for range 2 {
		if body := get(); !strings.Contains(body, guestName) || strings.Contains(body, guest) {
			t.Fatalf("visitor row: %s", body)
		}
	}
	a.command(guestToken, guest, "scene_enter", map[string]any{"destination": "bank"}, nethttp.StatusOK)
	if strings.Contains(get(), guestName) {
		t.Error("guest still listed after leaving")
	}

	playerID, otherName, _, other := a.registerAccount(false)
	members := placelog.NewMembers(a.valkey, placelog.DefaultMemberTTL)
	for _, row := range []placelog.Member{{CharacterID: guest, Name: guestName}, {CharacterID: other, Name: otherName}} {
		if err := members.Refresh(t.Context(), placelog.Place{Kind: "home", ID: owner}, row, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if body := get(); !strings.Contains(body, guestName) || !strings.Contains(body, otherName) {
		t.Fatal("missing visitors before account changes")
	}
	a.call(guestToken, nethttp.MethodDelete, "/players/me", "{}", nethttp.StatusOK, nil)
	if body := get(); strings.Contains(body, guestName) || !strings.Contains(body, otherName) {
		t.Error("deletion should remove only the deleted visitor")
	}
	a.callWithHeaders("", nethttp.MethodPost, "/admin/players/"+playerID+"/ban", "", map[string]string{"X-Admin-Key": a.adminKey}, nethttp.StatusOK, nil)
	if strings.Contains(get(), otherName) {
		t.Error("banned guest still listed")
	}
}
