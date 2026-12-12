package main

import (
	"context"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/helperquest"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/logging"
	"github.com/witchcraze/party2re/internal/monster"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil"
)

func TestHelperCompletesWithCapturedStageMonster(t *testing.T) {
	db := database.CreateTestDatabase(t, append(helperWiringRequiredTables,
		"run_receipts", "adventures", "character_adventure_unlocks", "character_jobs",
		"character_job_masteries", "equipment_slots", "character_monster_book", "character_item_collection",
		"character_custom_skills",
	)...)
	ctx := t.Context()
	client := testutil.OpenValkey(t)
	core, err := newCoreServices(db, client)
	if err != nil {
		t.Fatal(err)
	}
	econ, err := newEconServices(db, core)
	if err != nil {
		t.Fatal(err)
	}
	soc, err := newSocServices(db, core, econ, client, logging.Nop())
	if err != nil {
		t.Fatal(err)
	}
	combat, err := newCmbtServices(db, core, soc, econ, client)
	if err != nil {
		t.Fatal(err)
	}
	misc, err := newMiscServices(db, core, soc, econ, client)
	if err != nil {
		t.Fatal(err)
	}
	wireHooks(core, combat, econ, misc, soc)
	misc.helper.SetRandomSource(helperRareMonsterRandom{})

	actor, err := database.CreateTestCharacter(ctx, db, "HelperCapture_"+id.New()[:8])
	if err != nil {
		t.Fatal(err)
	}
	actor.Stats.Attack, actor.Stats.Agility = 100, 100
	if err := core.charRepo.Update(ctx, actor); err != nil {
		t.Fatal(err)
	}
	runs, err := database.NewRunRepository[adventure.NormalRun](db)
	if err != nil {
		t.Fatal(err)
	}
	history, err := database.NewAdventureRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	monsters, err := adventure.InitialMonsterCatalog()
	if err != nil {
		t.Fatal(err)
	}
	clock := &helperCaptureClock{now: time.Now().UTC()}
	normal, err := adventure.NewNormalRunService(adventure.NormalRunConfig{
		Store: runs, Characters: core.charRepo, Inventories: core.invRepo,
		Builder: combat.battle, Settler: combat.battle, History: history,
		Stages: combat.stages, Monsters: monsters, Jobs: core.jobCatalog,
		Clock: clock, Penalty: normalPenaltyAdapter{timers: soc.timer}, RNG: helperCaptureRolls{},
		ExitEffects: func(context.Context, string) (*runhost.DeliveryOutcome, error) { return nil, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	entry, err := normal.Enroll(ctx, actor.PlayerID, id.New(), runhost.Admission{
		ActorID: actor.ID, Name: "HelperCapture", StageID: adventure.StarterAdventure, Mode: "normal", Speed: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	command := func(version int, action, target string) runhost.Receipt {
		t.Helper()
		clock.now = clock.now.Add(3 * time.Second)
		res, err := normal.Command(ctx, runhost.Command{
			PlayerID: actor.PlayerID, ActorID: actor.ID, RunID: entry.Command.RunID,
			ID: id.New(), Version: version, Action: action, TargetID: target,
		})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		return res
	}
	advanced := command(entry.Version, "advance", "")
	run, err := runs.FindRun(ctx, entry.Command.RunID)
	if err != nil || run == nil || len(run.Enemies) == 0 {
		t.Fatal("stage encounter", run, err)
	}
	defeat := command(advanced.Version, "attack", run.Enemies[0])
	if len(defeat.MonsterTames) != 1 || !defeat.MonsterTames[0].Success || defeat.MonsterTames[0].MonsterID != "monster-001" {
		t.Fatalf("capture = %+v, want monster-001", defeat.MonsterTames)
	}
	command(defeat.Version, "exit", "")

	box, err := misc.monsterRepo.ListByCharacterIDAndLocation(ctx, actor.ID, monster.LocationBox)
	if err != nil || len(box) != 1 || box[0].MonsterID != "monster-001" {
		t.Fatal("captured ranch monster", box, err)
	}
	book, _, err := misc.collection.GetMonsterBook(ctx, actor.ID)
	if err != nil || len(book) != 1 || book[0].MonsterID != "ordinary-00-monster-29" ||
		book[0].Icon != "assets/images/placeholders/character/character-default.svg" {
		t.Fatal("capture book entry", book, err)
	}

	now := clock.Now()
	old := monster.MonsterInstance{
		ID: id.New(), CharacterID: actor.ID, MonsterID: "ordinary-00-monster-29",
		CustomName: "Older capture", Location: monster.LocationBox, CreatedAt: now, UpdatedAt: now,
	}
	if err := misc.monsterRepo.Save(ctx, old); err != nil {
		t.Fatal(err)
	}
	unrelated, err := misc.monster.TameMonster(ctx, actor.ID, "monster-002", box[0].CustomName)
	if err != nil {
		t.Fatal(err)
	}
	questRepo, err := database.NewHelperRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	quest := helperquest.Quest{
		ID: id.New(), Title: "Helper capture quest", Kind: helperquest.KindMonster,
		TargetID: "monster-001", TargetName: "ドットスライム", RequiredCount: 2, RewardItemID: "item-128",
		CreatedAt: now, ExpiresAt: now.Add(time.Hour),
	}
	if err := questRepo.Save(ctx, quest); err != nil {
		t.Fatal(err)
	}
	if _, err := misc.helper.CompleteQuest(ctx, actor.ID, quest.ID, now); err != nil {
		t.Fatal(err)
	}
	box, err = misc.monsterRepo.ListByCharacterIDAndLocation(ctx, actor.ID, monster.LocationBox)
	if err != nil || len(box) != 1 || box[0].ID != unrelated.ID {
		t.Fatal("remaining ranch monsters", box, err)
	}
	depot, err := econ.depotRepo.FindByCharacterID(ctx, actor.ID)
	if err != nil || depot.Quantity("item-128") != 1 {
		t.Fatal("quest reward", depot, err)
	}
}

type helperCaptureClock struct{ now time.Time }

func (c *helperCaptureClock) Now() time.Time { return c.now }

type helperCaptureRolls struct{}

func (helperCaptureRolls) Intn(int) int     { return 0 }
func (helperCaptureRolls) IntN(int) int     { return 0 }
func (helperCaptureRolls) Float64() float64 { return 0.001 }
