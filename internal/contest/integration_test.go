package contest_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/valkey-io/valkey-go"
	"github.com/witchcraze/party2re/internal/contest"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	core_scheduling "github.com/witchcraze/party2re/internal/core/scheduling"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/logging"
	"github.com/witchcraze/party2re/internal/scheduling"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/contesttest"
	"github.com/witchcraze/party2re/internal/testutil/valkeytest"
)

func contestIntegrationDB(t *testing.T) (*sql.DB, *database.ContestRepository, *database.CharacterRepository, database.TransactionProvider) {
	t.Helper()
	db := database.CreateTestDatabase(t, []string{"players", "characters", "character_depots", "character_photos", "screenshot_feed", "screenshot_feed_lock", "guilds", "guild_members", "character_memories", "contest_rounds", "contest_entries", "contest_votes", "contest_legends"}...)
	contestRepo, err := database.NewContestRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	charRepo, err := database.NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	txProvider := database.NewTransactionProvider(db)

	return db, contestRepo, charRepo, txProvider
}

func TestContestSettlement_OverduePostpone_DatabaseIntegration(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	_, contestRepo, charRepo, txProvider := contestIntegrationDB(t)

	// Step 1: Delayed recovery case (25 days overdue)
	// Active round absent, round 1 preparing with EndTime 2026-09-18T00:00:00Z, 0 entries
	oldEndTime := time.Date(2026, 9, 18, 0, 0, 0, 0, time.UTC)
	delayedCheckTime := time.Date(2026, 10, 13, 0, 0, 0, 0, time.UTC)                     // 25 days late
	expectedDelayedEnd := delayedCheckTime.Add(contest.ContestCycleDays * 24 * time.Hour) // 2026-10-23T00:00:00Z

	r1Init := contest.ContestRound{
		Round:     1,
		Status:    contest.StatusPreparing,
		StartTime: oldEndTime.Add(-10 * 24 * time.Hour),
		EndTime:   oldEndTime,
		CreatedAt: oldEndTime.Add(-10 * 24 * time.Hour),
		UpdatedAt: oldEndTime.Add(-10 * 24 * time.Hour),
	}
	if err := contestRepo.SaveRound(ctx, r1Init); err != nil {
		t.Fatalf("SaveRound failed: %v", err)
	}

	schedDelayed := &mockScheduler{}
	svcDelayed, err := contest.NewService(
		charRepo,
		contestRepo, contesttest.WithStubs(),
		contest.WithTransactionProvider(txProvider),
		contest.WithServiceScheduler(schedDelayed),
		contest.WithNowFunc(func() time.Time { return delayedCheckTime }),
	)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	handlerDelayed := testutil.Must(contest.NewContestSettlementHandler(svcDelayed))

	actionDelayed := core_scheduling.ScheduledAction{
		ID:          contest.SettlementActionID(1, oldEndTime),
		ActionType:  contest.ActionTypeContestSettlement,
		ActorID:     "system",
		ScheduledAt: r1Init.StartTime,
		ExecuteAt:   oldEndTime,
		State:       core_scheduling.StatePending,
	}

	if err := handlerDelayed.Handle(ctx, actionDelayed); err != nil {
		t.Fatalf("handler.Handle failed on delayed settlement: %v", err)
	}

	// Reload round 1 directly from database
	r1Reloaded, err := contestRepo.GetRoundByNumber(ctx, 1)
	if err != nil {
		t.Fatalf("GetRoundByNumber failed: %v", err)
	}

	if r1Reloaded.Status != contest.StatusPreparing {
		t.Errorf("expected round 1 still preparing, got %s", r1Reloaded.Status)
	}
	if !r1Reloaded.EndTime.Equal(expectedDelayedEnd) {
		t.Errorf("DB EndTime = %v, want %v (2026-10-23 00:00:00 UTC)", r1Reloaded.EndTime, expectedDelayedEnd)
	}

	// Verify scheduled action with mock scheduler: must be scheduled in the future
	if len(schedDelayed.scheduledActions) != 1 {
		t.Fatalf("expected 1 scheduled action, got %d", len(schedDelayed.scheduledActions))
	}
	scheduledDelayedAction := schedDelayed.scheduledActions[0]
	if !scheduledDelayedAction.ExecuteAt.Equal(expectedDelayedEnd) {
		t.Errorf("scheduled ExecuteAt = %v, want %v", scheduledDelayedAction.ExecuteAt, expectedDelayedEnd)
	}
	expectedDelayedActionPrefix := contest.SettlementActionID(1, expectedDelayedEnd)
	if !strings.HasPrefix(scheduledDelayedAction.ID, expectedDelayedActionPrefix) {
		t.Errorf("scheduled action ID = %q, want prefix %q", scheduledDelayedAction.ID, expectedDelayedActionPrefix)
	}
	if !scheduledDelayedAction.ExecuteAt.After(delayedCheckTime) {
		t.Errorf("scheduled ExecuteAt %v is not strictly after check time %v (past catch-up hazard!)", scheduledDelayedAction.ExecuteAt, delayedCheckTime)
	}

	// Step 2: Normal on-time comparison
	// Settle round 1 at expectedDelayedEnd (2026-10-23T00:00:00Z)
	onTimeCheck := expectedDelayedEnd
	expectedOnTimeEnd := onTimeCheck.Add(contest.ContestCycleDays * 24 * time.Hour) // 2026-11-02T00:00:00Z

	schedOnTime := &mockScheduler{}
	svcOnTime, err := contest.NewService(
		charRepo,
		contestRepo, contesttest.WithStubs(),
		contest.WithTransactionProvider(txProvider),
		contest.WithServiceScheduler(schedOnTime),
		contest.WithNowFunc(func() time.Time { return onTimeCheck }),
	)
	if err != nil {
		t.Fatalf("NewService on-time failed: %v", err)
	}

	handlerOnTime := testutil.Must(contest.NewContestSettlementHandler(svcOnTime))

	actionOnTime := core_scheduling.ScheduledAction{
		ID:          scheduledDelayedAction.ID,
		ActionType:  contest.ActionTypeContestSettlement,
		ActorID:     "system",
		ScheduledAt: delayedCheckTime,
		ExecuteAt:   expectedDelayedEnd,
		State:       core_scheduling.StatePending,
	}

	if err := handlerOnTime.Handle(ctx, actionOnTime); err != nil {
		t.Fatalf("handler.Handle failed on on-time settlement: %v", err)
	}

	r1OnTimeReloaded, err := contestRepo.GetRoundByNumber(ctx, 1)
	if err != nil {
		t.Fatalf("GetRoundByNumber failed: %v", err)
	}
	if !r1OnTimeReloaded.EndTime.Equal(expectedOnTimeEnd) {
		t.Errorf("DB EndTime on-time = %v, want %v", r1OnTimeReloaded.EndTime, expectedOnTimeEnd)
	}

	if len(schedOnTime.scheduledActions) != 1 {
		t.Fatalf("expected 1 scheduled action on-time, got %d", len(schedOnTime.scheduledActions))
	}
	scheduledOnTimeAction := schedOnTime.scheduledActions[0]
	if !scheduledOnTimeAction.ExecuteAt.Equal(expectedOnTimeEnd) {
		t.Errorf("scheduled ExecuteAt on-time = %v, want %v", scheduledOnTimeAction.ExecuteAt, expectedOnTimeEnd)
	}
	expectedOnTimePrefix := contest.SettlementActionID(1, expectedOnTimeEnd)
	if !strings.HasPrefix(scheduledOnTimeAction.ID, expectedOnTimePrefix) {
		t.Errorf("scheduled action ID = %q, want prefix %q", scheduledOnTimeAction.ID, expectedOnTimePrefix)
	}
}

type statefulSchedRepo struct {
	mu          sync.Mutex
	actions     map[string]core_scheduling.ScheduledAction
	locks       map[string]bool
	failSched   bool
	scheduleErr error
}

func newStatefulSchedRepo() *statefulSchedRepo {
	return &statefulSchedRepo{
		actions: make(map[string]core_scheduling.ScheduledAction),
		locks:   make(map[string]bool),
	}
}

func (r *statefulSchedRepo) Schedule(_ context.Context, action core_scheduling.ScheduledAction) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.failSched && r.scheduleErr != nil {
		return r.scheduleErr
	}
	r.actions[action.ID] = action
	return nil
}

func (r *statefulSchedRepo) FetchDue(_ context.Context, upTo time.Time, limit int) ([]core_scheduling.ScheduledAction, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var due []core_scheduling.ScheduledAction
	for _, a := range r.actions {
		if a.State == core_scheduling.StatePending && !a.ExecuteAt.After(upTo) {
			due = append(due, a)
			if len(due) >= limit {
				break
			}
		}
	}
	return due, nil
}

func (r *statefulSchedRepo) FindPendingByActorID(_ context.Context, actorID string) ([]core_scheduling.ScheduledAction, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var res []core_scheduling.ScheduledAction
	for _, a := range r.actions {
		if a.ActorID == actorID && (a.State == core_scheduling.StatePending || a.State == core_scheduling.StateProcessing) {
			res = append(res, a)
		}
	}
	return res, nil
}

func (r *statefulSchedRepo) AcquireLock(_ context.Context, actionID string, _ time.Duration) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.locks[actionID] {
		return false, nil
	}
	r.locks[actionID] = true
	return true, nil
}

func (r *statefulSchedRepo) RequeuePending(context.Context, core_scheduling.ScheduledAction) error {
	return nil
}

func (r *statefulSchedRepo) Save(_ context.Context, action core_scheduling.ScheduledAction) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.actions[action.ID] = action
	return nil
}

func TestContestSettlement_SchedulingFailureAndReconciliation_DatabaseIntegration(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, contestRepo, charRepo, txProvider := contestIntegrationDB(t)

	now := time.Date(2026, 10, 13, 12, 0, 0, 0, time.UTC)
	schedRepo := newStatefulSchedRepo()
	schedService := scheduling.NewService(schedRepo)

	svc, err := contest.NewService(
		charRepo,
		contestRepo, contesttest.WithStubs(),
		contest.WithTransactionProvider(txProvider),
		contest.WithServiceScheduler(schedService),
		contest.WithNowFunc(func() time.Time { return now }),
	)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	handler := testutil.Must(contest.NewContestSettlementHandler(svc))
	worker := scheduling.NewWorker(schedRepo, time.Second, logging.Nop())
	worker.RegisterHandler(contest.ActionTypeContestSettlement, handler)

	// Setup: insert player and character into real MariaDB
	char, err := database.CreateTestCharacter(ctx, db, "Photographer")
	if err != nil {
		t.Fatalf("CreateTestCharacter failed: %v", err)
	}

	photo, err := svc.CaptureScreenshot(ctx, char.ID, contest.ScreenshotCapture{Title: "Forest"})
	if err != nil {
		t.Fatalf("CaptureScreenshot failed: %v", err)
	}

	// -------------------------------------------------------------
	// Step 1: EnterContest with scheduler failure injected
	// -------------------------------------------------------------
	schedRepo.failSched = true
	schedRepo.scheduleErr = errors.New("queue unavailable")

	entry, enterErr := svc.EnterContest(ctx, char.ID, photo.ID, "GrandLandscape")
	if enterErr == nil {
		t.Fatal("expected ErrScheduleFailed from EnterContest when scheduler fails, got nil")
	}
	if !errors.Is(enterErr, contest.ErrScheduleFailed) {
		t.Fatalf("expected ErrScheduleFailed, got: %v", enterErr)
	}
	if entry.ID == "" {
		t.Fatal("expected entry to be returned non-empty, got empty entry")
	}

	// MariaDB verification: entry row exists
	savedEntry, findErr := contestRepo.FindEntryByRoundAndCharacter(ctx, entry.Round, char.ID)
	if findErr != nil {
		t.Fatalf("expected entry to exist in MariaDB, got: %v", findErr)
	}
	if savedEntry.ID != entry.ID {
		t.Errorf("saved entry ID = %q, want %q", savedEntry.ID, entry.ID)
	}

	// MariaDB verification: duplicate submission rejected (prevents double entry)
	_, retryErr := svc.EnterContest(ctx, char.ID, photo.ID, "AnotherTitle")
	if !errors.Is(retryErr, contest.ErrAlreadyEntered) {
		t.Fatalf("expected ErrAlreadyEntered on retry, got: %v", retryErr)
	}

	// Queue verification: no action was enqueued due to failure
	if len(schedRepo.actions) != 0 {
		t.Fatalf("expected 0 actions in queue after failure, got %d", len(schedRepo.actions))
	}

	// -------------------------------------------------------------
	// Step 2: Settlement check execution with scheduler failure
	// Round 1 is preparing with 1 entry (< quorum 5), EndTime arrives (now)
	// -------------------------------------------------------------
	r1, err := contestRepo.GetRoundByNumber(ctx, 1)
	if err != nil {
		t.Fatalf("GetRoundByNumber failed: %v", err)
	}
	r1.EndTime = now
	if err := contestRepo.SaveRound(ctx, r1); err != nil {
		t.Fatalf("SaveRound failed: %v", err)
	}

	dueAction := core_scheduling.ScheduledAction{
		ID:          contest.SettlementActionID(1, now),
		ActionType:  contest.ActionTypeContestSettlement,
		ActorID:     "system",
		ScheduledAt: now.Add(-10 * 24 * time.Hour),
		ExecuteAt:   now,
		State:       core_scheduling.StatePending,
	}
	schedRepo.actions[dueAction.ID] = dueAction

	// Worker processes action while next schedule fails
	worker.ProcessAction(ctx, dueAction)

	// MariaDB verification: round 1 was postponed and extended to now+10 days
	r1Postponed, err := contestRepo.GetRoundByNumber(ctx, 1)
	if err != nil {
		t.Fatalf("GetRoundByNumber failed: %v", err)
	}
	expectedPostponedEnd := now.Add(contest.ContestCycleDays * 24 * time.Hour)
	if !r1Postponed.EndTime.Equal(expectedPostponedEnd) {
		t.Errorf("MariaDB round 1 EndTime = %v, want %v", r1Postponed.EndTime, expectedPostponedEnd)
	}

	// Queue verification: the processed action is marked Failed (terminal state)
	finalProcessedAction := schedRepo.actions[dueAction.ID]
	if finalProcessedAction.State != core_scheduling.StateFailed {
		t.Errorf("expected due action state to be %s, got %s", core_scheduling.StateFailed, finalProcessedAction.State)
	}

	// -------------------------------------------------------------
	// Step 3: Disaster Recovery / Reconciliation
	// Scheduler recovers, ReconcileSettlementSchedule restores next reservation
	// -------------------------------------------------------------
	schedRepo.failSched = false
	schedRepo.scheduleErr = nil

	if err := svc.ReconcileSettlementSchedule(ctx); err != nil {
		t.Fatalf("ReconcileSettlementSchedule failed: %v", err)
	}

	expectedNextActionPrefix := contest.SettlementActionID(1, expectedPostponedEnd)
	var nextAction *core_scheduling.ScheduledAction
	for _, a := range schedRepo.actions {
		if strings.HasPrefix(a.ID, expectedNextActionPrefix) {
			nextAction = &a
			break
		}
	}
	if nextAction == nil {
		t.Fatalf("expected next scheduled action with prefix %q in queue, none found", expectedNextActionPrefix)
	}
	if nextAction.State != core_scheduling.StatePending {
		t.Errorf("expected next action state %s, got %s", core_scheduling.StatePending, nextAction.State)
	}
	if !nextAction.ExecuteAt.Equal(expectedPostponedEnd) {
		t.Errorf("expected next action ExecuteAt = %v, want %v", nextAction.ExecuteAt, expectedPostponedEnd)
	}

	// Reconcile must NOT duplicate entries, prizes, or alter MariaDB round
	r1AfterReconcile, _ := contestRepo.GetRoundByNumber(ctx, 1)
	if !r1AfterReconcile.EndTime.Equal(expectedPostponedEnd) {
		t.Errorf("round 1 EndTime changed during reconcile: %v", r1AfterReconcile.EndTime)
	}
	entries, _ := contestRepo.ListEntriesByRound(ctx, 1)
	if len(entries) != 1 {
		t.Errorf("expected 1 entry in round 1, got %d", len(entries))
	}

	// -------------------------------------------------------------
	// Step 4: Defense against replay of stale/old actions
	// Dispatching the old action (dueAction with now) again must NOT re-postpone
	// -------------------------------------------------------------
	err = handler.Handle(ctx, dueAction)
	if err != nil {
		t.Fatalf("expected stale action handling to return nil, got: %v", err)
	}
	r1AfterStale, _ := contestRepo.GetRoundByNumber(ctx, 1)
	if !r1AfterStale.EndTime.Equal(expectedPostponedEnd) {
		t.Errorf("stale action altered round 1 EndTime: %v, want %v", r1AfterStale.EndTime, expectedPostponedEnd)
	}
}

func cleanupValkeyAction(ctx context.Context, t testing.TB, client valkey.Client, actorID, actionID string) {
	t.Helper()
	run := func(op string, cmd valkey.Completed) {
		if err := client.Do(ctx, cmd).Error(); err != nil {
			t.Errorf("cleanup %s: %v", op, err)
		}
	}
	run("DEL party2:scheduled:action:"+actionID, client.B().Del().Key("party2:scheduled:action:"+actionID).Build())
	run("DEL party2:scheduled:lock:"+actionID, client.B().Del().Key("party2:scheduled:lock:"+actionID).Build())
	run("ZREM party2:scheduled:pending "+actionID, client.B().Zrem().Key("party2:scheduled:pending").Member(actionID).Build())
	if actorID != "" {
		run("SREM party2:scheduled:actor:"+actorID+" "+actionID, client.B().Srem().Key("party2:scheduled:actor:"+actorID).Member(actionID).Build())
	}
}

func cleanupValkeyActor(ctx context.Context, t testing.TB, client valkey.Client, actorID string, extraActionIDs ...string) {
	t.Helper()
	actorKey := "party2:scheduled:actor:" + actorID
	members, err := client.Do(ctx, client.B().Smembers().Key(actorKey).Build()).AsStrSlice()
	if err != nil {
		t.Errorf("cleanup SMEMBERS %s: %v", actorKey, err)
	}
	for _, actID := range append(members, extraActionIDs...) {
		if actID != "" {
			cleanupValkeyAction(ctx, t, client, actorID, actID)
		}
	}
	if err := client.Do(ctx, client.B().Del().Key(actorKey).Build()).Error(); err != nil {
		t.Errorf("cleanup DEL %s: %v", actorKey, err)
	}
}

func TestContestSettlement_RealValkey_StateTransitionsAndReconciliation_Integration(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	_, contestRepo, charRepo, txProvider := contestIntegrationDB(t)

	vkClient := testutil.OpenValkey(t)

	testActorID := fmt.Sprintf("contest:test:%s", id.New())
	var trackedActions []string
	var trackMu sync.Mutex
	trackAction := func(actionID string) {
		trackMu.Lock()
		defer trackMu.Unlock()
		trackedActions = append(trackedActions, actionID)
	}
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		trackMu.Lock()
		ids := append([]string(nil), trackedActions...)
		trackMu.Unlock()
		cleanupValkeyActor(cleanupCtx, t, vkClient, testActorID, ids...)
	})

	schedRepo := scheduling.NewValkeyRepository(vkClient)
	schedService := scheduling.NewService(schedRepo)

	now := time.Now().UTC().Truncate(time.Second)
	currentNow := now
	roundEndTime := now.Add(7 * 24 * time.Hour)
	r1 := contest.ContestRound{
		Round:     1,
		Status:    contest.StatusPreparing,
		StartTime: now,
		EndTime:   roundEndTime,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := contestRepo.SaveRound(ctx, r1); err != nil {
		t.Fatalf("SaveRound failed: %v", err)
	}

	svc, err := contest.NewService(
		charRepo,
		contestRepo, contesttest.WithStubs(),
		contest.WithTransactionProvider(txProvider),
		contest.WithServiceScheduler(schedService),
		contest.WithSettlementActorID(testActorID),
		contest.WithNowFunc(func() time.Time { return currentNow }),
	)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	// -------------------------------------------------------------
	// 1. Initial Reconciliation: creates Pending action in Valkey
	// -------------------------------------------------------------
	if err := svc.ReconcileSettlementSchedule(ctx); err != nil {
		t.Fatalf("ReconcileSettlementSchedule failed: %v", err)
	}

	actions, err := schedRepo.FindPendingByActorID(ctx, testActorID)
	if err != nil {
		t.Fatalf("FindPendingByActorID failed: %v", err)
	}
	if len(actions) != 1 {
		t.Fatalf("expected 1 pending action in Valkey, got %d", len(actions))
	}
	act1 := actions[0]
	trackAction(act1.ID)
	if act1.State != core_scheduling.StatePending {
		t.Errorf("expected StatePending, got %s", act1.State)
	}
	if !act1.ExecuteAt.Equal(roundEndTime) {
		t.Errorf("expected ExecuteAt = %v, got %v", roundEndTime, act1.ExecuteAt)
	}
	if !strings.HasPrefix(act1.ID, contest.SettlementActionID(1, roundEndTime)) {
		t.Errorf("act1 ID %q missing prefix", act1.ID)
	}

	// -------------------------------------------------------------
	// 2. Idempotent Reconciliation: existing Pending action preserved, no duplicate
	// -------------------------------------------------------------
	if err := svc.ReconcileSettlementSchedule(ctx); err != nil {
		t.Fatalf("duplicate ReconcileSettlementSchedule failed: %v", err)
	}
	actions2, err := schedRepo.FindPendingByActorID(ctx, testActorID)
	if err != nil {
		t.Fatalf("FindPendingByActorID after duplicate failed: %v", err)
	}
	if len(actions2) != 1 {
		t.Fatalf("expected still 1 action, got %d", len(actions2))
	}
	if actions2[0].ID != act1.ID {
		t.Errorf("action ID changed on idempotent reconcile: %q vs %q", actions2[0].ID, act1.ID)
	}

	// -------------------------------------------------------------
	// 2b. Concurrent Reconciliation: multiple goroutines racing simultaneously
	//     must not create duplicate actions.
	// -------------------------------------------------------------
	var wg sync.WaitGroup
	errCh := make(chan error, 10)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := svc.ReconcileSettlementSchedule(ctx); err != nil {
				errCh <- err
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Errorf("concurrent ReconcileSettlementSchedule error: %v", err)
	}
	actionsConcurrent, err := schedRepo.FindPendingByActorID(ctx, testActorID)
	if err != nil {
		t.Fatalf("FindPendingByActorID after concurrent reconcile failed: %v", err)
	}
	if len(actionsConcurrent) != 1 {
		t.Fatalf("expected exactly 1 action after concurrent reconcile, got %d", len(actionsConcurrent))
	}

	// -------------------------------------------------------------
	// 2c. Missing Queue Entry Repair:
	//     If only the party2:scheduled:pending sorted-set entry is lost while
	//     the actor index and Pending payload survive, ReconcileSettlementSchedule
	//     must restore the queue entry under the existing ID without duplication.
	// -------------------------------------------------------------
	hasDueAction := func(due []core_scheduling.ScheduledAction, actionID string) (core_scheduling.ScheduledAction, bool) {
		for _, a := range due {
			if a.ID == actionID {
				return a, true
			}
		}
		return core_scheduling.ScheduledAction{}, false
	}
	dueBeforeDrop, err := schedRepo.FetchDue(ctx, roundEndTime, 200)
	if err != nil {
		t.Fatalf("FetchDue before drop failed: %v", err)
	}
	if _, ok := hasDueAction(dueBeforeDrop, act1.ID); !ok {
		t.Fatalf("expected %q in FetchDue before queue drop", act1.ID)
	}
	if err := vkClient.Do(ctx, vkClient.B().Zrem().Key("party2:scheduled:pending").Member(act1.ID).Build()).Error(); err != nil {
		t.Fatalf("ZREM party2:scheduled:pending failed: %v", err)
	}
	dueAfterDrop, err := schedRepo.FetchDue(ctx, roundEndTime, 200)
	if err != nil {
		t.Fatalf("FetchDue after drop failed: %v", err)
	}
	if _, ok := hasDueAction(dueAfterDrop, act1.ID); ok {
		t.Fatalf("unexpected %q in FetchDue after queue drop", act1.ID)
	}

	for range 2 {
		if err := svc.ReconcileSettlementSchedule(ctx); err != nil {
			t.Fatalf("ReconcileSettlementSchedule after queue drop failed: %v", err)
		}
	}
	actionsAfterRepair, err := schedRepo.FindPendingByActorID(ctx, testActorID)
	if err != nil {
		t.Fatalf("FindPendingByActorID after queue repair failed: %v", err)
	}
	if len(actionsAfterRepair) != 1 || actionsAfterRepair[0].ID != act1.ID {
		t.Fatalf("expected existing reservation %q preserved, got %+v", act1.ID, actionsAfterRepair)
	}
	dueAfterRepair, err := schedRepo.FetchDue(ctx, roundEndTime, 200)
	if err != nil {
		t.Fatalf("FetchDue after repair failed: %v", err)
	}
	if _, ok := hasDueAction(dueAfterRepair, act1.ID); !ok {
		t.Fatalf("expected %q restored in FetchDue after repair", act1.ID)
	}

	// -------------------------------------------------------------
	// 3. Processing State Protection: action being processed is NOT overwritten
	// -------------------------------------------------------------
	act1.State = core_scheduling.StateProcessing
	if err := schedRepo.Save(ctx, act1); err != nil {
		t.Fatalf("Save processing action failed: %v", err)
	}

	if err := svc.ReconcileSettlementSchedule(ctx); err != nil {
		t.Fatalf("ReconcileSettlementSchedule during processing failed: %v", err)
	}
	actionsProc, err := schedRepo.FindPendingByActorID(ctx, testActorID)
	if err != nil {
		t.Fatalf("FindPendingByActorID during processing failed: %v", err)
	}
	if len(actionsProc) != 1 {
		t.Fatalf("expected 1 action during processing, got %d", len(actionsProc))
	}
	if actionsProc[0].ID != act1.ID {
		t.Errorf("processing action overwritten or replaced: %q vs %q", actionsProc[0].ID, act1.ID)
	}
	if actionsProc[0].State != core_scheduling.StateProcessing {
		t.Errorf("expected action to remain StateProcessing, got %s", actionsProc[0].State)
	}
	// Stale Pending snapshot from an earlier actor read must never resurrect Processing in the queue or overwrite it.
	if err := vkClient.Do(ctx, vkClient.B().Zrem().Key("party2:scheduled:pending").Member(act1.ID).Build()).Error(); err != nil {
		t.Fatalf("ZREM processing action failed: %v", err)
	}
	stalePending := act1
	stalePending.State = core_scheduling.StatePending
	if err := schedService.RequeuePending(ctx, stalePending); err != nil {
		t.Fatalf("RequeuePending with stale snapshot failed: %v", err)
	}
	dueDuringProc, err := schedRepo.FetchDue(ctx, roundEndTime, 200)
	if err != nil {
		t.Fatalf("FetchDue during processing failed: %v", err)
	}
	if _, ok := hasDueAction(dueDuringProc, act1.ID); ok {
		t.Fatalf("stale RequeuePending made Processing action %q executable", act1.ID)
	}
	if err := vkClient.Do(ctx, vkClient.B().Zscore().Key("party2:scheduled:pending").Member(act1.ID).Build()).Error(); !valkey.IsValkeyNil(err) {
		t.Fatalf("expected Processing queue entry cleaned by FetchDue, got err=%v", err)
	}
	actionsProcAfter, err := schedRepo.FindPendingByActorID(ctx, testActorID)
	if err != nil {
		t.Fatalf("FindPendingByActorID after stale RequeuePending failed: %v", err)
	}
	if len(actionsProcAfter) != 1 || actionsProcAfter[0].State != core_scheduling.StateProcessing {
		t.Fatalf("expected StateProcessing preserved, got %+v", actionsProcAfter)
	}

	// -------------------------------------------------------------
	// 4. Completed / Failed Protection: terminal action is NOT resurrected to Pending,
	//    and missing reservation is safely recreated with a distinct ID.
	// -------------------------------------------------------------
	act1.State = core_scheduling.StateFailed
	act1.RetainUntil = now.Add(24 * time.Hour)
	if err := schedRepo.Save(ctx, act1); err != nil {
		t.Fatalf("Save failed action failed: %v", err)
	}

	// Valkey check: act1 key is still in StateFailed
	storedStr, err := vkClient.Do(ctx, vkClient.B().Get().Key("party2:scheduled:action:"+act1.ID).Build()).ToString()
	if err != nil {
		t.Fatalf("Get act1 action failed: %v", err)
	}
	if !strings.Contains(storedStr, string(core_scheduling.StateFailed)) {
		t.Fatalf("stored act1 payload should have StateFailed, got: %s", storedStr)
	}

	// Reconciliation should notice that there are no pending/processing actions,
	// and register a NEW reservation with fresh ID without overwriting act1
	if err := svc.ReconcileSettlementSchedule(ctx); err != nil {
		t.Fatalf("ReconcileSettlementSchedule after failure failed: %v", err)
	}

	actionsAfterFail, err := schedRepo.FindPendingByActorID(ctx, testActorID)
	if err != nil {
		t.Fatalf("FindPendingByActorID after failure failed: %v", err)
	}
	if len(actionsAfterFail) != 1 {
		t.Fatalf("expected 1 new pending action, got %d", len(actionsAfterFail))
	}
	act2 := actionsAfterFail[0]
	trackAction(act2.ID)
	if act2.ID == act1.ID {
		t.Errorf("expected fresh action ID for recovery, but got same ID %q", act2.ID)
	}
	if act2.State != core_scheduling.StatePending {
		t.Errorf("expected new action state StatePending, got %s", act2.State)
	}

	// Crucial check: old act1 was NOT resurrected back to Pending!
	storedStrOld, err := vkClient.Do(ctx, vkClient.B().Get().Key("party2:scheduled:action:"+act1.ID).Build()).ToString()
	if err != nil {
		t.Fatalf("Get old act1 action failed: %v", err)
	}
	if !strings.Contains(storedStrOld, string(core_scheduling.StateFailed)) {
		t.Errorf("old act1 was corrupted/overwritten by reconciliation! Got: %s", storedStrOld)
	}

	// Stale Pending snapshot against terminal Failed state must keep Failed and only finalize metadata on FetchDue.
	if err := schedService.RequeuePending(ctx, stalePending); err != nil {
		t.Fatalf("RequeuePending with stale snapshot on Failed failed: %v", err)
	}
	storedStrOldAfterStale, err := vkClient.Do(ctx, vkClient.B().Get().Key("party2:scheduled:action:"+act1.ID).Build()).ToString()
	if err != nil {
		t.Fatalf("Get old act1 action after stale RequeuePending failed: %v", err)
	}
	if !strings.Contains(storedStrOldAfterStale, string(core_scheduling.StateFailed)) {
		t.Errorf("stale RequeuePending altered Failed payload! Got: %s", storedStrOldAfterStale)
	}
	if err := vkClient.Do(ctx, vkClient.B().Zrem().Key("party2:scheduled:pending").Member(act1.ID).Build()).Error(); err != nil {
		t.Fatalf("cleanup ZREM act1 failed: %v", err)
	}

	// -------------------------------------------------------------
	// 5. Due Delivery After Queue Repair:
	//    Drop act2 from party2:scheduled:pending, repair via ReconcileSettlementSchedule,
	//    then advance clock past deadline and verify FetchDue + Worker settles the round.
	// -------------------------------------------------------------
	if err := vkClient.Do(ctx, vkClient.B().Zrem().Key("party2:scheduled:pending").Member(act2.ID).Build()).Error(); err != nil {
		t.Fatalf("ZREM act2 failed: %v", err)
	}
	if err := svc.ReconcileSettlementSchedule(ctx); err != nil {
		t.Fatalf("ReconcileSettlementSchedule for act2 queue repair failed: %v", err)
	}
	currentNow = roundEndTime.Add(time.Minute)
	dueForDelivery, err := schedRepo.FetchDue(ctx, currentNow, 200)
	if err != nil {
		t.Fatalf("FetchDue for delivery failed: %v", err)
	}
	dueAct2, ok := hasDueAction(dueForDelivery, act2.ID)
	if !ok {
		t.Fatalf("expected repaired %q in FetchDue at %v", act2.ID, currentNow)
	}
	handler := testutil.Must(contest.NewContestSettlementHandler(svc))
	worker := scheduling.NewWorker(schedRepo, time.Second, logging.Nop())
	worker.RegisterHandler(contest.ActionTypeContestSettlement, handler)
	worker.ProcessAction(ctx, dueAct2)

	r1Settled, err := contestRepo.GetRoundByNumber(ctx, 1)
	if err != nil {
		t.Fatalf("GetRoundByNumber after due delivery failed: %v", err)
	}
	expectedNewEnd := currentNow.Add(contest.ContestCycleDays * 24 * time.Hour)
	if !r1Settled.EndTime.Equal(expectedNewEnd) {
		t.Errorf("round 1 EndTime after due delivery = %v, want %v", r1Settled.EndTime, expectedNewEnd)
	}
	postDeliveryPending, err := schedRepo.FindPendingByActorID(ctx, testActorID)
	if err != nil {
		t.Fatalf("FindPendingByActorID after delivery failed: %v", err)
	}
	var foundPostponed bool
	for _, a := range postDeliveryPending {
		trackAction(a.ID)
		if strings.HasPrefix(a.ID, contest.SettlementActionID(1, expectedNewEnd)) && a.State == core_scheduling.StatePending {
			foundPostponed = true
		}
	}
	if !foundPostponed {
		t.Errorf("expected next reservation for postponed deadline %v, got %+v", expectedNewEnd, postDeliveryPending)
	}
}

func TestContestSettlement_IndependentServices_ConcurrencyAndDuplicateActionSafety_Integration(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, contestRepo, charRepo, txProvider := contestIntegrationDB(t)

	vkClient := testutil.OpenValkey(t)

	testActorID := fmt.Sprintf("contest:test:%s", id.New())
	var trackedActions []string
	var trackMu sync.Mutex
	trackAction := func(actionID string) {
		trackMu.Lock()
		defer trackMu.Unlock()
		trackedActions = append(trackedActions, actionID)
	}
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		trackMu.Lock()
		ids := append([]string(nil), trackedActions...)
		trackMu.Unlock()
		cleanupValkeyActor(cleanupCtx, t, vkClient, testActorID, ids...)
	})

	schedRepo := scheduling.NewValkeyRepository(vkClient)
	schedService := scheduling.NewService(schedRepo)

	now := time.Now().UTC().Truncate(time.Second)
	round1EndTime := now.Add(-1 * time.Hour) // Past settlement deadline

	// Setup Round 1 (Active)
	r1 := contest.ContestRound{
		Round:     1,
		Status:    contest.StatusActive,
		StartTime: round1EndTime.Add(-7 * 24 * time.Hour),
		EndTime:   round1EndTime,
		CreatedAt: now.Add(-7 * 24 * time.Hour),
		UpdatedAt: now.Add(-7 * 24 * time.Hour),
	}
	if err := contestRepo.SaveRound(ctx, r1); err != nil {
		t.Fatalf("SaveRound 1 failed: %v", err)
	}

	// Setup Round 2 (Preparing) with quorum so round 1 concludes and round 2 promotes to active
	round2EndTime := round1EndTime.Add(7 * 24 * time.Hour)
	r2 := contest.ContestRound{
		Round:     2,
		Status:    contest.StatusPreparing,
		StartTime: round1EndTime,
		EndTime:   round2EndTime,
		CreatedAt: now.Add(-7 * 24 * time.Hour),
		UpdatedAt: now.Add(-7 * 24 * time.Hour),
	}
	if err := contestRepo.SaveRound(ctx, r2); err != nil {
		t.Fatalf("SaveRound 2 failed: %v", err)
	}

	// Create 5 contestants with initial 0 funds
	chars := make([]corecharacter.Character, 5)
	for i := 0; i < 5; i++ {
		c, err := database.CreateTestCharacterWithFunds(ctx, db, fmt.Sprintf("ConcHero%d_%s", i, id.New()[:6]), 0)
		if err != nil {
			t.Fatalf("CreateTestCharacterWithFunds %d failed: %v", i, err)
		}
		chars[i] = c

		// Round 1 entries (descending votes: Char 0 has 10, Char 1 has 9, Char 2 has 8...)
		entryR1 := contest.ContestEntry{
			ID:            id.New(),
			Round:         1,
			CharacterID:   c.ID,
			CharacterName: c.Name,
			Title:         fmt.Sprintf("R1 Entry %d", i),
			Votes:         10 - i,
			CreatedAt:     round1EndTime.Add(-time.Duration(10-i) * time.Hour),
			UpdatedAt:     round1EndTime.Add(-time.Duration(10-i) * time.Hour),
		}
		if err := contestRepo.SaveEntry(ctx, entryR1); err != nil {
			t.Fatalf("SaveEntry round 1 %d failed: %v", i, err)
		}

		// Round 2 entries (quorum met)
		entryR2 := contest.ContestEntry{
			ID:            id.New(),
			Round:         2,
			CharacterID:   c.ID,
			CharacterName: c.Name,
			Title:         fmt.Sprintf("R2 Entry %d", i),
			CreatedAt:     now,
			UpdatedAt:     now,
		}
		if err := contestRepo.SaveEntry(ctx, entryR2); err != nil {
			t.Fatalf("SaveEntry round 2 %d failed: %v", i, err)
		}
	}

	// Create two completely INDEPENDENT Service instances sharing storage
	prizes := &mockPrizes{}
	svc1, err := contest.NewService(
		charRepo,
		contestRepo, contesttest.WithStubs(),
		contest.WithTransactionProvider(txProvider),
		contest.WithServiceScheduler(schedService),
		contest.WithSettlementActorID(testActorID),
		contest.WithPrizeDelivery(prizes),
		contest.WithNowFunc(func() time.Time { return now }),
	)
	if err != nil {
		t.Fatalf("NewService 1 failed: %v", err)
	}
	svc2, err := contest.NewService(
		charRepo,
		contestRepo, contesttest.WithStubs(),
		contest.WithTransactionProvider(txProvider),
		contest.WithServiceScheduler(schedService),
		contest.WithSettlementActorID(testActorID),
		contest.WithPrizeDelivery(prizes),
		contest.WithNowFunc(func() time.Time { return now }),
	)
	if err != nil {
		t.Fatalf("NewService 2 failed: %v", err)
	}

	// 1. Concurrent reconcile across independent services: verify all return values
	var wg sync.WaitGroup
	reconcileErrs := make(chan error, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		reconcileErrs <- svc1.ReconcileSettlementSchedule(ctx)
	}()
	go func() {
		defer wg.Done()
		reconcileErrs <- svc2.ReconcileSettlementSchedule(ctx)
	}()
	wg.Wait()
	close(reconcileErrs)

	for err := range reconcileErrs {
		if err != nil {
			t.Fatalf("concurrent ReconcileSettlementSchedule returned error: %v", err)
		}
	}

	// 2. Independent verification of Reconcile Success:
	// Verify that concurrent reconcile succeeded in scheduling at least 1 valid action for Round 1
	// without relying on manual injection or error swallowing.
	reconciled, err := schedRepo.FindPendingByActorID(ctx, testActorID)
	if err != nil {
		t.Fatalf("FindPendingByActorID failed: %v", err)
	}
	for _, a := range reconciled {
		trackAction(a.ID)
	}

	var round1ReconciledActions []core_scheduling.ScheduledAction
	for _, a := range reconciled {
		if strings.HasPrefix(a.ID, contest.SettlementActionID(1, round1EndTime)) {
			round1ReconciledActions = append(round1ReconciledActions, a)
		}
	}
	if len(round1ReconciledActions) == 0 {
		t.Fatalf("expected concurrent reconcile to schedule at least 1 pending action for round 1, found %d (reconcile failed!)", len(round1ReconciledActions))
	}
	for _, a := range round1ReconciledActions {
		if a.State != core_scheduling.StatePending {
			t.Errorf("reconciled action state = %s, want StatePending", a.State)
		}
		if !a.ExecuteAt.Equal(round1EndTime) {
			t.Errorf("reconciled action ExecuteAt = %v, want %v", a.ExecuteAt, round1EndTime)
		}
	}

	// 3. Test duplicate action safety independently:
	// Ensure that even when duplicate scheduled actions exist in Valkey for Round 1,
	// concurrent worker execution processes them idempotently without double-settling or double-awarding.
	round1ExecutionActions := append([]core_scheduling.ScheduledAction(nil), round1ReconciledActions...)
	if len(round1ExecutionActions) < 2 {
		extraID := fmt.Sprintf("%s:%s", contest.SettlementActionID(1, round1EndTime), id.New())
		trackAction(extraID)
		extraAct := core_scheduling.ScheduledAction{
			ID:         extraID,
			ActionType: contest.ActionTypeContestSettlement,
			ActorID:    testActorID,
			ExecuteAt:  round1EndTime,
			State:      core_scheduling.StatePending,
		}
		if err := schedRepo.Schedule(ctx, extraAct); err != nil {
			t.Fatalf("Schedule extraAct failed: %v", err)
		}
		round1ExecutionActions = append(round1ExecutionActions, extraAct)
	}

	h1 := testutil.Must(contest.NewContestSettlementHandler(svc1))
	h2 := testutil.Must(contest.NewContestSettlementHandler(svc2))
	worker1 := scheduling.NewWorker(schedRepo, time.Second, logging.Nop())
	worker1.RegisterHandler(contest.ActionTypeContestSettlement, h1)
	worker2 := scheduling.NewWorker(schedRepo, time.Second, logging.Nop())
	worker2.RegisterHandler(contest.ActionTypeContestSettlement, h2)

	// Execute duplicate actions concurrently through independent workers
	for i := 0; i < len(round1ExecutionActions); i += 2 {
		actA := round1ExecutionActions[i]
		hasActB := i+1 < len(round1ExecutionActions)
		wg.Add(1)
		go func(a core_scheduling.ScheduledAction) {
			defer wg.Done()
			worker1.ProcessAction(ctx, a)
		}(actA)
		if hasActB {
			actB := round1ExecutionActions[i+1]
			wg.Add(1)
			go func(b core_scheduling.ScheduledAction) {
				defer wg.Done()
				worker2.ProcessAction(ctx, b)
			}(actB)
		}
		wg.Wait()
	}

	// 4. Assertions on MariaDB state:
	// Round 1 must be settled exactly once
	r1After, err := contestRepo.GetRoundByNumber(ctx, 1)
	if err != nil {
		t.Fatalf("GetRoundByNumber 1 failed: %v", err)
	}
	if r1After.Status != contest.StatusSettled {
		t.Errorf("round 1 status = %s, want settled", r1After.Status)
	}

	// Round 2 promoted to active
	r2After, err := contestRepo.GetRoundByNumber(ctx, 2)
	if err != nil {
		t.Fatalf("GetRoundByNumber 2 failed: %v", err)
	}
	if r2After.Status != contest.StatusActive {
		t.Errorf("round 2 status = %s, want active", r2After.Status)
	}

	// Exactly 1 winner legend archived for Round 1
	legends, totalLegends, err := contestRepo.ListLegends(ctx, 10, 0)
	if err != nil {
		t.Fatalf("ListLegends failed: %v", err)
	}
	if totalLegends != 1 || len(legends) != 1 {
		t.Fatalf("expected exactly 1 legend recorded, got total=%d len=%d", totalLegends, len(legends))
	}
	if legends[0].Round != 1 || legends[0].CharacterID != chars[0].ID {
		t.Errorf("legend record mismatch: round=%d char=%s, want round=1 char=%s", legends[0].Round, legends[0].CharacterID, chars[0].ID)
	}

	// ZERO duplicate prize awards: one held gold per placement.
	assertGoldDeliveries := func() {
		t.Helper()
		var gold []string
		for _, call := range prizes.snapshot() {
			if strings.HasPrefix(call, "gold|") {
				gold = append(gold, call)
			}
		}
		want := []string{
			fmt.Sprintf("gold|%s|%d|1|1", chars[0].ID, contest.PrizeFirst.Gold),
			fmt.Sprintf("gold|%s|%d|1|2", chars[1].ID, contest.PrizeSecond.Gold),
			fmt.Sprintf("gold|%s|%d|1|3", chars[2].ID, contest.PrizeThird.Gold),
		}
		slices.Sort(want)
		slices.Sort(gold)
		if !slices.Equal(gold, want) {
			t.Errorf("held gold = %q, want %q (DUPLICATE REWARDS DETECTED?)", gold, want)
		}
	}
	assertGoldDeliveries()

	// 5. Assertions on Valkey state:
	// A. No pending actions remain for Round 1
	pendingActions, err := schedRepo.FindPendingByActorID(ctx, testActorID)
	if err != nil {
		t.Fatalf("FindPendingByActorID failed: %v", err)
	}
	for _, a := range pendingActions {
		if strings.HasPrefix(a.ID, contest.SettlementActionID(1, round1EndTime)) {
			t.Errorf("stale pending action found for round 1: %s", a.ID)
		}
	}

	// B. Valid pending reservation exists for Round 2, exactly matching latest SQL round state
	var round2Reservation *core_scheduling.ScheduledAction
	expectedRound2Prefix := contest.SettlementActionID(r2After.Round, r2After.EndTime)
	for _, a := range pendingActions {
		if strings.HasPrefix(a.ID, expectedRound2Prefix) {
			temp := a
			round2Reservation = &temp
			trackAction(a.ID)
			break
		}
	}
	if round2Reservation == nil {
		t.Fatalf("expected valid next reservation for round %d with EndTime %v in Valkey, but none found in %v", r2After.Round, r2After.EndTime, pendingActions)
	}
	if !round2Reservation.ExecuteAt.Equal(r2After.EndTime) {
		t.Errorf("next reservation ExecuteAt = %v, want %v matching SQL EndTime", round2Reservation.ExecuteAt, r2After.EndTime)
	}
	if round2Reservation.State != core_scheduling.StatePending {
		t.Errorf("next reservation State = %s, want StatePending", round2Reservation.State)
	}

	// 6. Verification: Even if an old round pending reservation survives or arrives late,
	// executing it must not disrupt automated progress, replay settlement, or overwrite Round 2 reservation.
	staleRound1ActionID := fmt.Sprintf("%s:%s", contest.SettlementActionID(1, round1EndTime), id.New())
	trackAction(staleRound1ActionID)
	staleRound1Action := core_scheduling.ScheduledAction{
		ID:         staleRound1ActionID,
		ActionType: contest.ActionTypeContestSettlement,
		ActorID:    testActorID,
		ExecuteAt:  round1EndTime,
		State:      core_scheduling.StatePending,
	}
	if err := schedRepo.Schedule(ctx, staleRound1Action); err != nil {
		t.Fatalf("Schedule stale round 1 action failed: %v", err)
	}

	worker1.ProcessAction(ctx, staleRound1Action)

	// SQL state unchanged: Round 1 still settled, no further prize
	assertGoldDeliveries()

	// Valkey state unchanged: Round 2 next reservation still present and pending
	actionsAfterStale, err := schedRepo.FindPendingByActorID(ctx, testActorID)
	if err != nil {
		t.Fatalf("FindPendingByActorID after stale action failed: %v", err)
	}
	var round2StillPresent bool
	for _, a := range actionsAfterStale {
		if strings.HasPrefix(a.ID, expectedRound2Prefix) && a.State == core_scheduling.StatePending {
			round2StillPresent = true
			break
		}
	}
	if !round2StillPresent {
		t.Fatalf("Round 2 next reservation was disrupted or overwritten by stale round 1 action!")
	}
}

func TestContestSettlement_AdminSettle_ScheduleFailureReturnsCommittedResult_Integration(t *testing.T) {
	ctx := context.Background()
	_, contestRepo, charRepo, txProvider := contestIntegrationDB(t)

	now := time.Now().UTC().Truncate(time.Second)
	schedRepo := newStatefulSchedRepo()
	schedService := scheduling.NewService(schedRepo)

	r1 := contest.ContestRound{
		Round:     1,
		Status:    contest.StatusPreparing,
		StartTime: now.Add(-10 * 24 * time.Hour),
		EndTime:   now,
		CreatedAt: now.Add(-10 * 24 * time.Hour),
		UpdatedAt: now.Add(-10 * 24 * time.Hour),
	}
	if err := contestRepo.SaveRound(ctx, r1); err != nil {
		t.Fatalf("SaveRound failed: %v", err)
	}

	svc, err := contest.NewService(
		charRepo,
		contestRepo, contesttest.WithStubs(),
		contest.WithTransactionProvider(txProvider),
		contest.WithServiceScheduler(schedService),
		contest.WithNowFunc(func() time.Time { return now }),
	)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	// Inject scheduling failure
	schedRepo.failSched = true
	schedRepo.scheduleErr = errors.New("queue unavailable")

	result, settleErr := svc.SettleContest(ctx, true)
	if settleErr == nil || !errors.Is(settleErr, contest.ErrScheduleFailed) {
		t.Fatalf("expected ErrScheduleFailed from SettleContest on schedule error, got %v", settleErr)
	}
	if result.Round != 1 {
		t.Errorf("expected result.Round = 1, got %d", result.Round)
	}

	// MariaDB verification: round was postponed/saved despite schedule error (SQL committed!)
	r1After, err := contestRepo.GetRoundByNumber(ctx, 1)
	if err != nil {
		t.Fatalf("GetRoundByNumber failed: %v", err)
	}
	if r1After.EndTime.Equal(now) {
		t.Errorf("round 1 EndTime was not updated, SQL failed to commit!")
	}
}

func TestContestSettlement_GetOverview_SchedulingFailureAndReconciliation_DatabaseIntegration(t *testing.T) {
	ctx := context.Background()
	db, contestRepo, charRepo, txProvider := contestIntegrationDB(t)

	now := time.Now().UTC().Truncate(time.Second)
	schedRepo := newStatefulSchedRepo()
	schedService := scheduling.NewService(schedRepo)

	targetEndTime := now.Add(time.Hour)
	r1 := contest.ContestRound{
		Round:     1,
		Status:    contest.StatusActive,
		StartTime: now,
		EndTime:   targetEndTime,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := contestRepo.SaveRound(ctx, r1); err != nil {
		t.Fatalf("SaveRound failed: %v", err)
	}

	svc, err := contest.NewService(
		charRepo,
		contestRepo, contesttest.WithStubs(),
		contest.WithTransactionProvider(txProvider),
		contest.WithServiceScheduler(schedService),
		contest.WithNowFunc(func() time.Time { return now }),
	)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	// 1. Inject scheduler failure: ScheduleWithID fails
	schedRepo.failSched = true
	schedRepo.scheduleErr = errors.New("queue unavailable")

	// Direct ReconcileSettlementSchedule fails with ErrScheduleFailed
	if err := svc.ReconcileSettlementSchedule(ctx); !errors.Is(err, contest.ErrScheduleFailed) {
		t.Fatalf("expected ErrScheduleFailed from ReconcileSettlementSchedule, got: %v", err)
	}

	// Read-only observations succeed even when the scheduler is unavailable.
	overview, err := svc.GetOverview(ctx)
	if err != nil || overview.ActiveRound == nil || overview.ActiveRound.Round != 1 {
		t.Fatalf("expected active round 1 despite scheduler failure, got %+v, %v", overview, err)
	}

	// SQL round must be unchanged in MariaDB
	roundAfterFail, err := contestRepo.GetRoundByNumber(ctx, 1)
	if err != nil {
		t.Fatalf("GetRoundByNumber failed: %v", err)
	}
	if !roundAfterFail.EndTime.Equal(targetEndTime) || roundAfterFail.Status != contest.StatusActive {
		t.Fatalf("expected SQL round to remain untouched, got: %+v", roundAfterFail)
	}

	// Queue must have 0 actions
	if len(schedRepo.actions) != 0 {
		t.Fatalf("expected 0 actions scheduled during failure, got %d", len(schedRepo.actions))
	}

	// 2. Clear scheduler failure and verify recovery
	schedRepo.failSched = false
	schedRepo.scheduleErr = nil

	overview, err = svc.GetOverview(ctx)
	if err != nil {
		t.Fatalf("expected GetOverview to succeed after scheduler recovery, got: %v", err)
	}
	if overview.ActiveRound == nil || overview.ActiveRound.Round != 1 {
		t.Fatalf("expected ActiveRound 1, got %+v", overview.ActiveRound)
	}
	if len(schedRepo.actions) != 0 {
		t.Fatalf("expected read-only overview not to schedule actions, got %d", len(schedRepo.actions))
	}
	if err := svc.ReconcileSettlementSchedule(ctx); err != nil {
		t.Fatalf("expected explicit reconciliation to recover, got: %v", err)
	}

	// 1 scheduled action must now exist in the queue
	if len(schedRepo.actions) != 1 {
		t.Fatalf("expected 1 scheduled action after recovery, got %d", len(schedRepo.actions))
	}
	expectedActionPrefix := contest.SettlementActionID(1, targetEndTime)
	var createdAction *core_scheduling.ScheduledAction
	for _, a := range schedRepo.actions {
		if strings.HasPrefix(a.ID, expectedActionPrefix) {
			createdAction = &a
			break
		}
	}
	if createdAction == nil {
		t.Fatalf("expected scheduled action with prefix %q in queue", expectedActionPrefix)
	}
	if createdAction.State != core_scheduling.StatePending {
		t.Errorf("expected action State %s, got %s", core_scheduling.StatePending, createdAction.State)
	}
	if !createdAction.ExecuteAt.Equal(targetEndTime) {
		t.Errorf("expected action ExecuteAt %v, got %v", targetEndTime, createdAction.ExecuteAt)
	}

	// 3. Repeated reconciliation, reads, and unready settlement must preserve the single reservation.
	if err := svc.ReconcileSettlementSchedule(ctx); err != nil {
		t.Fatalf("subsequent reconciliation failed: %v", err)
	}
	if _, err := svc.SettleContest(ctx, false); !errors.Is(err, contest.ErrContestNotReadyToSettle) {
		t.Fatalf("expected ErrContestNotReadyToSettle, got %v", err)
	}
	if err := svc.ReconcileSettlementSchedule(ctx); err != nil {
		t.Fatalf("reconciliation after unready settlement failed: %v", err)
	}
	overview2, err := svc.GetOverview(ctx)
	if err != nil {
		t.Fatalf("subsequent GetOverview failed: %v", err)
	}
	if overview2.ActiveRound == nil || overview2.ActiveRound.Round != 1 {
		t.Fatalf("expected ActiveRound 1 on subsequent call, got %+v", overview2.ActiveRound)
	}
	if len(schedRepo.actions) != 1 {
		t.Fatalf("expected still 1 scheduled action (no duplicate), got %d", len(schedRepo.actions))
	}
	var activeCount int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM contest_rounds WHERE status = ?", contest.StatusActive).Scan(&activeCount); err != nil {
		t.Fatal(err)
	}
	if activeCount != 1 {
		t.Fatalf("expected 1 reserved round preserved in SQL, got %d", activeCount)
	}
}

func TestCleanupHelperReportsValkeyErrors(t *testing.T) {
	client := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(context.Context, valkey.Completed) valkey.ValkeyResult {
		return valkey.NewErrorResult(errors.New("injected cleanup failure"))
	}))
	spy := &testutil.SpyTB{TB: t}
	cleanupValkeyActor(context.Background(), spy, client, "actor1", "act1")
	if got := len(client.RecordedCommands()); got != 6 {
		t.Fatalf("cleanup attempted %d commands, want all 6 despite failures", got)
	}
	if len(spy.Errors) != 6 {
		t.Fatalf("cleanup reported %d errors, want 6: %q", len(spy.Errors), spy.Errors)
	}
	for i, key := range []string{"SMEMBERS party2:scheduled:actor:actor1", "DEL party2:scheduled:action:act1", "DEL party2:scheduled:lock:act1", "ZREM party2:scheduled:pending act1", "SREM party2:scheduled:actor:actor1 act1", "DEL party2:scheduled:actor:actor1"} {
		if !strings.Contains(spy.Errors[i], key) || !strings.Contains(spy.Errors[i], "injected cleanup failure") {
			t.Errorf("error %d = %q, want key %q and cause", i, spy.Errors[i], key)
		}
	}
}

func TestCaptureScreenshot_DatabaseConcurrencyAndFeedCap(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, contestRepo, charRepo, txProvider := contestIntegrationDB(t)

	char, err := database.CreateTestCharacter(ctx, db, "SnapHero")
	if err != nil {
		t.Fatal(err)
	}
	svc, err := contest.NewService(
		charRepo,
		contestRepo, contesttest.WithStubs(),
		contest.WithTransactionProvider(txProvider),
	)
	if err != nil {
		t.Fatal(err)
	}

	// Pre-fill 15 photos so concurrent workers contend across the 20-photo cap.
	for i := 0; i < 15; i++ {
		if _, err := svc.CaptureScreenshot(ctx, char.ID, contest.ScreenshotCapture{Title: fmt.Sprintf("Initial-%d", i)}); err != nil {
			t.Fatalf("prefill %d failed: %v", i, err)
		}
	}

	cfg := testutil.GetStressConfig()
	res := testutil.RunConcurrentStressTest(t, cfg, func(worker, op int) error {
		_, err := svc.CaptureScreenshot(ctx, char.ID, contest.ScreenshotCapture{
			Title: fmt.Sprintf("Race-%d-%d", worker, op),
		})
		if errors.Is(err, contest.ErrMaxPhotosReached) {
			return nil
		}
		return err
	})
	if res.Deadlocks > 0 || res.Failures > 0 {
		t.Fatalf("unexpected concurrency failures: %+v", res)
	}

	photos, err := svc.ListPhotos(ctx, char.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(photos) != contest.MaxPhotosPerCharacter {
		t.Fatalf("expected exactly %d photos after concurrent capture, got %d", contest.MaxPhotosPerCharacter, len(photos))
	}
	feed, err := svc.ListScreenshotFeed(ctx, 100, 0)
	if err != nil {
		t.Fatal(err)
	}
	if feed.Total != contest.MaxPhotosPerCharacter {
		t.Fatalf("expected %d public feed entries matching accepted captures, got %d", contest.MaxPhotosPerCharacter, feed.Total)
	}

	// Verify 999-entry cap in MariaDB when exceeding MaxScreenshotFeedEntries.
	for i := 0; i < contest.MaxScreenshotFeedEntries; i++ {
		if err := contestRepo.AppendScreenshotFeed(ctx, contest.ScreenshotFeedEntry{
			ID:      id.New(),
			Capture: contest.ScreenshotCapture{Title: fmt.Sprintf("Feed-%d", i)},
		}, contest.MaxScreenshotFeedEntries); err != nil {
			t.Fatalf("append feed %d failed: %v", i, err)
		}
	}
	feed, err = svc.ListScreenshotFeed(ctx, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if feed.Total != contest.MaxScreenshotFeedEntries || feed.Items[0].Capture.Title != fmt.Sprintf("Feed-%d", contest.MaxScreenshotFeedEntries-1) {
		t.Fatalf("expected feed capped at %d newest-first, got total=%d first=%+v", contest.MaxScreenshotFeedEntries, feed.Total, feed.Items[0])
	}

	// The album and the public copy are independent: the feed dropped this character's
	// oldest copies without touching the album, and deleting a photo leaves the feed alone.
	if photos, err = svc.ListPhotos(ctx, char.ID); err != nil || len(photos) != contest.MaxPhotosPerCharacter {
		t.Fatalf("album after feed trimming = %d photos, err=%v", len(photos), err)
	}
	if err := svc.DeletePhoto(ctx, char.ID, photos[0].ID); err != nil {
		t.Fatal(err)
	}
	if feed, err = svc.ListScreenshotFeed(ctx, 10, 0); err != nil || feed.Total != contest.MaxScreenshotFeedEntries {
		t.Fatalf("feed after deleting a photo = %d, err=%v", feed.Total, err)
	}
}

func TestCaptureScreenshot_MultiCharacterFeedCapConcurrency_DatabaseIntegration(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, contestRepo, charRepo, txProvider := contestIntegrationDB(t)

	svc, err := contest.NewService(
		charRepo,
		contestRepo, contesttest.WithStubs(),
		contest.WithTransactionProvider(txProvider),
	)
	if err != nil {
		t.Fatal(err)
	}

	// Pre-fill just below the 999 cap so every concurrent capture crosses the pruning threshold.
	const prefill = contest.MaxScreenshotFeedEntries - 4
	for i := 0; i < prefill; i++ {
		if err := contestRepo.AppendScreenshotFeed(ctx, contest.ScreenshotFeedEntry{
			ID:      id.New(),
			Capture: contest.ScreenshotCapture{Title: fmt.Sprintf("Seed-%d", i)},
		}, contest.MaxScreenshotFeedEntries); err != nil {
			t.Fatalf("seed feed %d failed: %v", i, err)
		}
	}

	cfg := testutil.GetStressConfig()
	chars := make([]corecharacter.Character, cfg.Workers)
	for i := range chars {
		c, err := database.CreateTestCharacter(ctx, db, fmt.Sprintf("MultiSnap-%d", i))
		if err != nil {
			t.Fatal(err)
		}
		chars[i] = c
	}

	res := testutil.RunConcurrentStressTest(t, cfg, func(worker, op int) error {
		_, err := svc.CaptureScreenshot(ctx, chars[worker].ID, contest.ScreenshotCapture{
			Title: fmt.Sprintf("Multi-%d-%d", worker, op),
		})
		return err
	})
	if res.Deadlocks > 0 || res.Failures > 0 || res.Successes != res.TotalOps {
		t.Fatalf("unexpected concurrency result: %+v", res)
	}

	for i, c := range chars {
		photos, err := svc.ListPhotos(ctx, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(photos) != cfg.OpsPerWorker {
			t.Fatalf("character %d expected %d photos, got %d", i, cfg.OpsPerWorker, len(photos))
		}
	}

	feed, err := svc.ListScreenshotFeed(ctx, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if feed.Total != contest.MaxScreenshotFeedEntries {
		t.Fatalf("expected public feed capped at %d after multi-character concurrent captures, got %d", contest.MaxScreenshotFeedEntries, feed.Total)
	}
}

type dbTxPrizeDelivery struct {
	db *sql.DB
}

func (d *dbTxPrizeDelivery) HoldContestGold(ctx context.Context, characterID string, amount, _, _ int) error {
	_, err := database.ExecutorFromContext(ctx, d.db).ExecContext(ctx,
		"UPDATE characters SET money = money + ? WHERE id = ?", amount, characterID)
	return err
}

func (d *dbTxPrizeDelivery) DeliverContestMedals(ctx context.Context, recipient corecharacter.Character, _ string, quantity, _ int) error {
	_, err := database.ExecutorFromContext(ctx, d.db).ExecContext(ctx,
		"UPDATE characters SET deposit = deposit + ? WHERE id = ?", quantity, recipient.ID)
	return err
}

type failingTransitionContestRepo struct {
	*database.ContestRepository
	failOnRound int
}

func (r *failingTransitionContestRepo) TransitionRound(ctx context.Context, round contest.ContestRound, expectedStatus string) error {
	if round.Round == r.failOnRound {
		// Pass a mismatched status to the real MariaDB guarded UPDATE to trigger a real conflict.
		return r.ContestRepository.TransitionRound(ctx, round, contest.StatusSettled)
	}
	return r.ContestRepository.TransitionRound(ctx, round, expectedStatus)
}

func seedContestRoundWithEntries(t *testing.T, ctx context.Context, db *sql.DB, repo *database.ContestRepository, roundNum int, status string, startTime, endTime time.Time, entryCount int) ([]corecharacter.Character, []contest.ContestEntry) {
	t.Helper()
	if err := repo.SaveRound(ctx, contest.ContestRound{
		Round:     roundNum,
		Status:    status,
		StartTime: startTime,
		EndTime:   endTime,
		CreatedAt: startTime,
		UpdatedAt: startTime,
	}); err != nil {
		t.Fatalf("SaveRound(%d) failed: %v", roundNum, err)
	}

	chars := make([]corecharacter.Character, 0, entryCount)
	entries := make([]contest.ContestEntry, 0, entryCount)
	for i := 0; i < entryCount; i++ {
		c, err := database.CreateTestCharacterWithFunds(ctx, db, fmt.Sprintf("CR%d-%d-%s", roundNum, i, id.New()[:4]), 1000)
		if err != nil {
			t.Fatalf("CreateTestCharacterWithFunds failed: %v", err)
		}
		chars = append(chars, c)
		e := contest.ContestEntry{
			ID:            id.New(),
			Round:         roundNum,
			CharacterID:   c.ID,
			CharacterName: c.Name,
			Title:         fmt.Sprintf("R%d-Entry-%d", roundNum, i),
			PhotoID:       id.New(),
			Votes:         10 - i,
			CreatedAt:     startTime.Add(time.Duration(i) * time.Minute),
			UpdatedAt:     startTime.Add(time.Duration(i) * time.Minute),
		}
		if err := repo.SaveEntry(ctx, e); err != nil {
			t.Fatalf("SaveEntry failed: %v", err)
		}
		entries = append(entries, e)
	}
	return chars, entries
}

func TestContestSettlement_TransitionConflictRollsBack_DatabaseIntegration(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	cases := []struct {
		name        string
		failOnRound int
	}{
		{name: "active settlement transition conflict", failOnRound: 1},
		{name: "preparing promotion transition conflict after active settle", failOnRound: 2},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db, contestRepo, charRepo, txProvider := contestIntegrationDB(t)
			memRepo, err := database.NewCharacterMemoryRepository(db)
			if err != nil {
				t.Fatal(err)
			}
			now := time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)

			chars1, entries1 := seedContestRoundWithEntries(t, ctx, db, contestRepo, 1, contest.StatusActive, now.Add(-10*24*time.Hour), now.Add(-time.Hour), contest.MinEntriesForContest)
			_, _ = seedContestRoundWithEntries(t, ctx, db, contestRepo, 2, contest.StatusPreparing, now.Add(-time.Hour), now.Add(9*24*time.Hour), contest.MinEntriesForContest)

			voter, err := database.CreateTestCharacterWithFunds(ctx, db, "Voter-"+id.New()[:4], 1000)
			if err != nil {
				t.Fatal(err)
			}
			if err := contestRepo.SaveVote(ctx, contest.ContestVote{
				ID:                 id.New(),
				Round:              1,
				EntryID:            entries1[0].ID,
				VoterCharacterID:   voter.ID,
				VoterCharacterName: voter.Name,
				CreatedAt:          now.Add(-2 * time.Hour),
			}); err != nil {
				t.Fatal(err)
			}

			wrappedRepo := &failingTransitionContestRepo{
				ContestRepository: contestRepo,
				failOnRound:       tc.failOnRound,
			}
			svc, err := contest.NewService(
				charRepo,
				wrappedRepo, contesttest.WithStubs(),
				contest.WithTransactionProvider(txProvider),
				contest.WithPrizeDelivery(&dbTxPrizeDelivery{db: db}),
				contest.WithMemoryRecorder(memRepo.AppendMemory),
				contest.WithNowFunc(func() time.Time { return now }),
			)
			if err != nil {
				t.Fatal(err)
			}

			if _, err := svc.SettleContest(ctx, true); !errors.Is(err, contest.ErrRoundTransitionConflict) {
				t.Fatalf("SettleContest err = %v, want ErrRoundTransitionConflict", err)
			}

			// Round 1 must still be active and Round 2 still preparing.
			r1, err := contestRepo.GetRoundByNumber(ctx, 1)
			if err != nil || r1.Status != contest.StatusActive {
				t.Fatalf("round 1 after rollback = %+v, err=%v; want active", r1, err)
			}
			r2, err := contestRepo.GetRoundByNumber(ctx, 2)
			if err != nil || r2.Status != contest.StatusPreparing {
				t.Fatalf("round 2 after rollback = %+v, err=%v; want preparing", r2, err)
			}
			if _, err := contestRepo.GetRoundByNumber(ctx, 3); !errors.Is(err, contest.ErrContestNotFound) {
				t.Fatalf("round 3 should not exist after rollback, got err=%v", err)
			}

			// Rankings, Hall of Fame legend, and prize gold/medals must all be rolled back.
			entriesAfter, err := contestRepo.ListEntriesByRound(ctx, 1)
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range entriesAfter {
				if e.Ranking != 0 {
					t.Fatalf("entry %s ranking = %d after rollback, want 0", e.ID, e.Ranking)
				}
			}
			legends, total, err := contestRepo.ListLegends(ctx, 10, 0)
			if err != nil || total != 0 || len(legends) != 0 {
				t.Fatalf("legends after rollback = %d (total=%d, err=%v), want 0", len(legends), total, err)
			}
			for _, c := range append(chars1, voter) {
				got, err := charRepo.FindByID(ctx, c.ID)
				if err != nil {
					t.Fatal(err)
				}
				if got.Money != 1000 || got.Deposit != 0 {
					t.Fatalf("character %s funds mutated after rollback: money=%d deposit=%d, want 1000/0", c.ID, got.Money, got.Deposit)
				}
				mems, err := memRepo.ListMemories(ctx, c.ID, 10)
				if err != nil || len(mems) != 0 {
					t.Fatalf("character %s memories mutated after rollback: %+v (err=%v)", c.ID, mems, err)
				}
			}
		})
	}
}

func TestContestSettlement_SameStatePostponement_DatabaseIntegration(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("preparing-only repeated postponement at same timestamp", func(t *testing.T) {
		db, contestRepo, charRepo, txProvider := contestIntegrationDB(t)
		now := time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)

		_, _ = seedContestRoundWithEntries(t, ctx, db, contestRepo, 1, contest.StatusPreparing, now.Add(-10*24*time.Hour), now.Add(-time.Hour), 2)

		svc, err := contest.NewService(
			charRepo,
			contestRepo, contesttest.WithStubs(),
			contest.WithTransactionProvider(txProvider),
			contest.WithNowFunc(func() time.Time { return now }),
		)
		if err != nil {
			t.Fatal(err)
		}

		for attempt := 1; attempt <= 2; attempt++ {
			res, err := svc.SettleContest(ctx, true)
			if err != nil {
				t.Fatalf("attempt %d SettleContest failed: %v", attempt, err)
			}
			if !res.Postponed || res.EntryCount != 2 {
				t.Fatalf("attempt %d unexpected result: %+v", attempt, res)
			}
		}
	})

	t.Run("active and preparing repeated postponement at same timestamp", func(t *testing.T) {
		db, contestRepo, charRepo, txProvider := contestIntegrationDB(t)
		now := time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)

		_, _ = seedContestRoundWithEntries(t, ctx, db, contestRepo, 1, contest.StatusActive, now.Add(-10*24*time.Hour), now.Add(-time.Hour), 2)
		_, _ = seedContestRoundWithEntries(t, ctx, db, contestRepo, 2, contest.StatusPreparing, now.Add(-time.Hour), now.Add(9*24*time.Hour), 2)

		svc, err := contest.NewService(
			charRepo,
			contestRepo, contesttest.WithStubs(),
			contest.WithTransactionProvider(txProvider),
			contest.WithNowFunc(func() time.Time { return now }),
		)
		if err != nil {
			t.Fatal(err)
		}

		for attempt := 1; attempt <= 2; attempt++ {
			res, err := svc.SettleContest(ctx, true)
			if err != nil {
				t.Fatalf("attempt %d SettleContest failed: %v", attempt, err)
			}
			if !res.Postponed || res.EntryCount != 2 {
				t.Fatalf("attempt %d unexpected result: %+v", attempt, res)
			}
		}
	})
}

func TestContestSettlement_ConcurrencyStress_DatabaseIntegration(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, contestRepo, charRepo, txProvider := contestIntegrationDB(t)
	memRepo, err := database.NewCharacterMemoryRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)
	chars1, entries1 := seedContestRoundWithEntries(t, ctx, db, contestRepo, 1, contest.StatusActive, now.Add(-10*24*time.Hour), now.Add(-time.Hour), contest.MinEntriesForContest)
	chars2, _ := seedContestRoundWithEntries(t, ctx, db, contestRepo, 2, contest.StatusPreparing, now.Add(-time.Hour), now.Add(9*24*time.Hour), contest.MinEntriesForContest)

	voter, err := database.CreateTestCharacterWithFunds(ctx, db, "StressVoter-"+id.New()[:4], 1000)
	if err != nil {
		t.Fatal(err)
	}
	if err := contestRepo.SaveVote(ctx, contest.ContestVote{
		ID:                 id.New(),
		Round:              1,
		EntryID:            entries1[0].ID,
		VoterCharacterID:   voter.ID,
		VoterCharacterName: voter.Name,
		CreatedAt:          now.Add(-2 * time.Hour),
	}); err != nil {
		t.Fatal(err)
	}

	svc, err := contest.NewService(
		charRepo,
		contestRepo, contesttest.WithStubs(),
		contest.WithTransactionProvider(txProvider),
		contest.WithPrizeDelivery(&dbTxPrizeDelivery{db: db}),
		contest.WithMemoryRecorder(memRepo.AppendMemory),
		contest.WithNowFunc(func() time.Time { return now }),
	)
	if err != nil {
		t.Fatal(err)
	}

	var settledCount atomic.Int32
	cfg := testutil.GetStressConfig()
	res := testutil.RunConcurrentStressTest(t, cfg, func(_, _ int) error {
		out, err := svc.SettleContest(ctx, false)
		if err != nil {
			if errors.Is(err, contest.ErrContestNotReadyToSettle) || errors.Is(err, contest.ErrRoundTransitionConflict) {
				return nil
			}
			return err
		}
		if out.PrizesDistributed {
			settledCount.Add(1)
		}
		return nil
	})
	if res.Deadlocks > 0 || res.Failures > 0 {
		t.Fatalf("unexpected concurrency failures: %+v", res)
	}
	if got := settledCount.Load(); got != 1 {
		t.Fatalf("expected exactly 1 settlement with prize distribution, got %d", got)
	}

	r1, err := contestRepo.GetRoundByNumber(ctx, 1)
	if err != nil || r1.Status != contest.StatusSettled {
		t.Fatalf("round 1 = %+v (err=%v), want settled", r1, err)
	}
	r2, err := contestRepo.GetRoundByNumber(ctx, 2)
	if err != nil || r2.Status != contest.StatusActive {
		t.Fatalf("round 2 = %+v (err=%v), want active", r2, err)
	}
	r3, err := contestRepo.GetRoundByNumber(ctx, 3)
	if err != nil || r3.Status != contest.StatusPreparing {
		t.Fatalf("round 3 = %+v (err=%v), want preparing", r3, err)
	}

	legends, totalLegends, err := contestRepo.ListLegends(ctx, 10, 0)
	if err != nil || totalLegends != 1 || len(legends) != 1 || legends[0].Round != 1 {
		t.Fatalf("unexpected legends: total=%d legends=%+v err=%v", totalLegends, legends, err)
	}

	// Verify reward conservation: total gold and medal deltas across all characters equal exactly one settlement.
	allChars := append(append([]corecharacter.Character{}, chars1...), chars2...)
	allChars = append(allChars, voter)
	var totalGoldDelta, totalMedals int64
	for _, c := range allChars {
		got, err := charRepo.FindByID(ctx, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		totalGoldDelta += int64(got.Money - 1000)
		totalMedals += int64(got.Deposit)
	}
	wantGold := int64(contest.PrizeFirst.Gold + contest.PrizeSecond.Gold + contest.PrizeThird.Gold)
	wantMedals := int64(contest.PrizeFirst.Medals + contest.PrizeSecond.Medals + contest.PrizeThird.Medals + 1)
	if totalGoldDelta != wantGold {
		t.Fatalf("gold delta = %d, want %d (reward conservation violated)", totalGoldDelta, wantGold)
	}
	if totalMedals != wantMedals {
		t.Fatalf("medal total = %d, want %d (reward conservation violated)", totalMedals, wantMedals)
	}
}

// Only the latest results stay after a settlement (contest.cgi:121-124,141-156).
func TestContestSettlement_ReplacesPreviousResults_DatabaseIntegration(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, contestRepo, charRepo, txProvider := contestIntegrationDB(t)
	now := time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)
	svc, err := contest.NewService(charRepo, contestRepo, contesttest.WithStubs(),
		contest.WithTransactionProvider(txProvider),
		contest.WithPrizeDelivery(&dbTxPrizeDelivery{db: db}),
		contest.WithNowFunc(func() time.Time { return now }),
	)
	if err != nil {
		t.Fatal(err)
	}
	vote := func(round int, entries []contest.ContestEntry, voter corecharacter.Character) {
		t.Helper()
		if err := contestRepo.SaveVote(ctx, contest.ContestVote{Round: round, EntryID: entries[0].ID, VoterCharacterID: voter.ID, VoterCharacterName: voter.Name, Comment: "nice"}); err != nil {
			t.Fatal(err)
		}
	}
	count := func(query string) int {
		t.Helper()
		var n int
		if err := db.QueryRowContext(ctx, query).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	past := func(want int) {
		t.Helper()
		round, entries, err := svc.GetPastResults(ctx)
		if err != nil || round == nil || round.Round != want || len(entries) != contest.MinEntriesForContest {
			t.Fatalf("past results = %+v with %d entries, %v; want round %d", round, len(entries), err, want)
		}
		comments := 0
		for _, e := range entries {
			comments += len(e.Comments)
		}
		if comments != 1 {
			t.Fatalf("round %d shows %d comments, want 1", want, comments)
		}
	}

	start, end := now.Add(-10*24*time.Hour), now.Add(-time.Hour)
	_, first := seedContestRoundWithEntries(t, ctx, db, contestRepo, 1, contest.StatusActive, start, end, contest.MinEntriesForContest)
	second, secondEntries := seedContestRoundWithEntries(t, ctx, db, contestRepo, 2, contest.StatusPreparing, start, end, contest.MinEntriesForContest)
	vote(1, first, second[0])
	vote(2, secondEntries, second[0])
	if _, err := svc.SettleContest(ctx, true); err != nil {
		t.Fatal(err)
	}
	past(1)

	if _, err := svc.SettleContest(ctx, true); err != nil {
		t.Fatal(err)
	}
	past(2)
	if rounds, entries, votes := count("SELECT COUNT(*) FROM contest_rounds WHERE round = 1"), count("SELECT COUNT(*) FROM contest_entries WHERE round = 1"), count("SELECT COUNT(*) FROM contest_votes WHERE round = 1"); rounds+entries+votes != 0 {
		t.Fatalf("round 1 left %d rounds, %d entries and %d votes", rounds, entries, votes)
	}
	if n := count("SELECT COUNT(*) FROM contest_legends"); n != 2 {
		t.Fatalf("legends = %d, want both winners", n)
	}

	// A round whose entrants are all gone does not replace the results.
	if err := contestRepo.SaveRound(ctx, contest.ContestRound{Round: 3, Status: contest.StatusActive, StartTime: start, EndTime: end}); err != nil {
		t.Fatal(err)
	}
	seedContestRoundWithEntries(t, ctx, db, contestRepo, 4, contest.StatusPreparing, start, end, contest.MinEntriesForContest)
	if res, err := svc.SettleContest(ctx, true); err != nil || res.PrizesDistributed || res.NextRound != 4 {
		t.Fatalf("empty round settlement = %+v, %v", res, err)
	}
	past(2)
	if _, err := contestRepo.GetRoundByNumber(ctx, 3); !errors.Is(err, contest.ErrContestNotFound) {
		t.Fatalf("empty round 3 = %v, want ErrContestNotFound", err)
	}
}

type pauseAfterListEntriesRepo struct {
	*database.ContestRepository
	targetRound int
	once        sync.Once
	entered     chan struct{}
	release     chan struct{}
}

func (r *pauseAfterListEntriesRepo) ListEntriesByRound(ctx context.Context, round int) ([]contest.ContestEntry, error) {
	entries, err := r.ContestRepository.ListEntriesByRound(ctx, round)
	if err == nil && round == r.targetRound {
		r.once.Do(func() {
			close(r.entered)
			<-r.release
		})
	}
	return entries, err
}

func TestContest_VoteAndEntrySerializedWithSettlement_DatabaseIntegration(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("vote blocked during settlement is refused and vote counts stay exact", func(t *testing.T) {
		db, contestRepo, charRepo, txProvider := contestIntegrationDB(t)
		memRepo, err := database.NewCharacterMemoryRepository(db)
		if err != nil {
			t.Fatal(err)
		}
		now := time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)

		_, entries1 := seedContestRoundWithEntries(t, ctx, db, contestRepo, 1, contest.StatusActive, now.Add(-10*24*time.Hour), now.Add(-time.Hour), contest.MinEntriesForContest)
		_, _ = seedContestRoundWithEntries(t, ctx, db, contestRepo, 2, contest.StatusPreparing, now.Add(-time.Hour), now.Add(9*24*time.Hour), contest.MinEntriesForContest)
		// Reset seeded Votes to 0 so votes strictly match contest_votes rows.
		for _, e := range entries1 {
			e.Votes = 0
			if err := contestRepo.SaveEntry(ctx, e); err != nil {
				t.Fatal(err)
			}
		}

		voter, err := database.CreateTestCharacterWithFunds(ctx, db, "LateVoter-"+id.New()[:4], 1000)
		if err != nil {
			t.Fatal(err)
		}

		pausedRepo := &pauseAfterListEntriesRepo{
			ContestRepository: contestRepo,
			targetRound:       1,
			entered:           make(chan struct{}),
			release:           make(chan struct{}),
		}
		settleSvc, err := contest.NewService(
			charRepo,
			pausedRepo, contesttest.WithStubs(),
			contest.WithTransactionProvider(txProvider),
			contest.WithPrizeDelivery(&dbTxPrizeDelivery{db: db}),
			contest.WithMemoryRecorder(memRepo.AppendMemory),
			contest.WithNowFunc(func() time.Time { return now }),
		)
		if err != nil {
			t.Fatal(err)
		}
		voteSvc, err := contest.NewService(
			charRepo,
			contestRepo, contesttest.WithStubs(),
			contest.WithTransactionProvider(txProvider),
			contest.WithNowFunc(func() time.Time { return now }),
		)
		if err != nil {
			t.Fatal(err)
		}

		settleErrCh := make(chan error, 1)
		go func() {
			_, err := settleSvc.SettleContest(ctx, false)
			settleErrCh <- err
		}()

		select {
		case <-pausedRepo.entered:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for settlement to pause")
		}

		voteErrCh := make(chan error, 1)
		go func() {
			_, err := voteSvc.Vote(ctx, voter.ID, entries1[0].ID, "late vote")
			voteErrCh <- err
		}()

		// Vote must remain blocked while settlement holds the active round lock.
		select {
		case err := <-voteErrCh:
			close(pausedRepo.release)
			<-settleErrCh
			t.Fatalf("Vote completed before settlement released active round lock: err=%v", err)
		case <-time.After(150 * time.Millisecond):
		}

		close(pausedRepo.release)

		select {
		case err := <-settleErrCh:
			if err != nil {
				t.Fatalf("SettleContest failed: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for SettleContest")
		}

		select {
		case err := <-voteErrCh:
			if !errors.Is(err, contest.ErrContestNotActive) && !errors.Is(err, contest.ErrEntryNotFound) {
				t.Fatalf("Vote after settlement err = %v, want ErrContestNotActive or ErrEntryNotFound", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for Vote")
		}

		entriesAfter, err := contestRepo.ListEntriesByRound(ctx, 1)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entriesAfter {
			entryVotes, err := contestRepo.ListVotesByEntryID(ctx, e.ID)
			if err != nil {
				t.Fatal(err)
			}
			if e.Votes != len(entryVotes) {
				t.Fatalf("entry %s votes=%d != contest_votes rows=%d", e.ID, e.Votes, len(entryVotes))
			}
		}
	})

	t.Run("consecutive entry refused across active+preparing rollover", func(t *testing.T) {
		db, contestRepo, charRepo, txProvider := contestIntegrationDB(t)
		memRepo, err := database.NewCharacterMemoryRepository(db)
		if err != nil {
			t.Fatal(err)
		}
		now := time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)

		_, _ = seedContestRoundWithEntries(t, ctx, db, contestRepo, 1, contest.StatusActive, now.Add(-10*24*time.Hour), now.Add(-time.Hour), contest.MinEntriesForContest)
		chars2, _ := seedContestRoundWithEntries(t, ctx, db, contestRepo, 2, contest.StatusPreparing, now.Add(-time.Hour), now.Add(9*24*time.Hour), contest.MinEntriesForContest)

		entrySvc, err := contest.NewService(
			charRepo,
			contestRepo, contesttest.WithStubs(),
			contest.WithTransactionProvider(txProvider),
			contest.WithNowFunc(func() time.Time { return now }),
		)
		if err != nil {
			t.Fatal(err)
		}
		photo, err := entrySvc.CaptureScreenshot(ctx, chars2[0].ID, contest.ScreenshotCapture{Title: "Snap"})
		if err != nil {
			t.Fatal(err)
		}

		pausedRepo := &pauseAfterListEntriesRepo{
			ContestRepository: contestRepo,
			targetRound:       1,
			entered:           make(chan struct{}),
			release:           make(chan struct{}),
		}
		settleSvc, err := contest.NewService(
			charRepo,
			pausedRepo, contesttest.WithStubs(),
			contest.WithTransactionProvider(txProvider),
			contest.WithPrizeDelivery(&dbTxPrizeDelivery{db: db}),
			contest.WithMemoryRecorder(memRepo.AppendMemory),
			contest.WithNowFunc(func() time.Time { return now }),
		)
		if err != nil {
			t.Fatal(err)
		}

		settleErrCh := make(chan error, 1)
		go func() {
			_, err := settleSvc.SettleContest(ctx, false)
			settleErrCh <- err
		}()

		select {
		case <-pausedRepo.entered:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for settlement to pause")
		}

		enterErrCh := make(chan error, 1)
		go func() {
			_, err := entrySvc.EnterContest(ctx, chars2[0].ID, photo.ID, "ConsecutiveTitle")
			enterErrCh <- err
		}()

		select {
		case err := <-enterErrCh:
			close(pausedRepo.release)
			<-settleErrCh
			t.Fatalf("EnterContest completed before settlement released round lock: err=%v", err)
		case <-time.After(150 * time.Millisecond):
		}

		close(pausedRepo.release)

		select {
		case err := <-settleErrCh:
			if err != nil {
				t.Fatalf("SettleContest failed: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for SettleContest")
		}

		select {
		case err := <-enterErrCh:
			if !errors.Is(err, contest.ErrConsecutiveEntryDisallowed) {
				t.Fatalf("EnterContest err = %v, want ErrConsecutiveEntryDisallowed", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for EnterContest")
		}

		if _, err := contestRepo.FindEntryByRoundAndCharacter(ctx, 3, chars2[0].ID); !errors.Is(err, contest.ErrEntryNotFound) {
			t.Fatalf("expected no entry in round 3 for round 2 entrant, got err=%v", err)
		}
	})

	t.Run("consecutive entry refused across initial preparing-only promotion", func(t *testing.T) {
		db, contestRepo, charRepo, txProvider := contestIntegrationDB(t)
		now := time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)

		chars1, _ := seedContestRoundWithEntries(t, ctx, db, contestRepo, 1, contest.StatusPreparing, now.Add(-10*24*time.Hour), now.Add(-time.Hour), contest.MinEntriesForContest)

		entrySvc, err := contest.NewService(
			charRepo,
			contestRepo, contesttest.WithStubs(),
			contest.WithTransactionProvider(txProvider),
			contest.WithNowFunc(func() time.Time { return now }),
		)
		if err != nil {
			t.Fatal(err)
		}
		photo, err := entrySvc.CaptureScreenshot(ctx, chars1[0].ID, contest.ScreenshotCapture{Title: "Snap"})
		if err != nil {
			t.Fatal(err)
		}

		pausedRepo := &pauseAfterListEntriesRepo{
			ContestRepository: contestRepo,
			targetRound:       1,
			entered:           make(chan struct{}),
			release:           make(chan struct{}),
		}
		settleSvc, err := contest.NewService(
			charRepo,
			pausedRepo, contesttest.WithStubs(),
			contest.WithTransactionProvider(txProvider),
			contest.WithNowFunc(func() time.Time { return now }),
		)
		if err != nil {
			t.Fatal(err)
		}

		settleErrCh := make(chan error, 1)
		go func() {
			_, err := settleSvc.SettleContest(ctx, false)
			settleErrCh <- err
		}()

		select {
		case <-pausedRepo.entered:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for settlement to pause")
		}

		enterErrCh := make(chan error, 1)
		go func() {
			_, err := entrySvc.EnterContest(ctx, chars1[0].ID, photo.ID, "ConsecutiveInitTitle")
			enterErrCh <- err
		}()

		select {
		case err := <-enterErrCh:
			close(pausedRepo.release)
			<-settleErrCh
			t.Fatalf("EnterContest completed before settlement released preparing round lock: err=%v", err)
		case <-time.After(150 * time.Millisecond):
		}

		close(pausedRepo.release)

		select {
		case err := <-settleErrCh:
			if err != nil {
				t.Fatalf("SettleContest failed: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for SettleContest")
		}

		select {
		case err := <-enterErrCh:
			if !errors.Is(err, contest.ErrConsecutiveEntryDisallowed) {
				t.Fatalf("EnterContest err = %v, want ErrConsecutiveEntryDisallowed", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for EnterContest")
		}

		if _, err := contestRepo.FindEntryByRoundAndCharacter(ctx, 2, chars1[0].ID); !errors.Is(err, contest.ErrEntryNotFound) {
			t.Fatalf("expected no entry in round 2 for round 1 entrant, got err=%v", err)
		}
	})
}

func TestContest_SettlementVoteAndEntryStress_DatabaseIntegration(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, contestRepo, charRepo, txProvider := contestIntegrationDB(t)
	memRepo, err := database.NewCharacterMemoryRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)
	chars1, entries1 := seedContestRoundWithEntries(t, ctx, db, contestRepo, 1, contest.StatusActive, now.Add(-10*24*time.Hour), now.Add(-time.Hour), contest.MinEntriesForContest)
	chars2, entries2 := seedContestRoundWithEntries(t, ctx, db, contestRepo, 2, contest.StatusPreparing, now.Add(-time.Hour), now.Add(9*24*time.Hour), contest.MinEntriesForContest)

	for _, e := range append(append([]contest.ContestEntry{}, entries1...), entries2...) {
		e.Votes = 0
		if err := contestRepo.SaveEntry(ctx, e); err != nil {
			t.Fatal(err)
		}
	}

	svc, err := contest.NewService(
		charRepo,
		contestRepo, contesttest.WithStubs(),
		contest.WithTransactionProvider(txProvider),
		contest.WithPrizeDelivery(&dbTxPrizeDelivery{db: db}),
		contest.WithMemoryRecorder(memRepo.AppendMemory),
		contest.WithNowFunc(func() time.Time { return now }),
	)
	if err != nil {
		t.Fatal(err)
	}

	cfg := testutil.GetStressConfig()
	totalOps := cfg.Workers * cfg.OpsPerWorker

	voters := make([]corecharacter.Character, totalOps)
	for i := range voters {
		c, err := database.CreateTestCharacterWithFunds(ctx, db, fmt.Sprintf("SVoter-%d-%s", i, id.New()[:4]), 1000)
		if err != nil {
			t.Fatal(err)
		}
		voters[i] = c
	}

	r2Photos := make([]contest.Photo, len(chars2))
	for i, c := range chars2 {
		p, err := svc.CaptureScreenshot(ctx, c.ID, contest.ScreenshotCapture{Title: fmt.Sprintf("R2Snap-%d", i)})
		if err != nil {
			t.Fatal(err)
		}
		r2Photos[i] = p
	}

	freshChars := make([]corecharacter.Character, totalOps)
	freshPhotos := make([]contest.Photo, totalOps)
	for i := range freshChars {
		c, err := database.CreateTestCharacterWithFunds(ctx, db, fmt.Sprintf("SFresh-%d-%s", i, id.New()[:4]), 1000)
		if err != nil {
			t.Fatal(err)
		}
		p, err := svc.CaptureScreenshot(ctx, c.ID, contest.ScreenshotCapture{Title: fmt.Sprintf("FreshSnap-%d", i)})
		if err != nil {
			t.Fatal(err)
		}
		freshChars[i] = c
		freshPhotos[i] = p
	}

	var settledCount atomic.Int32
	res := testutil.RunConcurrentStressTest(t, cfg, func(worker, op int) error {
		idx := worker*cfg.OpsPerWorker + op
		switch idx % 4 {
		case 0:
			out, err := svc.SettleContest(ctx, false)
			if err != nil {
				if errors.Is(err, contest.ErrContestNotReadyToSettle) || errors.Is(err, contest.ErrRoundTransitionConflict) {
					return nil
				}
				return err
			}
			if out.PrizesDistributed {
				settledCount.Add(1)
			}
			return nil
		case 1:
			target := entries1[idx%len(entries1)]
			_, err := svc.Vote(ctx, voters[idx].ID, target.ID, "great")
			if err != nil {
				if errors.Is(err, contest.ErrContestNotActive) || errors.Is(err, contest.ErrEntryNotFound) || errors.Is(err, contest.ErrAlreadyVoted) {
					return nil
				}
				return err
			}
			return nil
		case 2:
			r2Idx := idx % len(chars2)
			_, err := svc.EnterContest(ctx, chars2[r2Idx].ID, r2Photos[r2Idx].ID, fmt.Sprintf("Consec-%d", idx))
			if err != nil {
				if errors.Is(err, contest.ErrAlreadyEntered) || errors.Is(err, contest.ErrConsecutiveEntryDisallowed) {
					return nil
				}
				return err
			}
			return fmt.Errorf("round 2 entrant %s unexpectedly entered another round", chars2[r2Idx].ID)
		default:
			_, err := svc.EnterContest(ctx, freshChars[idx].ID, freshPhotos[idx].ID, fmt.Sprintf("Fresh-%d", idx))
			if err != nil {
				if errors.Is(err, contest.ErrAlreadyEntered) || errors.Is(err, contest.ErrDuplicateTitle) {
					return nil
				}
				return err
			}
			return nil
		}
	})
	if res.Deadlocks > 0 || res.Failures > 0 {
		t.Fatalf("unexpected concurrency failures: %+v", res)
	}
	if got := settledCount.Load(); got != 1 {
		t.Fatalf("expected exactly 1 settlement with prize distribution, got %d", got)
	}

	r1, err := contestRepo.GetRoundByNumber(ctx, 1)
	if err != nil || r1.Status != contest.StatusSettled {
		t.Fatalf("round 1 = %+v (err=%v), want settled", r1, err)
	}
	r2, err := contestRepo.GetRoundByNumber(ctx, 2)
	if err != nil || r2.Status != contest.StatusActive {
		t.Fatalf("round 2 = %+v (err=%v), want active", r2, err)
	}
	r3, err := contestRepo.GetRoundByNumber(ctx, 3)
	if err != nil || r3.Status != contest.StatusPreparing {
		t.Fatalf("round 3 = %+v (err=%v), want preparing", r3, err)
	}

	// Verify every settled Round 1 entry's votes equals its contest_votes rows.
	r1Entries, err := contestRepo.ListEntriesByRound(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	var winnerEntryID string
	for _, e := range r1Entries {
		votes, err := contestRepo.ListVotesByEntryID(ctx, e.ID)
		if err != nil {
			t.Fatal(err)
		}
		if e.Votes != len(votes) {
			t.Fatalf("settled round 1 entry %s votes=%d != contest_votes rows=%d", e.ID, e.Votes, len(votes))
		}
		if e.Ranking == 1 {
			winnerEntryID = e.ID
		}
	}
	if winnerEntryID == "" {
		t.Fatal("expected a rank-1 winner in settled round 1")
	}

	// Verify reward conservation including all voters who voted for the rank-1 entry.
	winnerVotes, err := contestRepo.ListVotesByEntryID(ctx, winnerEntryID)
	if err != nil {
		t.Fatal(err)
	}
	allChars := make([]corecharacter.Character, 0, len(chars1)+len(chars2)+len(voters)+len(freshChars))
	allChars = append(allChars, chars1...)
	allChars = append(allChars, chars2...)
	allChars = append(allChars, voters...)
	allChars = append(allChars, freshChars...)
	var totalGoldDelta, totalMedals int64
	for _, c := range allChars {
		got, err := charRepo.FindByID(ctx, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		totalGoldDelta += int64(got.Money - 1000)
		totalMedals += int64(got.Deposit)
	}
	wantGold := int64(contest.PrizeFirst.Gold + contest.PrizeSecond.Gold + contest.PrizeThird.Gold)
	wantMedals := int64(contest.PrizeFirst.Medals + contest.PrizeSecond.Medals + contest.PrizeThird.Medals + len(winnerVotes))
	if totalGoldDelta != wantGold {
		t.Fatalf("gold delta = %d, want %d", totalGoldDelta, wantGold)
	}
	if totalMedals != wantMedals {
		t.Fatalf("medal total = %d, want %d (winnerVotes=%d)", totalMedals, wantMedals, len(winnerVotes))
	}

	// Verify no Round 2 (now active) entrant also entered Round 3 (now preparing).
	r3Entries, err := contestRepo.ListEntriesByRound(ctx, 3)
	if err != nil {
		t.Fatal(err)
	}
	r2CharSet := make(map[string]bool, len(chars2))
	for _, c := range chars2 {
		r2CharSet[c.ID] = true
	}
	for _, e := range r3Entries {
		if r2CharSet[e.CharacterID] {
			t.Fatalf("consecutive entry violation: character %s is in both active round 2 and preparing round 3", e.CharacterID)
		}
	}
}

// A server killed mid-settlement leaves its action Processing, which no worker runs again.
func TestContestSettlementResumesAfterKill(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name               string
		winners, committed bool
	}{
		{name: "postponed without entries"},
		{name: "winners, killed before commit", winners: true},
		{name: "winners, killed after commit", winners: true, committed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			db, contestRepo, charRepo, txProvider := contestIntegrationDB(t)
			queue := scheduling.NewValkeyRepository(testutil.OpenIsolatedValkey(t, "party2:test:contest:"))
			now := time.Now().UTC().Truncate(time.Second)
			next := now.Add(contest.ContestCycleDays * 24 * time.Hour)
			ended := contest.ContestRound{Round: 1, Status: contest.StatusPreparing, StartTime: now.Add(-48 * time.Hour), EndTime: now.Add(-time.Hour), CreatedAt: now, UpdatedAt: now}
			current := ended.Round // the round whose settlement comes next
			var wantGold []string
			if tc.winners {
				ended.Status = contest.StatusActive
				current = 2
				if err := contestRepo.SaveRound(ctx, contest.ContestRound{Round: 2, Status: contest.StatusPreparing, StartTime: ended.EndTime, EndTime: next.Add(-time.Hour), CreatedAt: now, UpdatedAt: now}); err != nil {
					t.Fatal(err)
				}
			}
			if err := contestRepo.SaveRound(ctx, ended); err != nil {
				t.Fatal(err)
			}
			if tc.winners {
				gold := []int{contest.PrizeFirst.Gold, contest.PrizeSecond.Gold, contest.PrizeThird.Gold}
				for i := range contest.MinEntriesForContest {
					c, err := database.CreateTestCharacter(ctx, db, fmt.Sprintf("Kill%d_%s", i, id.New()[:6]))
					if err != nil {
						t.Fatal(err)
					}
					if err := contestRepo.SaveEntry(ctx, contest.ContestEntry{ID: id.New(), Round: 1, CharacterID: c.ID, CharacterName: c.Name, Title: fmt.Sprintf("Entry %d", i), Votes: 10 - i, CreatedAt: now, UpdatedAt: now}); err != nil {
						t.Fatal(err)
					}
					if i < len(gold) {
						wantGold = append(wantGold, fmt.Sprintf("gold|%s|%d|1|%d", c.ID, gold[i], i+1))
					}
				}
				slices.Sort(wantGold)
			}
			killed := core_scheduling.ScheduledAction{ID: contest.SettlementActionID(1, ended.EndTime) + ":killed", ActorID: contest.ContestSettlementActorID, ActionType: contest.ActionTypeContestSettlement, ExecuteAt: ended.EndTime, State: core_scheduling.StatePending}
			if err := queue.Schedule(ctx, killed); err != nil {
				t.Fatal(err)
			}
			killed.State = core_scheduling.StateProcessing
			if err := queue.Save(ctx, killed); err != nil {
				t.Fatal(err)
			}
			prizes := &mockPrizes{}
			newService := func(opts ...contest.Option) *contest.Service {
				t.Helper()
				svc, err := contest.NewService(charRepo, contestRepo, append([]contest.Option{contesttest.WithStubs(), contest.WithTransactionProvider(txProvider), contest.WithPrizeDelivery(prizes), contest.WithNowFunc(func() time.Time { return now })}, opts...)...)
				if err != nil {
					t.Fatal(err)
				}
				return svc
			}
			if tc.committed { // without a scheduler: killed before it reserved the next settlement
				if _, err := newService().SettleContest(ctx, false); err != nil {
					t.Fatal(err)
				}
			}

			svc := newService(contest.WithServiceScheduler(scheduling.NewService(queue)))
			// Startup reserves only, so it must not fail or settle.
			if err := svc.ReconcileSettlementSchedule(ctx); err != nil {
				t.Fatal(err)
			}
			if round, err := contestRepo.GetRoundByNumber(ctx, 1); err != nil || !tc.committed && round.Status != ended.Status {
				t.Fatalf("startup settled the round: %+v, %v", round, err)
			}
			handler := testutil.Must(contest.NewContestSettlementHandler(svc))
			for range 3 { // later ticks change nothing more
				if err := handler.Reconcile(ctx); err != nil {
					t.Fatal(err)
				}
				round, err := contestRepo.GetRoundByNumber(ctx, current)
				if err != nil || !round.EndTime.Equal(next) {
					t.Fatalf("round %d ends %v, %v; want %v", current, round.EndTime, err, next)
				}
				var gold []string
				for _, call := range prizes.snapshot() {
					if strings.HasPrefix(call, "gold|") {
						gold = append(gold, call)
					}
				}
				slices.Sort(gold)
				if !slices.Equal(gold, wantGold) {
					t.Fatalf("prizes = %q, want each once: %q", gold, wantGold)
				}
				actions, err := queue.FindPendingByActorID(ctx, contest.ContestSettlementActorID)
				if err != nil {
					t.Fatal(err)
				}
				var reserved int
				for _, a := range actions {
					if a.State == core_scheduling.StatePending && a.ExecuteAt.Equal(next) {
						reserved++
					}
				}
				if reserved != 1 {
					t.Fatalf("want one reservation of the next settlement, got %+v", actions)
				}
			}
			if tc.winners {
				if round, err := contestRepo.GetRoundByNumber(ctx, 1); err != nil || round.Status != contest.StatusSettled {
					t.Fatalf("ended round = %+v, %v; want settled", round, err)
				}
				if _, total, err := contestRepo.ListLegends(ctx, 10, 0); err != nil || total != 1 {
					t.Fatalf("hall of fame holds %d winners, %v; want 1", total, err)
				}
			}
		})
	}
}
