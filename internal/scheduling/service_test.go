package scheduling

import (
	"context"
	"testing"
	"time"
)

func TestService_Schedule(t *testing.T) {
	repo := newMockRepository()
	service := NewService(repo)

	executeAt := time.Now().Add(1 * time.Hour)
	params := map[string]string{"key": "value"}

	id, err := service.Schedule(context.Background(), "test_action", "actor_1", params, executeAt)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if id == "" {
		t.Error("expected non-empty ID")
	}

	if len(repo.actions) != 1 {
		t.Fatalf("expected 1 action, got %d", len(repo.actions))
	}

	saved := repo.actions[0]
	if saved.ID != id {
		t.Errorf("expected ID %s, got %s", id, saved.ID)
	}
	if saved.ActionType != "test_action" {
		t.Errorf("expected ActionType test_action, got %s", saved.ActionType)
	}
	if saved.ActorID != "actor_1" {
		t.Errorf("expected ActorID actor_1, got %s", saved.ActorID)
	}
	if saved.Params["key"] != "value" {
		t.Errorf("expected param key=value, got %v", saved.Params)
	}
}

func TestService_ScheduleWithID(t *testing.T) {
	repo := newMockRepository()
	service := NewService(repo)

	executeAt := time.Now().Add(2 * time.Hour)
	params := map[string]string{"foo": "bar"}
	customID := "custom-scheduled-id-123"

	err := service.ScheduleWithID(context.Background(), customID, "custom_action", "actor_system", params, executeAt)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if len(repo.actions) != 1 {
		t.Fatalf("expected 1 action, got %d", len(repo.actions))
	}

	saved := repo.actions[0]
	if saved.ID != customID {
		t.Errorf("expected ID %s, got %s", customID, saved.ID)
	}
	if saved.ActionType != "custom_action" {
		t.Errorf("expected ActionType custom_action, got %s", saved.ActionType)
	}
	if saved.ActorID != "actor_system" {
		t.Errorf("expected ActorID actor_system, got %s", saved.ActorID)
	}
}

func TestService_FindPendingByActorID(t *testing.T) {
	repo := newMockRepository()
	service := NewService(repo)
	ctx := context.Background()

	_, _ = service.Schedule(ctx, "contest_settlement", "contest:settlement", nil, time.Now().Add(1*time.Hour))
	_, _ = service.Schedule(ctx, "other_action", "other:actor", nil, time.Now().Add(1*time.Hour))

	actions, err := service.FindPendingByActorID(ctx, "contest:settlement")
	if err != nil {
		t.Fatalf("FindPendingByActorID failed: %v", err)
	}
	if len(actions) != 1 {
		t.Fatalf("expected 1 action, got %d", len(actions))
	}
	if actions[0].ActionType != "contest_settlement" {
		t.Errorf("expected contest_settlement, got %s", actions[0].ActionType)
	}
}

func TestService_HasPendingByActorID(t *testing.T) {
	repo := newMockRepository()
	service := NewService(repo)
	ctx := context.Background()

	if busy, err := service.HasPendingByActorID(ctx, "actor-1"); err != nil || busy {
		t.Fatalf("empty HasPendingByActorID = (%v, %v), want (false, nil)", busy, err)
	}
	if _, err := service.Schedule(ctx, "rescue", "actor-1", nil, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if busy, err := service.HasPendingByActorID(ctx, "actor-1"); err != nil || !busy {
		t.Fatalf("pending HasPendingByActorID = (%v, %v), want (true, nil)", busy, err)
	}
	if busy, err := service.HasPendingByActorID(ctx, "other"); err != nil || busy {
		t.Fatalf("other actor HasPendingByActorID = (%v, %v), want (false, nil)", busy, err)
	}
}
