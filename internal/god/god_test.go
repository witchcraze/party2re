package god_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/god"
	"github.com/witchcraze/party2re/internal/testutil/godtest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

type mockCharacterRepo struct {
	mu         sync.RWMutex
	characters map[string]corecharacter.Character
	// admit, when set, re-admits every locked read so catalog tests can grant
	// several wishes; admission tests leave it empty.
	admit god.Realm
}

func newMockCharacterRepo() *mockCharacterRepo {
	return &mockCharacterRepo{
		characters: make(map[string]corecharacter.Character),
	}
}

func (m *mockCharacterRepo) FindByID(ctx context.Context, id string) (corecharacter.Character, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	c, ok := m.characters[id]
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return c, nil
}

func (m *mockCharacterRepo) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	c, err := m.FindByID(ctx, id)
	if err == nil && m.admit != "" {
		c.GodVisit = string(m.admit)
	}
	return c, err
}

func (m *mockCharacterRepo) Update(ctx context.Context, character corecharacter.Character) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.characters[character.ID] = character
	return nil
}

type mockDepotRepo struct {
	mu     sync.RWMutex
	depots map[string]depot.Depot
}

func newMockDepotRepo() *mockDepotRepo {
	return &mockDepotRepo{
		depots: make(map[string]depot.Depot),
	}
}

func (m *mockDepotRepo) FindByCharacterIDForUpdate(ctx context.Context, characterID string) (depot.Depot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.depots[characterID]
	if !ok {
		d, _ = depot.NewDepotWithCapacity(characterID, 0, 0, 0)
		m.depots[characterID] = d
	}
	return d, nil
}

func (m *mockDepotRepo) Save(ctx context.Context, dep depot.Depot) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.depots[dep.CharacterID] = dep
	return nil
}

func TestGod_GetWishes_Heaven(t *testing.T) {
	repo := newMockCharacterRepo()
	svc, err := god.NewService(repo, godtest.WithStubs(), god.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	ctx := context.Background()

	// 1. Low-level character (Lv10)
	charLv10 := corecharacter.Character{ID: "char_10", Name: "Novice", Level: 10}
	repo.characters[charLv10.ID] = charLv10

	wishes, err := svc.GetWishes(ctx, "char_10", god.RealmHeaven)
	if err != nil {
		t.Fatalf("GetWishes failed: %v", err)
	}

	hasLimitBreak := false
	hasRestore := false
	hasMaid := false
	for _, w := range wishes {
		if w.ID == "wish_limit_break_level" {
			hasLimitBreak = true
		}
		if w.ID == "wish_restore_level_limit" {
			hasRestore = true
		}
		if w.ID == god.WishSecretMaid {
			hasMaid = true
		}
	}
	if hasMaid {
		t.Error("the secret maid wish is offered only by the god's inspection, never listed")
	}
	if hasLimitBreak {
		t.Error("Lv10 character should not see wish_limit_break_level")
	}
	if hasRestore {
		t.Error("Lv10 character should not see wish_restore_level_limit")
	}

	// 2. Max level character (Lv99, !OverLevel)
	charLv99 := corecharacter.Character{ID: "char_99", Name: "Master", Level: 99}
	repo.characters[charLv99.ID] = charLv99

	wishes99, err := svc.GetWishes(ctx, "char_99", god.RealmHeaven)
	if err != nil {
		t.Fatalf("GetWishes failed: %v", err)
	}

	hasLimitBreak = false
	for _, w := range wishes99 {
		if w.ID == "wish_limit_break_level" {
			hasLimitBreak = true
		}
	}
	if !hasLimitBreak {
		t.Error("Lv99 character should see wish_limit_break_level")
	}

	// 2b. Lv99 with temporary JobMemory does NOT see wish_limit_break_level (god.cgi:121)
	charTempMem := corecharacter.Character{
		ID:    "char_temp_mem",
		Name:  "TempMem",
		Level: 99,
		JobMemory: &corecharacter.JobMemory{
			Kind:  corecharacter.JobMemoryKindTemporary,
			JobID: "job-01",
		},
	}
	repo.characters[charTempMem.ID] = charTempMem
	wishesTemp, err := svc.GetWishes(ctx, "char_temp_mem", god.RealmHeaven)
	if err != nil {
		t.Fatalf("GetWishes failed: %v", err)
	}
	for _, w := range wishesTemp {
		if w.ID == "wish_limit_break_level" {
			t.Error("Lv99 character with temporary JobMemory should NOT see wish_limit_break_level")
		}
	}

	// 2c. Lv99 with persistent JobMemory DOES see wish_limit_break_level (god.cgi:121 checks only tmp_job_memory)
	charPersistMem := corecharacter.Character{
		ID:    "char_persist_mem",
		Name:  "PersistMem",
		Level: 99,
		JobMemory: &corecharacter.JobMemory{
			Kind:  corecharacter.JobMemoryKindPersistent,
			JobID: "job-01",
		},
	}
	repo.characters[charPersistMem.ID] = charPersistMem
	wishesPersist, err := svc.GetWishes(ctx, "char_persist_mem", god.RealmHeaven)
	if err != nil {
		t.Fatalf("GetWishes failed: %v", err)
	}
	hasLimitBreak = false
	for _, w := range wishesPersist {
		if w.ID == "wish_limit_break_level" {
			hasLimitBreak = true
		}
	}
	if !hasLimitBreak {
		t.Error("Lv99 character with persistent JobMemory SHOULD see wish_limit_break_level")
	}

	// 3. OverLevel character
	charOver := corecharacter.Character{ID: "char_over", Name: "Transcended", Level: 120, OverLevel: true}
	repo.characters[charOver.ID] = charOver

	wishesOver, err := svc.GetWishes(ctx, "char_over", god.RealmHeaven)
	if err != nil {
		t.Fatalf("GetWishes failed: %v", err)
	}

	hasRestore = false
	for _, w := range wishesOver {
		if w.ID == "wish_restore_level_limit" {
			hasRestore = true
		}
	}
	if !hasRestore {
		t.Error("OverLevel character should see wish_restore_level_limit")
	}
}

func TestGod_GetWishes_Underworld(t *testing.T) {
	repo := newMockCharacterRepo()
	svc, err := god.NewService(repo, godtest.WithStubs(), god.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	char := corecharacter.Character{
		ID:        "char_u",
		Name:      "Seeker",
		OverDepot: 2,
	}
	repo.characters[char.ID] = char

	wishes, err := svc.GetWishes(context.Background(), "char_u", god.RealmUnderworld)
	if err != nil {
		t.Fatalf("GetWishes underworld failed: %v", err)
	}

	if len(wishes) != 5 {
		t.Fatalf("expected 5 underworld wishes, got %d", len(wishes))
	}

	for _, w := range wishes {
		if w.ID == "wish_expand_depot" {
			if w.CurrentTier != 2 || w.MaxTier != 5 || !w.Available {
				t.Errorf("unexpected wish_expand_depot state: %+v", w)
			}
		}
	}
}

func TestGod_GrantWish_Heaven(t *testing.T) {
	repo := newMockCharacterRepo()
	repo.admit = god.RealmHeaven
	svc, err := god.NewService(repo, godtest.WithStubs(), god.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	ctx := context.Background()

	// 1. Stats wish
	char := corecharacter.Character{
		ID:    "char_hero",
		Name:  "Hero",
		Level: 50,
		Stats: corecharacter.Stats{
			MaxHP:   100,
			MaxMP:   50,
			HP:      80,
			MP:      40,
			Attack:  30,
			Defense: 20,
			Agility: 15,
		},
		Money:       1000,
		SmallMedals: 5,
	}
	repo.characters[char.ID] = char

	resStats, err := svc.GrantWish(ctx, "char_hero", "wish_stats")
	if err != nil {
		t.Fatalf("GrantWish stats failed: %v", err)
	}
	if resStats.Character.Stats.MaxHP != 140 || resStats.Character.Stats.HP != 80 {
		t.Errorf("expected HP 80/140, got %d/%d", resStats.Character.Stats.HP, resStats.Character.Stats.MaxHP)
	}
	if resStats.Character.Stats.MaxMP != 90 || resStats.Character.Stats.MP != 40 {
		t.Errorf("expected MP 40/90, got %d/%d", resStats.Character.Stats.MP, resStats.Character.Stats.MaxMP)
	}
	if resStats.Character.Stats.Attack != 70 || resStats.Character.Stats.Defense != 60 || resStats.Character.Stats.Agility != 55 {
		t.Errorf("unexpected stats: %+v", resStats.Character.Stats)
	}

	// 2. Money wish
	resMoney, err := svc.GrantWish(ctx, "char_hero", "wish_money")
	if err != nil {
		t.Fatalf("GrantWish money failed: %v", err)
	}
	if resMoney.Character.Money != 101000 {
		t.Errorf("expected money 101000, got %d", resMoney.Character.Money)
	}

	// 3. Small medals wish
	resMedals, err := svc.GrantWish(ctx, "char_hero", "wish_small_medals")
	if err != nil {
		t.Fatalf("GrantWish small medals failed: %v", err)
	}
	if resMedals.Character.SmallMedals != 25 {
		t.Errorf("expected small medals 25, got %d", resMedals.Character.SmallMedals)
	}

	// 4. The non-legacy refresh alias is rejected
	if _, err := svc.GrantWish(ctx, "char_hero", "wish_full_recovery"); !errors.Is(err, god.ErrWishNotFound) {
		t.Errorf("expected ErrWishNotFound for wish_full_recovery, got %v", err)
	}

	// 5. Limit break level (fail if < 99)
	_, err = svc.GrantWish(ctx, "char_hero", "wish_limit_break_level")
	if !errors.Is(err, god.ErrWishRequirement) || !errors.Is(err, god.ErrLimitBreakUnavailable) {
		t.Errorf("expected ErrWishRequirement + ErrLimitBreakUnavailable for Lv50 char, got %v", err)
	}

	// Restore level limit fails when not over-leveled
	_, err = svc.GrantWish(ctx, "char_hero", "wish_restore_level_limit")
	if !errors.Is(err, god.ErrWishRequirement) || !errors.Is(err, god.ErrLimitBreakNotActive) {
		t.Errorf("expected ErrWishRequirement + ErrLimitBreakNotActive when not OverLevel, got %v", err)
	}

	// Make Lv99 with temporary JobMemory -> fails limit break (god.cgi:121)
	char.Level = 99
	char.JobMemory = &corecharacter.JobMemory{
		Kind:  corecharacter.JobMemoryKindTemporary,
		JobID: "job-01",
	}
	repo.characters[char.ID] = char
	_, err = svc.GrantWish(ctx, "char_hero", "wish_limit_break_level")
	if !errors.Is(err, god.ErrWishRequirement) || !errors.Is(err, god.ErrLimitBreakUnavailable) {
		t.Errorf("expected ErrWishRequirement + ErrLimitBreakUnavailable for temporary JobMemory, got %v", err)
	}

	// A temporary JobMemory over a persistent one still fails limit break.
	char.JobMemory = &corecharacter.JobMemory{Kind: corecharacter.JobMemoryKindTemporary, JobID: "job-02",
		Covered: &corecharacter.JobMemory{Kind: corecharacter.JobMemoryKindPersistent, JobID: "job-01"}}
	repo.characters[char.ID] = char
	if _, err = svc.GrantWish(ctx, "char_hero", "wish_limit_break_level"); !errors.Is(err, god.ErrLimitBreakUnavailable) {
		t.Errorf("expected ErrLimitBreakUnavailable with both memories active, got %v", err)
	}

	// Persistent JobMemory allows limit break (god.cgi:121 checks only tmp_job_memory)
	char.JobMemory = &corecharacter.JobMemory{
		Kind:  corecharacter.JobMemoryKindPersistent,
		JobID: "job-01",
	}
	repo.characters[char.ID] = char
	resLimit, err := svc.GrantWish(ctx, "char_hero", "wish_limit_break_level")
	if err != nil {
		t.Fatalf("GrantWish limit break failed for Lv99 with persistent JobMemory: %v", err)
	}
	if !resLimit.Character.OverLevel {
		t.Error("expected OverLevel to be true")
	}

	// Limit break again while already OverLevel fails with ErrLimitBreakUnavailable
	_, err = svc.GrantWish(ctx, "char_hero", "wish_limit_break_level")
	if !errors.Is(err, god.ErrWishRequirement) || !errors.Is(err, god.ErrLimitBreakUnavailable) {
		t.Errorf("expected ErrWishRequirement + ErrLimitBreakUnavailable when already OverLevel, got %v", err)
	}

	// 6. Stats wish is refused when OverLevel
	if res, err := svc.GrantWish(ctx, "char_hero", "wish_stats"); err != nil || !res.Refused {
		t.Errorf("expected refused stats wish when OverLevel, got %+v %v", res, err)
	}

	// 7. Restore level limit
	resRestore, err := svc.GrantWish(ctx, "char_hero", "wish_restore_level_limit")
	if err != nil {
		t.Fatalf("GrantWish restore level limit failed: %v", err)
	}
	if resRestore.Character.OverLevel {
		t.Error("expected OverLevel to be false")
	}

	// 8. Lover joke wish
	resLover, err := svc.GrantWish(ctx, "char_hero", "wish_lover")
	if err != nil {
		t.Fatalf("GrantWish lover failed: %v", err)
	}
	if resLover.Wish.ID != god.WishLover {
		t.Errorf("expected the lover wish outcome, got %+v", resLover.Wish)
	}

}

func TestGod_GrantWish_Underworld(t *testing.T) {
	charRepo := newMockCharacterRepo()
	charRepo.admit = god.RealmUnderworld
	depotRepo := newMockDepotRepo()

	svc, err := god.NewService(charRepo, godtest.WithStubs(), god.WithDepotRepository(depotRepo), god.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	ctx := context.Background()

	char := corecharacter.Character{
		ID:   "char_underworld",
		Name: "DungeonMaster",
	}
	charRepo.characters[char.ID] = char

	// 1. Expand depot 5 times
	for tier := 1; tier <= 5; tier++ {
		res, err := svc.GrantWish(ctx, "char_underworld", "wish_expand_depot")
		if err != nil {
			t.Fatalf("tier %d depot expand failed: %v", tier, err)
		}
		if res.Character.OverDepot != tier {
			t.Errorf("expected OverDepot %d, got %d", tier, res.Character.OverDepot)
		}

		dep, _ := depotRepo.FindByCharacterIDForUpdate(ctx, "char_underworld")
		expectedCap := depot.CalculateCapacity(0, dep.ExDepot, tier)
		if dep.Capacity != expectedCap {
			t.Errorf("expected depot capacity %d, got %d", expectedCap, dep.Capacity)
		}
	}

	// 6th time -> refused (maxed): nothing changes and the visit continues
	before := charRepo.characters["char_underworld"]
	resMax, err := svc.GrantWish(ctx, "char_underworld", "wish_expand_depot")
	if err != nil || !resMax.Refused || resMax.Wish.ID != god.WishExpandDepot || resMax.Character.OverDepot != 5 {
		t.Errorf("expected refused 6th expand, got %+v %v", resMax, err)
	}
	if after := charRepo.characters["char_underworld"]; after.OverDepot != 5 || after.GodVisit != before.GodVisit {
		t.Errorf("refused expand changed the character: %+v", after)
	}

	// 2. Expand flea market
	resFlea, err := svc.GrantWish(ctx, "char_underworld", "wish_expand_flea_market")
	if err != nil {
		t.Fatalf("expand flea market failed: %v", err)
	}
	if resFlea.Character.OverFlea != 1 {
		t.Errorf("expected OverFlea 1, got %d", resFlea.Character.OverFlea)
	}

	// 3. Expand monster
	resMon, err := svc.GrantWish(ctx, "char_underworld", "wish_expand_monster")
	if err != nil {
		t.Fatalf("expand monster failed: %v", err)
	}
	if resMon.Character.OverMonster != 1 {
		t.Errorf("expected OverMonster 1, got %d", resMon.Character.OverMonster)
	}
	if resMon.Wish.Description != "+50枠" {
		t.Errorf("expected description '+50枠', got %q", resMon.Wish.Description)
	}

	// 4. Expand job memory
	resJob, err := svc.GrantWish(ctx, "char_underworld", "wish_expand_job_memory")
	if err != nil {
		t.Fatalf("expand job memory failed: %v", err)
	}
	if resJob.Character.OverFuture != 1 {
		t.Errorf("expected OverFuture 1, got %d", resJob.Character.OverFuture)
	}

	// 5. Expand shop store
	resStore, err := svc.GrantWish(ctx, "char_underworld", "wish_expand_shop_store")
	if err != nil {
		t.Fatalf("expand shop store failed: %v", err)
	}
	if resStore.Character.OverStore != 1 {
		t.Errorf("expected OverStore 1, got %d", resStore.Character.OverStore)
	}
}
