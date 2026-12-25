package main

import (
	"context"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/helperquest"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/logging"
	"github.com/witchcraze/party2re/internal/monster"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/runhosttest"
)

func TestCombinedSpeciesCatalogAndHelperGeneration(t *testing.T) {
	species, err := loadSpeciesCatalog()
	if err != nil {
		t.Fatal(err)
	}

	// Shared stage/map species, map-only species, and sealed-room-only species.
	for id, want := range map[string]string{
		"monster-002":  "スライム",
		"monster-223":  "地獄の騎士",
		"monster-238":  "流銀スライムキング",
		"monster-501":  "白騎士",
		"monster-511":  "四賢者",
		"monster-565":  "サイクロプス",
		"monster-570":  "悪魔の鏡",
		"monster-579":  "爆弾王",
		"monster-1811": "ファラオ",
	} {
		if got, ok := species.Name(id); !ok || got != want {
			t.Errorf("species.Name(%q) = %q, %t, want %q", id, got, ok, want)
		}
	}
	for alias, want := range map[string]string{
		"ordinary-00-monster-29": "monster-001",
		"ordinary-00-monster-38": "ordinary-00-monster-38", // shared with generated job-39
		"nm6-slime":              "monster-002",
		"nm9-white-knight":       "monster-501",
		"nm9-cyclops-a":          "monster-565",
		"nm10-quicksilver-king":  "monster-238",
		"nm11-bomb-king":         "monster-579",
		"king3-monster-3":        "monster-511",
		"king7-monster-1":        "monster-579",
		"nm17-blood-hand":        "monster-064",
		"nm17-mummy":             "monster-041",
		"nm17-wraith":            "monster-072",
		"nm17-mimic":             "monster-091",
		"nm17-ooze-pharaoh":      "monster-234",
		"nm17-calamity-box":      "monster-092",
	} {
		if got := species.CanonicalID(alias); got != want {
			t.Errorf("species.CanonicalID(%q) = %q, want %q", alias, got, want)
		}
	}
	for _, missing := range []string{"monster-005", "monster-515", "monster-578"} {
		if _, ok := species.Name(missing); ok {
			t.Errorf("unexpected species for unavailable slot %s", missing)
		}
	}

	now := time.Now().UTC()
	for _, tc := range []struct {
		name     string
		rolls    []int
		wantID   string
		wantName string
		wantRare bool
	}{
		{
			name: "rare primary 579 uses map/sealed-room species",
			// kind=4(3), rare(0), non-guild(1), need=1(0), idx=79(579), title(0), suffix(0), reward(0)
			rolls:    []int{3, 0, 1, 0, 79, 0, 0, 0},
			wantID:   "monster-579",
			wantName: "爆弾王",
			wantRare: true,
		},
		{
			name: "normal primary 238 uses map-only species",
			// kind=4(3), normal(1), non-guild(1), need=1(0), idx=117+(238-198)=157, title(0), suffix(0), reward(0)
			rolls:    []int{3, 1, 1, 0, 157, 0, 0, 0},
			wantID:   "monster-238",
			wantName: "流銀スライムキング",
			wantRare: false,
		},
		{
			name: "unavailable rare slot 515 retains fallback",
			// idx=15(515) misses -> fallback slot 0 -> monster-160
			rolls:    []int{3, 0, 1, 0, 15, 0, 0, 0, 0},
			wantID:   "monster-160",
			wantRare: true,
		},
		{
			name: "unavailable rare slot 578 retains fallback",
			// idx=78(578) misses -> fallback slot 0 -> monster-160
			rolls:    []int{3, 0, 1, 0, 78, 0, 0, 0, 0},
			wantID:   "monster-160",
			wantRare: true,
		},
		{
			name: "unavailable normal slot 005 retains fallback",
			// idx=1(005) misses -> fallback slot 0 -> monster-001
			rolls:    []int{3, 1, 1, 0, 1, 0, 0, 0, 0},
			wantID:   "monster-001",
			wantRare: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q, err := helperquest.GenerateQuest(&scriptedHelperRandom{vals: tc.rolls}, now, species.Name)
			if err != nil {
				t.Fatal(err)
			}
			if q.TargetID != tc.wantID || q.IsRare != tc.wantRare {
				t.Fatalf("quest = %+v, want TargetID=%s IsRare=%t", q, tc.wantID, tc.wantRare)
			}
			if tc.wantName != "" && q.TargetName != tc.wantName {
				t.Fatalf("quest.TargetName = %q, want %q", q.TargetName, tc.wantName)
			}
		})
	}
}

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
	misc, err := newTestMiscServices(db, core, soc, econ, client)
	if err != nil {
		t.Fatal(err)
	}
	combat, err := newCmbtServices(db, core, soc, econ, misc, client)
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
		Common: runhosttest.WithStubs(runhost.Common{
			Characters: core.charRepo, Inventories: core.invRepo,
			Builder: combat.battle, Settler: combat.battle, Jobs: core.jobCatalog,
			Clock: clock, Penalty: normalPenaltyAdapter{timers: soc.timer}, RNG: helperCaptureRolls{},
			JobAssetRunner: core.economy, JobAssetDepots: econ.depotRepo, JobAssetEquipment: econ.equipRepo,
			ExitEffects: func(context.Context, string) (*runhost.DeliveryOutcome, error) { return nil, nil },
		}),
		Store: runs, History: history, Stages: combat.stages, Monsters: monsters, OnceQuota: timer.NewOnceQuota(soc.timer),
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
	if err != nil || len(book) != 1 || book[0].MonsterID != "monster-001" ||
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

func TestHelperCompletesWithCapturedDungeonBombKing(t *testing.T) {
	db := database.CreateTestDatabase(t, append(helperWiringRequiredTables,
		"run_receipts", "character_jobs", "character_job_masteries", "equipment_slots",
		"character_monster_book", "character_item_collection", "character_custom_skills",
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
	misc, err := newTestMiscServices(db, core, soc, econ, client)
	if err != nil {
		t.Fatal(err)
	}
	combat, err := newCmbtServices(db, core, soc, econ, misc, client)
	if err != nil {
		t.Fatal(err)
	}
	wireHooks(core, combat, econ, misc, soc)

	actor, err := database.CreateTestCharacter(ctx, db, "HelperBombKing_"+id.New()[:8])
	if err != nil {
		t.Fatal(err)
	}
	actor.JobLevel = 23
	actor.Stats.Attack, actor.Stats.Agility = 5000, 5000
	if err := core.charRepo.Update(ctx, actor); err != nil {
		t.Fatal(err)
	}
	runs, err := database.NewRunRepository[dungeon.Run](db)
	if err != nil {
		t.Fatal(err)
	}
	clock := &helperCaptureClock{now: time.Now().UTC()}
	dng, err := dungeon.NewRunService(dungeon.RunConfig{
		Common: runhosttest.WithStubs(runhost.Common{
			Characters: core.charRepo, Inventories: core.invRepo,
			Builder: combat.battle, Settler: combat.battle, Jobs: core.jobCatalog,
			Clock: clock, Penalty: normalPenaltyAdapter{timers: soc.timer}, RNG: helperCaptureRolls{},
			JobAssetRunner: core.economy, JobAssetDepots: econ.depotRepo, JobAssetEquipment: econ.equipRepo,
			ExitEffects: func(context.Context, string) (*runhost.DeliveryOutcome, error) { return nil, nil },
		}),
		Store: runs, Quota: timer.NewOnceQuota(soc.timer),
		LoginMessage: func(context.Context, string) (string, error) { return "", nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	entry, err := dng.Enroll(ctx, actor.PlayerID, id.New(), runhost.Admission{
		ActorID: actor.ID, Name: "BombKingCapture", StageID: dungeon.NativeMap11ID, Mode: "dungeon", Speed: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	command := func(version int, action, target string) runhost.Receipt {
		t.Helper()
		clock.now = clock.now.Add(3 * time.Second)
		res, err := dng.Command(ctx, runhost.Command{
			PlayerID: actor.PlayerID, ActorID: actor.ID, RunID: entry.Command.RunID,
			ID: id.New(), Version: version, Action: action, TargetID: target,
		})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		return res
	}
	started := command(entry.Version, "advance", "")
	moved := command(started.Version, string(dungeon.DirectionNorth), "")
	run, err := runs.FindRun(ctx, entry.Command.RunID)
	if err != nil || run == nil || len(run.Enemies) == 0 {
		t.Fatalf("dungeon 11 encounter = %+v, err=%v", run, err)
	}
	defeat := command(moved.Version, "attack", run.Enemies[0])
	if len(defeat.MonsterTames) != 1 || !defeat.MonsterTames[0].Success || defeat.MonsterTames[0].MonsterID != "monster-579" {
		t.Fatalf("capture = %+v, want monster-579", defeat.MonsterTames)
	}
	command(defeat.Version, "exit", "")

	box, err := misc.monsterRepo.ListByCharacterIDAndLocation(ctx, actor.ID, monster.LocationBox)
	if err != nil || len(box) != 1 || box[0].MonsterID != "monster-579" {
		t.Fatalf("captured ranch monster = %+v, err=%v", box, err)
	}

	now := clock.Now()
	historical := monster.MonsterInstance{
		ID: id.New(), CharacterID: actor.ID, MonsterID: "nm11-bomb-king",
		CustomName: "Older bomb king", Location: monster.LocationBox, CreatedAt: now, UpdatedAt: now,
	}
	if err := misc.monsterRepo.Save(ctx, historical); err != nil {
		t.Fatal(err)
	}
	unrelated, err := misc.monster.TameMonster(ctx, actor.ID, "monster-002", "Slime")
	if err != nil {
		t.Fatal(err)
	}

	// Draw rare primary slot 579 (index 79) with RequiredCount=2 through production helper renewal.
	misc.helper.SetRandomSource(&scriptedHelperRandom{vals: []int{3, 0, 1, 1, 79, 0, 0, 0}})
	questRepo, err := database.NewHelperRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	expired := helperquest.Quest{
		ID: id.New(), Title: "Expired seed", Kind: helperquest.KindItem,
		TargetID: "item-001", TargetName: "薬草", RequiredCount: 2, RewardItemID: "item-128",
		CreatedAt: now.Add(-2 * time.Hour), ExpiresAt: now.Add(-time.Hour),
	}
	if err := questRepo.Save(ctx, expired); err != nil {
		t.Fatal(err)
	}
	exchange, err := misc.helper.CompleteQuest(ctx, actor.ID, "", now)
	if err != nil || len(exchange.Renewed) != 1 {
		t.Fatalf("CompleteQuest(empty) = %+v, err=%v", exchange, err)
	}
	active, err := misc.helper.ListQuests(ctx, now)
	if err != nil || len(active) != 1 {
		t.Fatalf("ListQuests = %+v, err=%v", active, err)
	}
	generated := active[0]
	if generated.Kind != helperquest.KindMonster || !generated.IsRare || generated.TargetID != "monster-579" || generated.TargetName != "爆弾王" || generated.RequiredCount != 2 {
		t.Fatalf("generated quest = %+v, want rare monster-579 (爆弾王) x2", generated)
	}

	// Complete the generated rare quest using the newly captured monster-579 + historical nm11-bomb-king.
	if _, err := misc.helper.CompleteQuest(ctx, actor.ID, generated.ID, now); err != nil {
		t.Fatalf("CompleteQuest(monster-579): %v", err)
	}
	box, err = misc.monsterRepo.ListByCharacterIDAndLocation(ctx, actor.ID, monster.LocationBox)
	if err != nil || len(box) != 1 || box[0].ID != unrelated.ID {
		t.Fatalf("remaining ranch monsters = %+v, want only %s", box, unrelated.ID)
	}
	depot, err := econ.depotRepo.FindByCharacterID(ctx, actor.ID)
	if err != nil || depot.Quantity(generated.RewardItemID) != 1 {
		t.Fatalf("quest reward %s missing in depot: %+v, err=%v", generated.RewardItemID, depot, err)
	}
}

type scriptedHelperRandom struct {
	vals []int
	idx  int
}

func (r *scriptedHelperRandom) Intn(max int) (int, error) {
	if max <= 0 {
		return 0, nil
	}
	if r.idx >= len(r.vals) {
		return 0, nil
	}
	v := r.vals[r.idx]
	r.idx++
	if v >= max {
		v = max - 1
	}
	return v, nil
}

type helperCaptureClock struct{ now time.Time }

func (c *helperCaptureClock) Now() time.Time { return c.now }

type helperCaptureRolls struct{}

func (helperCaptureRolls) Intn(int) int     { return 0 }
func (helperCaptureRolls) Float64() float64 { return 0.001 }
