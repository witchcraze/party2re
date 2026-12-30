package party_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/runhosttest"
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
				client := testutil.OpenValkey(t)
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
				if err := svc.RenewLobby(ctx, tc.lobby, tc.actor, runhosttest.Idle{}.PublishRow); !errors.Is(err, tc.want) {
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
			if err := svc.RenewLobby(ctx, closed.ID, ally, runhosttest.Idle{}.PublishRow); !errors.Is(err, party.ErrNotFound) && !errors.Is(err, party.ErrPartyNotRecruiting) {
				t.Fatalf("renew after timeout = %v", err)
			}
		})
	}
}

type failingRenewIdleStore struct {
	party.LobbyTimeoutRepository
	failRemaining int
	calls         int
	err           error
}

func (f *failingRenewIdleStore) RenewLobby(ctx context.Context, id, characterID string, now time.Time) error {
	f.calls++
	if f.failRemaining > 0 {
		f.failRemaining--
		return f.err
	}
	return f.LobbyTimeoutRepository.RenewLobby(ctx, id, characterID, now)
}

func TestRenewLobbySpeechPublishAndBoundedRecovery(t *testing.T) {
	ctx := t.Context()
	start := time.Now().UTC().Truncate(time.Millisecond)
	now := start
	clock := func() time.Time { return now }

	repo := party.NewMemoryRepository(party.WithLobbyClock(clock))
	p := sampleTestParty(id.New(), id.New(), "SpeechLobby")
	ally := id.New()
	seedIdleLobby(t, repo, p, ally)
	store := &failingRenewIdleStore{LobbyTimeoutRepository: repo}
	svc := newIdleService(t, repo, store, &sleepRecorder{deadlines: map[string][]time.Time{}}, clock)

	dueAt := func(at time.Duration) bool {
		ids, err := repo.DueLobbies(ctx, start.Add(at), 50)
		if err != nil {
			t.Fatal(err)
		}
		return slices.Contains(ids, p.ID)
	}

	// 1. Unadmitted outsider does not run publish or renew.
	now = start.Add(20 * time.Minute)
	pubCalls := 0
	if err := svc.RenewLobby(ctx, p.ID, "outsider", func(context.Context) error { pubCalls++; return nil }); !errors.Is(err, party.ErrCharacterNotInParty) {
		t.Fatalf("outsider renew = %v, want ErrCharacterNotInParty", err)
	}
	if pubCalls != 0 || store.calls != 0 || !dueAt(31*time.Minute) {
		t.Fatalf("outsider touched publish=%d renew=%d due31m=%v", pubCalls, store.calls, dueAt(31*time.Minute))
	}

	// 2. Known publish failure leaves the original idle deadline unchanged.
	appendErr := errors.New("placelog append failed")
	if err := svc.RenewLobby(ctx, p.ID, ally, func(context.Context) error { pubCalls++; return appendErr }); !errors.Is(err, appendErr) {
		t.Fatalf("publish failure = %v, want %v", err, appendErr)
	}
	if pubCalls != 1 || store.calls != 0 || !dueAt(31*time.Minute) {
		t.Fatalf("publish failure renewed lobby: pub=%d renew=%d due31m=%v", pubCalls, store.calls, dueAt(31*time.Minute))
	}

	// 3. Transient renewal failure after a committed publish retries once and succeeds.
	store.failRemaining = 1
	store.err = errors.New("valkey transient")
	if err := svc.RenewLobby(ctx, p.ID, ally, func(context.Context) error { pubCalls++; return nil }); err != nil {
		t.Fatalf("transient renewal failure = %v, want nil", err)
	}
	if pubCalls != 2 || store.calls != 2 || dueAt(49*time.Minute) || !dueAt(51*time.Minute) {
		t.Fatalf("transient retry state: pub=%d renew=%d due49m=%v due51m=%v", pubCalls, store.calls, dueAt(49*time.Minute), dueAt(51*time.Minute))
	}

	// 4. Persistent renewal failure after a committed publish returns a bounded nil outcome (1 retry max).
	now = start.Add(40 * time.Minute)
	store.calls = 0
	store.failRemaining = 5
	if err := svc.RenewLobby(ctx, p.ID, ally, func(context.Context) error { pubCalls++; return nil }); err != nil {
		t.Fatalf("persistent renewal failure after publish = %v, want bounded nil", err)
	}
	if pubCalls != 3 || store.calls != 2 {
		t.Fatalf("persistent retry count: pub=%d renew=%d, want pub=3 renew=2", pubCalls, store.calls)
	}

	// 5. Handoff boundary rejects without calling publish or renewing.
	svc.SetLobbyBoundaries(map[string]party.LobbyBoundary{"": party.LobbyBoundaryStub{LiveErr: runhost.HandedOffError{}}})
	if err := svc.RenewLobby(ctx, p.ID, ally, func(context.Context) error { pubCalls++; return nil }); !errors.Is(err, party.ErrPartyNotRecruiting) {
		t.Fatalf("handed-off renew = %v, want ErrPartyNotRecruiting", err)
	}
	if pubCalls != 3 {
		t.Fatalf("handed-off lobby invoked publish: pub=%d", pubCalls)
	}
}

type lockGuardPartyRepo struct {
	party.Repository
	getCalls  int
	lockCalls int
}

func (r *lockGuardPartyRepo) GetParty(ctx context.Context, partyID string) (party.Party, error) {
	r.getCalls++
	return r.Repository.GetParty(ctx, partyID)
}

func (r *lockGuardPartyRepo) WithPartyAdventureLock(ctx context.Context, partyID string, fn func(context.Context) error) error {
	r.lockCalls++
	return r.Repository.WithPartyAdventureLock(ctx, partyID, fn)
}

func TestRenewLobbyRejectsNilPublishBeforeLock(t *testing.T) {
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Millisecond)
	base := party.NewMemoryRepository(party.WithLobbyClock(func() time.Time { return now }))
	repo := &lockGuardPartyRepo{Repository: base}
	svc := newIdleService(t, repo, base, &sleepRecorder{deadlines: map[string][]time.Time{}}, func() time.Time { return now })

	if err := svc.RenewLobby(ctx, "party-1", "actor-1", nil); err == nil {
		t.Fatal("RenewLobby(nil publish) = nil, want error")
	}
	if repo.getCalls != 0 || repo.lockCalls != 0 {
		t.Fatalf("nil publish entered repo/lock path: gets=%d locks=%d", repo.getCalls, repo.lockCalls)
	}
}
