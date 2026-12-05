package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/helperquest"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/logging"
	"github.com/witchcraze/party2re/internal/monster"
	"github.com/witchcraze/party2re/internal/testutil"
)

var helperWiringRequiredTables = []string{
	"players",
	"characters",
	"inventory_items",
	"character_depots",
	"depot_items",
	"runs",
	"run_enrollments",
	"run_recipients",
	"guilds",
	"guild_members",
	"character_memories",
	"helper_quests",
	"character_monsters",
}

func TestHelperProductionGuildWiring(t *testing.T) {
	db := database.CreateTestDatabase(t, helperWiringRequiredTables...)
	ctx := context.Background()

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
	misc, err := newMiscServices(db, core, soc, econ, client)
	if err != nil {
		t.Fatal(err)
	}
	// Both completion replacement and expired-row exchange must use production catalog wiring.
	misc.helper.SetRandomSource(helperRareMonsterRandom{})

	runID := fmt.Sprintf("%06x", time.Now().UnixNano()%0x1000000)

	// Create test guild with leader character in dedicated DB
	testGuild, leader, err := database.CreateTestGuildWithLeader(ctx, db, fmt.Sprintf("HWG_%s", runID), 10000)
	if err != nil {
		t.Fatalf("CreateTestGuildWithLeader failed: %v", err)
	}

	// Setup depots with required turn-in materials (item-001 x 4) in dedicated DB
	leaderMaterial, err := item.NewInstance("item-001", 4)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.CreateTestDepot(ctx, db, leader.ID, 5, []item.Instance{leaderMaterial}); err != nil {
		t.Fatalf("CreateTestDepot for leader failed: %v", err)
	}

	// Create a guild-only quest in dedicated DB
	questRepo, err := database.NewHelperRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	guildQuest := helperquest.Quest{
		ID:            id.New(),
		Title:         "ギルド専用依頼",
		Kind:          helperquest.KindItem,
		TargetID:      "item-001",
		TargetName:    "薬草",
		RequiredCount: 2,
		RewardItemID:  "item-126", // 幸福袋
		IsRare:        false,
		IsGuild:       true,
		CreatedAt:     now,
		ExpiresAt:     now.Add(-time.Hour),
	}
	if err := questRepo.Save(ctx, guildQuest); err != nil {
		t.Fatalf("failed to save guildQuest: %v", err)
	}
	// 2. Affiliated leader completes guild-only quest -> succeeds
	res, err := misc.helper.CompleteQuest(ctx, leader.ID, guildQuest.ID, now)
	if err != nil {
		t.Fatalf("CompleteQuest for leader failed: %v", err)
	}

	if res.NewQuest == nil {
		t.Fatal("production catalog did not generate a replacement")
	}
	if res.NewQuest.TargetID != "monster-165" || res.NewQuest.TargetName == "" || !res.NewQuest.IsRare {
		t.Fatalf("replacement did not use native rare-monster fallback: %+v", res.NewQuest)
	}
	// Verify database persistence in dedicated DB:
	// a. Guild points incremented by 100 (GP100)
	gUpdated, _, err := soc.guildRepo.GetGuild(ctx, testGuild.ID)
	if err != nil {
		t.Fatalf("failed to get updated guild: %v", err)
	}
	if gUpdated.Points != 100 {
		t.Errorf("expected guild points 100, got %d", gUpdated.Points)
	}

}

type helperRareMonsterRandom struct{}

func (helperRareMonsterRandom) Intn(max int) (int, error) {
	switch max {
	case 4:
		return 3, nil // Monster quest.
	case 14:
		return 0, nil // Rare.
	case 15:
		return 1, nil // Nonguild.
	case 80:
		return 79, nil // Missing monster-579.
	case 6:
		return 5, nil // Fallback monster-165 and last rare reward slot.
	default:
		return 0, nil
	}
}

type faultyGuildPointAdapter struct {
	inner helperquest.GuildRepository
}

func (f *faultyGuildPointAdapter) FindGuildIDByCharacterID(ctx context.Context, characterID string) (string, error) {
	return f.inner.FindGuildIDByCharacterID(ctx, characterID)
}

func (f *faultyGuildPointAdapter) AddGuildPoints(ctx context.Context, guildID string, points int) error {
	if err := f.inner.AddGuildPoints(ctx, guildID, points); err != nil {
		return err
	}
	return errors.New("simulated guild point database failure")
}

func TestHelperProductionGuildWiring_GPUpdateErrorRollsBack(t *testing.T) {
	db := database.CreateTestDatabase(t, helperWiringRequiredTables...)
	ctx := context.Background()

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

	runID := fmt.Sprintf("%06x", time.Now().UnixNano()%0x1000000)
	testGuild, leader, err := database.CreateTestGuildWithLeader(ctx, db, fmt.Sprintf("HWG_FAIL_%s", runID), 10000)
	if err != nil {
		t.Fatalf("CreateTestGuildWithLeader failed: %v", err)
	}

	mat, err := item.NewInstance("item-001", 4)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.CreateTestDepot(ctx, db, leader.ID, 5, []item.Instance{mat}); err != nil {
		t.Fatalf("CreateTestDepot failed: %v", err)
	}

	questRepo, err := database.NewHelperRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	guildQuest := helperquest.Quest{
		ID:            id.New(),
		Title:         "ギルド専用依頼(失敗検証)",
		Kind:          helperquest.KindItem,
		TargetID:      "item-001",
		TargetName:    "薬草",
		RequiredCount: 2,
		RewardItemID:  "item-126",
		IsGuild:       true,
		CreatedAt:     now,
		ExpiresAt:     now.Add(24 * time.Hour),
	}
	if err := questRepo.Save(ctx, guildQuest); err != nil {
		t.Fatalf("failed to save guildQuest: %v", err)
	}

	monsterRepo, err := database.NewMonsterRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	prodGuildAdapter := &helperGuildAdapter{guild: soc.guild}
	faultyAdapter := &faultyGuildPointAdapter{inner: prodGuildAdapter}

	helperService := helperquest.NewService(
		questRepo,
		core.charRepo,
		faultyAdapter,
		core.txProvider,
		helperquest.WithMonsterLookup(testutil.MonsterNameLookup(t)), helperquest.WithDepotRepository(econ.depotRepo),
		helperquest.WithFarmRepository(&helperFarmAdapter{repo: monsterRepo}),
	)

	_, err = helperService.CompleteQuest(ctx, leader.ID, guildQuest.ID, now)
	if err == nil {
		t.Fatal("expected error when AddGuildPoints fails, got nil")
	}

	// Verify complete rollback in dedicated DB:
	// 1. Quest completed_at is still nil
	qInDB, err := questRepo.FindByIDForUpdate(ctx, guildQuest.ID)
	if err != nil {
		t.Fatalf("failed to load quest: %v", err)
	}
	if qInDB.CompletedAt != nil {
		t.Errorf("expected CompletedAt to be nil after rollback, got %v", qInDB.CompletedAt)
	}

	// 2. Character HelpCount remains 0
	leaderInDB, err := core.charRepo.FindByID(ctx, leader.ID)
	if err != nil {
		t.Fatalf("failed to find leader in DB: %v", err)
	}
	if leaderInDB.HelpCount != 0 {
		t.Errorf("expected leader HelpCount 0 after rollback, got %d", leaderInDB.HelpCount)
	}

	// 3. Materials in depot remain intact (4)
	leaderDepot, err := econ.depotRepo.FindByCharacterID(ctx, leader.ID)
	if err != nil {
		t.Fatalf("failed to find leader depot: %v", err)
	}
	if qty := leaderDepot.Quantity("item-001"); qty != 4 {
		t.Errorf("expected materials intact (4) after rollback, got %d", qty)
	}
	if qty := leaderDepot.Quantity("item-126"); qty != 0 {
		t.Errorf("expected no reward in depot after rollback, got %d", qty)
	}

	// 4. Guild points remain 0
	gCheck, _, err := soc.guildRepo.GetGuild(ctx, testGuild.ID)
	if err != nil {
		t.Fatalf("failed to get guild: %v", err)
	}
	if gCheck.Points != 0 {
		t.Errorf("expected guild points 0 after rollback, got %d", gCheck.Points)
	}

}

func TestHelperFarmAdapter_ConsumesInBoxEntryOrder(t *testing.T) {
	db := database.CreateTestDatabase(t, append(append([]string(nil), helperWiringRequiredTables...), "home_members")...)
	ctx := context.Background()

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
	misc, err := newMiscServices(db, core, soc, econ, client)
	if err != nil {
		t.Fatal(err)
	}

	alice, err := database.CreateTestCharacter(ctx, db, "HelperOrderA")
	if err != nil {
		t.Fatal(err)
	}
	bob, err := database.CreateTestCharacter(ctx, db, "HelperOrderB")
	if err != nil {
		t.Fatal(err)
	}

	// Older slime owned by Alice; Bob tames two newer slimes, then receives Alice's older slime,
	// then self-gifts Bob's first slime to move it to the end -> box order [b2, older, b1].
	olderTime := time.Now().UTC().Add(-48 * time.Hour).Truncate(time.Second)
	older := monster.MonsterInstance{
		ID: "old-" + id.New()[:28], CharacterID: alice.ID, MonsterID: "slime", CustomName: "古スラ",
		Location: monster.LocationBox, CreatedAt: olderTime, UpdatedAt: olderTime,
	}
	if err := misc.monsterRepo.Save(ctx, older); err != nil {
		t.Fatal(err)
	}
	b1, err := misc.monster.TameMonster(ctx, bob.ID, "slime", "ボブ1")
	if err != nil {
		t.Fatal(err)
	}
	b2, err := misc.monster.TameMonster(ctx, bob.ID, "slime", "ボブ2")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := misc.monster.SendMonster(ctx, alice.ID, bob.ID, older.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := misc.monster.SendMonster(ctx, bob.ID, bob.ID, b1.ID); err != nil {
		t.Fatal(err)
	}

	summary, err := misc.monster.GetSummary(ctx, bob.ID)
	if err != nil {
		t.Fatal(err)
	}
	var farmIDs []string
	for _, m := range summary.Monsters {
		farmIDs = append(farmIDs, m.ID)
	}
	if want := []string{b2.ID, older.ID, b1.ID}; !slices.Equal(farmIDs, want) {
		t.Fatalf("farm observation order = %v, want %v", farmIDs, want)
	}

	questRepo, err := database.NewHelperRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	q := helperquest.Quest{
		ID:            id.New(),
		Title:         "スライム2匹依頼",
		Kind:          helperquest.KindMonster,
		TargetID:      "slime",
		TargetName:    "スライム",
		RequiredCount: 2,
		RewardItemID:  "item-126",
		CreatedAt:     now,
		ExpiresAt:     now.Add(6 * 24 * time.Hour),
	}
	if err := questRepo.Save(ctx, q); err != nil {
		t.Fatal(err)
	}
	if _, err := database.CreateTestDepot(ctx, db, bob.ID, 5, nil); err != nil {
		t.Fatal(err)
	}

	if _, err := misc.helper.CompleteQuest(ctx, bob.ID, q.ID, now); err != nil {
		t.Fatalf("CompleteQuest failed: %v", err)
	}

	afterSummary, err := misc.monster.GetSummary(ctx, bob.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(afterSummary.Monsters) != 1 || afterSummary.Monsters[0].ID != b1.ID {
		t.Fatalf("remaining monsters after Helper Quest = %+v, want only %s", afterSummary.Monsters, b1.ID)
	}
}
