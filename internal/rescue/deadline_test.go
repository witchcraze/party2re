package rescue

import (
	"context"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

func TestEmergencyRescue_PublicationUsesSavedDeadline(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	repo := &stubRescueRepo{records: []RescueRecord{{
		ID: "receipt", CharacterID: "char-1", Reason: "stuck",
		CreatedAt: now.Add(-8 * time.Minute), SleepUntil: now.Add(2 * time.Minute), PenaltySeconds: 600,
	}}}
	timers := timertest.NewMemoryService()
	svc := newTestService(repo, heroRepo(), &stubScene{town: true}, timers)
	if _, err := svc.EmergencyRescue(ctx, "char-1", "retry", now); err != nil {
		t.Fatal(err)
	}
	remaining, err := timers.GetRemainingLock(ctx, timer.CategorySleep, "char-1")
	if err != nil || remaining > 2*time.Minute || remaining < time.Minute {
		t.Fatalf("sleep=%s err=%v", remaining, err)
	}
	if repo.records[0].AppliedAt.IsZero() {
		t.Fatal("receipt was not confirmed")
	}
}
