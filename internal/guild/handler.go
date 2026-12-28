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
)

// DailyInactivityCheckActionID returns the deterministic scheduled action ID for a given JST date.
func DailyInactivityCheckActionID(targetTime time.Time) string {
	return "guild_inactivity_check:" + targetTime.In(timer.JST).Format("2006-01-02")
}

// InactivityCheckHandler implements scheduling.ActionHandler to disband inactive guilds.
type InactivityCheckHandler struct {
	mu        sync.Mutex
	service   *Service
	scheduler core_scheduling.Scheduler
}

// NewInactivityCheckHandler creates the handler; scheduler holds its next daily check.
func NewInactivityCheckHandler(service *Service, scheduler core_scheduling.Scheduler) (*InactivityCheckHandler, error) {
	if service == nil || scheduler == nil {
		return nil, ErrMissingDependency
	}
	return &InactivityCheckHandler{service: service, scheduler: scheduler}, nil
}

// Reconcile ensures the next daily inactivity check reservation exists without running SQL disbandment.
func (h *InactivityCheckHandler) Reconcile(ctx context.Context) error {
	return h.reserveNext(ctx, h.service.nowFunc())
}

// Handle executes the scheduled inactivity check and re-schedules the next daily check.
func (h *InactivityCheckHandler) Handle(ctx context.Context, action core_scheduling.ScheduledAction) error {
	now := h.service.nowFunc()
	_, _, err := h.service.DisbandInactiveGuilds(ctx, now, 100)
	if err != nil {
		return err
	}
	return h.reserveNext(ctx, now)
}

func (h *InactivityCheckHandler) reserveNext(ctx context.Context, now time.Time) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	next := timer.NextMidnightJST(now)
	return core_scheduling.Reserve(ctx, h.scheduler, now, core_scheduling.Reservation{
		ActionType: ActionTypeGuildInactivityCheck,
		ActorID:    InactivityCheckActorID,
		IDPrefix:   DailyInactivityCheckActionID(next),
		ExecuteAt:  next,
	})
}
