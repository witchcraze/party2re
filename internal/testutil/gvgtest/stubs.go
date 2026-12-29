package gvgtest

import (
	"context"
	"maps"
	"sync"
	"time"

	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/testutil/battletest"
	"github.com/witchcraze/party2re/internal/testutil/runhosttest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

// WithStubs runs every transaction, including roster writes, in tx and sets the
// other dependencies and hooks a test does not exercise.
// Options passed after it replace them.
func WithStubs(tx gvg.TransactionProvider) gvg.Option {
	return func(s *gvg.Service) {
		gvg.WithParticipantBuilder(battletest.RowBuilder{})(s)
		gvg.WithPostBattleSettler(&battletest.Settler{})(s)
		gvg.WithExitClaimRepository(NewMemoryExitClaims())(s)
		gvg.WithSleepTimer(timertest.NewMemoryService())(s)
		gvg.WithActivityReader(runhosttest.Idle{})(s)
		gvg.WithActionWait(runhosttest.Idle{})(s)
		gvg.WithKickLog(runhosttest.Idle{}.PublishKick)(s)
		gvg.WithLeaveLog(runhosttest.Idle{}.PublishLeave)(s)
		gvg.WithQuestNames(runhosttest.QuestNames())(s)
		s.SetEntryCheck(func(context.Context, string) error { return nil })
		s.SetPostExitHook(func(context.Context, string) (*gvg.DeliveryOutcome, error) { return nil, nil })
		gvg.WithTransactionProvider(tx)(s)
		s.SetHandoff(func(ctx context.Context, _ string, fn func(context.Context) error) error { return tx.RunInTx(ctx, fn) })
	}
}

// MemoryExitClaims is an in-memory gvg.ExitClaimRepository. Claims survive a
// failed transaction unless it is also the service's TransactionProvider.
type MemoryExitClaims struct {
	mu     sync.Mutex
	claims map[[3]string]bool
}

// NewMemoryExitClaims creates an empty claim repository.
func NewMemoryExitClaims() *MemoryExitClaims {
	return &MemoryExitClaims{claims: make(map[[3]string]bool)}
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

func (r *MemoryExitClaims) HasRoomExitClaim(_ context.Context, roomID, characterID, joinID string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.claims[[3]string{roomID, characterID, joinID}], nil
}

func (r *MemoryExitClaims) ClaimRoomExit(_ context.Context, roomID, characterID, joinID string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := [3]string{roomID, characterID, joinID}
	claimed := !r.claims[key]
	r.claims[key] = true
	return claimed, nil
}

// RetireExitClaims keeps every claim; the SQL adapter's tests cover retirement.
func (r *MemoryExitClaims) RetireExitClaims(context.Context, time.Duration, int) error {
	return nil
}
