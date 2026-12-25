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

	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/home"
	"github.com/witchcraze/party2re/internal/placelog"
)

type stubHomeShareCard struct {
	data home.ShareCardData
	err  error
}

func (s stubHomeShareCard) GetShareCardData(context.Context, string) (home.ShareCardData, error) {
	return s.data, s.err
}

func TestHomeShareCardSource(t *testing.T) {
	t.Parallel()
	residents, phrase, err := homeShareCardSource{homes: stubHomeShareCard{
		data: home.ShareCardData{ResidentNames: []string{"スラ"}, Phrase: "やあ"},
	}}.HomeCardData(t.Context(), "hero")
	if err != nil || phrase != "やあ" || !slices.Equal(residents, []string{"スラ"}) {
		t.Fatalf("passthrough: %v, %q, %v", residents, phrase, err)
	}
	storage := errors.New("store down")
	for name, tc := range map[string]struct {
		in   error
		want error
	}{
		"missing home":  {home.ErrCharacterNotFound, corecharacter.ErrNotFound},
		"unsafe phrase": {home.ErrUnsafePhrase, character.ErrUnsafePresenceData},
		"storage error": {storage, storage},
	} {
		if _, _, err := (homeShareCardSource{homes: stubHomeShareCard{err: tc.in}}).HomeCardData(t.Context(), "hero"); !errors.Is(err, tc.want) {
			t.Errorf("%s: got %v, want %v", name, err, tc.want)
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
	_, ownerName, _, owner := a.registerAccount(false)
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
	a.command(guestToken, guest, "scene_home", map[string]any{"owner_name": ownerName}, nethttp.StatusOK)
	a.elapseActionWait(guest)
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
	a.call(guestToken, nethttp.MethodDelete, "/players/me", `{"password":"testpassword123"}`, nethttp.StatusOK, nil)
	if body := get(); strings.Contains(body, guestName) || !strings.Contains(body, otherName) {
		t.Error("deletion should remove only the deleted visitor")
	}
	a.callWithHeaders("", nethttp.MethodPost, "/admin/players/"+playerID+"/ban", "", map[string]string{"X-Admin-Key": a.adminKey}, nethttp.StatusOK, nil)
	if strings.Contains(get(), otherName) {
		t.Error("banned guest still listed")
	}
}
