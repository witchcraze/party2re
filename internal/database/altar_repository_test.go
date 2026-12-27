package database

import (
	"context"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/altar"
)

func TestNewAltarRepositoryNilDB(t *testing.T) {
	repo, err := NewAltarRepository(nil)
	if err == nil || repo != nil {
		t.Fatalf("NewAltarRepository(nil) = (%v, %v), want error", repo, err)
	}
}

func TestAltarRepositorySaveAndGetLatest(t *testing.T) {
	db := OpenTestDB(t)

	ctx := context.Background()
	player, err := CreateTestPlayer(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		playerRepo, repoErr := NewPlayerRepository(db)
		if repoErr != nil {
			t.Errorf("cleanup NewPlayerRepository: %v", repoErr)
			return
		}
		if delErr := playerRepo.Delete(context.Background(), player.ID); delErr != nil {
			t.Errorf("cleanup delete player %s: %v", player.ID, delErr)
		}
	})

	char, err := CreateTestCharacter(ctx, db, player.ID)
	if err != nil {
		t.Fatal(err)
	}
	RegisterCharacterCleanup(t, db, char)

	altarRepo, err := NewAltarRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().Truncate(time.Second)
	// The second awakening replaces the first.
	for _, awakening := range []altar.RamiaAwakening{
		{CharacterID: "earlier", CharacterName: "Earlier", ExpiresAt: now.Add(time.Minute)},
		{CharacterID: char.ID, CharacterName: char.Name, ExpiresAt: now.Add(30 * time.Minute)},
	} {
		if err := altarRepo.SaveAwakening(ctx, awakening); err != nil {
			t.Fatalf("SaveAwakening error = %v", err)
		}
		latest, err := altarRepo.GetLatestAwakening(ctx)
		if err != nil || latest == nil || latest.CharacterID != awakening.CharacterID || latest.CharacterName != awakening.CharacterName || !latest.ExpiresAt.Equal(awakening.ExpiresAt) {
			t.Fatalf("latest awakening = %+v, %v; want %+v", latest, err, awakening)
		}
	}
	var rows int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM altar_ramia_awakening`).Scan(&rows); err != nil || rows != 1 {
		t.Fatalf("awakening rows = %d, %v; want 1", rows, err)
	}
}
