package pvptest

import (
	"context"
	"sync"

	"github.com/witchcraze/party2re/internal/pvp"
)

// Recorder remembers each room's last committed transition, because the store
// deletes an ended room's record.
type Recorder struct {
	pvp.TransitionRepository
	mu   sync.Mutex
	last map[string]pvp.Transition
}

// NewRecorder records the transitions committed through repo.
func NewRecorder(repo pvp.TransitionRepository) *Recorder {
	return &Recorder{TransitionRepository: repo, last: make(map[string]pvp.Transition)}
}

// Restart puts a new store behind the same record, as a new process would.
func (r *Recorder) Restart(repo pvp.TransitionRepository) { r.TransitionRepository = repo }

func (r *Recorder) CommitTransition(ctx context.Context, t pvp.Transition, mutate func(context.Context) error) error {
	if err := r.TransitionRepository.CommitTransition(ctx, t, mutate); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.last[t.Detail.Room.ID] = t
	return nil
}

// LastTransition returns the stored transition or, once the room has ended, its final one.
func (r *Recorder) LastTransition(ctx context.Context, roomID string) (pvp.Transition, error) {
	t, err := r.FindTransition(ctx, roomID)
	if err != nil || t.Version != 0 {
		return t, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	t = r.last[roomID]
	t.Pending = false
	return t, nil
}
