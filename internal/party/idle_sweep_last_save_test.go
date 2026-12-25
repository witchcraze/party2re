package party_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/adventure"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

type stubPartyActivity map[string]time.Time

func (a stubPartyActivity) LastSave(_ context.Context, characterID string) (time.Time, error) {
	return a[characterID], nil
}

type trackingCharRepo struct {
	party.CharacterRepository
	chars map[string]corecharacter.Character
}

func (r *trackingCharRepo) FindByID(_ context.Context, id string) (corecharacter.Character, error) {
	c, ok := r.chars[id]
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return c, nil
}

func (r *trackingCharRepo) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	return r.FindByID(ctx, id)
}

func (r *trackingCharRepo) Update(_ context.Context, c corecharacter.Character) error {
	r.chars[c.ID] = c
	return nil
}

func TestSweepIdle_LastSaveDeadlinesAndRetry(t *testing.T) {
	run := func(t *testing.T, useValkey bool) {
		ctx := t.Context()
		t0 := time.Now().UTC().Add(2 * time.Hour).Truncate(time.Millisecond)
		now := t0

		memberBefore := id.New()
		memberAfter := id.New()
		memberElapsed := id.New()
		partyID := id.New()

		chars := &trackingCharRepo{chars: map[string]corecharacter.Character{
			memberBefore:  {ID: memberBefore, Name: "Before"},
			memberAfter:   {ID: memberAfter, Name: "After"},
			memberElapsed: {ID: memberElapsed, Name: "Elapsed"},
		}}

		var repo party.Repository
		var idleStore party.LobbyTimeoutRepository
		if useValkey {
			_, vr, _ := liveLobbyRepositoryWithClock(t, []string{partyID}, []string{memberBefore, memberAfter, memberElapsed}, func() time.Time { return now })
			repo, idleStore = vr, vr
		} else {
			mr := party.NewMemoryRepository(party.WithLobbyClock(func() time.Time { return now }))
			repo, idleStore = mr, mr
		}

		// Lobby last activity at t0 (created at t0); sweep at t0 + 31m:
		// - memberBefore:  lastSave = t0 - 10m (before room activity) -> deadline t0 + 50m (unexpired)
		// - memberAfter:   lastSave = t0 + 20m (after room activity)  -> deadline t0 + 80m (unexpired)
		// - memberElapsed: lastSave = t0 - 40m (> 1h before cleanup)  -> deadline t0 + 20m (elapsed)
		activity := stubPartyActivity{
			memberBefore:  t0.Add(-10 * time.Minute),
			memberAfter:   t0.Add(20 * time.Minute),
			memberElapsed: t0.Add(-40 * time.Minute),
		}

		sleep := &sleepRecorder{
			failActor: memberAfter,
			deadlines: make(map[string][]time.Time),
		}
		svc, err := party.NewService(
			repo,
			chars,
			liveTestStageProvider{},
			adventure.CalculateExitFatigue,
			party.WithStubs(),
			party.WithIdleSweep(idleStore, sleep),
			party.WithActivityReader(activity),
			party.WithClock(func() time.Time { return now }),
			party.WithTransactionProvider(txtest.Passthrough{}),
		)
		if err != nil {
			t.Fatal(err)
		}

		p := sampleTestParty(partyID, memberBefore, "WaitingLobby")
		p.CreatedAt, p.UpdatedAt = t0, t0
		seedIdleLobby(t, repo, p, memberAfter, memberElapsed)
		now = t0.Add(31 * time.Minute)

		wantBefore := activity[memberBefore].Add(time.Hour)
		wantAfter := activity[memberAfter].Add(time.Hour)

		// First sweep fails while publishing memberAfter's timer.
		if err := svc.SweepIdle(ctx); !errors.Is(err, errSleepWrite) {
			t.Fatalf("first SweepIdle err = %v, want %v", err, errSleepWrite)
		}

		// Advance clock and mutate last_save; retry MUST reuse the frozen per-member deadlines.
		now = now.Add(5 * time.Minute)
		activity[memberBefore] = now
		activity[memberAfter] = now
		activity[memberElapsed] = now
		sleep.failActor = ""

		if err := svc.SweepIdle(ctx); err != nil {
			t.Fatalf("retry SweepIdle: %v", err)
		}

		// Every member — including the already-elapsed one — receives pending_wake = true.
		for _, cid := range []string{memberBefore, memberAfter, memberElapsed} {
			ch, err := chars.FindByID(ctx, cid)
			if err != nil || !ch.PendingWake {
				t.Fatalf("member %s PendingWake=%v err=%v, want true", cid, ch.PendingWake, err)
			}
		}

		// Elapsed member never gets a sleep lock.
		if got := sleep.deadlines[memberElapsed]; len(got) != 0 {
			t.Fatalf("elapsed member got sleep deadlines %v, want none", got)
		}
		// Unexpired members keep their exact frozen lastSave+1h deadlines across retry.
		for cid, want := range map[string]time.Time{
			memberBefore: wantBefore,
			memberAfter:  wantAfter,
		} {
			got := sleep.deadlines[cid]
			if len(got) == 0 {
				t.Fatalf("member %s got no sleep deadline, want %s", cid, want)
			}
			for _, d := range got {
				if !d.Equal(want) {
					t.Fatalf("member %s deadline = %s, want frozen %s", cid, d, want)
				}
			}
		}
		if _, err := repo.GetParty(ctx, p.ID); !errors.Is(err, party.ErrNotFound) {
			t.Fatalf("timed out lobby still present: %v", err)
		}
	}

	t.Run("memory", func(t *testing.T) { run(t, false) })
	t.Run("valkey", func(t *testing.T) { run(t, true) })
}

func TestSweepIdle_LastSavePreservesLongerSleep(t *testing.T) {
	ctx := t.Context()
	now := time.Now().UTC().Add(2 * time.Hour).Truncate(time.Millisecond)
	repo := party.NewMemoryRepository(party.WithLobbyClock(func() time.Time { return now }))
	leader := id.New()
	chars := &trackingCharRepo{chars: map[string]corecharacter.Character{
		leader: {ID: leader, Name: "Leader"},
	}}

	timers := timertest.NewMemoryService()
	longer := now.Add(3 * time.Hour)
	if err := timers.SetLockUntil(ctx, timer.CategorySleep, leader, longer); err != nil {
		t.Fatal(err)
	}

	activity := stubPartyActivity{leader: now.Add(-10 * time.Minute)}
	svc, err := party.NewService(
		repo, chars, liveTestStageProvider{}, adventure.CalculateExitFatigue,
		party.WithStubs(),
		party.WithIdleSweep(repo, timers),
		party.WithActivityReader(activity),
		party.WithClock(func() time.Time { return now }),
		party.WithTransactionProvider(txtest.Passthrough{}),
	)
	if err != nil {
		t.Fatal(err)
	}
	p := sampleTestParty(id.New(), leader, "LongerSleep")
	seedIdleLobby(t, repo, p)
	now = now.Add(31 * time.Minute)
	if err := svc.SweepIdle(ctx); err != nil {
		t.Fatal(err)
	}
	rem, err := timers.GetRemainingLock(ctx, timer.CategorySleep, leader)
	if err != nil {
		t.Fatal(err)
	}
	got := time.Now().UTC().Add(rem)
	if diff := got.Sub(longer); diff < -2*time.Second || diff > 2*time.Second {
		t.Fatalf("longer sleep was shortened: got=%s want=%s", got, longer)
	}
}
