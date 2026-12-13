package runhost_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/runhost"
)

func TestRunExitEffectsOutcomeReplayAndRollback(t *testing.T) {
	ctx := context.Background()

	t.Run("outcomes and replay", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			want *runhost.DeliveryOutcome
		}{
			{"paid", &runhost.DeliveryOutcome{ItemName: "癒しの湧き水", Paid: true}},
			{"unpaid", &runhost.DeliveryOutcome{ItemName: "完熟トマトジュース", Paid: false}},
			{"none", nil},
		} {
			t.Run(tc.name, func(t *testing.T) {
				f := newSysFixture(t, 6)
				var calls atomic.Int32
				f.cfg.ExitEffects = func(_ context.Context, _ string) (*runhost.DeliveryOutcome, error) {
					calls.Add(1)
					return tc.want, nil
				}
				f.restart(t)
				c := f.character(t)
				runID := f.open(t, "test:"+id.New())
				joined, err := f.svc.Join(ctx, c.PlayerID, c.ID, runID, id.New())
				if err != nil {
					t.Fatal(err)
				}
				cmd := runhost.Command{PlayerID: c.PlayerID, ActorID: c.ID, RunID: runID, ID: id.New(), Version: joined.Version, Action: "exit"}
				first, err := f.svc.Command(ctx, cmd)
				if err != nil {
					t.Fatalf("exit: %v", err)
				}
				if !reflect.DeepEqual(first.Delivery, tc.want) || calls.Load() != 1 {
					t.Fatalf("delivery=%+v want=%+v calls=%d", first.Delivery, tc.want, calls.Load())
				}
				replayed, err := f.svc.Command(ctx, cmd)
				if err != nil {
					t.Fatalf("replay: %v", err)
				}
				if !reflect.DeepEqual(replayed, first) || calls.Load() != 1 {
					t.Fatalf("replay=%+v first=%+v calls=%d", replayed, first, calls.Load())
				}
			})
		}
	})

	t.Run("exit effects failure rolls back exit settlement", func(t *testing.T) {
		f := newSysFixture(t, 6)
		exitErr := errors.New("exit effects failed")
		f.cfg.ExitEffects = func(_ context.Context, _ string) (*runhost.DeliveryOutcome, error) {
			return nil, exitErr
		}
		f.restart(t)
		c := f.character(t)
		before, err := f.chars.FindByID(ctx, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		runID := f.open(t, "test:"+id.New())
		joined, err := f.svc.Join(ctx, c.PlayerID, c.ID, runID, id.New())
		if err != nil {
			t.Fatal(err)
		}
		afterJoin, err := f.chars.FindByID(ctx, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		cmd := runhost.Command{PlayerID: c.PlayerID, ActorID: c.ID, RunID: runID, ID: id.New(), Version: joined.Version, Action: "exit"}
		if _, err := f.svc.Command(ctx, cmd); !errors.Is(err, exitErr) {
			t.Fatalf("err=%v, want %v", err, exitErr)
		}
		afterFail, err := f.chars.FindByID(ctx, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		if afterFail.Tired != afterJoin.Tired || before.Tired == afterJoin.Tired {
			t.Fatalf("tired changed on rollback: before=%d afterJoin=%d afterFail=%d", before.Tired, afterJoin.Tired, afterFail.Tired)
		}
		if active, err := f.svc.GetActorRun(ctx, c.PlayerID, c.ID); err != nil || active == nil || active.Version != joined.Version {
			t.Fatalf("run state changed on rollback: active=%+v err=%v", active, err)
		}
		if receipt, err := f.svc.GetRunReceipt(ctx, cmd); err != nil || receipt != nil {
			t.Fatalf("receipt persisted on rollback: receipt=%+v err=%v", receipt, err)
		}
	})

	t.Run("late save failure rolls back exit effects SQL writes", func(t *testing.T) {
		f := newSysFixture(t, 6)
		c := f.character(t)
		runID := f.open(t, "test:"+id.New())
		joined, err := f.svc.Join(ctx, c.PlayerID, c.ID, runID, id.New())
		if err != nil {
			t.Fatal(err)
		}
		f.cfg.ExitEffects = func(txCtx context.Context, actorID string) (*runhost.DeliveryOutcome, error) {
			if _, err := database.ExecutorFromContext(txCtx, f.db).ExecContext(txCtx, `UPDATE characters SET money = money + 77 WHERE id = ?`, actorID); err != nil {
				return nil, err
			}
			return &runhost.DeliveryOutcome{ItemName: "癒しの湧き水", Paid: true}, nil
		}
		f.restart(t)
		f.failSave.Store(true)
		cmd := runhost.Command{PlayerID: c.PlayerID, ActorID: c.ID, RunID: runID, ID: id.New(), Version: joined.Version, Action: "exit"}
		if _, err := f.svc.Command(ctx, cmd); err == nil {
			t.Fatal("expected SaveRun failure")
		}
		afterFail, err := f.chars.FindByID(ctx, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		if afterFail.Money != 0 {
			t.Fatalf("money=%d, want 0 after rollback", afterFail.Money)
		}
	})
}

func TestRunWatcherExitSkipsExitEffects(t *testing.T) {
	f := newSysFixture(t, 6)
	ctx := context.Background()
	var calls atomic.Int32
	f.cfg.ExitEffects = func(_ context.Context, _ string) (*runhost.DeliveryOutcome, error) {
		calls.Add(1)
		return &runhost.DeliveryOutcome{ItemName: "癒しの湧き水", Paid: true}, nil
	}
	f.restart(t)
	c := f.character(t)
	runID := f.open(t, "test:"+id.New())
	joined, err := f.svc.Join(ctx, c.PlayerID, c.ID, runID, id.New())
	if err != nil {
		t.Fatal(err)
	}
	store, err := database.NewRunRepository[sysRun](f.db)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.WithRunForUpdate(ctx, runID, false, func(txCtx context.Context) error {
		r, err := store.FindRun(txCtx, runID)
		if err != nil {
			return err
		}
		p := r.Recipients[c.ID]
		p.Disposition = "puppet"
		r.Recipients[c.ID] = p
		r.Roster = slices.DeleteFunc(r.Roster, func(id string) bool { return id == c.ID })
		r.Version++
		if err := store.SaveRunRecipient(txCtx, runID, c.ID, p); err != nil {
			return err
		}
		return store.SaveRun(txCtx, *r, joined.Version)
	}); err != nil {
		t.Fatal(err)
	}
	version := f.version(t, runID)
	receipt, err := f.svc.Command(ctx, runhost.Command{PlayerID: c.PlayerID, ActorID: c.ID, RunID: runID, ID: id.New(), Version: version, Action: "exit"})
	if err != nil {
		t.Fatalf("watcher exit: %v", err)
	}
	if calls.Load() != 0 || receipt.Delivery != nil {
		t.Fatalf("watcher exit ran ExitEffects: calls=%d delivery=%+v", calls.Load(), receipt.Delivery)
	}
}

func TestRetainedSystemRoomSoloExitContinuation(t *testing.T) {
	for _, retain := range []bool{true, false} {
		name := "retained"
		if !retain {
			name = "disposed"
		}
		t.Run(name, func(t *testing.T) {
			f := newSysFixture(t, 6)
			f.retain.Store(retain)
			ctx := context.Background()
			c := f.character(t)
			runID := f.open(t, "test:"+id.New())
			joined, err := f.svc.Join(ctx, c.PlayerID, c.ID, runID, id.New())
			if err != nil {
				t.Fatal(err)
			}
			store, err := database.NewRunRepository[sysRun](f.db)
			if err != nil {
				t.Fatal(err)
			}
			if err := store.WithRunForUpdate(ctx, runID, false, func(txCtx context.Context) error {
				r, err := store.FindRun(txCtx, runID)
				if err != nil {
					return err
				}
				r.Battle.Fields.Temporary, r.Battle.Fields.Turns = "burn", 2
				r.Version++
				return store.SaveRun(txCtx, *r, joined.Version)
			}); err != nil {
				t.Fatal(err)
			}
			version := f.version(t, runID)
			receipt, err := f.svc.Command(ctx, runhost.Command{
				PlayerID: c.PlayerID, ActorID: c.ID, RunID: runID,
				ID: id.New(), Version: version, Action: "exit",
			})
			if err != nil {
				t.Fatalf("solo exit: %v", err)
			}
			if receipt.Disposition != "exit" {
				t.Fatalf("unexpected receipt: %+v", receipt)
			}
			var saved *sysRun
			if err := store.WithRunForUpdate(ctx, runID, false, func(txCtx context.Context) error {
				var err error
				saved, err = store.FindRun(txCtx, runID)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if !retain {
				if saved != nil {
					t.Fatalf("disposed run still exists: %+v", saved)
				}
				return
			}
			if saved == nil || !saved.Retained || saved.Battle.Fields.Turns != 1 {
				t.Fatalf("retained solo exit did not run tail: saved=%+v", saved)
			}
		})
	}
}
