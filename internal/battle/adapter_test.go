package battle_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"sync"
	"testing"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreequipment "github.com/witchcraze/party2re/internal/core/equipment"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/core/random"
	"github.com/witchcraze/party2re/internal/customskill"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/economy"
)

// --- Mock Implementations ---

type mockCharRepo struct {
	mu         sync.Mutex
	characters map[string]corecharacter.Character
	lockOrder  []string
}

func newMockCharRepo() *mockCharRepo {
	return &mockCharRepo{characters: make(map[string]corecharacter.Character)}
}

func (m *mockCharRepo) FindByID(_ context.Context, id string) (corecharacter.Character, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.characters[id]
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return c, nil
}

func (m *mockCharRepo) FindByIDForUpdate(_ context.Context, id string) (corecharacter.Character, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lockOrder = append(m.lockOrder, "char:"+id)
	c, ok := m.characters[id]
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return c, nil
}

func (m *mockCharRepo) Update(_ context.Context, character corecharacter.Character) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.characters[character.ID] = character
	return nil
}

type mockInvRepo struct {
	mu          sync.Mutex
	inventories map[string]coreinventory.Inventory
	lockOrder   []string
}

func newMockInvRepo() *mockInvRepo {
	return &mockInvRepo{inventories: make(map[string]coreinventory.Inventory)}
}

func (m *mockInvRepo) FindByCharacterID(_ context.Context, characterID string) (coreinventory.Inventory, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	inv, ok := m.inventories[characterID]
	if !ok {
		inv, _ = coreinventory.New(characterID)
	}
	return inv, nil
}

func (m *mockInvRepo) FindByCharacterIDForUpdate(_ context.Context, characterID string) (coreinventory.Inventory, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lockOrder = append(m.lockOrder, "inv:"+characterID)
	inv, ok := m.inventories[characterID]
	if !ok {
		inv, _ = coreinventory.New(characterID)
	}
	return inv, nil
}

func (m *mockInvRepo) Save(_ context.Context, inventory coreinventory.Inventory) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.inventories[inventory.CharacterID] = inventory
	return nil
}

type mockEquipRepo struct {
	mu         sync.Mutex
	equipments map[string]coreequipment.Equipment
}

func newMockEquipRepo() *mockEquipRepo {
	return &mockEquipRepo{equipments: make(map[string]coreequipment.Equipment)}
}

func (m *mockEquipRepo) FindByCharacterID(_ context.Context, characterID string) (coreequipment.Equipment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	eq, ok := m.equipments[characterID]
	if !ok {
		eq, _ = coreequipment.New(characterID)
	}
	return eq, nil
}

func (m *mockEquipRepo) Save(_ context.Context, value coreequipment.Equipment) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.equipments[value.CharacterID] = value
	return nil
}

type mockDepotRepo struct {
	mu        sync.Mutex
	depots    map[string]depot.Depot
	lockOrder []string
}

func newMockDepotRepo() *mockDepotRepo {
	return &mockDepotRepo{depots: make(map[string]depot.Depot)}
}

func (m *mockDepotRepo) FindByCharacterID(_ context.Context, characterID string) (depot.Depot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.depots[characterID]
	if !ok {
		return depot.Depot{}, depot.ErrNotFound
	}
	return d, nil
}

func (m *mockDepotRepo) FindByCharacterIDForUpdate(_ context.Context, characterID string) (depot.Depot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lockOrder = append(m.lockOrder, "depot:"+characterID)
	d, ok := m.depots[characterID]
	if !ok {
		return depot.Depot{}, depot.ErrNotFound
	}
	return d, nil
}

func (m *mockDepotRepo) Save(_ context.Context, value depot.Depot) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.depots[value.CharacterID] = value
	return nil
}

type mockJobProvider map[string]job.Definition

func (m mockJobProvider) FindByID(id string) (job.Definition, error) {
	d, ok := m[id]
	if !ok {
		return job.Definition{}, job.ErrInvalidDefinition
	}
	return d, nil
}

type mockCustomSkillRepo map[string]*customskill.CustomSkill

func (m mockCustomSkillRepo) FindCustomSkill(_ context.Context, characterID string) (*customskill.CustomSkill, error) {
	return m[characterID], nil
}

type mockTxProvider struct {
	mu sync.Mutex
}

func (m *mockTxProvider) RunInTx(ctx context.Context, fn func(context.Context) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return fn(ctx)
}

type fixedRNG struct {
	random.Generator
	val int
}

func (f fixedRNG) Intn(n int) int { return f.val % n }

// --- Unit Tests ---

func TestBuildParticipant(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()
	equipRepo := newMockEquipRepo()

	char := corecharacter.Character{
		ID:    "char-hero",
		Name:  "勇者アレル",
		JobID: "job-pharaoh",
		SP:    50,
		Stats: corecharacter.Stats{
			HP:      0, // Zero current HP -> should fallback to MaxHP
			MaxHP:   120,
			MP:      40,
			MaxMP:   40,
			Attack:  35,
			Defense: 25,
			Agility: 18,
		},
	}
	_ = charRepo.Update(ctx, char)

	svc := newService(t,
		battle.WithCharacterRepository(charRepo),
		battle.WithInventoryRepository(invRepo),
		battle.WithEquipmentRepository(equipRepo),
	)

	part, err := svc.BuildParticipant(ctx, "char-hero")
	if err != nil {
		t.Fatalf("BuildParticipant failed: %v", err)
	}

	// 1. HP fallback validation
	if part.HP != 120 {
		t.Errorf("part.HP = %d, want 120 (fallback to MaxHP)", part.HP)
	}
	if part.Attack != 35 || part.Defense != 25 || part.Agility != 18 {
		t.Errorf("part stats mismatch: atk=%d, def=%d, agi=%d", part.Attack, part.Defense, part.Agility)
	}

	if !slices.Contains(part.Abilities, "pharaoh") {
		t.Errorf("pharaoh ability missing: %v", part.Abilities)
	}

	for _, tc := range []struct {
		definitionID string
		ability      string
	}{
		{battle.ItemToukiShield, "touki_shield"},
		{battle.ItemDokuroAmulet, "dokuro_amulet"},
		{battle.ItemCursedTalisman, "cursed_revive"},
		{"item-001", ""},
	} {
		t.Run(tc.definitionID, func(t *testing.T) {
			inv, _ := coreinventory.New(char.ID)
			held, _ := coreitem.NewInstance(tc.definitionID, 1)
			if err := inv.Add(held); err != nil {
				t.Fatal(err)
			}
			if err := invRepo.Save(ctx, inv); err != nil {
				t.Fatal(err)
			}
			part, err := svc.BuildParticipant(ctx, char.ID)
			if err != nil {
				t.Fatal(err)
			}
			if tc.ability != "" && !slices.Contains(part.Abilities, tc.ability) {
				t.Errorf("%s ability missing: %v", tc.ability, part.Abilities)
			}
		})
	}
}

func TestBuildParticipant_EquipmentStats(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()
	equipRepo := newMockEquipRepo()

	char := corecharacter.Character{
		ID:        "char-warrior",
		Name:      "戦士ライアン",
		OverLevel: true,
		Stats: corecharacter.Stats{
			HP:      100,
			MaxHP:   100,
			Attack:  30,
			Defense: 20,
			Agility: 25,
		},
	}
	_ = charRepo.Update(ctx, char)

	inv, _ := coreinventory.New("char-warrior")
	// weapon-08: 銅の剣 (atk +14, wt 9)
	sword, _ := coreitem.NewInstance("weapon-08", 1)
	// armor-07: 鎖かたびら (def +24, wt 8)
	armor, _ := coreitem.NewInstance("armor-07", 1)
	// item-122: 力の指輪 (atk +20)
	ring, _ := coreitem.NewInstance("item-122", 1)

	_ = inv.Add(sword)
	_ = inv.Add(armor)
	_ = inv.Add(ring)
	_ = invRepo.Save(ctx, inv)

	equip, _ := coreequipment.New("char-warrior")
	equip.Slots[coreitem.SlotMainHand] = sword.ID
	equip.Slots[coreitem.SlotBody] = armor.ID
	equip.Slots[coreitem.SlotAccessory] = ring.ID
	_ = equipRepo.Save(ctx, equip)

	svc := newService(t,
		battle.WithCharacterRepository(charRepo),
		battle.WithInventoryRepository(invRepo),
		battle.WithEquipmentRepository(equipRepo),
	)

	part, err := svc.BuildParticipant(ctx, "char-warrior")
	if err != nil {
		t.Fatalf("BuildParticipant failed: %v", err)
	}

	// Entry row uses plain table weapon and armor values (quest.cgi:1182-1188);
	// kind-3 accessories (ring) apply only on reset_status.
	// Attack = 30 + 14 (sword) = 44
	// Defense = 20 + 24 (armor) = 44
	// Agility = 25 - 9 (sword) - 8 (armor) = 8
	if part.Attack != 44 {
		t.Errorf("part.Attack = %d, want 44", part.Attack)
	}
	if part.Defense != 44 {
		t.Errorf("part.Defense = %d, want 44", part.Defense)
	}
	if part.Agility != 8 {
		t.Errorf("part.Agility = %d, want 8", part.Agility)
	}
	if part.BaseStats != (corebattle.BattleBaseStats{Attack: 30, Defense: 20, Agility: 25}) || !part.OverLevel {
		t.Fatalf("equipment replaced immutable battle baselines: %+v", part)
	}
	if part.Gear == nil || part.Gear.ArmorDefense != 24 || part.Gear.WeaponWeight != 9 || part.Gear.ArmorWeight != 8 || part.Gear.WeaponID != "weapon-08" || part.Gear.ArmorID != "armor-07" || part.Gear.AccessoryID != "item-122" {
		t.Fatalf("evaluated gear terms lost: %+v", part.Gear)
	}
}

func TestBuildParticipantWithCurrentHP(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharRepo()
	char := corecharacter.Character{
		ID:   "char-hp-test",
		Name: "テストキャラ",
		Stats: corecharacter.Stats{
			HP:    100,
			MaxHP: 100,
		},
	}
	_ = charRepo.Update(ctx, char)

	svc := newService(t, battle.WithCharacterRepository(charRepo))
	part, err := svc.BuildParticipantWithCurrentHP(ctx, "char-hp-test", 42)
	if err != nil {
		t.Fatalf("BuildParticipantWithCurrentHP failed: %v", err)
	}
	if part.HP != 42 {
		t.Errorf("part.HP = %d, want 42", part.HP)
	}
}

func TestApplyPostBattleResult_SingleCharacterWithRunner(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()
	equipRepo := newMockEquipRepo()
	depotRepo := newMockDepotRepo()

	char := corecharacter.Character{
		ID:         "char-1",
		Name:       "ソロ勇者",
		JobID:      "job-warrior",
		Money:      1000,
		Level:      1,
		Experience: 0,
		JobLevel:   1,
		Stats: corecharacter.Stats{
			HP:      100,
			MaxHP:   100,
			MP:      50,
			MaxMP:   50,
			Attack:  20,
			Defense: 10,
		},
	}
	_ = charRepo.Update(ctx, char)

	// Inventory has an equipped prayer ring.
	inv, _ := coreinventory.New("char-1")
	pRing, _ := coreitem.NewInstance(battle.ItemPrayerRing, 1)
	if err := inv.Add(pRing); err != nil {
		t.Fatal(err)
	}
	_ = invRepo.Save(ctx, inv)

	equip, _ := coreequipment.New("char-1")
	equip.Slots[coreitem.SlotAccessory] = pRing.ID
	_ = equipRepo.Save(ctx, equip)

	jobDef := job.Definition{ID: "job-warrior", Name: "戦士", HPGrowth: 10, MPGrowth: 5, AttackGrowth: 3, DefenseGrowth: 3, AgilityGrowth: 2, CMPTier: 1, RequiredGender: "unspecified"}
	jobProv := mockJobProvider{"job-warrior": jobDef}

	txProv := &mockTxProvider{}
	txRunner, _ := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(txProv))

	svc := newService(t,
		battle.WithCharacterRepository(charRepo),
		battle.WithInventoryRepository(invRepo),
		battle.WithEquipmentRepository(equipRepo),
		battle.WithDepotRepository(depotRepo),
		battle.WithJobDefinitionProvider(jobProv),
		battle.WithTransactionRunner(txRunner),
		battle.WithRandomSource(fixedFloatRNG{}),
	)

	battleRes := corebattle.PartyBattleResult{
		Outcome: corebattle.OutcomeWin,
		RemainingHP: map[string]int{
			"char-1": 65,
		},
		RemainingMP: map[string]int{
			"char-1": 40,
		},
		ConsumedItems: map[string][]corebattle.ConsumedItem{
			"char-1": {
				{ID: battle.ItemPrayerRing, InstanceID: pRing.ID, Quantity: 1},
			},
		},
		TotalReward: corebattle.Reward{
			Experience: 50,
			Currency:   300,
		},
	}

	req := battle.ApplyPostBattleRequest{
		CharacterIDs:   []string{"char-1"},
		BattleResult:   battleRes,
		RecipientDrops: map[string][]string{"char-1": {"item-drop-tool", "weapon-01"}},
	}

	resp, err := svc.ApplyPostBattleResult(ctx, req)
	if err != nil {
		t.Fatalf("ApplyPostBattleResult failed: %v", err)
	}

	// 1. Verify character resources & stats
	savedChar, _ := charRepo.FindByID(ctx, "char-1")
	if savedChar.Stats.HP != 65 {
		t.Errorf("savedChar HP = %d, want 65", savedChar.Stats.HP)
	}
	if savedChar.Stats.MP != 40 {
		t.Errorf("savedChar MP = %d, want 40", savedChar.Stats.MP)
	}
	if savedChar.Money != 1300 {
		t.Errorf("savedChar Money = %d, want 1300", savedChar.Money)
	}
	if savedChar.Experience != 50 {
		t.Errorf("savedChar Experience = %d, want 50", savedChar.Experience)
	}

	// 2. Verify consumed items from inventory
	savedInv, _ := invRepo.FindByCharacterID(ctx, "char-1")
	_, ringFound := savedInv.Find(pRing.ID)
	if ringFound {
		t.Errorf("expected prayer ring to be consumed and removed from inventory")
	}

	// 3. Verify prayer ring unequipped
	savedEquip, _ := equipRepo.FindByCharacterID(ctx, "char-1")
	if _, equipped := savedEquip.Equipped(coreitem.SlotAccessory); equipped {
		t.Errorf("expected prayer ring to be unequipped from accessory slot")
	}

	// 4. Verify drops routing: one to inventory, one to depot
	if len(resp.InventoryDrops["char-1"]) != 1 {
		t.Errorf("expected 1 inventory drop, got %d", len(resp.InventoryDrops["char-1"]))
	}
	if len(resp.DepotDeliveries["char-1"]) != 1 {
		t.Errorf("expected 1 depot delivery, got %d", len(resp.DepotDeliveries["char-1"]))
	}

	savedDepot, err := depotRepo.FindByCharacterID(ctx, "char-1")
	if err != nil {
		t.Fatalf("depot not found: %v", err)
	}
	if len(savedDepot.Items) != 1 || savedDepot.Items[0].DefinitionID != "weapon-01" {
		t.Errorf("depot items mismatch: %+v", savedDepot.Items)
	}
}

func TestApplyPostBattleResult_MultiCharacterPartyWithProvider(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()
	equipRepo := newMockEquipRepo()
	depotRepo := newMockDepotRepo()
	txProv := &mockTxProvider{}

	charIDs := []string{"char-gamma", "char-alpha", "char-beta"}
	for _, id := range charIDs {
		c := corecharacter.Character{
			ID:       id,
			Name:     id,
			Money:    500,
			Level:    1,
			JobLevel: 1,
			Stats: corecharacter.Stats{
				HP:    100,
				MaxHP: 100,
				MP:    30,
				MaxMP: 30,
			},
		}
		_ = charRepo.Update(ctx, c)

		inv, _ := coreinventory.New(id)
		herb, _ := coreitem.NewInstance("item-001", 1)
		_ = inv.Add(herb)
		_ = invRepo.Save(ctx, inv)
	}

	svc := newService(t,
		battle.WithCharacterRepository(charRepo),
		battle.WithInventoryRepository(invRepo),
		battle.WithEquipmentRepository(equipRepo),
		battle.WithDepotRepository(depotRepo),
		battle.WithTransactionProvider(txProv),
	)

	battleRes := corebattle.PartyBattleResult{
		Outcome: corebattle.OutcomeWin,
		RemainingHP: map[string]int{
			"char-alpha": 80,
			"char-beta":  0, // Fallen member -> persists HP 0
			"char-gamma": 45,
		},
		RemainingMP: map[string]int{
			"char-alpha": 25,
			"char-beta":  10,
			"char-gamma": 20,
		},
		ConsumedItems: map[string][]corebattle.ConsumedItem{
			"char-alpha": {{ID: "item-001", Quantity: 1}},
		},
		TotalReward: corebattle.Reward{
			Experience: 100,
			Currency:   600,
		},
	}

	req := battle.ApplyPostBattleRequest{
		CharacterIDs: charIDs,
		BattleResult: battleRes,
		RecipientDrops: map[string][]string{
			"char-alpha": {"item-drop-rare"},
			"char-beta":  {"item-drop-rare"},
			"char-gamma": {"item-drop-rare"},
		},
	}

	resp, err := svc.ApplyPostBattleResult(ctx, req)
	if err != nil {
		t.Fatalf("ApplyPostBattleResult failed: %v", err)
	}

	// 1. Verify lock order: must be lexicographically ascending for Rank 2: char-alpha, char-beta, char-gamma
	expectedCharLocks := []string{"char:char-alpha", "char:char-beta", "char:char-gamma"}
	if len(charRepo.lockOrder) != 3 {
		t.Fatalf("expected 3 char locks, got %d: %v", len(charRepo.lockOrder), charRepo.lockOrder)
	}
	for i := range expectedCharLocks {
		if charRepo.lockOrder[i] != expectedCharLocks[i] {
			t.Errorf("char lock order[%d] = %s, want %s", i, charRepo.lockOrder[i], expectedCharLocks[i])
		}
	}

	// 2. Verify fallen member (char-beta) persists with HP = 0
	cBeta, _ := charRepo.FindByID(ctx, "char-beta")
	if cBeta.Stats.HP != 0 {
		t.Errorf("cBeta HP = %d, want 0", cBeta.Stats.HP)
	}
	if cBeta.Money != 1100 { // 500 + 600
		t.Errorf("cBeta Money = %d, want 1100", cBeta.Money)
	}

	// 3. Verify surviving member (char-alpha) HP = 80, consumed herb and received item-drop-rare into inventory
	cAlpha, _ := charRepo.FindByID(ctx, "char-alpha")
	if cAlpha.Stats.HP != 80 {
		t.Errorf("cAlpha HP = %d, want 80", cAlpha.Stats.HP)
	}
	invAlpha, _ := invRepo.FindByCharacterID(ctx, "char-alpha")
	if len(invAlpha.Items) != 1 || invAlpha.Items[0].DefinitionID != "item-drop-rare" {
		t.Errorf("expected char-alpha inventory to have item-drop-rare, got: %+v", invAlpha.Items)
	}

	// 4. Verify depot deliveries occurred for characters whose inventory remained full (char-beta, char-gamma)
	for _, id := range []string{"char-beta", "char-gamma"} {
		dep, err := depotRepo.FindByCharacterID(ctx, id)
		if err != nil {
			t.Errorf("depot not created for %s: %v", id, err)
			continue
		}
		if len(dep.Items) != 1 || dep.Items[0].DefinitionID != "item-drop-rare" {
			t.Errorf("expected item-drop-rare in %s depot, got: %+v", id, dep.Items)
		}
	}

	if len(resp.UpdatedCharacters) != 3 {
		t.Errorf("expected 3 updated characters in response, got %d", len(resp.UpdatedCharacters))
	}
}

func TestApplyPostBattleResult_DeadlockFreeConcurrency(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()
	equipRepo := newMockEquipRepo()
	depotRepo := newMockDepotRepo()
	txProv := &mockTxProvider{}

	for i := 1; i <= 6; i++ {
		id := "hero-" + string(rune('A'+i-1))
		c := corecharacter.Character{
			ID:       id,
			Name:     id,
			Money:    1000,
			Level:    1,
			JobLevel: 1,
			Stats: corecharacter.Stats{
				HP:    100,
				MaxHP: 100,
			},
		}
		_ = charRepo.Update(ctx, c)
		inv, _ := coreinventory.New(id)
		_ = invRepo.Save(ctx, inv)
	}

	svc := newService(t,
		battle.WithCharacterRepository(charRepo),
		battle.WithInventoryRepository(invRepo),
		battle.WithEquipmentRepository(equipRepo),
		battle.WithDepotRepository(depotRepo),
		battle.WithTransactionProvider(txProv),
	)

	// Run concurrent calls with reversed character ID orders to ensure strict sorting prevents deadlock
	var wg sync.WaitGroup
	errCh := make(chan error, 20)

	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			var ids []string
			if idx%2 == 0 {
				ids = []string{"hero-D", "hero-B", "hero-A"}
			} else {
				ids = []string{"hero-A", "hero-C", "hero-B"}
			}

			req := battle.ApplyPostBattleRequest{
				CharacterIDs: ids,
				BattleResult: corebattle.PartyBattleResult{
					Outcome: corebattle.OutcomeWin,
					TotalReward: corebattle.Reward{
						Currency: 50,
					},
				},
			}
			if _, err := svc.ApplyPostBattleResult(ctx, req); err != nil {
				errCh <- err
			}
		}(i)
	}

	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Fatalf("concurrent battle result application encountered error: %v", err)
	}
}

func TestApplyPostBattleResult_CrystalRewards(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()
	svc := newService(t,
		battle.WithCharacterRepository(charRepo),
		battle.WithInventoryRepository(invRepo),
	)

	char := corecharacter.Character{
		ID:      "char-crystal",
		Stats:   corecharacter.Stats{HP: 100, MaxHP: 100},
		Crystal: 100,
	}
	_ = charRepo.Update(ctx, char)
	inv, _ := coreinventory.New("char-crystal")
	_ = invRepo.Save(ctx, inv)

	req := battle.ApplyPostBattleRequest{
		CharacterIDs: []string{"char-crystal"},
		BattleResult: corebattle.PartyBattleResult{
			Outcome: corebattle.OutcomeWin,
			TotalReward: corebattle.Reward{
				Crystals: 5,
			},
		},
	}

	resp, err := svc.ApplyPostBattleResult(ctx, req)
	if err != nil {
		t.Fatalf("ApplyPostBattleResult failed: %v", err)
	}

	if resp.GainedCrystals["char-crystal"] != 5 {
		t.Errorf("expected GainedCrystals = 5, got %d", resp.GainedCrystals["char-crystal"])
	}

	saved, _ := charRepo.FindByID(ctx, "char-crystal")
	if saved.Crystal != 105 {
		t.Errorf("expected character crystal 105, got %d", saved.Crystal)
	}

	// Test max clamping at 999,999
	saved.Crystal = 999998
	_ = charRepo.Update(ctx, saved)

	_, err = svc.ApplyPostBattleResult(ctx, req)
	if err != nil {
		t.Fatalf("ApplyPostBattleResult clamping run failed: %v", err)
	}

	savedClamped, _ := charRepo.FindByID(ctx, "char-crystal")
	if savedClamped.Crystal != 999999 {
		t.Errorf("expected character crystal clamped to 999999, got %d", savedClamped.Crystal)
	}
}

func TestApplyPostBattleResult_RejectsInvalidConsumedItems(t *testing.T) {
	ctx := context.Background()
	inst, err := coreitem.NewInstance(battle.ItemDokuroAmulet, 1)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name    string
		entry   corebattle.ConsumedItem
		wantErr error
	}{
		{"foreign instance", corebattle.ConsumedItem{ID: inst.DefinitionID, InstanceID: "foreign", Quantity: 1}, coreinventory.ErrItemNotFound},
		{"excess quantity", corebattle.ConsumedItem{ID: inst.DefinitionID, Quantity: 2}, coreinventory.ErrItemNotFound},
		{"zero quantity", corebattle.ConsumedItem{ID: inst.DefinitionID, Quantity: 0}, coreinventory.ErrInvalidQuantity},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			charRepo, invRepo, equipRepo := newMockCharRepo(), newMockInvRepo(), newMockEquipRepo()
			charRepo.characters["hero"] = corecharacter.Character{
				ID: "hero", Stats: corecharacter.Stats{HP: 100, MaxHP: 100, MP: 30, MaxMP: 50},
			}
			invRepo.inventories["hero"] = coreinventory.Inventory{CharacterID: "hero", Items: []coreitem.Instance{inst}}
			equipRepo.equipments["hero"] = coreequipment.Equipment{
				CharacterID: "hero", Slots: map[coreitem.Slot]string{coreitem.SlotAccessory: inst.ID},
			}
			txRunner, err := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(&mockTxProvider{}))
			if err != nil {
				t.Fatal(err)
			}
			svc := newService(t,
				battle.WithCharacterRepository(charRepo),
				battle.WithInventoryRepository(invRepo),
				battle.WithEquipmentRepository(equipRepo),
				battle.WithTransactionRunner(txRunner),
			)
			_, err = svc.ApplyPostBattleResult(ctx, battle.ApplyPostBattleRequest{
				CharacterIDs: []string{"hero"},
				BattleResult: corebattle.PartyBattleResult{
					Outcome:       corebattle.OutcomeWin,
					RemainingHP:   map[string]int{"hero": 5},
					ConsumedItems: map[string][]corebattle.ConsumedItem{"hero": {tc.entry}},
				},
			})
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("ApplyPostBattleResult(%+v) error = %v, want %v", tc.entry, err, tc.wantErr)
			}
			if !reflect.DeepEqual(invRepo.inventories["hero"].Items, []coreitem.Instance{inst}) {
				t.Fatalf("inventory mutated on rejection: %+v", invRepo.inventories["hero"].Items)
			}
			if equipRepo.equipments["hero"].Slots[coreitem.SlotAccessory] != inst.ID {
				t.Fatalf("equipment mutated on rejection: %+v", equipRepo.equipments["hero"].Slots)
			}
		})
	}
}
