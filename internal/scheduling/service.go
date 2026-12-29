package scheduling

import (
	"context"
	"time"

	core_scheduling "github.com/witchcraze/party2re/internal/core/scheduling"
)

// Service provides methods to enqueue and manage scheduled actions.
type Service struct {
	repo core_scheduling.ScheduledActionRepository
}

func NewService(repo core_scheduling.ScheduledActionRepository) *Service {
	return &Service{
		repo: repo,
	}
}

// ScheduleWithID adds an action with an explicit ID to be executed at a specific time.
func (s *Service) ScheduleWithID(ctx context.Context, id, actionType, actorID string, params map[string]string, executeAt time.Time) error {
	action := core_scheduling.ScheduledAction{
		ID:          id,
		ActionType:  actionType,
		ActorID:     actorID,
		Params:      params,
		ScheduledAt: time.Now(),
		ExecuteAt:   executeAt,
		State:       core_scheduling.StatePending,
	}

	return s.repo.Schedule(ctx, action)
}

// FindPendingByActorID returns unfinished (Pending or Processing) work for an actor,
// delegating to the underlying scheduled action repository.
func (s *Service) FindPendingByActorID(ctx context.Context, actorID string) ([]core_scheduling.ScheduledAction, error) {
	return s.repo.FindPendingByActorID(ctx, actorID)
}

func (s *Service) RequeuePending(ctx context.Context, action core_scheduling.ScheduledAction) error {
	return s.repo.RequeuePending(ctx, action)
}
