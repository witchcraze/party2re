package main

import (
	"context"
	"errors"
	"github.com/witchcraze/party2re/internal/testutil/hometest"
	"slices"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/adventure"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/home"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

// A nil-embedded Repository panics on any Home row or resident read, proving
// Home availability reads only the owner character.
type untouchedHomeRepo struct{ home.Repository }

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
	homeSvc, err := home.NewService(untouchedHomeRepo{}, chars, hometest.WithStubs())
	if err != nil {
		t.Fatal(err)
	}
	soc := contextSocServices()
	soc.home = homeSvc
	scenes := newPlayerContext(&coreServices{charRepo: chars}, soc, &econServices{}, &cmbtServices{normal: &adventure.NormalRunService{}}, &miscServices{}, 0).SceneDefinitions()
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

type sleepWiringCharReader struct{ char corecharacter.Character }

func (r sleepWiringCharReader) FindByID(context.Context, string) (corecharacter.Character, error) {
	return r.char, nil
}

func TestNewPlayerContextWiresLiveSleepStatusForAdmission(t *testing.T) {
	ctx := context.Background()
	timers := timertest.NewMemoryService()
	char := corecharacter.Character{ID: "hero", PlayerID: "owner"}
	homeSvc, err := home.NewService(untouchedHomeRepo{}, sleepWiringCharReader{char: char}, hometest.WithStubs(),
		home.WithTimer(timers),
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := timers.SetLock(ctx, timer.CategorySleep, char.ID, 5*time.Minute); err != nil {
		t.Fatal(err)
	}
	soc := contextSocServices()
	soc.home, soc.timer = homeSvc, timers
	pc := newPlayerContext(
		&coreServices{navigation: &playercontext.ValkeyNavigationRepository{}},
		soc,
		&econServices{},
		&cmbtServices{normal: &adventure.NormalRunService{}},
		&miscServices{},
		0,
	)
	_, err = pc.AdmitCommand(ctx, playercontext.CommandAdmissionRequest{
		Action: "bank_deposit",
		Current: playercontext.Result{
			Snapshot:         playercontext.Snapshot{Character: char, LocationID: "bank"},
			AvailableActions: []string{"bank_deposit"},
		},
	})
	var rej *playercontext.AdmissionError
	if !errors.As(err, &rej) || rej.Reason != playercontext.AdmissionSleeping || !rej.Sleep.Sleeping || rej.Sleep.RemainingSeconds <= 0 {
		t.Fatalf("got err=%v, want AdmissionSleeping with remaining seconds", err)
	}
}
