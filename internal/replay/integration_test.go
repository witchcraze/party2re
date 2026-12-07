package replay_test

import (
	"context"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/replay"
)

func TestReplayIntegrationFlow(t *testing.T) {
	db := database.OpenTestDB(t)

	ctx := context.Background()
	repo, err := database.NewReplayRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	service, err := replay.NewService(repo, replayIdentity{}, replayIdentity{})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Resolve combat in Core Battle Engine
	battleEngine := corebattle.Engine{}
	battleReq := corebattle.Request{
		Participants: []corebattle.Participant{
			{ID: "warrior-01", HP: 120, Attack: 35, Defense: 15},
			{ID: "dragon-boss", HP: 200, Attack: 30, Defense: 10},
		},
	}
	battleRes, err := battleEngine.Resolve(battleReq)
	if err != nil {
		t.Fatalf("Resolve failed: %v", err)
	}

	// 2. Record Battle Replay using standardized recording helper
	initSnap := replay.ParticipantSnapshot{ID: "warrior-01", Name: "Legendary Warrior", MaxHP: 120, Attack: 35, Defense: 15, Agility: 12, JobID: "warrior", Level: 20}
	oppSnap := replay.ParticipantSnapshot{ID: "dragon-boss", Name: "Red Fire Dragon", MaxHP: 200, Attack: 30, Defense: 10, Agility: 8, JobID: "boss", Level: 25}
	replayID, err := service.RecordMatchFromResult(ctx, replay.CombatTypeBoss, initSnap, oppSnap, battleRes)
	if err != nil {
		t.Fatalf("RecordMatchFromResult failed: %v", err)
	}

	// 3. Fetch Full Replay Log for Playback
	replayDoc, err := repo.FindByID(ctx, replayID)
	if err != nil {
		t.Fatalf("GetReplay failed: %v", err)
	}
	if replayDoc.ID != replayID || replayDoc.TotalTurns != battleRes.Turns || len(replayDoc.TurnLogs) == 0 {
		t.Errorf("unexpected replay playback document: %#v", replayDoc)
	}

	// Verify turn log integrity
	logs, err := replay.DecodeJSON[[]corebattle.TurnLog](string(replayDoc.TurnLogs))
	if err != nil {
		t.Fatal(err)
	}
	lastLog := logs[len(logs)-1]
	if lastLog.Turn != battleRes.Turns {
		t.Errorf("expected final turn index %d, got %d", battleRes.Turns, lastLog.Turn)
	}

	// 4. Query Match History
	history, err := service.GetCharacterHistory(ctx, "owner", "warrior-01", replay.CombatTypeBoss, 5)
	if err != nil || len(history) != 0 {
		t.Fatalf("GetCharacterHistory failed: %v, len=%d", err, len(history))
	}
}
