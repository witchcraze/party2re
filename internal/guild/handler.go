package guild

import (
	"context"
	"fmt"
	"sync"
	"time"

	core_scheduling "github.com/witchcraze/party2re/internal/core/scheduling"
	"github.com/witchcraze/party2re/internal/id"
)

const (
	// ActionTypeGuildInactivityCheck is the scheduled action type for purging inactive guilds (join_guild.cgi:check_dead_guild).
	ActionTypeGuildInactivityCheck = "guild_inactivity_check"
	// InactivityCheckActorID is the scheduling actor index key for daily guild inactivity checks.
	InactivityCheckActorID = "guild:inactivity_check"
	// ActionTypeGuildPointDecay is the scheduled action type for daily 20% guild point decay (login.cgi:448).
	ActionTypeGuildPointDecay = "guild_point_decay"
	// PointDecayActorID is the scheduling actor index key for daily guild point decay.
	PointDecayActorID = "guild:point_decay"
)

// Scheduler defines the scheduling capability needed for recurring actions.
type Scheduler interface {
	ScheduleWithID(ctx context.Context, id, actionType, actorID string, params map[string]string, executeAt time.Time) error
	FindPendingByActorID(ctx context.Context, actorID string) ([]core_scheduling.ScheduledAction, error)
	RequeuePending(ctx context.Context, action core_scheduling.ScheduledAction) error
}

// NextMidnightJST returns the next 00:00:00 in Japan Standard Time (UTC+9) after t.
func NextMidnightJST(t time.Time) time.Time {
	jst := time.FixedZone("JST", 9*60*60)
	tJST := t.In(jst)
	return time.Date(tJST.Year(), tJST.Month(), tJST.Day()+1, 0, 0, 0, 0, jst)
}

// DailyInactivityCheckActionID returns the deterministic scheduled action ID for a given JST date.
func DailyInactivityCheckActionID(targetTime time.Time) string {
	jst := time.FixedZone("JST", 9*60*60)
	return "guild_inactivity_check:" + targetTime.In(jst).Format("2006-01-02")
}

// DailyPointDecayActionID returns the deterministic scheduled action ID for a given JST date.
func DailyPointDecayActionID(targetTime time.Time) string {
	jst := time.FixedZone("JST", 9*60*60)
	return "guild_point_decay:" + targetTime.In(jst).Format("2006-01-02")
}

type dailySchedule struct {
	mu         sync.Mutex
	scheduler  Scheduler
	actorID    string
	actionType string
	actionID   func(time.Time) string
	nowFunc    func() time.Time
}

func newDailySchedule(service *Service, actorID, actionType string, actionID func(time.Time) string) dailySchedule {
	nowFunc := func() time.Time { return time.Now().UTC() }
	if service != nil && service.nowFunc != nil {
		nowFunc = service.nowFunc
	}
	return dailySchedule{
		actorID:    actorID,
		actionType: actionType,
		actionID:   actionID,
		nowFunc:    nowFunc,
	}
}

func (d *dailySchedule) Reconcile(ctx context.Context) error {
	if d.scheduler == nil {
		return nil
	}
	now := d.nowFunc()
	return d.ensure(ctx, now, NextMidnightJST(now))
}

func (d *dailySchedule) ensure(ctx context.Context, now, next time.Time) error {
	if d.scheduler == nil {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()

	reserved, err := d.hasReservation(ctx, now, next)
	if err != nil {
		return err
	}
	if reserved {
		return nil
	}
	// Discovery and enqueue are not atomic: a fresh nonce prevents overwriting a concurrent Processing payload.
	actionID := d.actionID(next) + ":" + id.New()
	if err := d.scheduler.ScheduleWithID(ctx, actionID, d.actionType, d.actorID, nil, next); err != nil {
		return fmt.Errorf("enqueue %s: %w", d.actionType, err)
	}
	return nil
}

func (d *dailySchedule) hasReservation(ctx context.Context, now, next time.Time) (bool, error) {
	var nextPending core_scheduling.ScheduledAction
	var hasNextPending bool
	var nextProcessing bool

	for _, actorID := range []string{d.actorID, "system"} {
		actions, err := d.scheduler.FindPendingByActorID(ctx, actorID)
		if err != nil {
			return false, fmt.Errorf("discover %s reservation: %w", d.actionType, err)
		}
		for _, action := range actions {
			if action.ActionType != d.actionType {
				continue
			}
			if action.ExecuteAt.Equal(next) {
				if action.State == core_scheduling.StateProcessing {
					nextProcessing = true
				} else if action.State == core_scheduling.StatePending && !hasNextPending {
					nextPending = action
					hasNextPending = true
				}
				continue
			}
			if action.State == core_scheduling.StatePending && !action.ExecuteAt.After(now) {
				if err := d.scheduler.RequeuePending(ctx, action); err != nil {
					return false, fmt.Errorf("requeue %s reservation: %w", d.actionType, err)
				}
			}
		}
	}

	if nextProcessing {
		return true, nil
	}
	if hasNextPending {
		if err := d.scheduler.RequeuePending(ctx, nextPending); err != nil {
			return false, fmt.Errorf("requeue %s reservation: %w", d.actionType, err)
		}
		return true, nil
	}
	return false, nil
}

// InactivityCheckOption configures an InactivityCheckHandler.
type InactivityCheckOption func(*InactivityCheckHandler)

// WithScheduler configures the scheduler used to re-enqueue daily recurring inactivity checks.
func WithScheduler(scheduler Scheduler) InactivityCheckOption {
	return func(h *InactivityCheckHandler) {
		h.schedule.scheduler = scheduler
	}
}

// InactivityCheckHandler implements scheduling.ActionHandler to disband inactive guilds.
type InactivityCheckHandler struct {
	service  *Service
	schedule dailySchedule
}

// NewInactivityCheckHandler creates a new InactivityCheckHandler.
func NewInactivityCheckHandler(service *Service, opts ...InactivityCheckOption) *InactivityCheckHandler {
	h := &InactivityCheckHandler{
		service:  service,
		schedule: newDailySchedule(service, InactivityCheckActorID, ActionTypeGuildInactivityCheck, DailyInactivityCheckActionID),
	}
	for _, opt := range opts {
		opt(h)
	}
	return h
}

// Reconcile ensures the next daily inactivity check reservation exists without running SQL disbandment.
func (h *InactivityCheckHandler) Reconcile(ctx context.Context) error {
	return h.schedule.Reconcile(ctx)
}

// Handle executes the scheduled inactivity check and re-schedules the next daily check.
func (h *InactivityCheckHandler) Handle(ctx context.Context, action core_scheduling.ScheduledAction) error {
	now := h.schedule.nowFunc()
	_, _, err := h.service.DisbandInactiveGuilds(ctx, now, 100)
	if err != nil {
		return err
	}
	return h.schedule.ensure(ctx, now, NextMidnightJST(now))
}

// PointDecayOption configures a PointDecayHandler.
type PointDecayOption func(*PointDecayHandler)

// WithPointDecayScheduler configures the scheduler used to re-enqueue daily recurring point decay.
func WithPointDecayScheduler(scheduler Scheduler) PointDecayOption {
	return func(h *PointDecayHandler) {
		h.schedule.scheduler = scheduler
	}
}

// PointDecayHandler implements scheduling.ActionHandler to decay guild points daily.
type PointDecayHandler struct {
	service  *Service
	schedule dailySchedule
}

// NewPointDecayHandler creates a new PointDecayHandler.
func NewPointDecayHandler(service *Service, opts ...PointDecayOption) *PointDecayHandler {
	h := &PointDecayHandler{
		service:  service,
		schedule: newDailySchedule(service, PointDecayActorID, ActionTypeGuildPointDecay, DailyPointDecayActionID),
	}
	for _, opt := range opts {
		opt(h)
	}
	return h
}

// Reconcile ensures the next daily point-decay reservation exists without reapplying SQL decay.
func (h *PointDecayHandler) Reconcile(ctx context.Context) error {
	return h.schedule.Reconcile(ctx)
}

// Handle executes the daily guild point decay and re-schedules the next daily action.
func (h *PointDecayHandler) Handle(ctx context.Context, action core_scheduling.ScheduledAction) error {
	now := h.schedule.nowFunc()
	if err := h.service.DecayGuildPoints(ctx, DefaultPointDecayFactor); err != nil {
		return err
	}
	return h.schedule.ensure(ctx, now, NextMidnightJST(now))
}
