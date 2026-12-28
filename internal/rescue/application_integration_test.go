package rescue_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/rescue"
	"github.com/witchcraze/party2re/internal/testutil"
)

type rescueFixture struct {
	db      *sql.DB
	char    corecharacter.Character
	chars   *database.CharacterRepository
	records *database.RescueRepository
	scene   *playercontext.ValkeyNavigationRepository
	timers  timer.Service
	tx      *database.DefaultTransactionProvider
}

func newRescueFixture(t *testing.T) *rescueFixture {
	t.Helper()
	client := testutil.OpenValkey(t)
	f := &rescueFixture{db: database.OpenTestDB(t), timers: timer.NewService(client)}
	var err error
	f.chars, err = database.NewCharacterRepository(f.db)
	if err != nil {
		t.Fatal(err)
	}
	f.records, err = database.NewRescueRepository(f.db)
	if err != nil {
		t.Fatal(err)
	}
	f.char, err = database.CreateTestCharacter(context.Background(), f.db, "")
	if err != nil {
		t.Fatal(err)
	}
	f.scene = playercontext.NewValkeyNavigationRepository(client)
	f.tx = database.NewTransactionProvider(f.db)
	t.Cleanup(func() {
		ctx := context.Background()
		if err := f.scene.Clear(ctx, f.char.ID); err != nil {
			t.Error(err)
		}
		if err := f.timers.ReleaseLock(ctx, timer.CategorySleep, f.char.ID); err != nil {
			t.Error(err)
		}
		if _, err := f.db.ExecContext(ctx, `DELETE FROM rescue_records WHERE character_id = ?`, f.char.ID); err != nil {
			t.Error(err)
		}
		if err := f.chars.Delete(ctx, f.char.ID); err != nil {
			t.Error(err)
		}
		if _, err := f.db.ExecContext(ctx, `DELETE FROM players WHERE id = ?`, f.char.PlayerID); err != nil {
			t.Error(err)
		}
	})
	return f
}

func (f *rescueFixture) service() *rescue.Service {
	return idleRescue(f.records, f.chars, f.scene, f.timers, f.tx)
}

// idleRescue is a service whose characters have no remaining feature activity.
func idleRescue(records rescue.RescueRepository, chars rescue.CharacterRepository, scene rescue.SavedScene, timers rescue.TimerService, tx rescue.TransactionProvider) *rescue.Service {
	svc := testutil.Must(rescue.NewService(records, chars, scene, timers, tx))
	svc.SetActivityReader(&activityFacts{})
	return svc
}

func (f *rescueFixture) enter(t *testing.T, ctx context.Context, scene string) {
	t.Helper()
	if err := f.scene.Save(ctx, f.char.ID, playercontext.Selection{Destination: scene}); err != nil {
		t.Fatal(err)
	}
}

// state checks whether a penalty is still owed, and the saved scene; the town has no record.
func (f *rescueFixture) state(t *testing.T, ctx context.Context, applied bool, scene string) rescue.RescueRecord {
	t.Helper()
	rec, err := f.records.FindOwed(ctx, f.char.ID)
	if applied && !errors.Is(err, rescue.ErrNoRescueRecord) || !applied && err != nil {
		t.Fatalf("applied=%v: %+v, %v", applied, rec, err)
	}
	if n, err := f.scene.Load(ctx, f.char.ID); err != nil || n.Destination != scene {
		t.Fatalf("scene=%+v, %v; want %q", n, err, scene)
	}
	return rec
}

type afterCommitTx struct {
	rescue.TransactionProvider
	after func(context.Context) error
}

func (p *afterCommitTx) RunInTx(ctx context.Context, fn func(context.Context) error) error {
	if err := p.TransactionProvider.RunInTx(ctx, fn); err != nil {
		return err
	}
	if p.after != nil {
		after := p.after
		p.after = nil
		return after(ctx)
	}
	return nil
}

type activityFacts struct{ kinds []string }

func (a *activityFacts) ActivityKinds(context.Context, string, string) ([]string, error) {
	return a.kinds, nil
}

func TestRescueIntegration_DelayedDuplicatePreservesLaterScene(t *testing.T) {
	f := newRescueFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	f.enter(t, ctx, "bank")
	committed, resume := make(chan struct{}), make(chan struct{})
	gate := &afterCommitTx{TransactionProvider: f.tx, after: func(ctx context.Context) error {
		close(committed)
		select {
		case <-resume:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}}
	activity := &activityFacts{}
	slow := testutil.Must(rescue.NewService(f.records, f.chars, f.scene, f.timers, gate))
	slow.SetActivityReader(activity)
	result := make(chan error, 1)
	go func() { _, err := slow.EmergencyRescue(ctx, f.char.ID, "slow", time.Now().UTC()); result <- err }()
	joined := false
	defer func() {
		cancel()
		if !joined {
			<-result
		}
	}()
	select {
	case <-committed:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	pending := f.state(t, ctx, false, "bank")
	fast, err := f.service().EmergencyRescue(ctx, f.char.ID, "fast", time.Now().UTC())
	if err != nil || fast.ID != pending.ID {
		t.Fatalf("concurrent rescue=%+v, %v", fast, err)
	}
	f.state(t, ctx, true, "")
	if remaining, err := f.timers.GetRemainingLock(ctx, timer.CategorySleep, f.char.ID); err != nil || remaining < 590*time.Second {
		t.Fatalf("healthy sleep=%s, %v", remaining, err)
	}
	if err := f.timers.SetLockUntil(ctx, timer.CategorySleep, f.char.ID, time.Now().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	f.enter(t, ctx, "quest")
	activity.kinds = []string{"dungeon"}
	close(resume)
	err = <-result
	joined = true
	if err != nil {
		t.Fatal(err)
	}
	f.state(t, ctx, true, "quest")
	if locked, err := f.timers.IsLocked(ctx, timer.CategorySleep, f.char.ID); err != nil || locked {
		t.Fatalf("expired sleep recreated: %v, %v", locked, err)
	}
}

type interceptedScene struct {
	rescue.SavedScene
	before func(context.Context) error
}

func (c interceptedScene) Clear(ctx context.Context, actor string) error {
	if err := c.before(ctx); err != nil {
		return err
	}
	return c.SavedScene.Clear(ctx, actor)
}

// An activity started after the receipt was committed keeps its scene and still owes the sleep.
func TestRescueIntegration_RevalidatesActivityAfterRecordCommit(t *testing.T) {
	f := newRescueFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	f.enter(t, ctx, "quest")
	activity := &activityFacts{}
	gate := &afterCommitTx{TransactionProvider: f.tx, after: func(context.Context) error {
		activity.kinds = []string{"dungeon"}
		return nil
	}}
	svc := testutil.Must(rescue.NewService(f.records, f.chars, f.scene, f.timers, gate))
	svc.SetActivityReader(activity)
	if _, err := svc.EmergencyRescue(ctx, f.char.ID, "stuck", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	f.state(t, ctx, true, "quest")
	if locked, err := f.timers.IsLocked(ctx, timer.CategorySleep, f.char.ID); err != nil || !locked {
		t.Fatalf("sleep=%v, %v", locked, err)
	}
	if after, err := f.chars.FindByID(ctx, f.char.ID); err != nil || !after.PendingWake {
		t.Fatalf("PendingWake=%v, err=%v", after.PendingWake, err)
	}
}

func TestRescueIntegration_ApplicationLockAndCancellation(t *testing.T) {
	f := newRescueFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	f.enter(t, ctx, "bank")
	applying := make(chan struct{})
	scene := interceptedScene{SavedScene: f.scene, before: func(ctx context.Context) error {
		close(applying)
		<-ctx.Done()
		return ctx.Err()
	}}
	requestCtx, cancelRequest := context.WithCancel(ctx)
	result := make(chan error, 1)
	go func() {
		_, err := idleRescue(f.records, f.chars, scene, f.timers, f.tx).EmergencyRescue(requestCtx, f.char.ID, "stuck", time.Now().UTC())
		result <- err
	}()
	joined := false
	defer func() {
		cancelRequest()
		if !joined {
			<-result
		}
	}()
	select {
	case <-applying:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	f.state(t, ctx, false, "bank")
	err := f.tx.RunInTx(ctx, func(ctx context.Context) error {
		var id string
		return database.ExecutorFromContext(ctx, f.db).QueryRowContext(ctx,
			`SELECT id FROM characters WHERE id = ? FOR UPDATE NOWAIT`, f.char.ID).Scan(&id)
	})
	var sqlErr *mysql.MySQLError
	if !errors.As(err, &sqlErr) || sqlErr.Number != 1205 {
		t.Fatalf("application did not hold character lock: %v", err)
	}
	cancelRequest()
	err = <-result
	joined = true
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled rescue=%v", err)
	}
	f.state(t, ctx, false, "bank")
	if _, err := f.service().EmergencyRescue(ctx, f.char.ID, "retry", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	f.state(t, ctx, true, "")
}

type failedConfirmation struct{ rescue.RescueRepository }

var errRescueStore = errors.New("injected rescue store failure")

func (r failedConfirmation) Settle(ctx context.Context, id string) error {
	if err := r.RescueRepository.Settle(ctx, id); err != nil {
		return err
	}
	return errRescueStore
}

type failedDeadline struct{ timer.Service }

func (failedDeadline) ExtendLockUntil(context.Context, string, string, time.Time) error {
	return errRescueStore
}

func TestRescueIntegration_FailureRecoveryKeepsReceiptAndDeadline(t *testing.T) {
	for _, stage := range []string{"clear", "timer", "confirmation"} {
		t.Run(stage, func(t *testing.T) {
			f := newRescueFixture(t)
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			f.enter(t, ctx, "bank")
			var scene rescue.SavedScene = f.scene
			var timers rescue.TimerService = f.timers
			var records rescue.RescueRepository = f.records
			switch stage {
			case "clear":
				scene = interceptedScene{SavedScene: f.scene, before: func(context.Context) error { return errRescueStore }}
			case "timer":
				timers = failedDeadline{f.timers}
			case "confirmation":
				records = failedConfirmation{f.records}
			}
			if err := f.timers.SetLock(ctx, timer.CategorySleep, f.char.ID, time.Hour); err != nil {
				t.Fatal(err)
			}
			_, err := idleRescue(records, f.chars, scene, timers, f.tx).EmergencyRescue(ctx, f.char.ID, "stuck", time.Now().UTC())
			if !errors.Is(err, errRescueStore) {
				t.Fatalf("failure=%v", err)
			}
			wantScene := ""
			if stage == "clear" {
				wantScene = "bank"
			}
			before := f.state(t, ctx, false, wantScene)
			want := time.Hour
			if stage == "confirmation" {
				want += 600 * time.Second
			}
			if remaining, err := f.timers.GetRemainingLock(ctx, timer.CategorySleep, f.char.ID); err != nil || remaining < want-10*time.Second || remaining > want {
				t.Fatalf("sleep after failure=%s, %v; want %s", remaining, err, want)
			}
			if afterFail, err := f.chars.FindByID(ctx, f.char.ID); err != nil || afterFail.PendingWake {
				t.Fatalf("PendingWake after %s failure = %v, err=%v; want false", stage, afterFail.PendingWake, err)
			}
			rec, err := f.service().EmergencyRescue(ctx, f.char.ID, "retry", time.Now().UTC())
			if err != nil || rec.ID != before.ID {
				t.Fatalf("retry=%+v, %v", rec, err)
			}
			f.state(t, ctx, true, "")
			if !rec.SleepUntil.Equal(before.SleepUntil) {
				t.Fatal("retry changed deadline")
			}
			if remaining, err := f.timers.GetRemainingLock(ctx, timer.CategorySleep, f.char.ID); err != nil || remaining < time.Hour+590*time.Second || remaining > time.Hour+600*time.Second {
				t.Fatalf("sleep after retry=%s, %v", remaining, err)
			}
			if afterRetry, err := f.chars.FindByID(ctx, f.char.ID); err != nil || !afterRetry.PendingWake {
				t.Fatalf("PendingWake after retry = %v, err=%v; want true", afterRetry.PendingWake, err)
			}
		})
	}
}
