package casinotest

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/witchcraze/party2re/internal/casino"
)

// MemoryDepartureRepository is an explicitly injected test adapter.
type MemoryDepartureRepository struct {
	mu     sync.Mutex
	states map[string][]byte
	claims map[string]string
}

var _ casino.DepartureRepository = (*MemoryDepartureRepository)(nil)

func NewMemoryDepartureRepository() *MemoryDepartureRepository {
	return &MemoryDepartureRepository{states: make(map[string][]byte), claims: make(map[string]string)}
}

func (r *MemoryDepartureRepository) FindDeparture(_ context.Context, roomID string) (casino.Departure, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.find(roomID)
}

func (r *MemoryDepartureRepository) find(roomID string) (casino.Departure, error) {
	var d casino.Departure
	if data := r.states[roomID]; len(data) > 0 {
		if err := json.Unmarshal(data, &d); err != nil {
			return casino.Departure{}, err
		}
	}
	d.Detail.Room.PasswordHash = d.PasswordHash
	d.Detail.Room.DepartureVersion = d.Version
	return d, nil
}

func (r *MemoryDepartureRepository) FindPendingDeparture(_ context.Context, characterID string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.claims[characterID], nil
}

func (r *MemoryDepartureRepository) CommitDeparture(ctx context.Context, d *casino.Departure, mutate func(context.Context) error) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if d == nil {
		return casino.ErrDepartureRecovery
	}
	previous, err := r.find(d.Detail.Room.ID)
	if err != nil {
		return err
	}
	if previous.Pending || previous.Version != 0 && previous.Version+1 != d.Version {
		return casino.ErrDepartureRecovery
	}
	for _, characterID := range d.ClaimedIDs {
		if r.claims[characterID] != "" {
			return casino.ErrDepartureRecovery
		}
	}
	if err := mutate(ctx); err != nil {
		return err
	}
	data, err := json.Marshal(d)
	if err != nil {
		return err
	}
	for _, characterID := range d.ClaimedIDs {
		r.claims[characterID] = d.Detail.Room.ID
	}
	r.states[d.Detail.Room.ID] = data
	return nil
}

func (r *MemoryDepartureRepository) AcknowledgeDeparture(_ context.Context, roomID string, version int) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	d, err := r.find(roomID)
	if err != nil {
		return false, err
	}
	if d.Version != version {
		return false, casino.ErrDepartureRecovery
	}
	if !d.Pending {
		return false, nil
	}
	d.Pending = false
	data, err := json.Marshal(d)
	if err != nil {
		return false, err
	}
	for _, characterID := range d.ClaimedIDs {
		if r.claims[characterID] == roomID {
			delete(r.claims, characterID)
		}
	}
	r.states[roomID] = data
	return true, nil
}

// RetireDepartures keeps every receipt; the SQL adapter's tests cover retirement.
func (r *MemoryDepartureRepository) RetireDepartures(context.Context, time.Duration, int) error {
	return nil
}
