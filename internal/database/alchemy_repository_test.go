package database

import (
	"context"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/alchemy"
)

func TestAlchemyRepositoryNilDB(t *testing.T) {
	if _, err := NewAlchemyRepository(nil); err == nil {
		t.Fatal("NewAlchemyRepository(nil) expected error, got nil")
	}
}

func TestAlchemyRepositoryLifecycle(t *testing.T) {
	db := OpenTestDB(t)

	ctx := context.Background()
	alcRepo, err := NewAlchemyRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	char, err := CreateTestCharacter(ctx, db, "Alchemy Repo Test")
	if err != nil {
		t.Fatal(err)
	}
	RegisterCharacterCleanup(t, db, char)

	// 1. Initially empty state
	initialState, err := alcRepo.GetSynthesisState(ctx, char.ID)
	if err != nil {
		t.Fatalf("GetSynthesisState failed: %v", err)
	}
	if initialState.State != alchemy.StateNone || initialState.RecipeID != "" {
		t.Errorf("expected StateNone, got %+v", initialState)
	}

	// 2. Save ongoing synthesis state
	now := time.Now().UTC().Truncate(time.Second)
	savedState := alchemy.Synthesis{
		CharacterID: char.ID,
		RecipeID:    "recipe-001",
		State:       alchemy.StateOngoing,
		StartedAt:   &now,
		TotalCrafts: 0,
		CompAlc:     false,
	}
	if err := alcRepo.SaveSynthesisState(ctx, savedState); err != nil {
		t.Fatalf("SaveSynthesisState failed: %v", err)
	}

	fetchedState, err := alcRepo.GetSynthesisState(ctx, char.ID)
	if err != nil {
		t.Fatalf("GetSynthesisState failed: %v", err)
	}
	if fetchedState.State != alchemy.StateOngoing || fetchedState.RecipeID != "recipe-001" {
		t.Errorf("expected StateOngoing with recipe-001, got %+v", fetchedState)
	}

	// 3. Complete ongoing synthesis (e.g. home sleep hook)
	if err := alcRepo.CompleteOngoingSynthesis(ctx, char.ID); err != nil {
		t.Fatalf("CompleteOngoingSynthesis failed: %v", err)
	}
	completedState, err := alcRepo.GetSynthesisStateForUpdate(ctx, char.ID)
	if err != nil {
		t.Fatalf("GetSynthesisStateForUpdate failed: %v", err)
	}
	if completedState.State != alchemy.StateCompleted {
		t.Errorf("expected StateCompleted, got %v", completedState.State)
	}

	// 4. Recipes discovery and crafting
	recipes, err := alcRepo.GetDiscoveredRecipes(ctx, char.ID)
	if err != nil {
		t.Fatalf("GetDiscoveredRecipes failed: %v", err)
	}
	if len(recipes) != 0 {
		t.Errorf("expected 0 discovered recipes, got %d", len(recipes))
	}

	if err := alcRepo.SaveDiscoveredRecipe(ctx, char.ID, "recipe-001", false); err != nil {
		t.Fatalf("SaveDiscoveredRecipe failed: %v", err)
	}
	if err := alcRepo.SaveDiscoveredRecipe(ctx, char.ID, "recipe-002", false); err != nil {
		t.Fatalf("SaveDiscoveredRecipe failed: %v", err)
	}

	recipes, err = alcRepo.GetDiscoveredRecipes(ctx, char.ID)
	if err != nil {
		t.Fatalf("GetDiscoveredRecipes failed: %v", err)
	}
	if len(recipes) != 2 {
		t.Fatalf("expected 2 discovered recipes, got %d", len(recipes))
	}

	count, err := alcRepo.CountCraftedRecipes(ctx, char.ID)
	if err != nil {
		t.Fatalf("CountCraftedRecipes failed: %v", err)
	}
	if count != 0 {
		t.Errorf("expected 0 crafted recipes, got %d", count)
	}

	if err := alcRepo.MarkRecipeCrafted(ctx, char.ID, "recipe-001"); err != nil {
		t.Fatalf("MarkRecipeCrafted failed: %v", err)
	}
	count, err = alcRepo.CountCraftedRecipes(ctx, char.ID)
	if err != nil {
		t.Fatalf("CountCraftedRecipes failed: %v", err)
	}
	if count != 1 {
		t.Errorf("expected 1 crafted recipe, got %d", count)
	}

	// 5. Title award
	if err := alcRepo.SetCompAlcTitle(ctx, char.ID); err != nil {
		t.Fatalf("SetCompAlcTitle failed: %v", err)
	}
	finalState, err := alcRepo.GetSynthesisState(ctx, char.ID)
	if err != nil {
		t.Fatalf("GetSynthesisState failed: %v", err)
	}
	if !finalState.CompAlc {
		t.Errorf("expected CompAlc == true, got false")
	}
}

func TestAlchemyRepositoryDiscoveredRecipesOrder(t *testing.T) {
	db := OpenTestDB(t)

	ctx := context.Background()
	alcRepo, err := NewAlchemyRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	char, err := CreateTestCharacter(ctx, db, "Alchemy Order Test")
	if err != nil {
		t.Fatal(err)
	}
	RegisterCharacterCleanup(t, db, char)

	t1 := time.Date(2026, 1, 1, 0, 0, 1, 0, time.UTC)
	t2 := time.Date(2026, 1, 1, 0, 0, 2, 0, time.UTC)
	t3 := time.Date(2026, 1, 1, 0, 0, 3, 0, time.UTC)
	seed := []struct {
		id string
		at time.Time
	}{
		{"recipe-113", t1},
		{"recipe-050", t2},
		{"recipe-010", t2},
		{"recipe-001", t3},
	}
	for _, s := range seed {
		if _, err := db.ExecContext(ctx,
			"INSERT INTO character_alchemy_recipes (character_id, recipe_id, is_crafted, discovered_at) VALUES (?, ?, FALSE, ?)",
			char.ID, s.id, s.at,
		); err != nil {
			t.Fatalf("seed %s: %v", s.id, err)
		}
	}

	want := []string{"recipe-113", "recipe-010", "recipe-050", "recipe-001"}
	assertOrder := func(label string, got []alchemy.DiscoveredRecipe) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("%s len = %d, want %d", label, len(got), len(want))
		}
		for i, wantID := range want {
			if got[i].RecipeID != wantID {
				t.Errorf("%s[%d].RecipeID = %q, want %q", label, i, got[i].RecipeID, wantID)
			}
		}
	}

	recipes, err := alcRepo.GetDiscoveredRecipes(ctx, char.ID)
	if err != nil {
		t.Fatalf("GetDiscoveredRecipes: %v", err)
	}
	assertOrder("initial", recipes)

	if err := alcRepo.MarkRecipeCrafted(ctx, char.ID, "recipe-113"); err != nil {
		t.Fatalf("MarkRecipeCrafted: %v", err)
	}
	recipes, err = alcRepo.GetDiscoveredRecipes(ctx, char.ID)
	if err != nil {
		t.Fatalf("GetDiscoveredRecipes after craft: %v", err)
	}
	assertOrder("after craft", recipes)
	if !recipes[0].IsCrafted {
		t.Errorf("expected recipes[0] (recipe-113) to be crafted")
	}
}
