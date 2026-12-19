package database

import (
	"context"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
)

func TestCharacterRepositoryListRetentionEvidenceExcludesSystemPrincipal(t *testing.T) {
	db := CreateTestDatabase(t, "players", "characters", "character_activity", "character_depots")
	playerRepo, err := NewPlayerRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	charRepo, err := NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `INSERT INTO players (id, password_hash, created_at) VALUES (?, 'system_hash', UTC_TIMESTAMP(6))`, coreplayer.SystemPlayerID); err != nil {
		t.Fatalf("seed system principal: %v", err)
	}

	legacyChar, err := corecharacter.NewWithOptions("legacys", "job-01", "m", nil)
	if err != nil {
		t.Fatal(err)
	}
	legacyChar.PlayerID = coreplayer.SystemPlayerID
	if err := charRepo.Save(ctx, legacyChar); err != nil {
		t.Fatalf("save system-owned character: %v", err)
	}

	p, err := coreplayer.New("playable", "pass12345678901", time.Now().UTC().Truncate(time.Microsecond))
	if err != nil {
		t.Fatal(err)
	}
	if err := playerRepo.Save(ctx, p); err != nil {
		t.Fatalf("save player: %v", err)
	}
	playableChar, err := corecharacter.NewWithOptions("playable", "job-01", "m", nil)
	if err != nil {
		t.Fatal(err)
	}
	playableChar.PlayerID = p.ID
	if err := charRepo.Save(ctx, playableChar); err != nil {
		t.Fatalf("save playable character: %v", err)
	}

	evidence, err := charRepo.ListRetentionEvidence(ctx)
	if err != nil {
		t.Fatalf("ListRetentionEvidence() failed: %v", err)
	}
	if len(evidence) != 1 {
		t.Fatalf("ListRetentionEvidence() = %d rows, want 1", len(evidence))
	}
	if evidence[0].PlayerID != p.ID || evidence[0].CharacterID != playableChar.ID {
		t.Fatalf("ListRetentionEvidence()[0] = %+v, want player=%s char=%s", evidence[0], p.ID, playableChar.ID)
	}
}
