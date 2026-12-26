package gvgtest

import (
	"context"
	"maps"
	"sync"

	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/testutil/battletest"
	"github.com/witchcraze/party2re/internal/testutil/runhosttest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

// WithStubs sets the exit, battle row and timing dependencies a test does not exercise.
// Options passed after it replace them.
func WithStubs() gvg.Option {
	return func(s *gvg.Service) {
		gvg.WithParticipantBuilder(battletest.RowBuilder{})(s)
		gvg.WithPostBattleSettler(&battletest.Settler{})(s)
		gvg.WithExitClaimRepository(NewMemoryExitClaims())(s)
		gvg.WithSleepTimer(timertest.NewMemoryService())(s)
		gvg.WithActivityReader(runhosttest.Idle{})(s)
		gvg.WithActionWait(runhosttest.Idle{})(s)
		gvg.WithKickLog(runhosttest.Idle{}.PublishKick)(s)
		gvg.WithQuestNames(runhosttest.QuestNames())(s)
	}
}

// MemoryExitClaims is an in-memory gvg.ExitClaimRepository. Claims survive a
// failed transaction unless it is also the service's TransactionProvider.
type MemoryExitClaims struct {
	mu     sync.Mutex
	claims map[[3]string]gvg.ExitClaimState
}

// NewMemoryExitClaims creates an empty claim repository.
func NewMemoryExitClaims() *MemoryExitClaims {
	return &MemoryExitClaims{claims: make(map[[3]string]gvg.ExitClaimState)}
}

// RunInTx restores the claims when fn fails. It isolates nothing.
func (r *MemoryExitClaims) RunInTx(ctx context.Context, fn func(context.Context) error) error {
	r.mu.Lock()
	before := maps.Clone(r.claims)
	r.mu.Unlock()
	err := fn(ctx)
	if err != nil {
		r.mu.Lock()
		r.claims = before
		r.mu.Unlock()
	}
	return err
}

func (r *MemoryExitClaims) FindRoomExitClaim(_ context.Context, roomID, characterID, joinID string) (gvg.ExitClaimState, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.claims[[3]string{roomID, characterID, joinID}], nil
}

func (r *MemoryExitClaims) ClaimRoomExitForUpdate(_ context.Context, roomID, characterID, joinID string) (gvg.ExitClaimState, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := [3]string{roomID, characterID, joinID}
	before := r.claims[key]
	r.claims[key] = gvg.ExitClaimState{AlreadyClaimed: true, DeliveryDone: before.DeliveryDone}
	return before, nil
}

func (r *MemoryExitClaims) MarkExitDeliveryDone(_ context.Context, roomID, characterID, joinID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.claims[[3]string{roomID, characterID, joinID}] = gvg.ExitClaimState{AlreadyClaimed: true, DeliveryDone: true}
	return nil
}
