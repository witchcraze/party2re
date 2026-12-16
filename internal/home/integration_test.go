package home_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/home"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/inventory"
	"github.com/witchcraze/party2re/internal/monster"
	"github.com/witchcraze/party2re/internal/testutil"
)

var homeBaseTables = sync.OnceValues(func() ([]string, error) {
	dbCfg, err := database.ConfigFromEnvironment()
	if err != nil {
		return nil, err
	}
	source, err := database.OpenWithConfig(dbCfg)
	if err != nil {
		return nil, err
	}
	defer source.Close() //lint:ignore error-swallow test schema lookup read completed
	rows, err := source.QueryContext(context.Background(), "SELECT table_name FROM information_schema.tables WHERE table_schema = DATABASE() AND table_type = 'BASE TABLE'")
	if err != nil {
		return nil, err
	}
	defer rows.Close() //lint:ignore error-swallow test schema lookup read completed
	var tables []string
	for rows.Next() {
		var table string
		if err := rows.Scan(&table); err != nil {
			return nil, err
		}
		tables = append(tables, table)
	}
	return tables, rows.Err()
})

// BuildHouse checks town capacity, so it needs a dedicated database.
func homeIsolatedDB(t *testing.T) *sql.DB {
	t.Helper()
	if os.Getenv("PARTY2_DB_DSN") == "" {
		t.Skip("PARTY2_DB_DSN is not configured")
	}
	// Estate reclamation traverses the full schema, unlike subset-based fixtures.
	tables, err := homeBaseTables()
	if err != nil {
		t.Fatal(err)
	}
	return database.CreateTestDatabase(t, tables...)
}

func TestHomeServiceIntegration(t *testing.T) {
	t.Parallel()
	db := homeIsolatedDB(t)

	ctx := context.Background()

	var fkChecks int
	if err := db.QueryRowContext(ctx, "SELECT @@FOREIGN_KEY_CHECKS").Scan(&fkChecks); err != nil || fkChecks != 1 {
		t.Fatalf("foreign key checks must be enabled in the test body: value=%d err=%v", fkChecks, err)
	}

	char1, err := database.CreateTestCharacter(ctx, db, "HomeIntegrationHero1")
	if err != nil {
		t.Fatal(err)
	}
	char2, err := database.CreateTestCharacter(ctx, db, "HomeIntegrationHero2")
	if err != nil {
		t.Fatal(err)
	}

	homeRepo, err := database.NewHomeRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	charRepo, err := database.NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	invRepo, err := database.NewInventoryRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	txProvider := database.NewTransactionProvider(db)
	eco, err := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(txProvider))
	if err != nil {
		t.Fatal(err)
	}
	monsterRepo, err := database.NewMonsterRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	svc, err := home.NewService(
		homeRepo,
		charRepo,
		home.WithCharacterUpdater(charRepo),
		home.WithEconomy(eco),
	)
	if err != nil {
		t.Fatal(err)
	}
	svc.SetHomePetReader(&testPetAdapter{repo: monsterRepo})

	_ = monsterRepo.Save(ctx, monster.MonsterInstance{
		ID:          "inst-pet-1",
		CharacterID: char1.ID,
		MonsterID:   "m001",
		CustomName:  "ポチ",
		Location:    "home",
	})

	// 1. Visit & View
	view, err := svc.GetHomeView(ctx, char1.ID, char2.ID, char2.PlayerID)
	if err != nil {
		t.Fatalf("GetHomeView failed: %v", err)
	}
	if view.Owner.ID != char1.ID {
		t.Errorf("expected owner ID %s, got %s", char1.ID, view.Owner.ID)
	}

	// 2. Character color

	if _, err := svc.SetCharacterColor(ctx, char1.ID, "#123456"); err != nil {
		t.Fatalf("SetCharacterColor failed: %v", err)
	}

	// 3. Letters
	letter, err := svc.SendLetter(ctx, char2.ID, char1.ID, "Nice house!")
	if err != nil {
		t.Fatalf("SendLetter failed: %v", err)
	}

	unread, err := svc.GetUnreadLetterCount(ctx, char1.ID)
	if err != nil || unread != 1 {
		t.Errorf("expected 1 unread, got %d, err=%v", unread, err)
	}

	err = svc.ReadLetter(ctx, letter.ID, char1.ID)
	if err != nil {
		t.Fatalf("ReadLetter failed: %v", err)
	}

	// 4. Companion phrases
	phrase, err := svc.TeachCompanionPhrase(ctx, char1.ID, "いらっしゃい！")
	if err != nil {
		t.Fatalf("TeachCompanionPhrase failed: %v", err)
	}

	talk, err := svc.TalkToCompanion(ctx, char1.ID)
	if err != nil || talk.Phrase != "いらっしゃい！" || talk.PetName != "ポチ" {
		t.Errorf("expected 'いらっしゃい！' from 'ポチ', got %+v, err=%v", talk, err)
	}

	if _, err = svc.ForgetCompanionPhrase(ctx, phrase.ID, char1.ID); err != nil {
		t.Fatalf("ForgetCompanionPhrase failed: %v", err)
	}

	// An evicted phrase is never spoken.
	svc.SetCompanionPhraseLimit(1)
	for _, taught := range []string{"ふるい", "あたらしい"} {
		if _, err := svc.TeachCompanionPhrase(ctx, char1.ID, taught); err != nil {
			t.Fatalf("TeachCompanionPhrase(%s) failed: %v", taught, err)
		}
	}
	for range 20 {
		talk, err := svc.TalkToCompanion(ctx, char1.ID)
		if err != nil || talk.Phrase != "あたらしい" {
			t.Fatalf("expected only the retained phrase, got %+v, err=%v", talk, err)
		}
	}

	t.Run("delivery flag rearming", func(t *testing.T) {
		for range 2 {
			if err := svc.AddDeliveryFlag(ctx, char1.ID, "money_transfer", "flag"); err != nil {
				t.Fatal(err)
			}
		}
		notices, err := svc.ListDeliveryNotices(ctx, char1.ID, true)
		if err != nil || len(notices) != 1 {
			t.Fatalf("deduplicated flag = %+v, %v", notices, err)
		}
		if err := svc.ClearDeliveryNotices(ctx, char1.ID, []string{notices[0].ID}); err != nil {
			t.Fatal(err)
		}
		if err := svc.AddDeliveryFlag(ctx, char1.ID, "money_transfer", "flag"); err != nil {
			t.Fatal(err)
		}
		notices, err = svc.ListDeliveryNotices(ctx, char1.ID, true)
		if err != nil || len(notices) != 1 {
			t.Fatalf("rearmed flag = %+v, %v", notices, err)
		}
		older, newer := id.New(), id.New()
		for _, notice := range []home.DeliveryNotice{
			{ID: older, CharacterID: char1.ID, NoticeType: "item_transfer", Message: "older", CreatedAt: notices[0].CreatedAt.Add(-time.Hour)},
			{ID: newer, CharacterID: char1.ID, NoticeType: "item_transfer", Message: "newer", CreatedAt: notices[0].CreatedAt.Add(time.Hour)},
		} {
			if err := homeRepo.AddDeliveryNotice(ctx, notice); err != nil {
				t.Fatal(err)
			}
		}
		notices, err = svc.ListDeliveryNotices(ctx, char1.ID, true)
		if err != nil || len(notices) != 3 || notices[0].ID != newer || notices[2].ID != older {
			t.Fatalf("notice order = %+v, %v", notices, err)
		}
	})

	// 5. Town House Estate (メケメケ村: 500G)
	char1.Money = 1000
	if err := charRepo.Update(ctx, char1); err != nil {
		t.Fatal(err)
	}

	buildRes, err := svc.BuildHouse(ctx, char1.ID, "town1", "001")
	if err != nil {
		t.Fatalf("BuildHouse failed: %v", err)
	}
	if buildRes.TownID != "town1" || buildRes.HouseStyle != "001" {
		t.Errorf("unexpected build result: %+v", buildRes)
	}

	// Town listing reads the owner's name through the join.
	houses, err := svc.ListTownHouses(ctx, "town1")
	if err != nil {
		t.Fatalf("ListTownHouses failed: %v", err)
	}
	if !slices.ContainsFunc(houses, func(h home.TownHouse) bool { return h.CharacterID == char1.ID && h.OwnerName == char1.Name }) {
		t.Errorf("town1 houses %+v miss %s", houses, char1.Name)
	}
}

type testPetAdapter struct {
	repo *database.MonsterRepository
}

func (a *testPetAdapter) ListHomePets(ctx context.Context, characterID string) ([]home.HomePet, error) {
	monsters, err := a.repo.ListByCharacterIDAndLocation(ctx, characterID, "home")
	if err != nil {
		return nil, err
	}
	res := make([]home.HomePet, len(monsters))
	for i, m := range monsters {
		res[i] = home.HomePet{
			ID:         m.ID,
			CustomName: m.CustomName,
			MonsterID:  m.MonsterID,
		}
	}
	return res, nil
}

type testDepotManagerAdapter struct {
	repo *database.DepotRepository
}

func (a *testDepotManagerAdapter) FindByCharacterID(ctx context.Context, characterID string) (depot.Depot, error) {
	return a.repo.FindByCharacterID(ctx, characterID)
}

func (a *testDepotManagerAdapter) Consume(ctx context.Context, characterID, itemInstanceID string, quantity int) error {
	dp, err := a.repo.FindByCharacterIDForUpdate(ctx, characterID)
	if err != nil {
		return err
	}
	if _, err := dp.Consume(itemInstanceID, quantity); err != nil {
		return err
	}
	return a.repo.Save(ctx, dp)
}

func (a *testDepotManagerAdapter) AppendDeliveries(ctx context.Context, characterID string, items []coreitem.Instance) error {
	dp, err := a.repo.FindByCharacterIDForUpdate(ctx, characterID)
	if err != nil {
		return err
	}
	for _, inst := range items {
		dp.AppendDelivery(inst)
	}
	return a.repo.Save(ctx, dp)
}

func (a *testDepotManagerAdapter) ConsumeOne(ctx context.Context, characterID, itemInstanceID string) error {
	return a.Consume(ctx, characterID, itemInstanceID, 1)
}

func TestHomeItemUsage_Integration(t *testing.T) {
	t.Parallel()
	db := database.OpenTestDB(t)

	ctx := context.Background()

	char, err := database.CreateTestCharacter(ctx, db, "HomeItemHero")
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, db, char)
	invSeedID := "inv-seed-" + char.ID[:8]
	depotSeedID := "depot-seed-" + char.ID[:8]

	homeRepo, err := database.NewHomeRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	charRepo, err := database.NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	invRepo, err := database.NewInventoryRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	depotRepo, err := database.NewDepotRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	txProvider := database.NewTransactionProvider(db)
	eco, err := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(txProvider))
	if err != nil {
		t.Fatal(err)
	}
	invService, err := inventory.NewService(invRepo)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := coreitem.InitialCatalog()
	if err != nil {
		t.Fatal(err)
	}
	depotAdapter := &testDepotManagerAdapter{repo: depotRepo}

	svc, err := home.NewService(
		homeRepo,
		charRepo,
		home.WithEconomy(eco),
		home.WithInventoryManager(invService),
		home.WithDepotManager(depotAdapter),
		home.WithItemCatalog(cat),
	)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Inventory seed consumption (item-018: 力の種 -> Attack increase)
	initialAttack := char.Stats.Attack
	inv, err := invRepo.FindByCharacterID(ctx, char.ID)
	if err != nil {
		inv, _ = coreinventory.New(char.ID)
	}
	if err := inv.Add(coreitem.Instance{ID: invSeedID, DefinitionID: "item-018", Quantity: 1}); err != nil {
		t.Fatal(err)
	}
	if err := invRepo.Save(ctx, inv); err != nil {
		t.Fatal(err)
	}

	resInv, err := svc.UseHomeItem(ctx, char.ID, invSeedID, "inventory")
	if err != nil {
		t.Fatalf("UseHomeItem inventory failed: %v", err)
	}
	if !resInv.Consumed || resInv.Action != "consumed" {
		t.Fatalf("expected consumed action, got %+v", resInv)
	}

	// Verify persistence directly from repositories
	reloadedChar, err := charRepo.FindByID(ctx, char.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reloadedChar.Stats.Attack <= initialAttack {
		t.Errorf("expected attack to increase from %d, got %d", initialAttack, reloadedChar.Stats.Attack)
	}

	reloadedInv, err := invRepo.FindByCharacterID(ctx, char.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, found := reloadedInv.Find(invSeedID); found {
		t.Errorf("expected inv-seed-1 to be deleted from inventory")
	}

	// 2. Depot seed consumption (item-019: 守りの種 -> Defense increase)
	initialDefense := reloadedChar.Stats.Defense
	dp, err := depotRepo.FindByCharacterID(ctx, char.ID)
	if err != nil {
		dp, _ = depot.NewDepotWithCapacity(char.ID, 0, 0, 0)
	}
	dp.Items = append(dp.Items, coreitem.Instance{ID: depotSeedID, DefinitionID: "item-019", Quantity: 1})
	if err := depotRepo.Save(ctx, dp); err != nil {
		t.Fatal(err)
	}

	resDepot, err := svc.UseHomeItem(ctx, char.ID, depotSeedID, "depot")
	if err != nil {
		t.Fatalf("UseHomeItem depot failed: %v", err)
	}
	if !resDepot.Consumed || resDepot.Action != "consumed" {
		t.Fatalf("expected consumed action, got %+v", resDepot)
	}

	// Verify persistence in depot
	reloadedCharAfterDepot, err := charRepo.FindByID(ctx, char.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reloadedCharAfterDepot.Stats.Defense <= initialDefense {
		t.Errorf("expected defense to increase from %d, got %d", initialDefense, reloadedCharAfterDepot.Stats.Defense)
	}

	reloadedDepot, err := depotRepo.FindByCharacterID(ctx, char.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range reloadedDepot.Items {
		if it.ID == depotSeedID {
			t.Errorf("expected depot-seed-1 to be removed from depot")
		}
	}
}

func TestHomeItemUsage_ConcurrentStress(t *testing.T) {
	t.Parallel()
	db := database.OpenTestDB(t)

	ctx := context.Background()

	char, err := database.CreateTestCharacter(ctx, db, "HomeStressHero")
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, db, char)

	homeRepo, err := database.NewHomeRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	charRepo, err := database.NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	invRepo, err := database.NewInventoryRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	depotRepo, err := database.NewDepotRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	txProvider := database.NewTransactionProvider(db)
	eco, err := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(txProvider))
	if err != nil {
		t.Fatal(err)
	}
	invService, err := inventory.NewService(invRepo)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := coreitem.InitialCatalog()
	if err != nil {
		t.Fatal(err)
	}
	depotAdapter := &testDepotManagerAdapter{repo: depotRepo}

	svc, err := home.NewService(
		homeRepo,
		charRepo,
		home.WithEconomy(eco),
		home.WithInventoryManager(invService),
		home.WithDepotManager(depotAdapter),
		home.WithItemCatalog(cat),
	)
	if err != nil {
		t.Fatal(err)
	}

	// The inventory calls race to consume a single held seed.
	inv, _ := coreinventory.New(char.ID)
	seed := coreitem.Instance{ID: id.New(), DefinitionID: "item-018", Quantity: 1}
	if err := inv.Add(seed); err != nil {
		t.Fatal(err)
	}
	if err := invRepo.Save(ctx, inv); err != nil {
		t.Fatal(err)
	}

	// Prepare 15 depot seed items (item-019: 守りの種)
	dp, _ := depot.NewDepotWithCapacity(char.ID, 0, 0, 0)
	for i := 0; i < 15; i++ {
		dp.Items = append(dp.Items, coreitem.Instance{
			ID:           fmt.Sprintf("stress-depot-seed-%s-%d", char.ID[:8], i),
			DefinitionID: "item-019",
			Quantity:     1,
		})
	}
	if err := depotRepo.Save(ctx, dp); err != nil {
		t.Fatal(err)
	}

	// Concurrency test: 30 workers attempt concurrent item usages (mixed inventory and depot)
	cfg := testutil.ConcurrencyStressConfig{
		Workers:      10,
		OpsPerWorker: 3,
	}

	var opCounter int64
	var inventorySuccesses int64
	var depotSuccesses int64

	stressRes := testutil.RunConcurrentStressTest(t, cfg, func(workerID int, op int) error {
		curOp := atomic.AddInt64(&opCounter, 1) - 1
		var itemID string
		var source string
		if curOp < 15 {
			itemID = seed.ID
			source = "inventory"
		} else {
			itemID = fmt.Sprintf("stress-depot-seed-%s-%d", char.ID[:8], curOp-15)
			source = "depot"
		}

		res, err := svc.UseHomeItem(ctx, char.ID, itemID, source)
		if err != nil {
			if errors.Is(err, home.ErrItemNotFound) {
				return nil
			}
			return err
		}
		if res.Consumed {
			if source == "inventory" {
				atomic.AddInt64(&inventorySuccesses, 1)
			} else {
				atomic.AddInt64(&depotSuccesses, 1)
			}
		}
		return nil
	})

	if stressRes.Deadlocks > 0 {
		t.Fatalf("encountered %d deadlocks during concurrent home item usage", stressRes.Deadlocks)
	}

	// Verify database integrity
	finalChar, err := charRepo.FindByID(ctx, char.ID)
	if err != nil {
		t.Fatal(err)
	}
	if finalChar.Stats.Attack <= char.Stats.Attack {
		t.Errorf("expected attack to have increased after %d inventory seed consumptions", inventorySuccesses)
	}
	if finalChar.Stats.Defense <= char.Stats.Defense {
		t.Errorf("expected defense to have increased after %d depot seed consumptions", depotSuccesses)
	}

	finalInv, err := invRepo.FindByCharacterID(ctx, char.ID)
	if err != nil {
		t.Fatal(err)
	}
	if inventorySuccesses != 1 || len(finalInv.Items) != 0 {
		t.Errorf("expected the held seed to be consumed once, got %d successes and inventory %+v", inventorySuccesses, finalInv.Items)
	}

	finalDepot, err := depotRepo.FindByCharacterID(ctx, char.ID)
	if err != nil {
		t.Fatal(err)
	}
	expectedDepotRemaining := 15 - int(depotSuccesses)
	if len(finalDepot.Items) != expectedDepotRemaining {
		t.Errorf("expected %d depot items remaining, got %d", expectedDepotRemaining, len(finalDepot.Items))
	}
}
