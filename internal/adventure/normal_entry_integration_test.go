package adventure_test

import (
	"context"
	"errors"
	"testing"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/runhost"
)

func TestNormalRunDailyAdmissionRollbackAndRetry(t *testing.T) {
	f := newNormalFixture(t, 1)
	c := f.actors[0]
	c.Level = 80
	if err := f.chars.Update(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	f.actors[0] = c
	locks := timer.NewMemoryService()
	f.cfg.EntryLocks = locks
	f.restart(t)
	for _, badName := range []string{"", "   ", "bad space", "全角　空白", "bad@name", "＠冒険", "bad/name"} {
		if _, err := f.svc.Enroll(context.Background(), c.PlayerID, "bad-name", runhost.Admission{ActorID: c.ID, Name: badName, StageID: "stage-26", Mode: "normal", Speed: 3}); !errors.Is(err, adventure.ErrInvalidQuestName) {
			t.Fatalf("bad name %q: got %v, want ErrInvalidQuestName", badName, err)
		}
		if locked, err := locks.IsLocked(context.Background(), timer.CategoryDungeonOnce, c.ID); err != nil || locked {
			t.Fatalf("invalid quest name %q acquired daily lock: locked=%v err=%v", badName, locked, err)
		}
	}
	f.store.failWrite.Store(true)
	if _, err := f.svc.Enroll(context.Background(), c.PlayerID, "daily", runhost.Admission{ActorID: c.ID, Name: "solo-quest", StageID: "stage-26", Mode: "normal", Speed: 3}); err == nil {
		t.Fatal("failed admission succeeded")
	}
	if locked, err := locks.IsLocked(context.Background(), timer.CategoryDungeonOnce, c.ID); err != nil || locked {
		t.Fatal("aborted admission retained daily claim", locked, err)
	}
	f.store.failWrite.Store(false)
	entry, err := f.svc.Enroll(context.Background(), c.PlayerID, "daily", runhost.Admission{ActorID: c.ID, Name: "solo-quest", StageID: "stage-26", Mode: "normal", Speed: 3})
	if err != nil {
		t.Fatal(err)
	}
	f.restart(t)
	if _, err := f.svc.Enroll(context.Background(), c.PlayerID, "daily", runhost.Admission{ActorID: c.ID, Name: "solo-quest", StageID: "stage-26", Mode: "normal", Speed: 3}); err != nil {
		t.Fatal("committed daily admission could not be retried", err)
	}
	f.send(t, entry.Command.RunID, 0, "exit", "")
	for _, stage := range []string{"stage-26", " stage-26 "} {
		if _, err := f.svc.Enroll(context.Background(), c.PlayerID, "another", runhost.Admission{ActorID: c.ID, Name: "solo-quest", StageID: stage, Mode: "normal", Speed: 3}); !errors.Is(err, adventure.ErrDailyOnceAlreadyUsed) {
			t.Fatal(stage, err)
		}
	}
}

func TestNormalRunAdmissionSnapshotIsImmutable(t *testing.T) {
	f := newNormalFixture(t, 1)
	entry := f.enter(t, "normal")
	r, err := f.store.FindRun(context.Background(), entry.Command.RunID)
	if err != nil {
		t.Fatal(err)
	}
	r.Admission.StageID = "stage-01"
	r.Version++
	err = f.store.WithRunForUpdate(context.Background(), r.ID, false, func(ctx context.Context) error { return f.store.SaveRun(ctx, *r, r.Version-1) })
	if !errors.Is(err, runhost.ErrConflict) {
		t.Fatal("admission snapshot changed", err)
	}
	if _, err := f.svc.Enroll(context.Background(), f.actors[0].PlayerID, "start", runhost.Admission{ActorID: f.actors[0].ID, Name: "solo-quest", StageID: adventure.StarterAdventure, Mode: "normal", Speed: 3}); err != nil {
		t.Fatal("original admission receipt lost", err)
	}
}
