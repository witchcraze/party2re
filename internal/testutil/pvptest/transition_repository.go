package pvptest

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"sync"
	"time"

	"github.com/witchcraze/party2re/internal/pvp"
)

// MemoryTransitionRepository is an explicitly injected in-memory TransitionRepository for tests.
type MemoryTransitionRepository struct {
	mu     sync.Mutex
	states map[string][]byte
	claims map[string]string
}

var _ pvp.TransitionRepository = (*MemoryTransitionRepository)(nil)

// NewMemoryTransitionRepository creates a new in-memory transition repository.
func NewMemoryTransitionRepository() *MemoryTransitionRepository {
	return &MemoryTransitionRepository{states: make(map[string][]byte), claims: make(map[string]string)}
}

func (r *MemoryTransitionRepository) FindTransition(_ context.Context, roomID string) (pvp.Transition, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var t pvp.Transition
	if data := r.states[roomID]; len(data) > 0 {
		if err := json.Unmarshal(data, &t); err != nil {
			return pvp.Transition{}, err
		}
	}
	if t.LastActivityAt.IsZero() {
		t.LastActivityAt = t.Detail.Room.CreatedAt
	}
	t.Detail.Room.FinancialVersion = t.Version
	t.Detail.Room.PasswordHash = t.PasswordHash
	t.Detail.Room.LastActivityAt = t.LastActivityAt
	return t, nil
}

func (r *MemoryTransitionRepository) FindCharacterClaim(_ context.Context, characterID string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.claims[characterID], nil
}

func (r *MemoryTransitionRepository) CommitTransition(ctx context.Context, t pvp.Transition, mutate func(context.Context) error) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	var previous pvp.Transition
	if data := r.states[t.Detail.Room.ID]; len(data) > 0 {
		if err := json.Unmarshal(data, &previous); err != nil {
			return err
		}
	}
	if previous.Version+1 != t.Version || previous.Pending || !pvp.CanTransitionFrom(previous.Detail.Room.Status, t.Kind) {
		return pvp.ErrTransitionConflict
	}
	last := previous.LastActivityAt
	if last.IsZero() {
		last = previous.Detail.Room.CreatedAt
	}
	if pvp.IsActivityTransitionKind(t.Kind) && !last.IsZero() && t.LastActivityAt.After(last.Add(pvp.InactivityTimeout)) {
		return pvp.ErrRoomInactive
	}
	if t.AddedID != "" && r.claims[t.AddedID] != "" {
		return pvp.ErrAlreadyInRoom
	}
	data, err := json.Marshal(t)
	if err != nil {
		return err
	}
	if err := mutate(ctx); err != nil {
		return err
	}
	if t.AddedID != "" {
		r.claims[t.AddedID] = t.Detail.Room.ID
	}
	r.states[t.Detail.Room.ID] = data
	return nil
}

func (r *MemoryTransitionRepository) ListOverdueRooms(_ context.Context, cutoff time.Time, after pvp.OverdueCursor, limit int) ([]pvp.OverdueCursor, error) {
	if limit <= 0 {
		return nil, nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	var due []pvp.OverdueCursor
	seen := make(map[string]bool)
	for _, roomID := range r.claims {
		if seen[roomID] {
			continue
		}
		seen[roomID] = true
		var t pvp.Transition
		if data := r.states[roomID]; len(data) > 0 {
			if err := json.Unmarshal(data, &t); err != nil {
				return nil, err
			}
		}
		if t.LastActivityAt.IsZero() {
			t.LastActivityAt = t.Detail.Room.CreatedAt
		}
		if t.Pending || (!t.LastActivityAt.IsZero() && t.LastActivityAt.Before(cutoff)) {
			c := pvp.OverdueCursor{RoomID: roomID, LastActivityAt: t.LastActivityAt.UTC()}
			if after.RoomID != "" && cmp.Or(c.LastActivityAt.Compare(after.LastActivityAt.UTC()), cmp.Compare(c.RoomID, after.RoomID)) <= 0 {
				continue
			}
			due = append(due, c)
		}
	}
	slices.SortFunc(due, func(a, b pvp.OverdueCursor) int {
		return cmp.Or(a.LastActivityAt.Compare(b.LastActivityAt), cmp.Compare(a.RoomID, b.RoomID))
	})
	return due[:min(len(due), limit)], nil
}

func (r *MemoryTransitionRepository) AcknowledgeTransition(_ context.Context, roomID string, version int) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var t pvp.Transition
	if err := json.Unmarshal(r.states[roomID], &t); err != nil {
		return false, err
	}
	if t.Version != version {
		return false, pvp.ErrTransitionConflict
	}
	if !t.Pending {
		return false, nil
	}
	for _, characterID := range t.RemovedIDs {
		if r.claims[characterID] == roomID {
			delete(r.claims, characterID)
		}
	}
	t.Pending = false
	data, err := json.Marshal(t)
	if err != nil {
		return false, err
	}
	r.states[roomID] = data
	return true, nil
}
