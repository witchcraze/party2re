package guild_test

import (
	"context"
	"errors"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

func TestFoundMovesTheFounderOnlyAfterTheFoundingCommits(t *testing.T) {
	commitErr, moveErr := errors.New("commit failure"), errors.New("move failure")
	for name, tc := range map[string]struct {
		commitErr, moveErr error
		unwired            bool
		created, moves     int
	}{
		"moved":            {created: 1, moves: 1},
		"move failed":      {moveErr: moveErr, created: 1, moves: 1},
		"founding refused": {commitErr: commitErr, created: 1},
		"no mover":         {unwired: true},
	} {
		t.Run(name, func(t *testing.T) {
			created, moves, committed := 0, 0, false
			svc, err := guild.NewService(&mockGuildRepo{
				createGuildFn: func(_ context.Context, g guild.Guild, m guild.Member, _ int) (guild.Guild, guild.Member, corecharacter.Character, error) {
					created++
					committed = tc.commitErr == nil
					return g, m, corecharacter.Character{ID: m.CharacterID, PlayerID: "owner"}, tc.commitErr
				},
			}, guild.WithTransactionProvider(txtest.Passthrough{}))
			if err != nil {
				t.Fatal(err)
			}
			if !tc.unwired {
				svc.SetFounderMover(func(_ context.Context, playerID, characterID string) error {
					if !committed || playerID != "owner" || characterID != "founder" {
						t.Fatalf("moved %s/%s, committed=%v", playerID, characterID, committed)
					}
					moves++
					return tc.moveErr
				})
			}
			got, err := svc.Found(context.Background(), "founder", "Knights")
			if created != tc.created || moves != tc.moves {
				t.Fatalf("created=%d moves=%d", created, moves)
			}
			if tc.unwired || tc.commitErr != nil {
				if err == nil || got != (guild.Founding{}) || !errors.Is(err, tc.commitErr) && !tc.unwired {
					t.Fatalf("refused founding: %+v %v", got, err)
				}
				return
			}
			if err != nil || got.Guild.Name != "Knights" || got.Founder.ID != "founder" || got.Moved != (tc.moveErr == nil) {
				t.Fatalf("founding: %+v %v", got, err)
			}
		})
	}
}
