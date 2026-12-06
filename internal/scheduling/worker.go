package scheduling

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	core_scheduling "github.com/witchcraze/party2re/internal/core/scheduling"
	"github.com/witchcraze/party2re/internal/logging"
)

type Worker struct {
	repo        core_scheduling.ScheduledActionRepository
	handlers    map[string]ActionHandler
	reconcilers map[string]func(context.Context) error
	interval    time.Duration
	logger      logging.Logger

	reconcileMu sync.Mutex
	inFlight    map[string]bool
	wg          sync.WaitGroup
}

func NewWorker(repo core_scheduling.ScheduledActionRepository, interval time.Duration, logger logging.Logger) *Worker {
	return &Worker{
		repo:        repo,
		handlers:    make(map[string]ActionHandler),
		reconcilers: make(map[string]func(context.Context) error),
		interval:    interval,
		logger:      logger,
		inFlight:    make(map[string]bool),
	}
}

func (w *Worker) RegisterHandler(actionType string, handler ActionHandler) {
	w.handlers[actionType] = handler
}

// RegisterReconciler opts a feature into running fn on every tick to repair or expire its own state.
func (w *Worker) RegisterReconciler(actionType string, reconcile func(context.Context) error) {
	if reconcile == nil {
		return
	}
	w.reconcilers[actionType] = reconcile
}

func (w *Worker) Run(ctx context.Context) {
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	defer w.wg.Wait()

	w.logger.Info(ctx, "Starting scheduled action worker", slog.String("interval", w.interval.String()))

	for {
		select {
		case <-ctx.Done():
			w.logger.Info(ctx, "Stopping scheduled action worker")
			return
		case <-ticker.C:
			w.processDueActions(ctx)
			if ctx.Err() == nil {
				w.launchReconcilers(ctx)
			}
		}
	}
}

const defaultFetchLimit = 50

// processActions runs one synchronous worker tick (due actions before reconcilers)
// and waits for launched reconcilers to finish. Run calls processDueActions and
// launchReconcilers without waiting so slow callbacks never delay later polls.
func (w *Worker) processActions(ctx context.Context) {
	w.processDueActions(ctx)
	if ctx.Err() == nil {
		w.launchReconcilers(ctx)
	}
	w.wg.Wait()
}

func (w *Worker) processDueActions(ctx context.Context) {
	actions, err := w.repo.FetchDue(ctx, time.Now(), defaultFetchLimit)
	if err != nil {
		w.logger.Error(ctx, "Failed to fetch due actions", err)
		return
	}
	for _, action := range actions {
		if ctx.Err() != nil {
			return
		}
		w.processAction(ctx, action)
	}
}

func (w *Worker) launchReconcilers(ctx context.Context) {
	for actionType, reconcile := range w.reconcilers {
		if ctx.Err() != nil {
			return
		}
		w.reconcileMu.Lock()
		if w.inFlight[actionType] {
			w.reconcileMu.Unlock()
			continue
		}
		w.inFlight[actionType] = true
		w.wg.Add(1)
		w.reconcileMu.Unlock()

		go w.runReconciler(ctx, actionType, reconcile)
	}
}

func (w *Worker) runReconciler(ctx context.Context, actionType string, reconcile func(context.Context) error) {
	reconcileCtx, cancel := context.WithTimeout(ctx, w.interval)
	defer func() {
		cancel()
		w.reconcileMu.Lock()
		delete(w.inFlight, actionType)
		w.reconcileMu.Unlock()
		w.wg.Done()
	}()

	if reconcileCtx.Err() != nil {
		return
	}
	if err := reconcile(reconcileCtx); err != nil {
		w.logger.Error(ctx, "Failed to reconcile scheduled actions", err, slog.String("type", actionType))
	}
}

func (w *Worker) isReconcilerInFlight(actionType string) bool {
	w.reconcileMu.Lock()
	defer w.reconcileMu.Unlock()
	return w.inFlight[actionType]
}

// ProcessAction executes the processing lifecycle for a single scheduled action.
func (w *Worker) ProcessAction(ctx context.Context, action core_scheduling.ScheduledAction) { //lint:ignore production-deadcode tracked in #3418
	w.processAction(ctx, action)
}

func (w *Worker) processAction(ctx context.Context, action core_scheduling.ScheduledAction) {
	// Defense-in-depth: validate before acquiring any lock or dispatching.
	// FetchDue already validates, but actions may arrive from other paths.
	if err := action.Validate(); err != nil {
		w.logger.Warn(ctx, "Skipping invalid scheduled action", slog.String("action_id", action.ID), slog.String("error_type", "validation"))
		return
	}

	// Terminal records left in the queue need metadata cleanup only. Their handler
	// has already run; a surviving lock must not prevent finalization.
	if action.State == core_scheduling.StateCompleted || action.State == core_scheduling.StateFailed {
		if err := w.repo.Save(ctx, action); err != nil {
			w.logger.Error(ctx, "Failed to finalize terminal action metadata", err, slog.String("action_id", action.ID))
		}
		return
	}
	// Processing may have applied feature effects even if final persistence failed.
	// Lock expiry is not permission to replay an uncertain outcome.
	// FetchDue excludes Processing from candidate batches; defense-in-depth ensures
	// direct dispatches never re-execute them.
	if action.State == core_scheduling.StateProcessing {
		return
	}
	// Defer pending dispatch while the same feature's reconciler is running so
	// handlers and reconcilers sharing a feature mutex never stall the poll loop.
	if w.isReconcilerInFlight(action.ActionType) {
		return
	}

	// Attempt to acquire lock to prevent duplicate processing
	acquired, err := w.repo.AcquireLock(ctx, action.ID, 5*time.Minute)
	if err != nil {
		w.logger.Error(ctx, "Failed to acquire lock for action", err, slog.String("action_id", action.ID))
		return
	}

	if !acquired {
		return // Someone else is processing this or it's already processed
	}

	// Lock acquired, mark as processing
	if err := action.MarkProcessing(); err != nil {
		w.logger.Error(ctx, "Failed to mark action as processing", err, slog.String("action_id", action.ID))
		return
	}

	if err := w.repo.Save(ctx, action); err != nil {
		w.logger.Error(ctx, "Failed to save action state as processing", err, slog.String("action_id", action.ID))
		return
	}

	// Dispatch to handler
	handler, exists := w.handlers[action.ActionType]
	var handleErr error
	if !exists {
		handleErr = fmt.Errorf("no handler registered for action type: %s", action.ActionType)
	} else {
		handleErr = handler.Handle(ctx, action)
	}

	// Mark outcome
	if handleErr != nil {
		w.logger.Error(ctx, "Failed to process action", handleErr, slog.String("action_id", action.ID), slog.String("type", action.ActionType))
		if err := action.MarkFailed(24 * time.Hour); err != nil {
			w.logger.Error(ctx, "Failed to mark action as failed", err, slog.String("action_id", action.ID))
		}
	} else {
		if err := action.MarkCompleted(24 * time.Hour); err != nil {
			w.logger.Error(ctx, "Failed to mark action as completed", err, slog.String("action_id", action.ID))
		}
	}

	if err := w.repo.Save(ctx, action); err != nil {
		w.logger.Error(ctx, "Failed to save action final state", err, slog.String("action_id", action.ID))
	}
}
