package plantation_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/plantation"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

func TestNewServiceRequiresTransactionDependencies(t *testing.T) {
	itemDefs, err := coreitem.InitialCatalog()
	if err != nil {
		t.Fatal(err)
	}
	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()
	runner := txtest.NewEconomy(t, charRepo, invRepo, txtest.Passthrough{})
	if _, err := plantation.NewService(charRepo, invRepo, newMockDepotRepo(), newMockPlotRepo(), itemDefs, plantation.WithTransactionRunner(runner)); err == nil {
		t.Fatal("expected NewService without TransactionProvider to fail")
	}
	if _, err := plantation.NewService(charRepo, invRepo, newMockDepotRepo(), newMockPlotRepo(), itemDefs, plantation.WithTransactionProvider(txtest.Passthrough{})); err == nil {
		t.Fatal("expected NewService without TransactionRunner to fail")
	}
}

type mockRNG struct {
	values []int
	idx    int
}

func (m *mockRNG) Intn(n int) int {
	if len(m.values) == 0 {
		return 0
	}
	v := m.values[m.idx%len(m.values)]
	m.idx++
	if n <= 0 {
		return 0
	}
	return v % n
}

type mockCharRepo struct {
	chars map[string]corecharacter.Character
}

func newMockCharRepo() *mockCharRepo {
	return &mockCharRepo{chars: make(map[string]corecharacter.Character)}
}

func (m *mockCharRepo) FindByID(_ context.Context, id string) (corecharacter.Character, error) {
	c, ok := m.chars[id]
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return c, nil
}

func (m *mockCharRepo) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	return m.FindByID(ctx, id)
}

func (m *mockCharRepo) Update(_ context.Context, c corecharacter.Character) error {
	m.chars[c.ID] = c
	return nil
}

type mockInvRepo struct {
	invs map[string]coreinventory.Inventory
}

func newMockInvRepo() *mockInvRepo {
	return &mockInvRepo{invs: make(map[string]coreinventory.Inventory)}
}

func (m *mockInvRepo) FindByCharacterID(_ context.Context, characterID string) (coreinventory.Inventory, error) {
	inv, ok := m.invs[characterID]
	if !ok {
		return coreinventory.New(characterID)
	}
	return inv, nil
}

func (m *mockInvRepo) FindByCharacterIDForUpdate(ctx context.Context, characterID string) (coreinventory.Inventory, error) {
	return m.FindByCharacterID(ctx, characterID)
}

func (m *mockInvRepo) Save(_ context.Context, inv coreinventory.Inventory) error {
	m.invs[inv.CharacterID] = inv
	return nil
}

type mockDepotRepo struct {
	depots map[string]depot.Depot
}

func newMockDepotRepo() *mockDepotRepo {
	return &mockDepotRepo{depots: make(map[string]depot.Depot)}
}

func (m *mockDepotRepo) FindByCharacterID(_ context.Context, characterID string) (depot.Depot, error) {
	d, ok := m.depots[characterID]
	if !ok {
		dep, _ := depot.NewDepotWithCapacity(characterID, 0, 0, 0)
		dep.Capacity = 50
		return dep, nil
	}
	return d, nil
}

func (m *mockDepotRepo) FindByCharacterIDForUpdate(ctx context.Context, characterID string) (depot.Depot, error) {
	return m.FindByCharacterID(ctx, characterID)
}

func (m *mockDepotRepo) Save(_ context.Context, d depot.Depot) error {
	m.depots[d.CharacterID] = d
	return nil
}

type mockPlotRepo struct {
	plots map[string]plantation.Plot
}

func newMockPlotRepo() *mockPlotRepo {
	return &mockPlotRepo{plots: make(map[string]plantation.Plot)}
}

func (m *mockPlotRepo) GetPlot(_ context.Context, characterID string) (plantation.Plot, error) {
	p, ok := m.plots[characterID]
	if !ok {
		return plantation.Plot{}, plantation.ErrPlotNotFound
	}
	return p, nil
}

func (m *mockPlotRepo) GetPlotForUpdate(ctx context.Context, characterID string) (plantation.Plot, error) {
	return m.GetPlot(ctx, characterID)
}

func (m *mockPlotRepo) SavePlot(_ context.Context, p plantation.Plot) error {
	m.plots[p.CharacterID] = p
	return nil
}

func (m *mockPlotRepo) DeletePlot(_ context.Context, characterID string) error {
	delete(m.plots, characterID)
	return nil
}

func setupTestHarness(t *testing.T) (*plantation.Service, *mockCharRepo, *mockInvRepo, *mockDepotRepo, *mockPlotRepo) {
	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()
	depotRepo := newMockDepotRepo()
	plotRepo := newMockPlotRepo()

	itemDefs, err := coreitem.InitialCatalog()
	if err != nil {
		t.Fatalf("failed to load initial item catalog: %v", err)
	}

	fixedNow := time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC)
	txRunner := txtest.NewEconomy(t, charRepo, invRepo, txtest.Passthrough{})
	svc, err := plantation.NewService(
		charRepo,
		invRepo,
		depotRepo,
		plotRepo,
		itemDefs,
		plantation.WithTransactionProvider(txtest.Passthrough{}),
		plantation.WithTransactionRunner(txRunner),
		plantation.WithNow(func() time.Time { return fixedNow }),
	)
	if err != nil {
		t.Fatalf("failed to construct service: %v", err)
	}

	return svc, charRepo, invRepo, depotRepo, plotRepo
}

func TestCatalogs(t *testing.T) {
	seeds := plantation.AllSeeds()
	if len(seeds) != 6 {
		t.Fatalf("expected 6 seeds, got %d", len(seeds))
	}

	ferts := plantation.AllFertilizers()
	if len(ferts) != 14 {
		t.Fatalf("expected 14 selectable fertilizers, got %d", len(ferts))
	}

	s, ok := plantation.FindSeed("red")
	if !ok || s.Name != "赤の種" || s.Price != 50 {
		t.Fatalf("seed 'red' lookup failed: %+v", s)
	}

	f, ok := plantation.FindFertilizer("magic_powder")
	if !ok || f.Name != "魔法の粉" || !f.IsItem || f.ItemID != "item-081" {
		t.Fatalf("fertilizer 'magic_powder' lookup failed: %+v", f)
	}

	defaultF := plantation.GetDefaultFertilizer()
	if defaultF.ID != "none" || defaultF.WitherRate != 10 {
		t.Fatalf("default fertilizer mismatch: %+v", defaultF)
	}

	if _, ok := plantation.FindFertilizer("none"); ok {
		t.Errorf("FindFertilizer(\"none\") should return false for internal default")
	}
	if _, ok := plantation.FindFertilizer("なし"); ok {
		t.Errorf("FindFertilizer(\"なし\") should return false for internal default")
	}
}

func TestCleanRoomFertilizerNames(t *testing.T) {
	testCases := []struct {
		id         string
		cleanName  string
		legacyName string
		itemID     string
	}{
		{id: "yggdrasil_dew", cleanName: "霊樹のしずく", legacyName: "世界樹のしずく", itemID: "item-005"},
		{id: "gysahl_greens", cleanName: "走鳥の野菜", legacyName: "ギザールの野菜", itemID: "item-037"},
		{id: "kupo_nut", cleanName: "幻獣の実", legacyName: "クポの実", itemID: "item-038"},
		{id: "padekia_root", cleanName: "薬草の根っこ", legacyName: "パデキアの根っこ", itemID: "item-010"},
	}

	for _, tc := range testCases {
		fert, ok := plantation.FindFertilizer(tc.id)
		if !ok {
			t.Fatalf("fertilizer %s not found", tc.id)
		}
		if fert.Name != tc.cleanName {
			t.Errorf("fertilizer %s Name: expected %q, got %q", tc.id, tc.cleanName, fert.Name)
		}
		if fert.ItemID != tc.itemID {
			t.Errorf("fertilizer %s ItemID: expected %q, got %q", tc.id, tc.itemID, fert.ItemID)
		}

		// Lookup by clean-room name should succeed
		byClean, okClean := plantation.FindFertilizer(tc.cleanName)
		if !okClean || byClean.ID != tc.id {
			t.Errorf("lookup by clean name %q failed: %+v", tc.cleanName, byClean)
		}

		// Lookup by legacy copyrighted name should fail
		if _, okLegacy := plantation.FindFertilizer(tc.legacyName); okLegacy {
			t.Errorf("lookup by legacy copyrighted name %q should fail, but succeeded", tc.legacyName)
		}
	}
}

func TestGetStatus(t *testing.T) {
	svc, charRepo, _, _, plotRepo := setupTestHarness(t)
	ctx := context.Background()
	charID := "c1"
	charRepo.chars[charID] = corecharacter.Character{ID: charID, Name: "Hero", Money: 1000}

	// Case 1: No plot
	st, err := svc.GetStatus(ctx, charID)
	if err != nil {
		t.Fatalf("GetStatus error: %v", err)
	}
	if st.Status != plantation.StatusNone || st.Plot != nil {
		t.Fatalf("expected StatusNone, got %v", st.Status)
	}

	// Case 2: Growing
	now := time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC)
	matures := timer.NextMidnightJST(now)
	plotRepo.plots[charID] = plantation.Plot{
		CharacterID: charID,
		SeedID:      "red",
		SownAt:      now,
		MaturesAt:   matures,
	}

	st, err = svc.GetStatus(ctx, charID)
	if err != nil {
		t.Fatalf("GetStatus error: %v", err)
	}
	if st.Status != plantation.StatusGrowing || st.Plot == nil {
		t.Fatalf("expected StatusGrowing, got %v", st.Status)
	}

	// Case 3: Ready (matured)
	plotRepo.plots[charID] = plantation.Plot{
		CharacterID: charID,
		SeedID:      "red",
		SownAt:      now.Add(-24 * time.Hour),
		MaturesAt:   now.Add(-1 * time.Hour),
	}
	st, err = svc.GetStatus(ctx, charID)
	if err != nil {
		t.Fatalf("GetStatus error: %v", err)
	}
	if st.Status != plantation.StatusReady {
		t.Fatalf("expected StatusReady, got %v", st.Status)
	}
}

func TestGetStatusListsOnlyHeldItemFertilizers(t *testing.T) {
	svc, charRepo, invRepo, depotRepo, _ := setupTestHarness(t)
	ctx := context.Background()
	charRepo.chars["c1"] = corecharacter.Character{ID: "c1", Name: "Hero"}
	names := func() []string {
		st, err := svc.GetStatus(ctx, "c1")
		if err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, f := range st.Fertilizers {
			out = append(out, f.ID)
		}
		return out
	}
	if got := names(); fmt.Sprint(got) != "[rice_bran oil_cake bone_meal lime chemical]" {
		t.Fatalf("without items: %v", got)
	}
	inv, _ := coreinventory.New("c1")
	dung, _ := coreitem.NewInstance("item-130", 1)
	_ = inv.Add(dung)
	_ = invRepo.Save(ctx, inv)
	dep, _ := depot.NewDepotWithCapacity("c1", 0, 0, 0)
	dep.Capacity = 50
	nut, _ := coreitem.NewInstance("item-038", 1)
	_ = dep.AddItem(nut)
	_ = depotRepo.Save(ctx, dep)
	if got := names(); fmt.Sprint(got) != "[rice_bran oil_cake bone_meal lime chemical kupo_nut horse_dung]" {
		t.Fatalf("with held items: %v", got)
	}
}

func TestFertilizeReportsTheAppliedFertilizer(t *testing.T) {
	svc, charRepo, _, _, plotRepo := setupTestHarness(t)
	ctx := context.Background()
	charRepo.chars["c1"] = corecharacter.Character{ID: "c1", Name: "Hero", Money: 1000}
	applied := "bone_meal"
	plotRepo.plots["c1"] = plantation.Plot{CharacterID: "c1", SeedID: "red", FertilizerID: &applied}
	_, err := svc.Fertilize(ctx, "c1", "lime")
	var appliedErr plantation.FertilizerAppliedError
	if !errors.Is(err, plantation.ErrFertilizerAlreadyApplied) || !errors.As(err, &appliedErr) || appliedErr.Name != "骨粉" {
		t.Fatalf("got %v", err)
	}
}

func TestSow(t *testing.T) {
	svc, charRepo, _, _, plotRepo := setupTestHarness(t)
	ctx := context.Background()
	charID := "c1"
	charRepo.chars[charID] = corecharacter.Character{ID: charID, Name: "Hero", Money: 100}

	// Invalid seed
	if _, err := svc.Sow(ctx, charID, "invalid"); !errors.Is(err, plantation.ErrInvalidSeedID) {
		t.Fatalf("expected ErrInvalidSeedID, got %v", err)
	}

	// Insufficient gold (gold seed costs 500)
	if _, err := svc.Sow(ctx, charID, "gold"); !errors.Is(err, plantation.ErrInsufficientGold) {
		t.Fatalf("expected ErrInsufficientGold, got %v", err)
	}

	// Successful sow (red seed costs 50)
	res, err := svc.Sow(ctx, charID, "red")
	if err != nil {
		t.Fatalf("Sow failed: %v", err)
	}
	if res.Plot.SeedID != "red" {
		t.Errorf("expected seed red, got %s", res.Plot.SeedID)
	}
	if charRepo.chars[charID].Money != 50 {
		t.Errorf("expected wallet 50, got %d", charRepo.chars[charID].Money)
	}
	if _, exists := plotRepo.plots[charID]; !exists {
		t.Fatal("expected plot in repository")
	}

	// Already sown
	if _, err := svc.Sow(ctx, charID, "red"); !errors.Is(err, plantation.ErrPlotAlreadySown) {
		t.Fatalf("expected ErrPlotAlreadySown, got %v", err)
	}
}

func TestFertilize(t *testing.T) {
	svc, charRepo, invRepo, depotRepo, plotRepo := setupTestHarness(t)
	ctx := context.Background()
	charID := "c1"
	charRepo.chars[charID] = corecharacter.Character{ID: charID, Name: "Hero", Money: 1000}

	now := time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC)
	plotRepo.plots[charID] = plantation.Plot{
		CharacterID: charID,
		SeedID:      "red",
		SownAt:      now,
		MaturesAt:   timer.NextMidnightJST(now),
	}

	// 1. Gold fertilizer: chemical (costs 500)
	res, err := svc.Fertilize(ctx, charID, "chemical")
	if err != nil {
		t.Fatalf("Fertilize with chemical failed: %v", err)
	}
	if *res.Plot.FertilizerID != "chemical" {
		t.Errorf("expected fertilizer chemical, got %v", res.Plot.FertilizerID)
	}
	if charRepo.chars[charID].Money != 500 {
		t.Errorf("expected wallet 500, got %d", charRepo.chars[charID].Money)
	}

	// 2. Already applied fertilizer
	if _, err := svc.Fertilize(ctx, charID, "bone_meal"); !errors.Is(err, plantation.ErrFertilizerAlreadyApplied) {
		t.Fatalf("expected ErrFertilizerAlreadyApplied, got %v", err)
	}

	// 3. Item fertilizer from Depot
	charID2 := "c2"
	charRepo.chars[charID2] = corecharacter.Character{ID: charID2, Name: "Hero2", Money: 100}
	plotRepo.plots[charID2] = plantation.Plot{
		CharacterID: charID2,
		SeedID:      "gold",
		SownAt:      now,
		MaturesAt:   timer.NextMidnightJST(now),
	}

	dep, _ := depot.NewDepotWithCapacity(charID2, 0, 0, 0)
	dep.Capacity = 50
	magicPowder, _ := coreitem.NewInstance("item-081", 2)
	_ = dep.AddItem(magicPowder)
	_ = depotRepo.Save(ctx, dep)

	res2, err := svc.Fertilize(ctx, charID2, "magic_powder")
	if err != nil {
		t.Fatalf("Fertilize with magic_powder failed: %v", err)
	}
	if *res2.Plot.FertilizerID != "magic_powder" {
		t.Errorf("expected fertilizer magic_powder, got %v", res2.Plot.FertilizerID)
	}
	// Verify depot quantity decremented from 2 to 1
	d2, _ := depotRepo.FindByCharacterID(ctx, charID2)
	if d2.Quantity("item-081") != 1 {
		t.Errorf("expected 1 magic_powder in depot, got %d", d2.Quantity("item-081"))
	}

	// 4. Item fertilizer from Inventory
	charID3 := "c3"
	charRepo.chars[charID3] = corecharacter.Character{ID: charID3, Name: "Hero3", Money: 100}
	plotRepo.plots[charID3] = plantation.Plot{
		CharacterID: charID3,
		SeedID:      "silver",
		SownAt:      now,
		MaturesAt:   timer.NextMidnightJST(now),
	}

	inv, _ := coreinventory.New(charID3)
	horseDung, _ := coreitem.NewInstance("item-130", 1)
	_ = inv.Add(horseDung)
	_ = invRepo.Save(ctx, inv)

	res3, err := svc.Fertilize(ctx, charID3, "horse_dung")
	if err != nil {
		t.Fatalf("Fertilize with horse_dung failed: %v", err)
	}
	if *res3.Plot.FertilizerID != "horse_dung" {
		t.Errorf("expected horse_dung, got %v", res3.Plot.FertilizerID)
	}
	inv3, _ := invRepo.FindByCharacterID(ctx, charID3)
	if inv3.Quantity("item-130") != 0 {
		t.Errorf("expected 0 horse_dung in inventory, got %d", inv3.Quantity("item-130"))
	}

	// 5. Item fertilizer missing
	charID4 := "c4"
	charRepo.chars[charID4] = corecharacter.Character{ID: charID4, Name: "Hero4", Money: 100}
	plotRepo.plots[charID4] = plantation.Plot{
		CharacterID: charID4,
		SeedID:      "blue",
		SownAt:      now,
		MaturesAt:   timer.NextMidnightJST(now),
	}
	if _, err := svc.Fertilize(ctx, charID4, "kupo_nut"); !errors.Is(err, plantation.ErrMissingFertilizerItem) {
		t.Fatalf("expected ErrMissingFertilizerItem, got %v", err)
	}

	// 6. Fertilize with clean-room item from Depot using clean-room name
	charID5 := "c5"
	charRepo.chars[charID5] = corecharacter.Character{ID: charID5, Name: "Hero5", Money: 100}
	plotRepo.plots[charID5] = plantation.Plot{
		CharacterID: charID5,
		SeedID:      "green",
		SownAt:      now,
		MaturesAt:   timer.NextMidnightJST(now),
	}
	dep5, _ := depot.NewDepotWithCapacity(charID5, 0, 0, 0)
	dep5.Capacity = 50
	cleanItem, _ := coreitem.NewInstance("item-037", 1) // 走鳥の野菜
	_ = dep5.AddItem(cleanItem)
	_ = depotRepo.Save(ctx, dep5)

	res5, err := svc.Fertilize(ctx, charID5, "走鳥の野菜")
	if err != nil {
		t.Fatalf("Fertilize with clean-room name 走鳥の野菜 failed: %v", err)
	}
	if *res5.Plot.FertilizerID != "gysahl_greens" {
		t.Errorf("expected fertilizer gysahl_greens, got %v", res5.Plot.FertilizerID)
	}
	if res5.FertilizerName != "走鳥の野菜" {
		t.Errorf("expected fertilizer name '走鳥の野菜', got %q", res5.FertilizerName)
	}
	d5, _ := depotRepo.FindByCharacterID(ctx, charID5)
	if d5.Quantity("item-037") != 0 {
		t.Errorf("expected 0 item-037 in depot, got %d", d5.Quantity("item-037"))
	}
}

func TestFertilize_RejectInternalDefault(t *testing.T) {
	for _, alias := range []string{"none", "なし"} {
		t.Run("reject_"+alias, func(t *testing.T) {
			svc, charRepo, invRepo, depotRepo, plotRepo := setupTestHarness(t)
			ctx := context.Background()
			charID := "c_default"
			charRepo.chars[charID] = corecharacter.Character{ID: charID, Name: "Hero", Money: 1000}

			now := time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC)
			plotRepo.plots[charID] = plantation.Plot{
				CharacterID: charID,
				SeedID:      "red",
				SownAt:      now,
				MaturesAt:   timer.NextMidnightJST(now),
			}

			// Reject internal default fertilizer request
			_, err := svc.Fertilize(ctx, charID, alias)
			if !errors.Is(err, plantation.ErrInvalidFertilizerID) {
				t.Fatalf("expected ErrInvalidFertilizerID for alias %q, got %v", alias, err)
			}

			// Plot must remain unfertilized
			plot := plotRepo.plots[charID]
			if plot.FertilizerID != nil {
				t.Errorf("expected plot FertilizerID to remain nil, got %v", *plot.FertilizerID)
			}

			// Wallet, inventory, depot must remain unchanged
			if charRepo.chars[charID].Money != 1000 {
				t.Errorf("expected wallet to remain 1000, got %d", charRepo.chars[charID].Money)
			}
			if inv, _ := invRepo.FindByCharacterID(ctx, charID); len(inv.Items) != 0 {
				t.Errorf("expected inventory to remain empty, got %d items", len(inv.Items))
			}
			if dep, _ := depotRepo.FindByCharacterID(ctx, charID); len(dep.Items) != 0 {
				t.Errorf("expected depot to remain empty, got %d items", len(dep.Items))
			}

			// Applying a real fertilizer after rejection succeeds normally
			res, err := svc.Fertilize(ctx, charID, "rice_bran")
			if err != nil {
				t.Fatalf("subsequent Fertilize with rice_bran failed: %v", err)
			}
			if *res.Plot.FertilizerID != "rice_bran" {
				t.Errorf("expected fertilizer rice_bran, got %v", *res.Plot.FertilizerID)
			}
			if charRepo.chars[charID].Money != 850 {
				t.Errorf("expected wallet 850 after rice_bran, got %d", charRepo.chars[charID].Money)
			}
		})
	}
}

func TestHarvest_NotMatured(t *testing.T) {
	svc, charRepo, _, _, plotRepo := setupTestHarness(t)
	ctx := context.Background()
	charID := "c1"
	charRepo.chars[charID] = corecharacter.Character{ID: charID, Name: "Hero"}

	now := time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC)
	plotRepo.plots[charID] = plantation.Plot{
		CharacterID: charID,
		SeedID:      "red",
		SownAt:      now,
		MaturesAt:   now.Add(5 * time.Hour), // Still growing
	}

	_, err := svc.Harvest(ctx, charID)
	if !errors.Is(err, plantation.ErrCropNotMatured) {
		t.Fatalf("expected ErrCropNotMatured, got %v", err)
	}
}

func TestHarvest_Wither(t *testing.T) {
	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()
	depotRepo := newMockDepotRepo()
	plotRepo := newMockPlotRepo()
	itemDefs, _ := coreitem.InitialCatalog()

	charID := "c1"
	charRepo.chars[charID] = corecharacter.Character{ID: charID, Name: "Hero"}

	now := time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC)
	// Chemical fertilizer has 35% wither rate
	fertID := "chemical"
	plotRepo.plots[charID] = plantation.Plot{
		CharacterID:  charID,
		SeedID:       "red",
		FertilizerID: &fertID,
		SownAt:       now.Add(-24 * time.Hour),
		MaturesAt:    now.Add(-1 * time.Hour),
	}

	// RNG roll 5 < 35 -> triggers wither
	rng := &mockRNG{values: []int{5}}
	svc, err := plantation.NewService(
		charRepo, invRepo, depotRepo, plotRepo, itemDefs,
		plantation.WithTransactionProvider(txtest.Passthrough{}),
		plantation.WithTransactionRunner(txtest.NewEconomy(t, charRepo, invRepo, txtest.Passthrough{})),
		plantation.WithNow(func() time.Time { return now }),
		plantation.WithRNG(rng),
	)
	if err != nil {
		t.Fatal(err)
	}

	res, err := svc.Harvest(context.Background(), charID)
	if err != nil {
		t.Fatalf("Harvest failed: %v", err)
	}
	if !res.Withered {
		t.Fatal("expected crop to wither")
	}
	if len(res.Yields) != 0 {
		t.Errorf("expected 0 yields, got %d", len(res.Yields))
	}
	// Verify plot deleted
	if _, exists := plotRepo.plots[charID]; exists {
		t.Fatal("expected plot to be deleted upon wither")
	}
}

func TestHarvest_SuccessAndDepotDeposit(t *testing.T) {
	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()
	depotRepo := newMockDepotRepo()
	plotRepo := newMockPlotRepo()
	itemDefs, _ := coreitem.InitialCatalog()

	charID := "c1"
	charRepo.chars[charID] = corecharacter.Character{ID: charID, Name: "Hero"}

	now := time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC)
	fertID := "magic_powder" // 0% wither, yield bonus 2, prob bonus 28
	plotRepo.plots[charID] = plantation.Plot{
		CharacterID:  charID,
		SeedID:       "gold", // High: items 21..22, Low: item 1, HighRate: 18%
		FertilizerID: &fertID,
		SownAt:       now.Add(-24 * time.Hour),
		MaturesAt:    now.Add(-1 * time.Hour),
	}

	// RNG sequence:
	// 1. wither roll: 50 (>= 0 -> success)
	// 2. yield bonus roll: 1 (extra 1 item -> total 2 items)
	// Item 1:
	// 3. high roll: 10 (< 18 + 28 = 46 -> High!)
	// 4. seed.HighRand offset: 1 -> item 21 + 1 = 22 (幸せの種 / item-022)
	// Item 2:
	// 5. high roll: 80 (>= 46 -> Low!)
	// (Gold LowRand is 0, so item 1 / 薬草 / item-001)
	rng := &mockRNG{values: []int{50, 1, 10, 1, 80}}
	svc, err := plantation.NewService(
		charRepo, invRepo, depotRepo, plotRepo, itemDefs,
		plantation.WithTransactionProvider(txtest.Passthrough{}),
		plantation.WithTransactionRunner(txtest.NewEconomy(t, charRepo, invRepo, txtest.Passthrough{})),
		plantation.WithNow(func() time.Time { return now }),
		plantation.WithRNG(rng),
	)
	if err != nil {
		t.Fatal(err)
	}

	res, err := svc.Harvest(context.Background(), charID)
	if err != nil {
		t.Fatalf("Harvest failed: %v", err)
	}
	if res.Withered {
		t.Fatal("expected crop NOT to wither")
	}
	if len(res.Yields) != 2 {
		t.Fatalf("expected 2 yields, got %d", len(res.Yields))
	}

	// Verify items delivered to Depot
	dep, _ := depotRepo.FindByCharacterID(context.Background(), charID)
	if dep.Quantity("item-022") != 1 {
		t.Errorf("expected 1 item-022 in depot, got %d", dep.Quantity("item-022"))
	}
	if dep.Quantity("item-001") != 1 {
		t.Errorf("expected 1 item-001 in depot, got %d", dep.Quantity("item-001"))
	}

	// Verify plot deleted
	if _, exists := plotRepo.plots[charID]; exists {
		t.Fatal("expected plot to be deleted upon harvest")
	}
}

func TestHarvest_FullDepotDeliversAndClearsPlot(t *testing.T) {
	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()
	depotRepo := newMockDepotRepo()
	plotRepo := newMockPlotRepo()
	itemDefs, _ := coreitem.InitialCatalog()

	charID := "c1"
	charRepo.chars[charID] = corecharacter.Character{ID: charID, Name: "Hero"}

	now := time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC)
	fertID := "magic_powder"
	plotRepo.plots[charID] = plantation.Plot{
		CharacterID:  charID,
		SeedID:       "red",
		FertilizerID: &fertID,
		SownAt:       now.Add(-24 * time.Hour),
		MaturesAt:    now.Add(-1 * time.Hour),
	}

	// Depot filled to capacity (5 slots for JobLevel 0)
	dep, _ := depot.NewDepotWithCapacity(charID, 0, 0, 0)
	for i := 1; i <= 5; i++ {
		inst, _ := coreitem.NewInstance(fmt.Sprintf("armor-%02d", i), 1)
		_ = dep.AddItem(inst)
	}
	_ = depotRepo.Save(context.Background(), dep)

	rng := &mockRNG{values: []int{50, 0, 50, 0}}
	svc, err := plantation.NewService(
		charRepo, invRepo, depotRepo, plotRepo, itemDefs,
		plantation.WithTransactionProvider(txtest.Passthrough{}),
		plantation.WithTransactionRunner(txtest.NewEconomy(t, charRepo, invRepo, txtest.Passthrough{})),
		plantation.WithNow(func() time.Time { return now }),
		plantation.WithRNG(rng),
	)
	if err != nil {
		t.Fatal(err)
	}

	// The whole harvest is delivered and the plot cleared, so no retry reroll exists.
	if _, err := svc.Harvest(context.Background(), charID); err != nil {
		t.Fatalf("harvest into full depot: %v", err)
	}
	if _, exists := plotRepo.plots[charID]; exists {
		t.Fatal("plot must be cleared after delivery")
	}
	got, _ := depotRepo.FindByCharacterID(context.Background(), charID)
	if len(got.Items) <= 5 {
		t.Fatalf("harvest must be stored above capacity 5, got %d slots", len(got.Items))
	}
}

func TestHarvest_RedSeedYieldBoundsAndRateBoundary(t *testing.T) {
	now := time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC)
	itemDefs, err := coreitem.DefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name     string
		highRoll int
		randPick int
		wantID   string
	}{
		{name: "high rate boundary lower bound", highRoll: 24, randPick: 0, wantID: "item-016"},
		{name: "high rate boundary upper bound", highRoll: 24, randPick: 4, wantID: "item-020"},
		{name: "low rate boundary lower bound", highRoll: 25, randPick: 0, wantID: "item-002"},
		{name: "low rate boundary upper bound", highRoll: 25, randPick: 1, wantID: "item-003"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			charRepo := newMockCharRepo()
			invRepo := newMockInvRepo()
			depotRepo := newMockDepotRepo()
			plotRepo := newMockPlotRepo()
			charRepo.chars["c1"] = corecharacter.Character{ID: "c1", Name: "Hero"}
			plotRepo.plots["c1"] = plantation.Plot{
				CharacterID: "c1",
				SeedID:      "red",
				SownAt:      now.Add(-24 * time.Hour),
				MaturesAt:   now.Add(-1 * time.Hour),
			}
			// witherRoll 10 >= 10 (default none WitherRate) avoids withering; YieldBonus is 0.
			rng := &mockRNG{values: []int{10, tc.highRoll, tc.randPick}}
			svc, err := plantation.NewService(
				charRepo, invRepo, depotRepo, plotRepo, itemDefs,
				plantation.WithTransactionProvider(txtest.Passthrough{}),
				plantation.WithTransactionRunner(txtest.NewEconomy(t, charRepo, invRepo, txtest.Passthrough{})),
				plantation.WithNow(func() time.Time { return now }),
				plantation.WithRNG(rng),
			)
			if err != nil {
				t.Fatal(err)
			}
			res, err := svc.Harvest(context.Background(), "c1")
			if err != nil {
				t.Fatalf("Harvest failed: %v", err)
			}
			if res.Withered || len(res.Yields) != 1 || res.Yields[0].ItemID != tc.wantID || res.Yields[0].Quantity != 1 {
				t.Fatalf("got %+v, want single yield %s", res, tc.wantID)
			}
		})
	}
}

type lockOrderCharRepo struct {
	*mockCharRepo
	locks *[]string
}

func (r *lockOrderCharRepo) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	*r.locks = append(*r.locks, "characters")
	return r.mockCharRepo.FindByIDForUpdate(ctx, id)
}

type lockOrderInvRepo struct {
	*mockInvRepo
	locks *[]string
}

func (r *lockOrderInvRepo) FindByCharacterIDForUpdate(ctx context.Context, characterID string) (coreinventory.Inventory, error) {
	*r.locks = append(*r.locks, "inventory_items")
	return r.mockInvRepo.FindByCharacterIDForUpdate(ctx, characterID)
}

type lockOrderDepotRepo struct {
	*mockDepotRepo
	locks *[]string
}

func (r *lockOrderDepotRepo) FindByCharacterIDForUpdate(ctx context.Context, characterID string) (depot.Depot, error) {
	*r.locks = append(*r.locks, "character_depots")
	return r.mockDepotRepo.FindByCharacterIDForUpdate(ctx, characterID)
}

type lockOrderPlotRepo struct {
	*mockPlotRepo
	locks   *[]string
	saveErr error
}

func (r *lockOrderPlotRepo) GetPlotForUpdate(ctx context.Context, characterID string) (plantation.Plot, error) {
	*r.locks = append(*r.locks, "plantation_plots")
	return r.mockPlotRepo.GetPlotForUpdate(ctx, characterID)
}

func (r *lockOrderPlotRepo) SavePlot(ctx context.Context, p plantation.Plot) error {
	if r.saveErr != nil {
		return r.saveErr
	}
	return r.mockPlotRepo.SavePlot(ctx, p)
}

func TestSowAndFertilize_ExactBalanceOverdraftNotFoundAndLockOrder(t *testing.T) {
	ctx := context.Background()
	itemDefs, err := coreitem.InitialCatalog()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 9, 12, 10, 0, 0, 0, time.UTC)

	t.Run("character not found maps to corecharacter.ErrNotFound", func(t *testing.T) {
		svc, _, _, _, _ := setupTestHarness(t)
		if _, err := svc.Sow(ctx, "missing", "red"); !errors.Is(err, corecharacter.ErrNotFound) {
			t.Fatalf("Sow missing char err = %v, want corecharacter.ErrNotFound", err)
		}
		if _, err := svc.Fertilize(ctx, "missing", "rice_bran"); !errors.Is(err, corecharacter.ErrNotFound) {
			t.Fatalf("Fertilize missing char err = %v, want corecharacter.ErrNotFound", err)
		}
	})

	t.Run("Sow exact balance and overdraft", func(t *testing.T) {
		svc, charRepo, _, _, plotRepo := setupTestHarness(t)
		charRepo.chars["overdraft"] = corecharacter.Character{ID: "overdraft", Money: 49}
		if _, err := svc.Sow(ctx, "overdraft", "red"); !errors.Is(err, plantation.ErrInsufficientGold) {
			t.Fatalf("Sow overdraft err = %v, want ErrInsufficientGold", err)
		}
		if charRepo.chars["overdraft"].Money != 49 {
			t.Fatalf("overdraft changed money to %d", charRepo.chars["overdraft"].Money)
		}
		if _, ok := plotRepo.plots["overdraft"]; ok {
			t.Fatal("overdraft saved a plot")
		}

		charRepo.chars["exact"] = corecharacter.Character{ID: "exact", Money: 50}
		if _, err := svc.Sow(ctx, "exact", "red"); err != nil {
			t.Fatalf("Sow exact balance failed: %v", err)
		}
		if charRepo.chars["exact"].Money != 0 {
			t.Fatalf("exact balance money = %d, want 0", charRepo.chars["exact"].Money)
		}
	})

	t.Run("Fertilize gold exact balance and overdraft", func(t *testing.T) {
		svc, charRepo, _, _, plotRepo := setupTestHarness(t)
		charRepo.chars["overdraft"] = corecharacter.Character{ID: "overdraft", Money: 149}
		plotRepo.plots["overdraft"] = plantation.Plot{CharacterID: "overdraft", SeedID: "red", SownAt: now, MaturesAt: timer.NextMidnightJST(now)}
		if _, err := svc.Fertilize(ctx, "overdraft", "rice_bran"); !errors.Is(err, plantation.ErrInsufficientGold) {
			t.Fatalf("Fertilize overdraft err = %v, want ErrInsufficientGold", err)
		}
		if charRepo.chars["overdraft"].Money != 149 || plotRepo.plots["overdraft"].FertilizerID != nil {
			t.Fatalf("overdraft mutated state: money=%d fert=%v", charRepo.chars["overdraft"].Money, plotRepo.plots["overdraft"].FertilizerID)
		}

		charRepo.chars["exact"] = corecharacter.Character{ID: "exact", Money: 150}
		plotRepo.plots["exact"] = plantation.Plot{CharacterID: "exact", SeedID: "red", SownAt: now, MaturesAt: timer.NextMidnightJST(now)}
		if _, err := svc.Fertilize(ctx, "exact", "rice_bran"); err != nil {
			t.Fatalf("Fertilize exact balance failed: %v", err)
		}
		if charRepo.chars["exact"].Money != 0 {
			t.Fatalf("exact balance money = %d, want 0", charRepo.chars["exact"].Money)
		}
	})

	t.Run("Fertilize item locks Rank 2 -> Rank 3 -> Rank 5 -> Rank 8 and leaves wallet/inventory untouched on SavePlot error", func(t *testing.T) {
		var locks []string
		baseChars := newMockCharRepo()
		baseInvs := newMockInvRepo()
		baseDepots := newMockDepotRepo()
		basePlots := newMockPlotRepo()

		baseChars.chars["c1"] = corecharacter.Character{ID: "c1", Money: 500}
		inv, _ := coreinventory.New("c1")
		dung, _ := coreitem.NewInstance("item-130", 1)
		_ = inv.Add(dung)
		_ = baseInvs.Save(ctx, inv)
		basePlots.plots["c1"] = plantation.Plot{CharacterID: "c1", SeedID: "red", SownAt: now, MaturesAt: timer.NextMidnightJST(now)}

		chars := &lockOrderCharRepo{mockCharRepo: baseChars, locks: &locks}
		invs := &lockOrderInvRepo{mockInvRepo: baseInvs, locks: &locks}
		depots := &lockOrderDepotRepo{mockDepotRepo: baseDepots, locks: &locks}
		plots := &lockOrderPlotRepo{mockPlotRepo: basePlots, locks: &locks, saveErr: errors.New("plot save failed")}

		svc, err := plantation.NewService(
			chars, invs, depots, plots, itemDefs,
			plantation.WithTransactionProvider(txtest.Passthrough{}),
			plantation.WithTransactionRunner(txtest.NewEconomy(t, chars, invs, txtest.Passthrough{})),
			plantation.WithNow(func() time.Time { return now }),
		)
		if err != nil {
			t.Fatal(err)
		}

		if _, err := svc.Fertilize(ctx, "c1", "horse_dung"); err == nil {
			t.Fatal("expected plot save failure")
		}
		wantLocks := "[characters inventory_items character_depots plantation_plots]"
		if fmt.Sprint(locks) != wantLocks {
			t.Fatalf("lock order = %v, want %s", locks, wantLocks)
		}
		// ExecuteTransaction must not persist tc.Inventory when callback fails.
		gotInv, _ := baseInvs.FindByCharacterID(ctx, "c1")
		if gotInv.Quantity("item-130") != 1 {
			t.Fatalf("inventory mutated despite SavePlot failure: qty=%d", gotInv.Quantity("item-130"))
		}
	})
}
