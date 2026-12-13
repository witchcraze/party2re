package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
)

// cardSources fakes every owning feature; fail names the read that breaks.
type cardSources struct {
	view    character.ProfileView
	owner   coreplayer.Player
	sampled time.Time
	fail    string
	err     error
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

func TestCharacterCardAdapter(t *testing.T) {
	t.Parallel()
	now := time.Unix(1_700_000_000, 0)
	adapter := func(s cardSources) characterCardAdapter {
		return characterCardAdapter{profiles: s, players: s, equipment: s, presence: s, activity: s, now: func() time.Time { return now }}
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
}

func TestCharacterShareCardProductionWiring(t *testing.T) {
	t.Parallel()
	a := newScenarioApp(t)
	playerID, _, token, hero := a.registerAccountViaHTTP(true)
	get := func(token, characterID string) (int, string) {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "/share/characters/"+characterID, nil)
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
		a.call(token, http.MethodPost, "/api/v1/characters/"+hero+"/actions", `{"action":"presence_enter","params":{"login_message":"<i>hi</i>"}}`, http.StatusOK, nil)
	}

	a.forgetPresence(hero)
	saved, _ := clocks()
	status, body := get("", hero)
	if status != http.StatusOK || !strings.Contains(body, "最終更新日") {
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
	if status, body = get("", hero); status != http.StatusOK || !strings.Contains(body, "ログイン中") || !strings.Contains(body, "&lt;i&gt;hi&lt;/i&gt;") {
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
	if status != http.StatusNotFound || body != missing {
		t.Errorf("banned card differs from a missing one: %d %s", status, body)
	}
}
