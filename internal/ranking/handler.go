package ranking

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	core_scheduling "github.com/witchcraze/party2re/internal/core/scheduling"
	"github.com/witchcraze/party2re/internal/core/timer"
)

const (
	// RankingActionTypeRefresh is the scheduled action type for refreshing ranking snapshots.
	RankingActionTypeRefresh = "party2:ranking:refresh"
	// RankingActionTypeRotateWeekly is the scheduled action type for rotating weekly job change rankings.
	RankingActionTypeRotateWeekly = "party2:ranking:rotate_weekly"

	dailyRefreshActorID = "ranking:daily"
	weeklyRotateActorID = "ranking:weekly"
)

// DailyRefreshActionID generates the deterministic JST date prefix for daily refresh wake-up IDs.
func DailyRefreshActionID(t time.Time) string {
	return fmt.Sprintf("ranking:daily_refresh:%s", t.In(timer.JST).Format("2006-01-02"))
}

// WeeklyRotateActionID generates the deterministic JST date prefix for weekly wake-up IDs.
func WeeklyRotateActionID(t time.Time) string {
	return fmt.Sprintf("ranking:weekly_rotate:%s", t.In(timer.JST).Format("2006-01-02"))
}

// RefreshOption configures optional dependencies for RefreshHandler.
type RefreshOption func(*RefreshHandler)

// WithRefreshScheduler configures the scheduler used to maintain recurring daily publication.
func WithRefreshScheduler(scheduler core_scheduling.Scheduler) RefreshOption {
	return func(h *RefreshHandler) {
		h.scheduler = scheduler
	}
}

// RefreshHandler implements scheduling.ActionHandler to execute periodic ranking refreshes.
type RefreshHandler struct {
	reconcileMu      sync.Mutex
	service          *Service
	scheduler        core_scheduling.Scheduler
	verifiedBoundary time.Time
}

// NewRefreshHandler creates a new RefreshHandler.
func NewRefreshHandler(service *Service, opts ...RefreshOption) *RefreshHandler {
	h := &RefreshHandler{
		service: service,
	}
	for _, opt := range opts {
		opt(h)
	}
	return h
}

// Handle processes the ranking refresh scheduled action.
func (h *RefreshHandler) Handle(ctx context.Context, action core_scheduling.ScheduledAction) error {
	rankingTypeStr := strings.TrimSpace(action.Params["ranking_type"])
	if rankingTypeStr == "" || strings.EqualFold(rankingTypeStr, "all") {
		if action.ActorID == dailyRefreshActorID {
			// A scheduled daily wake-up defers to durable snapshot timestamps so
			// worker/startup reconciliation and due delivery never refresh twice.
			return h.Reconcile(ctx)
		}
		return h.service.RefreshAllSnapshots(ctx)
	}
	t := RankingType(strings.ToLower(rankingTypeStr))
	if !IsValidRankingType(t) {
		return fmt.Errorf("invalid ranking type %q: %w", rankingTypeStr, ErrInvalidRankingType)
	}
	return h.service.RefreshSnapshot(ctx, t)
}

// Reconcile publishes missing or stale daily boards on startup/recovery and restores the next JST midnight wake-up.
func (h *RefreshHandler) Reconcile(ctx context.Context) error {
	h.reconcileMu.Lock()
	defer h.reconcileMu.Unlock()

	now := h.service.nowFunc().UTC()
	boundary := currentDailyBoundaryJST(now)
	next := timer.NextMidnightJST(now).UTC()

	if h.verifiedBoundary.Before(boundary) {
		snapshots, err := h.service.GetAllSnapshots(ctx)
		if err != nil {
			return fmt.Errorf("read ranking snapshots for daily reconciliation: %w", err)
		}
		if dailySnapshotsNeedRefresh(snapshots, boundary) {
			if err := h.service.RefreshAllSnapshots(ctx); err != nil {
				return err
			}
		}
		h.verifiedBoundary = boundary
	}

	if h.scheduler == nil {
		return nil
	}
	return core_scheduling.Reserve(ctx, h.scheduler, now, core_scheduling.Reservation{
		ActionType: RankingActionTypeRefresh,
		ActorID:    dailyRefreshActorID,
		IDPrefix:   DailyRefreshActionID(next),
		Params:     map[string]string{"ranking_type": "all"},
		ExecuteAt:  next,
	})
}

func dailySnapshotsNeedRefresh(snapshots map[RankingType]RankingSnapshot, boundary time.Time) bool {
	for _, rt := range dailyRefreshTypes {
		snap, ok := snapshots[rt]
		if !ok || snap.SnapshotData == "" || snap.CalculatedAt.Before(boundary) {
			return true
		}
	}
	return false
}

// RotateWeeklyHandler implements scheduling.ActionHandler to execute weekly job change ranking rotation.
type RotateWeeklyHandler struct {
	reconcileMu sync.Mutex
	service     *Service
	scheduler   core_scheduling.Scheduler
	verifiedDue time.Time
}

// NewRotateWeeklyHandler creates a new RotateWeeklyHandler.
func NewRotateWeeklyHandler(service *Service, scheduler core_scheduling.Scheduler) *RotateWeeklyHandler {
	return &RotateWeeklyHandler{
		service:   service,
		scheduler: scheduler,
	}
}

// Handle processes the weekly job change ranking rotation action.
func (h *RotateWeeklyHandler) Handle(ctx context.Context, action core_scheduling.ScheduledAction) error {
	// An action is only a wake-up: stale or uncertain deliveries defer to durable SQL progress.
	return h.Reconcile(ctx)
}

// Reconcile settles overdue counters once, then restores the next reservation, also on startup and worker ticks.
// Enqueue errors occur after SQL commit; retrying reconciliation never repeats that settlement or hits SQL on healthy ticks.
func (h *RotateWeeklyHandler) Reconcile(ctx context.Context) error {
	h.reconcileMu.Lock()
	defer h.reconcileMu.Unlock()

	now := h.service.nowFunc().UTC()
	next := h.verifiedDue
	if !next.After(now) {
		var err error
		next, err = h.service.RotateWeeklyJobChangeRanking(ctx)
		if err != nil {
			return err
		}
		h.verifiedDue = next
	}
	if h.scheduler == nil {
		return nil
	}
	return core_scheduling.Reserve(ctx, h.scheduler, now, core_scheduling.Reservation{
		ActionType: RankingActionTypeRotateWeekly,
		ActorID:    weeklyRotateActorID,
		IDPrefix:   WeeklyRotateActionID(next),
		ExecuteAt:  next,
	})
}
