package main

import (
	"context"
	"errors"
	nethttp "net/http"
	"slices"
	"testing"

	"github.com/witchcraze/party2re/internal/api/http"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
)

type logoutPlayers struct {
	http.PlayerService
	authErr    error
	logoutErr  error
	authCalled bool
	loggedOut  bool
	events     *[]string
}

func (p *logoutPlayers) Authenticate(_ context.Context, sessionID string) (coreplayer.Player, error) {
	p.authCalled = true
	if p.events != nil {
		*p.events = append(*p.events, "authenticate")
	}
	if p.authErr != nil {
		return coreplayer.Player{}, p.authErr
	}
	if sessionID != "s" {
		return coreplayer.Player{}, coreplayer.ErrAuthentication
	}
	return coreplayer.Player{ID: "p"}, nil
}

func (p *logoutPlayers) Logout(context.Context, string) error {
	if p.events != nil {
		*p.events = append(*p.events, "logout")
	}
	if p.logoutErr != nil {
		return p.logoutErr
	}
	p.loggedOut = true
	return nil
}

type logoutCharacters struct {
	char *corecharacter.Character
	err  error
}

func (c logoutCharacters) GetForPlayer(_ context.Context, playerID string) (corecharacter.Character, error) {
	if c.err != nil {
		return corecharacter.Character{}, c.err
	}
	if c.char == nil || playerID != "p" {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return *c.char, nil
}

type leaveRecorder struct {
	left   []string
	err    error
	events *[]string
}

func (l *leaveRecorder) Leave(_ context.Context, id string) error {
	if l.events != nil {
		*l.events = append(*l.events, "leave")
	}
	l.left = append(l.left, id)
	return l.err
}

func TestLogoutLeavesCharacterAndAlwaysLogsOut(t *testing.T) {
	hero := &corecharacter.Character{ID: "a", PlayerID: "p"}

	var events []string
	players, members := &logoutPlayers{events: &events}, &leaveRecorder{events: &events}
	s := placeMemberLogout{PlayerService: players, characters: logoutCharacters{char: hero}, members: members}
	if err := s.Logout(context.Background(), "s"); err != nil || !players.loggedOut || !slices.Equal(members.left, []string{"a"}) {
		t.Fatalf("logout: %v, logged out %v, left %v", err, players.loggedOut, members.left)
	}
	if !slices.Equal(events, []string{"authenticate", "logout", "leave"}) {
		t.Fatalf("call order: got %v, want [authenticate logout leave]", events)
	}
	// Missing character (non-playable account) and lookup errors never block logout.
	players, members = &logoutPlayers{}, &leaveRecorder{}
	s = placeMemberLogout{PlayerService: players, characters: logoutCharacters{}, members: members}
	if err := s.Logout(context.Background(), "s"); err != nil || !players.loggedOut || len(members.left) != 0 {
		t.Fatalf("missing character: %v, logged out %v, left %v", err, players.loggedOut, members.left)
	}
	players, members = &logoutPlayers{}, &leaveRecorder{}
	s = placeMemberLogout{PlayerService: players, characters: logoutCharacters{err: errors.New("storage down")}, members: members}
	if err := s.Logout(context.Background(), "s"); err != nil || !players.loggedOut || len(members.left) != 0 {
		t.Fatalf("lookup failed: %v, logged out %v, left %v", err, players.loggedOut, members.left)
	}
	// A failed removal or an unknown session never blocks logout.
	players, members = &logoutPlayers{}, &leaveRecorder{err: errors.New("down")}
	s = placeMemberLogout{PlayerService: players, characters: logoutCharacters{char: hero}, members: members}
	if err := s.Logout(context.Background(), "s"); err != nil || !players.loggedOut {
		t.Fatalf("failed leave blocked logout: %v %v", err, players.loggedOut)
	}
	players, members = &logoutPlayers{}, &leaveRecorder{}
	s = placeMemberLogout{PlayerService: players, characters: logoutCharacters{char: hero}, members: members}
	if err := s.Logout(context.Background(), "x"); err != nil || !players.loggedOut || len(members.left) != 0 {
		t.Fatalf("unknown session: %v %v %v", err, players.loggedOut, members.left)
	}
	players, members = &logoutPlayers{authErr: errors.New("lookup failed")}, &leaveRecorder{}
	s = placeMemberLogout{PlayerService: players, characters: logoutCharacters{char: hero}, members: members}
	if err := s.Logout(context.Background(), "s"); err != nil || !players.loggedOut || len(members.left) != 0 {
		t.Fatalf("session lookup failed: %v %v %v", err, players.loggedOut, members.left)
	}
}

func TestLogoutFailureDoesNotLeavePlaceMembers(t *testing.T) {
	hero := &corecharacter.Character{ID: "a", PlayerID: "p"}
	for _, wantErr := range []error{
		coreplayer.ErrInvalidSession,
		errors.New("valkey unavailable"),
	} {
		players, members := &logoutPlayers{logoutErr: wantErr}, &leaveRecorder{}
		s := placeMemberLogout{PlayerService: players, characters: logoutCharacters{char: hero}, members: members}
		err := s.Logout(context.Background(), "s")
		if !errors.Is(err, wantErr) {
			t.Fatalf("logout error: got %v, want %v", err, wantErr)
		}
		if len(members.left) != 0 {
			t.Fatalf("expected no place member removal on logout error %v, got %v", wantErr, members.left)
		}
	}
}

func TestLogoutSkipsPATPlaceMemberRemoval(t *testing.T) {
	hero := &corecharacter.Character{ID: "a", PlayerID: "p"}
	for _, token := range []string{
		coreplayer.APITokenPrefix + "secret",
		"  " + coreplayer.APITokenPrefix + "secret",
	} {
		players, members := &logoutPlayers{}, &leaveRecorder{}
		s := placeMemberLogout{PlayerService: players, characters: logoutCharacters{char: hero}, members: members}
		if err := s.Logout(context.Background(), token); err != nil || !players.loggedOut || players.authCalled || len(members.left) != 0 {
			t.Fatalf("token %q: err=%v loggedOut=%v authCalled=%v left=%v", token, err, players.loggedOut, players.authCalled, members.left)
		}
	}
}

// Whoever moves is seen in the new place at once, without a further command, as
// legacy auto_reload loads that place (lib/system.cgi idou).
func TestMoverIsSeenByOthersInTheNewPlace(t *testing.T) {
	t.Parallel()
	a := newScenarioApp(t)
	_, _, watcherToken, watcher := a.registerAccount(true)
	_, name, token, mover := a.registerAccount(true)
	a.command(watcherToken, watcher, "scene_enter", map[string]any{"destination": "tavern"}, nethttp.StatusOK)
	seen := func() int {
		t.Helper()
		var observed http.PlayerContextResponse
		a.call(watcherToken, nethttp.MethodGet, "/api/v1/characters/"+watcher+"/context", "", nethttp.StatusOK, &observed)
		count := 0
		for _, m := range observed.Scene.Members {
			if m.Name == name {
				count++
			}
		}
		return count
	}
	if n := seen(); n != 0 {
		t.Fatalf("listed %d times before arriving", n)
	}
	a.command(token, mover, "scene_enter", map[string]any{"destination": "tavern"}, nethttp.StatusOK)
	if n := seen(); n != 1 {
		t.Fatalf("listed %d times after arriving", n)
	}
	a.elapseActionWait(mover)
	a.command(token, mover, "scene_back", map[string]any{}, nethttp.StatusOK)
	if n := seen(); n != 0 {
		t.Fatalf("listed %d times after leaving", n)
	}
}
