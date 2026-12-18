package main

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/playercontext"
)

// No Home service is wired, so any Home row or resident read would panic.
func TestPlayerContextHomeAvailabilityReadsOnlyTheOwner(t *testing.T) {
	db, owner := newHomePetCharacter(t)
	ctx := context.Background()
	var rows int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM character_homes WHERE character_id = ?", owner.ID).Scan(&rows); err != nil || rows != 0 {
		t.Fatalf("owner must have no Home row: %d %v", rows, err)
	}
	chars, err := database.NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	scenes := newPlayerContext(&coreServices{charRepo: chars}, &socServices{}, &econServices{}, &cmbtServices{}, &miscServices{}).SceneDefinitions()
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	for _, sceneID := range []string{"home", "home_collection", "home_monster_book", "home_job_master", "home_profile", "home_adventure_record"} {
		i := slices.IndexFunc(scenes, func(d playercontext.SceneDefinition) bool { return d.ID == sceneID })
		if i < 0 || scenes[i].SubjectAvailable == nil {
			t.Fatalf("%s: no Home availability reader", sceneID)
		}
		available := scenes[i].SubjectAvailable
		if ok, err := available(ctx, "visitor", owner.ID); !ok || err != nil {
			t.Errorf("%s: owner without Home row = %t %v", sceneID, ok, err)
		}
		if ok, err := available(ctx, "visitor", id.New()); ok || err != nil {
			t.Errorf("%s: missing owner = %t %v", sceneID, ok, err)
		}
		if ok, err := available(cancelled, "visitor", owner.ID); ok || !errors.Is(err, context.Canceled) {
			t.Errorf("%s: required read failure = %t %v", sceneID, ok, err)
		}
	}
}
