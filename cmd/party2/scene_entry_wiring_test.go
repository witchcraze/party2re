package main

import (
	"context"
	"testing"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/alchemy"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/testutil"
)

func TestSceneEntryProductionWiring(t *testing.T) {
	f := newHookWiringFixture(t, newIsolatedValkeyClient(t))
	ctx := context.Background()
	pc := newPlayerContext(f.core, f.soc, f.econ, f.cmbt, f.misc)
	enter := func(destination string) (playercontext.SceneEntry, error) {
		return pc.EnterScene(ctx, f.char.PlayerID, f.char.ID, destination, func(delivered any) []placelog.Entry {
			return []placelog.Entry{{Text: delivered.(alchemy.ClaimResult).Recipe.ID}}
		})
	}
	nothing := func(when string) {
		t.Helper()
		if got, err := enter("alchemy"); err != nil || got.Delivered != nil {
			t.Fatalf("%s: %+v %v", when, got, err)
		}
	}
	nothing("nothing started")

	alcRepo, err := database.NewAlchemyRepository(f.db)
	if err != nil {
		t.Fatal(err)
	}
	if err := alcRepo.SaveDiscoveredRecipe(ctx, f.char.ID, "recipe-001", false); err != nil {
		t.Fatal(err)
	}
	dep, err := depot.FindOrCreate(ctx, f.econ.depotRepo, f.char)
	if err != nil {
		t.Fatal(err)
	}
	herbs, err := item.NewInstance("item-001", 2)
	if err != nil {
		t.Fatal(err)
	}
	dep.Deliver(herbs)
	if err := f.econ.depotRepo.Save(ctx, dep); err != nil {
		t.Fatal(err)
	}
	if _, err := f.econ.alchemy.Synthesize(ctx, f.char.ID, "recipe-001"); err != nil {
		t.Fatal(err)
	}
	nothing("unfinished")
	if err := f.econ.alchemy.CompleteOngoingSynthesis(ctx, f.char.ID); err != nil {
		t.Fatal(err)
	}

	entries := make([]playercontext.SceneEntry, 4)
	races := make([]func() error, len(entries))
	for i := range races {
		races[i] = func() (err error) {
			entries[i], err = enter("alchemy")
			return err
		}
	}
	for _, err := range testutil.RunRace(races...) {
		if err != nil {
			t.Fatal(err)
		}
	}
	delivered := 0
	for _, e := range entries {
		if _, ok := e.Delivered.(alchemy.ClaimResult); ok {
			delivered++
		}
	}
	rows, err := f.soc.placeLog.Read(ctx, placelog.Place{Kind: placelog.KindFacility, ID: "alchemy"}, f.char.ID)
	if err != nil {
		t.Fatal(err)
	}
	after, err := f.econ.depotRepo.FindByCharacterID(ctx, f.char.ID)
	if err != nil {
		t.Fatal(err)
	}
	if delivered != 1 || len(rows) != 1 || rows[0].Text != "recipe-001" || after.Quantity("item-002") != 1 {
		t.Fatalf("concurrent entries: delivered=%d rows=%+v product=%d", delivered, rows, after.Quantity("item-002"))
	}
	nothing("already delivered")

	// Records unlock on the first entry and stay unlocked.
	records, err := database.NewAdventureRepository(f.db)
	if err != nil {
		t.Fatal(err)
	}
	for range 50 {
		if err := records.Save(ctx, adventure.Adventure{ID: id.New(), CharacterID: f.char.ID, StageID: "stage-01", IsCleared: true, Resolved: true}); err != nil {
			t.Fatal(err)
		}
	}
	for i, newly := range []int{1, 0} {
		if _, err := enter("home"); err != nil {
			t.Fatal(err)
		}
		got, err := enter("home_adventure_record")
		record, ok := got.Delivered.(adventure.RecordEntryResult)
		if err != nil || !ok || !record.Unlocks.Try || len(record.NewlyUnlocked) != newly {
			t.Fatalf("record entry %d: %+v %v", i, got, err)
		}
	}
}
