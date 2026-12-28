package casino_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/casino"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/testutil/casinotest"
)

type sleepTimerFunc func(ctx context.Context, category, actor string, until time.Time) error

func (f sleepTimerFunc) ExtendLockUntil(ctx context.Context, category, actor string, until time.Time) error {
	return f(ctx, category, actor, until)
}

func TestPurgeIdleRoomsDefersDeadlineExhaustedRoom(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		newRepo func(t *testing.T) casino.RoomRepository
	}{
		{
			name:    "memory",
			newRepo: func(t *testing.T) casino.RoomRepository { return casinotest.NewMemoryRoomRepository() },
		},
		{
			name: "valkey",
			newRepo: func(t *testing.T) casino.RoomRepository {
				t.Helper()
				repo, err := casino.NewValkeyRoomRepository(newInMemoryValkeyClient(), casinotest.Nameless{})
				if err != nil {
					t.Fatal(err)
				}
				return repo
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			now := time.Now().UTC().Truncate(time.Second)
			repo := tc.newRepo(t)

			r1 := casino.Room{ID: "room-1", Status: casino.RoomStatusWaiting, UpdatedAt: now.Add(-40 * time.Minute)}
			r2 := casino.Room{ID: "room-2", Status: casino.RoomStatusWaiting, UpdatedAt: now.Add(-35 * time.Minute)}
			if err := repo.CreateRoom(ctx, r1, casino.RoomMember{RoomID: r1.ID, CharacterID: "c1", JoinedAt: r1.UpdatedAt, LastActionAt: r1.UpdatedAt}); err != nil {
				t.Fatal(err)
			}
			if err := repo.CreateRoom(ctx, r2, casino.RoomMember{RoomID: r2.ID, CharacterID: "c2", JoinedAt: r2.UpdatedAt, LastActionAt: r2.UpdatedAt}); err != nil {
				t.Fatal(err)
			}

			charRepo := &inMemoryCharRepo{chars: map[string]corecharacter.Character{
				"c1": {ID: "c1"},
				"c2": {ID: "c2"},
			}}
			txProvider := &rollbackCharTxProvider{repo: charRepo}
			stallC1 := true
			var attempted []string
			swept := map[string]bool{}
			svc, err := casino.NewService(
				newMockPrizeCasinoRepo(), casinotest.WithStubs(),
				casino.WithRoomRepository(repo),
				casino.WithCharacterRepository(charRepo),
				casino.WithTransactionProvider(txProvider),
				casino.WithIdleRoomSleep(sleepTimerFunc(func(callCtx context.Context, category, actor string, _ time.Time) error {
					if category != timer.CategorySleep {
						return fmt.Errorf("unexpected sleep category %q", category)
					}
					attempted = append(attempted, actor)
					if stallC1 && actor == "c1" {
						<-callCtx.Done()
						return callCtx.Err()
					}
					swept[actor] = true
					return nil
				})),
			)
			if err != nil {
				t.Fatal(err)
			}

			// Tick 1: room-1 exhausts the tick deadline; deferral must still succeed
			// using a bounded non-expired context so room-1 moves behind room-2.
			tick1Ctx, cancel1 := context.WithTimeout(ctx, 20*time.Millisecond)
			defer cancel1()
			if err := casino.PurgeIdleRoomsAtForTest(svc, tick1Ctx, now); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("tick 1 error = %v, want context.DeadlineExceeded", err)
			}
			if swept["c2"] {
				t.Fatalf("tick 1 swept c2 after deadline exhaustion")
			}

			// Tick 2: room-2 is attempted first and purged even while room-1 still stalls.
			attempted = nil
			tick2Ctx, cancel2 := context.WithTimeout(ctx, 20*time.Millisecond)
			defer cancel2()
			if err := casino.PurgeIdleRoomsAtForTest(svc, tick2Ctx, now); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("tick 2 error = %v, want context.DeadlineExceeded from stalled room-1", err)
			}
			if !swept["c2"] {
				t.Fatalf("tick 2 did not sweep follower room-2; attempted = %v", attempted)
			}
			if len(attempted) < 1 || attempted[0] != "c2" {
				t.Fatalf("tick 2 attempted = %v, want c2 first", attempted)
			}
			if detail, err := repo.GetRoomForPurge(ctx, r2.ID); err == nil && detail.Room.Status != casino.RoomStatusDisbanded {
				t.Fatalf("room-2 still live after tick 2: %+v", detail.Room)
			}

			// Tick 3: once room-1 stops stalling, it is purged cleanly.
			stallC1 = false
			if err := casino.PurgeIdleRoomsAtForTest(svc, ctx, now); err != nil {
				t.Fatalf("tick 3 error = %v", err)
			}
			if !swept["c1"] {
				t.Fatalf("tick 3 did not sweep recovered room-1")
			}
		})
	}
}

type deferSpyRoomRepo struct {
	casino.RoomRepository
	deferCalls int
	deferCtx   context.Context
}

func (r *deferSpyRoomRepo) DeferIdleRoom(ctx context.Context, roomID string, cutoff time.Time) error {
	r.deferCalls++
	r.deferCtx = ctx
	return r.RoomRepository.DeferIdleRoom(ctx, roomID, cutoff)
}

func TestPurgeIdleRoomsSkipsDeferralOnParentCancel(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC().Truncate(time.Second)
	base := casinotest.NewMemoryRoomRepository()
	spy := &deferSpyRoomRepo{RoomRepository: base}

	r1 := casino.Room{ID: "room-1", Status: casino.RoomStatusWaiting, UpdatedAt: now.Add(-40 * time.Minute)}
	if err := base.CreateRoom(t.Context(), r1, casino.RoomMember{RoomID: r1.ID, CharacterID: "c1", JoinedAt: r1.UpdatedAt, LastActionAt: r1.UpdatedAt}); err != nil {
		t.Fatal(err)
	}
	charRepo := &inMemoryCharRepo{chars: map[string]corecharacter.Character{"c1": {ID: "c1"}}}
	txProvider := &rollbackCharTxProvider{repo: charRepo}

	parentCtx, cancelParent := context.WithCancel(t.Context())
	defer cancelParent()

	svc, err := casino.NewService(
		newMockPrizeCasinoRepo(), casinotest.WithStubs(),
		casino.WithRoomRepository(spy),
		casino.WithCharacterRepository(charRepo),
		casino.WithTransactionProvider(txProvider),
		casino.WithIdleRoomSleep(sleepTimerFunc(func(callCtx context.Context, category, _ string, _ time.Time) error {
			if category != timer.CategorySleep {
				return fmt.Errorf("unexpected sleep category %q", category)
			}
			cancelParent()
			return callCtx.Err()
		})),
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := casino.PurgeIdleRoomsAtForTest(svc, parentCtx, now); !errors.Is(err, context.Canceled) {
		t.Fatalf("PurgeIdleRooms error = %v, want context.Canceled", err)
	}
	if spy.deferCalls != 0 {
		t.Fatalf("DeferIdleRoom called %d times on parent cancel, want 0", spy.deferCalls)
	}
}

func TestPurgeIdleRoomsBoundsBatchSize(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		newRepo func(t *testing.T) casino.RoomRepository
	}{
		{
			name:    "memory",
			newRepo: func(t *testing.T) casino.RoomRepository { return casinotest.NewMemoryRoomRepository() },
		},
		{
			name: "valkey",
			newRepo: func(t *testing.T) casino.RoomRepository {
				t.Helper()
				repo, err := casino.NewValkeyRoomRepository(newInMemoryValkeyClient(), casinotest.Nameless{})
				if err != nil {
					t.Fatal(err)
				}
				return repo
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			now := time.Now().UTC().Truncate(time.Second)
			repo := tc.newRepo(t)
			chars := make(map[string]corecharacter.Character, 51)
			for i := range 51 {
				roomID := fmt.Sprintf("room-%02d", i)
				charID := fmt.Sprintf("char-%02d", i)
				chars[charID] = corecharacter.Character{ID: charID}
				r := casino.Room{
					ID:        roomID,
					Status:    casino.RoomStatusWaiting,
					UpdatedAt: now.Add(-40*time.Minute + time.Duration(i)*time.Second),
				}
				if err := repo.CreateRoom(ctx, r, casino.RoomMember{RoomID: roomID, CharacterID: charID, JoinedAt: r.UpdatedAt, LastActionAt: r.UpdatedAt}); err != nil {
					t.Fatal(err)
				}
			}
			charRepo := &inMemoryCharRepo{chars: chars}
			txProvider := &rollbackCharTxProvider{repo: charRepo}
			swept := 0
			svc, err := casino.NewService(
				newMockPrizeCasinoRepo(), casinotest.WithStubs(),
				casino.WithRoomRepository(repo),
				casino.WithCharacterRepository(charRepo),
				casino.WithTransactionProvider(txProvider),
				casino.WithIdleRoomSleep(sleepTimerFunc(func(_ context.Context, category, _ string, _ time.Time) error {
					if category != timer.CategorySleep {
						return fmt.Errorf("unexpected sleep category %q", category)
					}
					swept++
					return nil
				})),
			)
			if err != nil {
				t.Fatal(err)
			}

			for _, want := range []int{50, 51} {
				if err := casino.PurgeIdleRoomsAtForTest(svc, ctx, now); err != nil {
					t.Fatalf("PurgeIdleRooms error = %v", err)
				}
				if swept != want {
					t.Fatalf("swept = %d, want %d", swept, want)
				}
			}
		})
	}
}

func TestPurgeIdleRoomsUsesConfiguredIdle(t *testing.T) {
	t.Parallel()
	idle := timer.RoomIdle{Timeout: 3 * time.Hour, Sleep: 5 * time.Hour}
	repo, err := casino.NewValkeyRoomRepository(newInMemoryValkeyClient(), casinotest.Nameless{}, casino.WithValkeyRoomIdle(idle))
	if err != nil {
		t.Fatal(err)
	}
	last := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)
	room := casino.Room{ID: "room", Status: casino.RoomStatusWaiting, UpdatedAt: last}
	if err := repo.CreateRoom(t.Context(), room, casino.RoomMember{RoomID: room.ID, CharacterID: "c1", JoinedAt: last, LastActionAt: last}); err != nil {
		t.Fatal(err)
	}
	chars := &inMemoryCharRepo{chars: map[string]corecharacter.Character{"c1": {ID: "c1"}}}
	var slept []time.Time
	svc, err := casino.NewService(newMockPrizeCasinoRepo(), casinotest.WithStubs(), casino.WithRoomRepository(repo), casino.WithCharacterRepository(chars),
		casino.WithTransactionProvider(&rollbackCharTxProvider{repo: chars}), casino.WithRoomIdle(idle),
		casino.WithIdleRoomSleep(sleepTimerFunc(func(_ context.Context, _, _ string, until time.Time) error {
			slept = append(slept, until)
			return nil
		})))
	if err != nil {
		t.Fatal(err)
	}
	// An hour old, the room is past the default timeout but still live.
	if rooms, err := svc.ListRooms(t.Context()); err != nil || len(rooms) != 1 {
		t.Fatalf("live rooms %+v, %v", rooms, err)
	}
	if err := casino.PurgeIdleRoomsAtForTest(svc, t.Context(), last.Add(idle.Timeout)); err != nil || len(slept) != 0 {
		t.Fatalf("at the timeout: slept %v, %v", slept, err)
	}
	if err := casino.PurgeIdleRoomsAtForTest(svc, t.Context(), last.Add(idle.Timeout+time.Second)); err != nil || len(slept) != 1 || !slept[0].Equal(last.Add(idle.Sleep)) {
		t.Fatalf("past the timeout: slept %v, %v; want until %v", slept, err, last.Add(idle.Sleep))
	}
}
