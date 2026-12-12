package guild

import (
	"context"
	"sync"
	"time"

	core_scheduling "github.com/witchcraze/party2re/internal/core/scheduling"
	"github.com/witchcraze/party2re/internal/core/timer"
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

// DailyInactivityCheckActionID returns the deterministic scheduled action ID for a given JST date.
func DailyInactivityCheckActionID(targetTime time.Time) string {
	return "guild_inactivity_check:" + targetTime.In(timer.JST).Format("2006-01-02")
}

// DailyPointDecayActionID returns the deterministic scheduled action ID for a given JST date.
func DailyPointDecayActionID(targetTime time.Time) string {
	return "guild_point_decay:" + targetTime.In(timer.JST).Format("2006-01-02")
}

type dailySchedule struct {
	mu         sync.Mutex
	scheduler  core_scheduling.Scheduler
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
	return d.ensure(ctx, now, timer.NextMidnightJST(now))
}

func (d *dailySchedule) ensure(ctx context.Context, now, next time.Time) error {
	if d.scheduler == nil {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return core_scheduling.Reserve(ctx, d.scheduler, now, core_scheduling.Reservation{
		ActionType:    d.actionType,
		ActorID:       d.actorID,
		LegacyActorID: "system",
		IDPrefix:      d.actionID(next),
		ExecuteAt:     next,
	})
}

// InactivityCheckOption configures an InactivityCheckHandler.
type InactivityCheckOption func(*InactivityCheckHandler)

// WithScheduler configures the scheduler used to re-enqueue daily recurring inactivity checks.
func WithScheduler(scheduler core_scheduling.Scheduler) InactivityCheckOption {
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
	return h.schedule.ensure(ctx, now, timer.NextMidnightJST(now))
}

// PointDecayOption configures a PointDecayHandler.
type PointDecayOption func(*PointDecayHandler)

// WithPointDecayScheduler configures the scheduler used to re-enqueue daily recurring point decay.
func WithPointDecayScheduler(scheduler core_scheduling.Scheduler) PointDecayOption {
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
	if err := h.service.decayScheduledGuildPoints(ctx, action.ExecuteAt); err != nil {
		return err
	}
	return h.schedule.ensure(ctx, now, timer.NextMidnightJST(now))
}
