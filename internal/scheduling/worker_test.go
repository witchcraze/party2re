package scheduling

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	core_scheduling "github.com/witchcraze/party2re/internal/core/scheduling"
)

type mockRepository struct {
	mu             sync.Mutex
	actions        []core_scheduling.ScheduledAction
	locked         map[string]bool
	saved          map[string]core_scheduling.ScheduledAction
	fetchDueErr    error
	acquireLockErr error
	saveErr        error
}

func newMockRepository() *mockRepository {
	return &mockRepository{
		locked: make(map[string]bool),
		saved:  make(map[string]core_scheduling.ScheduledAction),
	}
}

func (m *mockRepository) Schedule(ctx context.Context, action core_scheduling.ScheduledAction) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.actions = append(m.actions, action)
	return nil
}

func (m *mockRepository) FetchDue(ctx context.Context, upTo time.Time, limit int) ([]core_scheduling.ScheduledAction, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fetchDueErr != nil {
		return nil, m.fetchDueErr
	}
	actions := make([]core_scheduling.ScheduledAction, len(m.actions))
	copy(actions, m.actions)
	return actions, nil
}

func (m *mockRepository) FindPendingByActorID(_ context.Context, actorID string) ([]core_scheduling.ScheduledAction, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var actions []core_scheduling.ScheduledAction
	for _, action := range m.actions {
		if action.ActorID == actorID && (action.State == core_scheduling.StatePending || action.State == core_scheduling.StateProcessing) {
			actions = append(actions, action)
		}
	}
	return actions, nil
}

func (m *mockRepository) RequeuePending(context.Context, core_scheduling.ScheduledAction) error {
	return nil
}

func (m *mockRepository) AcquireLock(ctx context.Context, actionID string, lockTTL time.Duration) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.acquireLockErr != nil {
		return false, m.acquireLockErr
	}
	if m.locked[actionID] {
		return false, nil
	}
	m.locked[actionID] = true
	return true, nil
}

func (m *mockRepository) Save(ctx context.Context, action core_scheduling.ScheduledAction) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.saveErr != nil {
		return m.saveErr
	}
	m.saved[action.ID] = action
	return nil
}

type mockHandler struct {
	handled bool
	err     error
	// called, when non-nil, receives a signal after each handled action so tests
	// running the worker in a goroutine can wait without racing on handled.
	called chan struct{}
}

func (h *mockHandler) Handle(ctx context.Context, action core_scheduling.ScheduledAction) error {
	h.handled = true
	if h.called != nil {
		select {
		case h.called <- struct{}{}:
		default:
		}
	}
	return h.err
}

type mockLogger struct{}

// processActions runs one synchronous worker tick (due actions before reconcilers)
// and waits for launched reconcilers to finish.
func (w *Worker) processActions(ctx context.Context) {
	w.processDueActions(ctx)
	if ctx.Err() == nil {
		w.launchReconcilers(ctx)
	}
	w.wg.Wait()
}

func (m *mockLogger) Info(ctx context.Context, msg string, attrs ...slog.Attr)             {}
func (m *mockLogger) Warn(ctx context.Context, msg string, attrs ...slog.Attr)             {}
func (m *mockLogger) Error(ctx context.Context, msg string, err error, attrs ...slog.Attr) {}

func TestWorker_ReconcilesWithEmptyOrUnavailableQueue(t *testing.T) {
	repo := newMockRepository()
	worker := NewWorker(repo, time.Second, &mockLogger{})
	calls := 0
	worker.RegisterReconciler("lottery", func(ctx context.Context) error {
		calls++
		return errors.New("temporary registration failure")
	})
	handler := &mockHandler{}
	worker.RegisterHandler("test_action", handler)
	repo.actions = []core_scheduling.ScheduledAction{{ID: "unrelated", ActionType: "test_action", ActorID: "actor", ExecuteAt: time.Now().Add(-time.Hour), State: core_scheduling.StatePending}}
	worker.processActions(context.Background())
	if !handler.handled {
		t.Fatal("reconciliation error blocked unrelated work")
	}
	repo.fetchDueErr = errors.New("queue unavailable")
	worker.processActions(context.Background())
	if calls != 2 {
		t.Fatalf("reconciliation calls = %d, want 2", calls)
	}
}

func TestWorker_BoundsSlowReconcilerAfterDueActions(t *testing.T) {
	repo := newMockRepository()
	worker := NewWorker(repo, 20*time.Millisecond, &mockLogger{})
	handler := &mockHandler{}
	worker.RegisterHandler("test_action", handler)
	repo.actions = []core_scheduling.ScheduledAction{{ID: "due", ActionType: "test_action", ActorID: "actor", ExecuteAt: time.Now().Add(-time.Minute), State: core_scheduling.StatePending}}
	var handledFirst bool
	worker.RegisterReconciler("slow", func(ctx context.Context) error {
		handledFirst = handler.handled
		<-ctx.Done() // blocks until the per-tick bound cancels it
		return ctx.Err()
	})
	done := make(chan struct{})
	go func() {
		worker.processActions(context.Background())
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("slow reconciler was not cancelled")
	}
	if !handledFirst {
		t.Fatal("due action waited behind the reconciler")
	}
}

func TestWorker(t *testing.T) {
	repo := newMockRepository()
	logger := &mockLogger{}
	worker := NewWorker(repo, 1*time.Millisecond, logger)

	handler := &mockHandler{}
	worker.RegisterHandler("test_action", handler)

	// Add a pending action (all required fields set so Validate passes)
	action := core_scheduling.ScheduledAction{
		ID:         "1",
		ActionType: "test_action",
		ActorID:    "char-1",
		State:      core_scheduling.StatePending,
		ExecuteAt:  time.Now().Add(-1 * time.Hour), // Past due
	}
	repo.actions = append(repo.actions, action)

	// Run processAction directly for testing
	worker.processAction(context.Background(), action)

	if !handler.handled {
		t.Error("expected handler to be called")
	}

	saved, ok := repo.saved["1"]
	if !ok {
		t.Fatal("expected action to be saved")
	}

	if saved.State != core_scheduling.StateCompleted {
		t.Errorf("expected state to be %s, got %s", core_scheduling.StateCompleted, saved.State)
	}
}

func TestWorker_AlreadyLocked(t *testing.T) {
	repo := newMockRepository()
	logger := &mockLogger{}
	worker := NewWorker(repo, 1*time.Millisecond, logger)

	handler := &mockHandler{}
	worker.RegisterHandler("test_action", handler)

	action := core_scheduling.ScheduledAction{
		ID:         "2",
		ActionType: "test_action",
		ActorID:    "char-1",
		State:      core_scheduling.StatePending,
		ExecuteAt:  time.Now(),
	}

	// Pre-lock
	repo.locked["2"] = true

	worker.processAction(context.Background(), action)

	if handler.handled {
		t.Error("expected handler NOT to be called when locked")
	}
}

// A record left in Processing by a killed server may have taken effect, so its handler never runs again.
func TestWorker_UncertainActionNotRepeated(t *testing.T) {
	handler := &mockHandler{}
	worker := NewWorker(newMockRepository(), time.Millisecond, &mockLogger{})
	worker.RegisterHandler("test_action", handler)

	worker.processAction(t.Context(), core_scheduling.ScheduledAction{
		ID: "1", ActionType: "test_action", ActorID: "system", State: core_scheduling.StateProcessing, ExecuteAt: time.Now(),
	})

	if handler.handled {
		t.Error("an action with an unknown outcome ran again")
	}
}

func TestWorker_InvalidActionRejected(t *testing.T) {
	repo := newMockRepository()
	logger := &mockLogger{}
	worker := NewWorker(repo, 1*time.Millisecond, logger)

	handler := &mockHandler{}
	worker.RegisterHandler("test_action", handler)

	// Action with empty ActionType fails Validate: should be skipped before lock/dispatch.
	action := core_scheduling.ScheduledAction{
		ID:         "bad-1",
		ActionType: "", // invalid: empty
		ActorID:    "char-1",
		State:      core_scheduling.StatePending,
		ExecuteAt:  time.Now(),
	}

	worker.processAction(context.Background(), action)

	if handler.handled {
		t.Error("expected handler NOT to be called for invalid action")
	}
	if repo.locked["bad-1"] {
		t.Error("expected lock NOT to be acquired for invalid action")
	}
}

func TestWorker_Run_ContextCancel(t *testing.T) {
	repo := newMockRepository()
	logger := &mockLogger{}
	worker := NewWorker(repo, 50*time.Millisecond, logger)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})

	go func() {
		worker.Run(ctx)
		close(done)
	}()

	cancel()

	select {
	case <-done:
		// Succeeded in stopping
	case <-time.After(500 * time.Millisecond):
		t.Fatal("worker.Run did not stop after context cancellation")
	}
}

func TestWorker_Run_TickerExecution(t *testing.T) {
	repo := newMockRepository()
	logger := &mockLogger{}
	worker := NewWorker(repo, 10*time.Millisecond, logger)

	handler := &mockHandler{called: make(chan struct{}, 1)}
	worker.RegisterHandler("tick_action", handler)

	action := core_scheduling.ScheduledAction{
		ID:         "tick-1",
		ActionType: "tick_action",
		ActorID:    "char-tick",
		State:      core_scheduling.StatePending,
		ExecuteAt:  time.Now().Add(-1 * time.Minute),
	}
	repo.actions = append(repo.actions, action)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan struct{})
	go func() {
		worker.Run(ctx)
		close(done)
	}()

	// Wait for ticker to trigger the handler (dead-man bound only).
	select {
	case <-handler.called:
	case <-time.After(5 * time.Second):
		t.Fatal("expected handler to be invoked by worker ticker")
	}

	// Stop the worker and wait for exit; the close(done) edge makes handled safe to read.
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("worker.Run did not stop after context cancellation")
	}

	if !handler.handled {
		t.Fatal("expected handler to be invoked by worker ticker")
	}
}

func TestWorker_processActions_FetchDueError(t *testing.T) {
	repo := newMockRepository()
	repo.fetchDueErr = errors.New("simulated fetch error")
	logger := &mockLogger{}
	worker := NewWorker(repo, time.Minute, logger)

	handler := &mockHandler{}
	worker.RegisterHandler("action", handler)

	// Should not panic, logs error and returns
	worker.processActions(context.Background())

	if handler.handled {
		t.Error("handler should not have been called when FetchDue fails")
	}
}

func TestWorker_processActions_RecoveryAfterTransientFetchError(t *testing.T) {
	repo := newMockRepository()
	repo.fetchDueErr = errors.New("transient network error")
	logger := &mockLogger{}
	worker := NewWorker(repo, time.Minute, logger)

	handler := &mockHandler{}
	worker.RegisterHandler("action", handler)

	action := core_scheduling.ScheduledAction{
		ID:         "recover-1",
		ActionType: "action",
		ActorID:    "char-1",
		State:      core_scheduling.StatePending,
		ExecuteAt:  time.Now().Add(-time.Minute),
	}
	repo.actions = []core_scheduling.ScheduledAction{action}

	// First attempt: FetchDue fails
	worker.processActions(context.Background())
	if handler.handled {
		t.Fatal("handler should not have been called during fetch error")
	}

	// Clear error to simulate recovery
	repo.fetchDueErr = nil

	// Second attempt: FetchDue succeeds
	worker.processActions(context.Background())
	if !handler.handled {
		t.Fatal("handler should have been called after transient error resolved")
	}
	if repo.saved["recover-1"].State != core_scheduling.StateCompleted {
		t.Errorf("expected completed state, got %s", repo.saved["recover-1"].State)
	}
}

func TestWorker_processAction_AcquireLockError(t *testing.T) {
	repo := newMockRepository()
	repo.acquireLockErr = errors.New("lock backend failure")
	logger := &mockLogger{}
	worker := NewWorker(repo, time.Minute, logger)

	handler := &mockHandler{}
	worker.RegisterHandler("action", handler)

	action := core_scheduling.ScheduledAction{
		ID:         "lock-err-1",
		ActionType: "action",
		ActorID:    "char-1",
		State:      core_scheduling.StatePending,
		ExecuteAt:  time.Now(),
	}

	worker.processAction(context.Background(), action)

	if handler.handled {
		t.Error("handler should not have been called when AcquireLock errors")
	}
}

func TestWorker_processAction_SaveProcessingError(t *testing.T) {
	repo := newMockRepository()
	repo.saveErr = errors.New("save backend failure")
	logger := &mockLogger{}
	worker := NewWorker(repo, time.Minute, logger)

	handler := &mockHandler{}
	worker.RegisterHandler("action", handler)

	action := core_scheduling.ScheduledAction{
		ID:         "save-err-1",
		ActionType: "action",
		ActorID:    "char-1",
		State:      core_scheduling.StatePending,
		ExecuteAt:  time.Now(),
	}

	worker.processAction(context.Background(), action)

	if handler.handled {
		t.Error("handler should not have been called when Save fails")
	}
}

func TestWorker_processAction_UnregisteredActionType(t *testing.T) {
	repo := newMockRepository()
	logger := &mockLogger{}
	worker := NewWorker(repo, time.Minute, logger)

	action := core_scheduling.ScheduledAction{
		ID:         "unreg-1",
		ActionType: "unknown_type",
		ActorID:    "char-1",
		State:      core_scheduling.StatePending,
		ExecuteAt:  time.Now(),
	}

	worker.processAction(context.Background(), action)

	saved, ok := repo.saved["unreg-1"]
	if !ok {
		t.Fatal("expected action to be saved")
	}
	if saved.State != core_scheduling.StateFailed {
		t.Errorf("expected state to be %s, got %s", core_scheduling.StateFailed, saved.State)
	}
}

func TestWorker_processAction_HandlerError(t *testing.T) {
	repo := newMockRepository()
	logger := &mockLogger{}
	worker := NewWorker(repo, time.Minute, logger)

	handler := &mockHandler{err: errors.New("execution failed")}
	worker.RegisterHandler("failing_action", handler)

	action := core_scheduling.ScheduledAction{
		ID:         "fail-1",
		ActionType: "failing_action",
		ActorID:    "char-1",
		State:      core_scheduling.StatePending,
		ExecuteAt:  time.Now(),
	}

	worker.processAction(context.Background(), action)

	if !handler.handled {
		t.Fatal("expected handler to be called")
	}

	saved, ok := repo.saved["fail-1"]
	if !ok {
		t.Fatal("expected action to be saved")
	}
	if saved.State != core_scheduling.StateFailed {
		t.Errorf("expected state to be %s, got %s", core_scheduling.StateFailed, saved.State)
	}
}

type recordingHandler struct {
	calledIDs   chan string
	initialID   string
	initialDone *atomic.Bool
	mu          sync.Mutex
	seen        []string
}

func (h *recordingHandler) Handle(_ context.Context, action core_scheduling.ScheduledAction) error {
	h.mu.Lock()
	h.seen = append(h.seen, action.ID)
	h.mu.Unlock()
	if h.initialDone != nil && action.ID == h.initialID {
		h.initialDone.Store(true)
	}
	if h.calledIDs != nil {
		h.calledIDs <- action.ID
	}
	return nil
}

func waitSignal(t *testing.T, ch <-chan struct{}, desc string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for %s", desc)
	}
}

func waitActionID(t *testing.T, ch <-chan string, want string) {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case got := <-ch:
			if got == want {
				return
			}
		case <-deadline:
			t.Fatalf("timed out waiting for handled action %q", want)
		}
	}
}

func TestWorker_Run_DueActionsAndHealthyReconcilerProgressDuringSlowReconcilers(t *testing.T) {
	repo := newMockRepository()
	past := time.Now().Add(-time.Minute)
	repo.actions = []core_scheduling.ScheduledAction{
		{ID: "initial-1", ActionType: "work", ActorID: "actor-1", State: core_scheduling.StatePending, ExecuteAt: past},
		{ID: "uncertain-1", ActionType: "work", ActorID: "actor-2", State: core_scheduling.StateProcessing, ExecuteAt: past},
	}

	var initialDone atomic.Bool
	handler := &recordingHandler{
		calledIDs:   make(chan string, 16),
		initialID:   "initial-1",
		initialDone: &initialDone,
	}
	worker := NewWorker(repo, 10*time.Millisecond, &mockLogger{})
	worker.RegisterHandler("work", handler)

	releaseSlow := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseSlow) }) }
	t.Cleanup(release)

	slow1Started := make(chan struct{})
	slow1Retried := make(chan struct{}, 1)
	var slow1Calls atomic.Int32
	var slow1SawInitial atomic.Bool
	worker.RegisterReconciler("slow-1", func(ctx context.Context) error {
		if slow1Calls.Add(1) == 1 {
			slow1SawInitial.Store(initialDone.Load())
			close(slow1Started)
			<-releaseSlow
			return nil
		}
		select {
		case slow1Retried <- struct{}{}:
		default:
		}
		return nil
	})

	slow2Started := make(chan struct{})
	slow2Retried := make(chan struct{}, 1)
	var slow2Calls atomic.Int32
	var slow2SawInitial atomic.Bool
	worker.RegisterReconciler("slow-2", func(ctx context.Context) error {
		if slow2Calls.Add(1) == 1 {
			slow2SawInitial.Store(initialDone.Load())
			close(slow2Started)
			<-releaseSlow
			return nil
		}
		select {
		case slow2Retried <- struct{}{}:
		default:
		}
		return nil
	})

	healthyTicks := make(chan struct{}, 32)
	var healthyCalls atomic.Int32
	var healthySawInitial atomic.Bool
	worker.RegisterReconciler("healthy", func(ctx context.Context) error {
		if healthyCalls.Add(1) == 1 {
			healthySawInitial.Store(initialDone.Load())
		}
		select {
		case healthyTicks <- struct{}{}:
		default:
		}
		return nil
	})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		worker.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		release()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	})

	waitActionID(t, handler.calledIDs, "initial-1")

	waitSignal(t, slow1Started, "slow-1 initial start")
	waitSignal(t, slow2Started, "slow-2 initial start")
	waitSignal(t, healthyTicks, "healthy initial tick")

	// Drain any buffered healthy ticks before enqueuing late due work so we
	// observe fresh healthy progress while both slow reconcilers remain blocked.
	for len(healthyTicks) > 0 {
		<-healthyTicks
	}

	if err := repo.Schedule(ctx, core_scheduling.ScheduledAction{
		ID:         "late-1",
		ActionType: "work",
		ActorID:    "actor-3",
		State:      core_scheduling.StatePending,
		ExecuteAt:  time.Now().Add(-time.Second),
	}); err != nil {
		t.Fatal(err)
	}

	waitActionID(t, handler.calledIDs, "late-1")
	waitSignal(t, healthyTicks, "healthy progress while slow reconcilers are blocked")

	release()
	waitSignal(t, slow1Retried, "slow-1 follow-up reconciliation")
	waitSignal(t, slow2Retried, "slow-2 follow-up reconciliation")

	cancel()
	waitSignal(t, done, "worker shutdown")

	if !slow1SawInitial.Load() || !slow2SawInitial.Load() || !healthySawInitial.Load() {
		t.Fatalf("expected initial due actions before first reconciler tick (slow1=%v slow2=%v healthy=%v)",
			slow1SawInitial.Load(), slow2SawInitial.Load(), healthySawInitial.Load())
	}

	handler.mu.Lock()
	defer handler.mu.Unlock()
	for _, id := range handler.seen {
		if id == "uncertain-1" {
			t.Fatal("reconciliation triggered unsafe replay of Processing action")
		}
	}
}

func TestWorker_Run_BlockedReconcilerCancelledRetriedAndNoOverlap(t *testing.T) {
	repo := newMockRepository()
	worker := NewWorker(repo, 15*time.Millisecond, &mockLogger{})

	var active atomic.Int32
	var overlapped atomic.Bool
	var calls atomic.Int32
	call1Started := make(chan struct{})
	call2Started := make(chan struct{}, 1)

	worker.RegisterReconciler("blocked", func(ctx context.Context) error {
		if active.Add(1) > 1 {
			overlapped.Store(true)
		}
		defer active.Add(-1)

		switch calls.Add(1) {
		case 1:
			close(call1Started)
			<-ctx.Done()
			return ctx.Err()
		case 2:
			select {
			case call2Started <- struct{}{}:
			default:
			}
			return nil
		default:
			return nil
		}
	})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		worker.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	})

	waitSignal(t, call1Started, "blocked reconciler first call")
	waitSignal(t, call2Started, "blocked reconciler retry after cancellation")

	cancel()
	waitSignal(t, done, "worker shutdown")

	if overlapped.Load() {
		t.Fatal("reconciler callbacks overlapped for the same feature")
	}
}

func TestWorker_Run_ShutdownCancelsAndJoinsReconcilers(t *testing.T) {
	repo := newMockRepository()
	worker := NewWorker(repo, 10*time.Millisecond, &mockLogger{})

	started := make(chan struct{})
	var cleanedUp atomic.Bool
	var once sync.Once
	worker.RegisterReconciler("cleanup", func(ctx context.Context) error {
		once.Do(func() { close(started) })
		<-ctx.Done()
		cleanedUp.Store(true)
		return ctx.Err()
	})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		worker.Run(ctx)
	}()

	waitSignal(t, started, "reconciler start")
	cancel()
	waitSignal(t, done, "worker shutdown")

	if !cleanedUp.Load() {
		t.Fatal("worker.Run returned before joining active reconciler")
	}
}

func TestWorker_Run_SkipsSameTypeDispatchWhileReconcilerInFlight(t *testing.T) {
	repo := newMockRepository()
	worker := NewWorker(repo, 10*time.Millisecond, &mockLogger{})

	var featureMu sync.Mutex
	reconcileStarted := make(chan struct{})
	releaseReconcile := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseReconcile) }) }
	t.Cleanup(release)

	var reconcileCalls atomic.Int32
	worker.RegisterReconciler("shared", func(ctx context.Context) error {
		featureMu.Lock()
		defer featureMu.Unlock()
		if reconcileCalls.Add(1) == 1 {
			close(reconcileStarted)
			<-releaseReconcile
		}
		return nil
	})

	sharedHandled := make(chan string, 1)
	worker.RegisterHandler("shared", handlerFunc(func(_ context.Context, a core_scheduling.ScheduledAction) error {
		featureMu.Lock()
		defer featureMu.Unlock()
		select {
		case sharedHandled <- a.ID:
		default:
		}
		return nil
	}))

	otherHandled := make(chan string, 1)
	worker.RegisterHandler("other", handlerFunc(func(_ context.Context, a core_scheduling.ScheduledAction) error {
		select {
		case otherHandled <- a.ID:
		default:
		}
		return nil
	}))

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		worker.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		release()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	})

	waitSignal(t, reconcileStarted, "shared reconciler acquiring feature mutex")

	past := time.Now().Add(-time.Second)
	for _, action := range []core_scheduling.ScheduledAction{
		{ID: "shared-due", ActionType: "shared", ActorID: "actor-1", State: core_scheduling.StatePending, ExecuteAt: past},
		{ID: "other-due", ActionType: "other", ActorID: "actor-2", State: core_scheduling.StatePending, ExecuteAt: past},
	} {
		if err := repo.Schedule(ctx, action); err != nil {
			t.Fatal(err)
		}
	}

	// "other-due" must complete even though "shared-due" precedes it and the
	// "shared" reconciler still holds featureMu.
	waitActionID(t, otherHandled, "other-due")

	release()
	waitActionID(t, sharedHandled, "shared-due")

	cancel()
	waitSignal(t, done, "worker shutdown")

	repo.mu.Lock()
	saved := repo.saved["shared-due"]
	repo.mu.Unlock()
	if saved.State != core_scheduling.StateCompleted {
		t.Fatalf("shared-due state = %s, want %s", saved.State, core_scheduling.StateCompleted)
	}
}

type handlerFunc func(context.Context, core_scheduling.ScheduledAction) error

func (f handlerFunc) Handle(ctx context.Context, a core_scheduling.ScheduledAction) error {
	return f(ctx, a)
}

type actionHandlerFunc func(context.Context) error

func (f actionHandlerFunc) Handle(ctx context.Context, _ core_scheduling.ScheduledAction) error {
	return f(ctx)
}

func TestWorker_Run_StopLetsStartedActionFinish(t *testing.T) {
	repo := newMockRepository()
	action := core_scheduling.ScheduledAction{ID: "started", ActionType: "draw", ActorID: "system", ExecuteAt: time.Now().Add(-time.Second), State: core_scheduling.StatePending}
	repo.actions = []core_scheduling.ScheduledAction{action}
	worker := NewWorker(repo, 10*time.Millisecond, &mockLogger{})
	started, release := make(chan struct{}), make(chan struct{})
	var handlerErr error
	worker.RegisterHandler("draw", actionHandlerFunc(func(ctx context.Context) error {
		close(started)
		<-release
		handlerErr = ctx.Err()
		return handlerErr
	}))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); worker.Run(ctx) }()

	waitSignal(t, started, "handler start")
	cancel()
	close(release)
	waitSignal(t, done, "worker shutdown")
	if handlerErr != nil {
		t.Fatalf("started action was cancelled: %v", handlerErr)
	}
	if got := repo.saved["started"].State; got != core_scheduling.StateCompleted {
		t.Fatalf("recorded state = %q, want completed", got)
	}
}
