package player

import (
	"context"
	"errors"
	"testing"

	coreplayer "github.com/witchcraze/party2re/internal/core/player"
)

func TestPopulation(t *testing.T) {
	t.Parallel()
	players := &playerRepositoryStub{players: []coreplayer.Player{{ID: "p1"}, {ID: "p2"}}}
	for _, tc := range []struct{ configured, want int }{{5, 5}, {0, 0}, {-1, 0}} {
		svc, err := NewService(players, &sessionRepositoryStub{}, WithMaxPlayers(tc.configured))
		if err != nil {
			t.Fatal(err)
		}
		registered, limit, err := svc.Population(context.Background())
		if err != nil || registered != 2 || limit != tc.want {
			t.Fatalf("limit %d: got %d/%d, %v", tc.configured, registered, limit, err)
		}
	}

	boom := errors.New("boom")
	svc, err := NewService(&playerRepositoryStub{countActiveErr: boom}, &sessionRepositoryStub{})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.Population(context.Background()); !errors.Is(err, boom) {
		t.Fatalf("count error: %v", err)
	}
}
