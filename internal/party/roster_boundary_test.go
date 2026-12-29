package party

import (
	"context"
	"errors"
	"testing"
)

// LobbyBoundaryStub is a lobby that has not started, unless LiveErr is set.
type LobbyBoundaryStub struct {
	LiveErr, ReadErr error
}

func (b LobbyBoundaryStub) WithWaitingLobby(ctx context.Context, _ string, fn func(context.Context) error) error {
	if b.LiveErr != nil {
		return b.LiveErr
	}
	return fn(ctx)
}

func (b LobbyBoundaryStub) CheckWaitingLobby(context.Context, string) error {
	return b.ReadErr
}

func TestLobbyBoundaryDispatch(t *testing.T) {
	svc, repo, _ := setupTestService(t)
	ctx := t.Context()
	normal := errors.New("normal writer")
	challenge := errors.New("challenge writer")
	dungeon := errors.New("dungeon writer")
	boundaries := map[string]LobbyBoundary{
		"":            LobbyBoundaryStub{LiveErr: normal},
		KindChallenge: LobbyBoundaryStub{LiveErr: challenge},
		KindDungeon:   LobbyBoundaryStub{LiveErr: dungeon},
	}
	svc.SetLobbyBoundaries(boundaries)
	for kind, want := range map[string]error{"": normal, KindChallenge: challenge, KindDungeon: dungeon} {
		repo.parties["live"] = Party{ID: "live", Kind: kind}
		if _, err := svc.JoinParty(ctx, "live", "actor", ""); !errors.Is(err, want) {
			t.Fatalf("kind %q: got %v, want %v", kind, err, want)
		}
	}
	if _, err := svc.JoinParty(ctx, "missing", "actor", ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing lobby must skip all writers, got %v", err)
	}
	failure := errors.New("read failed")
	boundaries[KindDungeon] = LobbyBoundaryStub{ReadErr: failure}
	if _, err := svc.JoinParty(ctx, "missing", "actor", ""); !errors.Is(err, failure) {
		t.Fatalf("missing lobby read = %v, want %v", err, failure)
	}
}
