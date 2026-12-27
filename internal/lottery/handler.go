package lottery

import (
	"context"
	"fmt"
	"sync"
	"time"

	core_scheduling "github.com/witchcraze/party2re/internal/core/scheduling"
	"github.com/witchcraze/party2re/internal/core/timer"
)

const (
	// ActionTypeTakarakujiDraw is the scheduled action type for executing recurring takarakuji drawings.
	ActionTypeTakarakujiDraw = "takarakuji_draw"
)

// DrawActionID returns the date prefix shared by reservations for a JST draw time.
func DrawActionID(targetTime time.Time) string {
	return "takarakuji_draw:" + targetTime.In(timer.JST).Format("2006-01-02")
}

// DrawOption configures a DrawHandler.
type DrawOption func(*DrawHandler)

// WithScheduler configures the scheduler used to re-enqueue recurring takarakuji drawings.
func WithScheduler(scheduler core_scheduling.Scheduler) DrawOption {
	return func(h *DrawHandler) {
		h.scheduler = scheduler
	}
}

// DrawHandler implements scheduling.ActionHandler to execute periodic takarakuji drawings.
type DrawHandler struct {
	reconcileMu sync.Mutex
	service     *Service
	scheduler   core_scheduling.Scheduler
}

// NewDrawHandler creates a new DrawHandler.
func NewDrawHandler(service *Service, opts ...DrawOption) *DrawHandler {
	h := &DrawHandler{
		service: service,
	}
	for _, opt := range opts {
		opt(h)
	}
	return h
}

// Handle treats the action only as a wake-up: the round in SQL decides whether a draw is due.
func (h *DrawHandler) Handle(ctx context.Context, action core_scheduling.ScheduledAction) error {
	now := h.service.now()
	if action.ExecuteAt.After(now) {
		now = action.ExecuteAt
	}
	return h.reconcile(ctx, now)
}

// Reconcile draws an overdue round and restores the current one's reservation on every worker tick,
// so a reservation that a killed server left Processing cannot stop the draws.
func (h *DrawHandler) Reconcile(ctx context.Context) error {
	return h.reconcile(ctx, h.service.now())
}

// Reserve only restores the current round's reservation, so startup never depends on a draw.
func (h *DrawHandler) Reserve(ctx context.Context) error {
	h.reconcileMu.Lock()
	defer h.reconcileMu.Unlock()
	round, err := h.service.getOrCreateActiveRound(ctx, h.service.now())
	if err != nil {
		return err
	}
	return h.scheduleRound(ctx, round)
}

func (h *DrawHandler) reconcile(ctx context.Context, now time.Time) error {
	h.reconcileMu.Lock()
	defer h.reconcileMu.Unlock()
	round, err := h.service.getOrCreateActiveRound(ctx, now)
	if err != nil {
		return err
	}
	if !now.Before(round.DrawDate) {
		result, err := h.service.DrawTakarakuji(ctx, now)
		if err != nil {
			return err
		}
		round = result.NextRound
	}
	return h.scheduleRound(ctx, round)
}

func (h *DrawHandler) scheduleRound(ctx context.Context, round TakarakujiRound) error {
	if h.scheduler == nil {
		return nil
	}
	return core_scheduling.Reserve(ctx, h.scheduler, h.service.now(), core_scheduling.Reservation{
		ActionType: ActionTypeTakarakujiDraw,
		ActorID:    "system",
		IDPrefix:   fmt.Sprintf("%s:round-%d", DrawActionID(round.DrawDate), round.RoundID),
		ExecuteAt:  round.DrawDate,
	})
}
