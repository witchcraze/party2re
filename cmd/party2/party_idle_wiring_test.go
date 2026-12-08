package main

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/home"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/party"
)

// An idle waiting lobby's sleep ends in sleep.cgi's recovery (quest.cgi:172–184,
// sleep.cgi:19–38), even when a penalty write fails between members.
func TestPartyIdleTimeoutWakeProductionWiring(t *testing.T) {
	fault := &valkeyCommandFault{Client: newIsolatedValkeyClient(t)}
	f := newHookWiringFixture(t, fault)
	ctx := t.Context()
	peer, err := database.CreateTestCharacter(ctx, f.db, "")
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, f.db, peer)
	actors := []string{f.char.ID, peer.ID}
	slices.Sort(actors)
	for _, actor := range actors {
		if _, err := f.db.ExecContext(ctx, `UPDATE characters SET hp = 5, max_hp = 30, mp = 1, max_mp = 6, tired = 40 WHERE id = ?`, actor); err != nil {
			t.Fatal(err)
		}
	}

	createdAt := time.Now().UTC().Add(-31 * time.Minute)
	repo := party.NewValkeyRepository(fault, party.WithLobbyClock(func() time.Time { return createdAt }))
	lobby := party.Party{ID: id.New(), LeaderCharacterID: actors[0], Name: "Idle", StageID: "stage-00", Speed: 3, MaxMembers: 4, Status: party.StatusRecruiting, CreatedAt: createdAt, UpdatedAt: createdAt}
	if err := repo.SaveParty(ctx, lobby); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := f.db.ExecContext(context.Background(), `DELETE FROM runs WHERE run_id = ?`, f.cmbt.normal.ID("party:"+lobby.ID)); err != nil {
			t.Error(err)
		}
	})
	// A member deleted while waiting must not block the others' penalty.
	for i, actor := range append(slices.Clone(actors), id.New()) {
		if err := repo.AddMember(ctx, party.Member{PartyID: lobby.ID, CharacterID: actor, IsLeader: i == 0, JoinedAt: createdAt.Add(time.Duration(i) * time.Second)}); err != nil {
			t.Fatal(err)
		}
	}

	load := func(actor string) corecharacter.Character {
		t.Helper()
		c, err := f.core.charRepo.FindByID(ctx, actor)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	deadline := func(actor string) int64 {
		t.Helper()
		ms, err := fault.Do(ctx, fault.B().Pexpiretime().Key(timer.PrefixTimer+timer.CategorySleep+":"+actor).Build()).AsInt64()
		if err != nil {
			t.Fatal(err)
		}
		return ms
	}

	sleepErr := errors.New("sleep write failed")
	fault.before = func(_ context.Context, command []string) error {
		if len(command) >= 2 && command[0] == "SET" && command[1] == timer.PrefixTimer+timer.CategorySleep+":"+actors[1] {
			return sleepErr
		}
		return nil
	}
	if err := f.cmbt.party.SweepIdle(ctx); !errors.Is(err, sleepErr) {
		t.Fatalf("interrupted sweep = %v", err)
	}
	if _, err := repo.GetParty(ctx, lobby.ID); err != nil {
		t.Fatalf("interrupted sweep lost the retry evidence: %v", err)
	}
	for _, actor := range actors {
		if load(actor).PendingWake {
			t.Fatalf("%s owes a wake before every sleep was published", actor)
		}
	}
	until := deadline(actors[0])

	fault.before = nil
	// The failed lobby is due again only after the millisecond of its retry score.
	time.Sleep(time.Millisecond)
	if err := f.cmbt.party.SweepIdle(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.GetParty(ctx, lobby.ID); !errors.Is(err, party.ErrNotFound) {
		t.Fatalf("timed out lobby = %v", err)
	}
	for _, actor := range actors {
		if c := load(actor); !c.PendingWake || c.Stats.HP != 5 || c.Tired != 40 || deadline(actor) != until {
			t.Fatalf("%s after timeout: pending=%t HP=%d tired=%d deadline=%d, want deadline %d", actor, c.PendingWake, c.Stats.HP, c.Tired, deadline(actor), until)
		}
		if _, err := f.soc.home.Wake(ctx, actor); !errors.Is(err, home.ErrStillSleeping) {
			t.Fatalf("early wake = %v", err)
		}
		if err := f.soc.timer.ReleaseLock(ctx, timer.CategorySleep, actor); err != nil {
			t.Fatal(err)
		}
		if state, err := f.soc.home.GetSleepStatus(ctx, actor); err != nil || !state.CanWake {
			t.Fatalf("after the sleep: %+v %v", state, err)
		}
		woke, err := f.soc.home.Wake(ctx, actor)
		if err != nil || !woke.Recovered {
			t.Fatalf("wake = %+v %v", woke, err)
		}
		if c := load(actor); c.PendingWake || c.Stats.HP != 30 || c.Stats.MP != 6 || c.Tired != 0 {
			t.Fatalf("%s after wake: %+v", actor, c)
		}
		if again, err := f.soc.home.Wake(ctx, actor); err != nil || again.Recovered {
			t.Fatalf("second wake = %+v %v", again, err)
		}
	}
}
