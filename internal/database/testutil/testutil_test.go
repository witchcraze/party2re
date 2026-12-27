package testutil

import (
	"context"
	"fmt"
	"testing"

	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/id"
)

func TestTestutilReExports(t *testing.T) {
	db := database.OpenTestDB(t)

	ctx := context.Background()

	// 1. CreateTestCharacterWithFunds
	name := id.New()[:8]
	c, err := CreateTestCharacterWithFunds(ctx, db, name, 8888)
	if err != nil {
		t.Fatalf("CreateTestCharacterWithFunds failed: %v", err)
	}
	database.RegisterCharacterCleanup(t, db, c)
	if c.Money != 8888 || c.Name != name {
		t.Fatalf("expected money 8888 and name %s, got %+v", name, c)
	}

	// 2. CreateTestGuildWithLeader
	gname := fmt.Sprintf("TU_Gld_%s", id.New()[:8])
	g, leader, err := CreateTestGuildWithLeader(ctx, db, gname, 10000)
	if err != nil {
		t.Fatalf("CreateTestGuildWithLeader failed: %v", err)
	}
	database.RegisterCharacterCleanup(t, db, leader)
	t.Cleanup(func() {
		guildRepo, repoErr := database.NewGuildRepository(db)
		if repoErr != nil {
			t.Errorf("cleanup NewGuildRepository: %v", repoErr)
			return
		}
		if disbandErr := guildRepo.DisbandGuild(context.Background(), g.ID); disbandErr != nil {
			t.Errorf("cleanup DisbandGuild %s: %v", g.ID, disbandErr)
		}
	})
	if g.LeaderCharacterID != leader.ID || g.Name != gname {
		t.Fatalf("expected leader ID and name match: %s vs %s, %s vs %s", g.LeaderCharacterID, leader.ID, g.Name, gname)
	}

	// 3. CreateTestInventoryWithItems
	it, _ := coreitem.NewInstance("potion-01", 1)
	inv, err := CreateTestInventoryWithItems(ctx, db, c.ID, []coreitem.Instance{it})
	if err != nil {
		t.Fatalf("CreateTestInventoryWithItems failed: %v", err)
	}
	if len(inv.Items) != 1 {
		t.Fatalf("expected 1 item, got %d", len(inv.Items))
	}

	// 4. CreateTestDepot
	dep, err := CreateTestDepot(ctx, db, c.ID, 3, []coreitem.Instance{it})
	if err != nil {
		t.Fatalf("CreateTestDepot failed: %v", err)
	}
	if dep.ExDepot != 3 {
		t.Fatalf("expected ExDepot 3, got %d", dep.ExDepot)
	}

	// 5. RunRace2
	err1, err2 := RunRace2(
		func() error { return nil },
		func() error { return nil },
	)
	if err1 != nil || err2 != nil {
		t.Fatalf("unexpected race errors: %v, %v", err1, err2)
	}
}
