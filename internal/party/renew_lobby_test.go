package party_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/party"
)

type lobbyStore interface {
	party.Repository
	party.LobbyTimeoutRepository
}

// Talk renews a waiting lobby for its members, and for spectators when it
// admits visitors; the Valkey script and the memory adapter agree.
func TestRenewLobbyAdmitsMembersAndVisitors(t *testing.T) {
	for _, store := range []string{"memory", "valkey"} {
		t.Run(store, func(t *testing.T) {
			ctx := t.Context()
			start := time.Now().UTC().Truncate(time.Millisecond)
			now := start
			clock := func() time.Time { return now }
			var repo lobbyStore = party.NewMemoryRepository(party.WithLobbyClock(clock))
			open := sampleTestParty(id.New(), id.New(), "Open")
			open.AllowSpectators = true
			closed := sampleTestParty(id.New(), id.New(), "Closed")
			ally, outsider := id.New(), id.New()
			if store == "valkey" {
				client, closeClient := getLiveValkeyClient(t)
				t.Cleanup(closeClient)
				prefix := "party2:test:party-lobby:" + id.New() + ":"
				t.Cleanup(func() {
					keys := []string{prefix + "lobbies", prefix + "lobby:" + open.ID, prefix + "lobby:" + closed.ID}
					for _, actor := range []string{open.LeaderCharacterID, closed.LeaderCharacterID, ally} {
						keys = append(keys, prefix+"character:"+actor)
					}
					for _, key := range keys {
						if err := client.Do(context.Background(), client.B().Del().Key(key).Build()).Error(); err != nil {
							t.Error(err)
						}
					}
				})
				repo = party.NewValkeyRepository(client, party.WithLobbyKeyPrefix(prefix+"lobby:"),
					party.WithCharacterKeyPrefix(prefix+"character:"), party.WithLobbiesIndexKey(prefix+"lobbies"), party.WithLobbyClock(clock))
			}
			svc := newIdleService(t, repo, repo, &sleepRecorder{deadlines: map[string][]time.Time{}}, clock)
			seedIdleLobby(t, repo, open)
			seedIdleLobby(t, repo, closed, ally)

			now = start.Add(20 * time.Minute)
			for _, tc := range []struct {
				lobby, actor string
				want         error
			}{
				{closed.ID, outsider, party.ErrCharacterNotInParty},
				{"missing-" + id.New(), ally, party.ErrNotFound},
				{closed.ID, ally, nil},
				{open.ID, outsider, nil},
			} {
				if err := svc.RenewLobby(ctx, tc.lobby, tc.actor); !errors.Is(err, tc.want) {
					t.Fatalf("renew %s by %s = %v, want %v", tc.lobby, tc.actor, err, tc.want)
				}
			}
			due := func(at time.Duration) []string {
				t.Helper()
				ids, err := repo.DueLobbies(ctx, start.Add(at), 50)
				if err != nil {
					t.Fatal(err)
				}
				return slices.DeleteFunc(ids, func(id string) bool { return id != open.ID && id != closed.ID })
			}
			if ids := due(49 * time.Minute); len(ids) != 0 {
				t.Fatalf("renewed lobbies due before their new deadline: %v", ids)
			}
			if ids := due(51 * time.Minute); len(ids) != 2 {
				t.Fatalf("renewed lobbies due after their new deadline = %v", ids)
			}

			// A timed-out lobby is no longer waiting, so talk cannot revive it.
			now = start.Add(51 * time.Minute)
			if err := svc.SweepIdle(ctx); err != nil {
				t.Fatal(err)
			}
			if err := svc.RenewLobby(ctx, closed.ID, ally); !errors.Is(err, party.ErrNotFound) && !errors.Is(err, party.ErrPartyNotRecruiting) {
				t.Fatalf("renew after timeout = %v", err)
			}
		})
	}
}
