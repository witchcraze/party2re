package chapel_test

import (
	"context"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/chapel"
	core_scheduling "github.com/witchcraze/party2re/internal/core/scheduling"
)

func TestResetHandler_HandleResidualAction_PreservesBlessings(t *testing.T) {
	ctx := context.Background()
	repo := &mockChapelRepo{
		blessing: chapel.CharacterBlessing{
			CharacterID:    "char1",
			ActiveBlessing: chapel.BlessingExp,
			PrayedAt:       time.Now().UTC(),
		},
	}
	svc, err := chapel.NewService(repo)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	handler := chapel.NewResetHandler()

	action := core_scheduling.ScheduledAction{
		ID:         "act-reset-all",
		ActionType: chapel.ActionTypeChapelReset,
		ActorID:    "system",
		Params:     map[string]string{"character_id": "all"},
	}

	if err := handler.Handle(ctx, action); err != nil {
		t.Fatalf("Handle failed: %v", err)
	}

	// Residual action must be a no-op: blessing is preserved
	b, err := svc.GetBlessing(ctx, "char1")
	if err != nil {
		t.Fatalf("GetBlessing failed: %v", err)
	}
	if b.ActiveBlessing != chapel.BlessingExp {
		t.Errorf("expected blessing to be preserved as BlessingExp, got %v", b.ActiveBlessing)
	}
}

func TestResetHandler_HandleResidualSingle_PreservesBlessings(t *testing.T) {
	ctx := context.Background()
	repo := &mockChapelRepo{
		blessing: chapel.CharacterBlessing{
			CharacterID:    "char-specific",
			ActiveBlessing: chapel.BlessingGold,
			PrayedAt:       time.Now().UTC(),
		},
	}
	svc, err := chapel.NewService(repo)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	handler := chapel.NewResetHandler()

	action := core_scheduling.ScheduledAction{
		ID:         "act-reset-single",
		ActionType: chapel.ActionTypeChapelReset,
		ActorID:    "char-specific",
	}

	if err := handler.Handle(ctx, action); err != nil {
		t.Fatalf("Handle single failed: %v", err)
	}

	b, err := svc.GetBlessing(ctx, "char-specific")
	if err != nil {
		t.Fatalf("GetBlessing failed: %v", err)
	}
	if b.ActiveBlessing != chapel.BlessingGold {
		t.Errorf("expected blessing to be preserved as BlessingGold, got %v", b.ActiveBlessing)
	}
}
