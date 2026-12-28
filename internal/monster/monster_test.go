package monster_test

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/monster"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/stagedata"
	"github.com/witchcraze/party2re/internal/testutil/socialtest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

func TestNewServiceRequiresDependencies(t *testing.T) {
	chars, monsters := newMockCharacterRepo(), newMockMonsterRepo()
	for name, drop := range map[string]monster.Option{
		"":             func(*monster.Service) {},
		"transactions": monster.WithTransactionProvider(nil),
		"names":        monster.WithCharacterNames(nil),
		"companions":   monster.WithHomeCompanionStore(nil),
	} {
		_, err := monster.NewService(chars, monsters, socialtest.Monster(), drop)
		if want := name != ""; errors.Is(err, monster.ErrMissingDependency) != want || !want && err != nil {
			t.Errorf("without %q: err = %v", name, err)
		}
	}
	if _, err := monster.NewService(nil, monsters, socialtest.Monster()); !errors.Is(err, monster.ErrMissingDependency) {
		t.Errorf("without characters: err = %v", err)
	}
	if _, err := monster.NewService(chars, nil, socialtest.Monster()); !errors.Is(err, monster.ErrMissingDependency) {
		t.Errorf("without monsters: err = %v", err)
	}
}

type mockCharacterRepo struct {
	mu         sync.Mutex
	characters map[string]corecharacter.Character
}

func newMockCharacterRepo() *mockCharacterRepo {
	return &mockCharacterRepo{
		characters: make(map[string]corecharacter.Character),
	}
}

func (m *mockCharacterRepo) FindByID(ctx context.Context, id string) (corecharacter.Character, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.characters[id]
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return c, nil
}

func (m *mockCharacterRepo) FindByName(_ context.Context, name string) (corecharacter.Character, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, c := range m.characters {
		if c.Name == name {
			return c, nil
		}
	}
	return corecharacter.Character{}, corecharacter.ErrNotFound
}

func (m *mockCharacterRepo) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	return m.FindByID(ctx, id)
}

type mockMonsterRepo struct {
	mu        sync.Mutex
	monsters  map[string]monster.MonsterInstance
	orders    map[string]int64
	nextOrder int64
}

func newMockMonsterRepo() *mockMonsterRepo {
	return &mockMonsterRepo{
		monsters: make(map[string]monster.MonsterInstance),
		orders:   make(map[string]int64),
	}
}

func (m *mockMonsterRepo) sortList(list []monster.MonsterInstance) {
	slices.SortFunc(list, func(a, b monster.MonsterInstance) int {
		if c := cmp.Compare(m.orders[a.ID], m.orders[b.ID]); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})
}

func (m *mockMonsterRepo) ListByCharacterID(ctx context.Context, characterID string) ([]monster.MonsterInstance, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var list []monster.MonsterInstance
	for _, inst := range m.monsters {
		if inst.CharacterID == characterID {
			list = append(list, inst)
		}
	}
	m.sortList(list)
	return list, nil
}

func (m *mockMonsterRepo) ListByCharacterIDAndLocation(ctx context.Context, characterID, location string) ([]monster.MonsterInstance, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var list []monster.MonsterInstance
	for _, inst := range m.monsters {
		if inst.CharacterID == characterID && inst.Location == location {
			list = append(list, inst)
		}
	}
	m.sortList(list)
	return list, nil
}

func (m *mockMonsterRepo) FindByID(ctx context.Context, id string) (monster.MonsterInstance, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	inst, ok := m.monsters[id]
	if !ok {
		return monster.MonsterInstance{}, monster.ErrMonsterNotFound
	}
	return inst, nil
}

func (m *mockMonsterRepo) FindByIDForUpdate(ctx context.Context, id string) (monster.MonsterInstance, error) {
	return m.FindByID(ctx, id)
}

func (m *mockMonsterRepo) Save(ctx context.Context, inst monster.MonsterInstance) error {
	return m.save(inst, false)
}

func (m *mockMonsterRepo) SaveAtEnd(ctx context.Context, inst monster.MonsterInstance) error {
	return m.save(inst, true)
}

func (m *mockMonsterRepo) save(inst monster.MonsterInstance, forceEnd bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	prev, exists := m.monsters[inst.ID]
	if forceEnd || !exists || prev.CharacterID != inst.CharacterID || prev.Location != inst.Location {
		m.nextOrder++
		m.orders[inst.ID] = m.nextOrder
	}
	m.monsters[inst.ID] = inst
	return nil
}

func (m *mockMonsterRepo) Delete(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.monsters, id)
	delete(m.orders, id)
	return nil
}

func (m *mockMonsterRepo) CountByLocation(ctx context.Context, characterID, location string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	count := 0
	for _, inst := range m.monsters {
		if inst.CharacterID == characterID && inst.Location == location {
			count++
		}
	}
	return count, nil
}

type mockTxProvider struct{}

func (tp *mockTxProvider) RunInTx(ctx context.Context, fn func(txCtx context.Context) error) error {
	return fn(ctx)
}

type mockHomeCompanionStore struct {
	mu         sync.Mutex
	companions map[string]monster.HomeCompanion
	listErr    error
	deleteErr  error
}

func newMockHomeCompanionStore() *mockHomeCompanionStore {
	return &mockHomeCompanionStore{
		companions: make(map[string]monster.HomeCompanion),
	}
}

func (s *mockHomeCompanionStore) ListHomeCompanions(_ context.Context, characterID string) ([]monster.HomeCompanion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.listErr != nil {
		return nil, s.listErr
	}
	var res []monster.HomeCompanion
	for _, c := range s.companions {
		if c.CharacterID == characterID {
			res = append(res, c)
		}
	}
	return res, nil
}

func (s *mockHomeCompanionStore) FindHomeCompanionForUpdate(_ context.Context, id string) (monster.HomeCompanion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.companions[id]
	if !ok {
		return monster.HomeCompanion{}, monster.ErrMonsterNotFound
	}
	return c, nil
}

func (s *mockHomeCompanionStore) DeleteHomeCompanion(_ context.Context, characterID, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.deleteErr != nil {
		return s.deleteErr
	}
	c, ok := s.companions[id]
	if !ok || c.CharacterID != characterID {
		return monster.ErrMonsterNotFound
	}
	delete(s.companions, id)
	return nil
}

func TestValidateMonsterName(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantErr error
	}{
		{"valid ascii", "Slime", nil},
		{"valid japanese", "スライム", nil},
		{"valid ascii with at mark", "@スライム", nil},
		{"valid ascii at sign internal", "Slime@1", nil},
		{"valid max length 8 ascii", "12345678", nil},
		{"valid max length 8 japanese", "一二三四五六七八", nil},
		{"too long 9 chars ascii", "123456789", monster.ErrNameTooLong},
		{"too long 9 chars japanese", "一二三四五六七八九", monster.ErrNameTooLong},
		{"empty string", "", monster.ErrInvalidName},
		{"whitespace only", "   ", monster.ErrInvalidName},
		{"leading space", " Slime", monster.ErrInvalidName},
		{"trailing space", "Slime ", monster.ErrInvalidName},
		{"leading and trailing spaces", " Slime ", monster.ErrInvalidName},
		{"leading fullwidth space", "　スライム", monster.ErrInvalidName},
		{"trailing fullwidth space", "スライム　", monster.ErrInvalidName},
		{"contains space", "S lime", monster.ErrInvalidName},
		{"contains tab", "S\tlime", monster.ErrInvalidName},
		{"contains fullwidth space", "S　lime", monster.ErrInvalidName},
		{"contains comma", "S,lime", monster.ErrInvalidName},
		{"contains semicolon", "S;lime", monster.ErrInvalidName},
		{"contains single quote", "S'lime", monster.ErrInvalidName},
		{"contains double quote", "S\"lime", monster.ErrInvalidName},
		{"contains ampersand", "S&lime", monster.ErrInvalidName},
		{"contains brackets", "S<lime>", monster.ErrInvalidName},
		{"contains fullwidth at sign", "＠スライム", monster.ErrInvalidName},
		{"contains fullwidth at sign inside", "スラ＠りん", monster.ErrInvalidName},
		{"contains nbsp", "スラ\u00A0りん", monster.ErrInvalidName},
		{"contains em space", "スラ\u2003りん", monster.ErrInvalidName},
		{"contains control char", "スラ\x00りん", monster.ErrInvalidName},
		{"contains zero-width char", "スラ\u200Bりん", monster.ErrInvalidName},
		{"contains bidi override", "スラ\u202Eりん", monster.ErrInvalidName},
		{"contains zalgo marks", "ス\u20D0\u20D1\u20D2ラ", monster.ErrInvalidName},
		{"cr lf stripped to valid", "スラ\r\nイム", nil},
		{"decode_pt mark stripped to valid", "Ka\u0301Pet", nil},
		{"only cr lf empty", "\r\n", monster.ErrInvalidName},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := monster.ValidateMonsterName(tt.input)
			if tt.wantErr == nil {
				if err != nil {
					t.Fatalf("ValidateMonsterName(%q) unexpected error = %v", tt.input, err)
				}
			} else {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("ValidateMonsterName(%q) error = %v, want %v", tt.input, err, tt.wantErr)
				}
			}
		})
	}
}

func TestMonsterService_Rename_Validation(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharacterRepo()
	monRepo := newMockMonsterRepo()
	charRepo.characters["c1"] = corecharacter.Character{ID: "c1", Name: "Hero"}

	svc, err := monster.NewService(charRepo, monRepo, socialtest.Monster(), monster.WithTransactionProvider(&mockTxProvider{}), monster.WithCharacterNames(charRepo))
	if err != nil {
		t.Fatal(err)
	}

	inst, err := svc.TameMonster(ctx, "c1", "slime", "スラりん")
	if err != nil {
		t.Fatalf("TameMonster failed: %v", err)
	}

	invalidCases := []struct {
		name    string
		newName string
		wantErr error
	}{
		{"leading whitespace", " スラりん", monster.ErrInvalidName},
		{"trailing whitespace", "スラりん ", monster.ErrInvalidName},
		{"surrounding whitespace", "  スラりん  ", monster.ErrInvalidName},
		{"fullwidth at symbol", "＠スラりん", monster.ErrInvalidName},
		{"nine runes japanese", "一二三四五六七八九", monster.ErrNameTooLong},
		{"forbidden comma", "スラ,りん", monster.ErrInvalidName},
		{"nbsp", "スラ\u00A0りん", monster.ErrInvalidName},
		{"em space", "スラ\u2003りん", monster.ErrInvalidName},
		{"control char", "スラ\x00りん", monster.ErrInvalidName},
		{"zero-width", "スラ\u200Bりん", monster.ErrInvalidName},
		{"bidi override", "スラ\u202Eりん", monster.ErrInvalidName},
		{"zalgo marks", "ス\u20D0\u20D1\u20D2ラ", monster.ErrInvalidName},
	}

	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := svc.Rename(ctx, "c1", inst.ID, tc.newName)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Rename(%q) error = %v, want %v", tc.newName, err, tc.wantErr)
			}

			// Verify in storage that custom name was not modified
			stored, err := monRepo.FindByID(ctx, inst.ID)
			if err != nil {
				t.Fatalf("FindByID failed: %v", err)
			}
			if stored.CustomName != "スラりん" {
				t.Fatalf("CustomName modified after failed rename: got %q, want %q", stored.CustomName, "スラりん")
			}
		})
	}

	// Valid rename with ASCII @
	formerName := inst.CustomName
	updated, former, err := svc.Rename(ctx, "c1", inst.ID, "@スラりん")
	if err != nil {
		t.Fatalf("Rename with ASCII @ failed: %v", err)
	}
	if former != formerName {
		t.Fatalf("former name = %q, want %q", former, formerName)
	}
	if updated.CustomName != "@スラりん" {
		t.Fatalf("updated CustomName = %q, want %q", updated.CustomName, "@スラりん")
	}

	stored, err := monRepo.FindByID(ctx, inst.ID)
	if err != nil {
		t.Fatalf("FindByID failed: %v", err)
	}
	if stored.CustomName != "@スラりん" {
		t.Fatalf("stored CustomName = %q, want %q", stored.CustomName, "@スラりん")
	}

	// Stripping CR/LF and decode_pt combining marks on Rename
	stripped, _, err := svc.Rename(ctx, "c1", inst.ID, "Ka\u0301\r\nスラ")
	if err != nil {
		t.Fatalf("Rename stripped failed: %v", err)
	}
	if stripped.CustomName != "Kaスラ" {
		t.Fatalf("stripped CustomName = %q, want Kaスラ", stripped.CustomName)
	}
}

func TestMonsterService_TameMonster_Whitespace(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharacterRepo()
	monRepo := newMockMonsterRepo()
	charRepo.characters["c1"] = corecharacter.Character{ID: "c1", Name: "Hero"}
	svc, err := monster.NewService(charRepo, monRepo, socialtest.Monster(), monster.WithTransactionProvider(&mockTxProvider{}), monster.WithCharacterNames(charRepo))
	if err != nil {
		t.Fatal(err)
	}

	if inst, err := svc.TameMonster(ctx, "c1", "king_slime", " King Slime "); err != nil || inst.CustomName != "King Slime" {
		t.Fatalf("ordinary space in encounter name should be allowed and trimmed: inst=%+v, err=%v", inst, err)
	}
	if inst, err := svc.TameMonster(ctx, "c1", "king_slime", "   "); err != nil || inst.CustomName != "king_slime" {
		t.Fatalf("ordinary-space-only encounter name should fall back to monsterID: inst=%+v, err=%v", inst, err)
	}
	for _, bad := range []string{
		"King\u00A0Slime", "King\u2003Slime", "King　Slime", "King\tSlime",
		"\u00A0King Slime", "King Slime\u2003", "\u00A0", "\tKing Slime", "　King Slime",
	} {
		if _, err := svc.TameMonster(ctx, "c1", "king_slime", bad); !errors.Is(err, monster.ErrInvalidName) {
			t.Errorf("TameMonster(%q) = %v, want ErrInvalidName", bad, err)
		}
	}
}

func TestMonsterService_TameMonster_CatalogAtNames(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharacterRepo()
	monRepo := newMockMonsterRepo()
	charRepo.characters["c1"] = corecharacter.Character{ID: "c1", Name: "Hero"}
	svc, err := monster.NewService(charRepo, monRepo, socialtest.Monster(), monster.WithTransactionProvider(&mockTxProvider{}), monster.WithCharacterNames(charRepo))
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		monsterID string
		name      string
	}{
		{"monster-919_Phantom", "エクキュイス@ファントム"},
		{"monster-919_EX_Phantom", "ディスキュイス@ファントム"},
	}
	for _, tc := range cases {
		inst, err := svc.TameMonster(ctx, "c1", tc.monsterID, tc.name)
		if err != nil {
			t.Fatalf("TameMonster(%q, %q) failed: %v", tc.monsterID, tc.name, err)
		}
		if inst.CustomName != tc.name {
			t.Fatalf("CustomName = %q, want %q", inst.CustomName, tc.name)
		}
	}

	// Fill remaining box slots to capacity and confirm @ names report ErrBoxFull.
	for i := len(cases); i < monster.BaseBoxCapacity; i++ {
		if _, err := svc.TameMonster(ctx, "c1", "slime", fmt.Sprintf("fill-%d", i)); err != nil {
			t.Fatalf("fill box %d: %v", i, err)
		}
	}
	for _, tc := range cases {
		if _, err := svc.TameMonster(ctx, "c1", tc.monsterID, tc.name); !errors.Is(err, monster.ErrBoxFull) {
			t.Fatalf("full box TameMonster(%q, %q) = %v, want ErrBoxFull", tc.monsterID, tc.name, err)
		}
	}
}

func TestBoxCapacityForCharacter(t *testing.T) {
	tests := []struct {
		name        string
		jobLevel    int
		level       int
		overMonster int
		wantCap     int
	}{
		{"standard base", 0, 50, 0, 50},
		{"standard tier 1", 0, 50, 1, 100},
		{"standard tier 2", 0, 50, 2, 150},
		{"standard tier 3", 0, 50, 3, 200},
		{"standard tier 4", 0, 50, 4, 250},
		{"standard tier 5 (max)", 0, 50, 5, 300},
		{"standard tier 6 (clamped)", 0, 50, 6, 300},
		{"negative tier (floored)", 0, 50, -1, 50},
		{"high level but low job level does not grant veteran bonus", 0, 100, 0, 50},
		{"high level 99 and low job level", 0, 99, 0, 50},
		{"veteran job level 100 with level 1", 100, 1, 0, 100},
		{"veteran job level 100 with level 1 and tier 5 max", 100, 1, 5, 350},
		{"veteran job level 120 with level 50 and tier 2", 120, 50, 2, 200},
		{"veteran job level 100 with level 1 and tier 6 (clamped)", 100, 1, 6, 350},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			char := corecharacter.Character{
				JobLevel:    tt.jobLevel,
				Level:       tt.level,
				OverMonster: tt.overMonster,
			}
			got := monster.BoxCapacityForCharacter(char)
			if got != tt.wantCap {
				t.Errorf("BoxCapacityForCharacter(%+v) = %d, want %d", char, got, tt.wantCap)
			}
		})
	}
}

func TestMonsterService_TameAndSummary(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharacterRepo()
	monRepo := newMockMonsterRepo()
	charRepo.characters["c1"] = corecharacter.Character{ID: "c1", Name: "Hero", OverMonster: 0}

	svc, err := monster.NewService(charRepo, monRepo, socialtest.Monster(), monster.WithTransactionProvider(&mockTxProvider{}), monster.WithCharacterNames(charRepo))
	if err != nil {
		t.Fatal(err)
	}

	// Initial summary
	summary, err := svc.GetSummary(ctx, "c1")
	if err != nil {
		t.Fatalf("GetSummary failed: %v", err)
	}
	if summary.BoxCount != 0 || summary.BoxCapacity != 50 || summary.HomeCount != 0 || summary.HomeCapacity != 50 {
		t.Errorf("unexpected initial summary: %+v", summary)
	}

	// Tame first monster
	inst, err := svc.TameMonster(ctx, "c1", "slime", "スラりん")
	if err != nil {
		t.Fatalf("TameMonster failed: %v", err)
	}
	if inst.CustomName != "スラりん" || inst.Location != monster.LocationBox {
		t.Errorf("unexpected tamed instance: %+v", inst)
	}

	// Tame with empty custom name defaults to monster ID
	inst2, err := svc.TameMonster(ctx, "c1", "goblin", "")
	if err != nil {
		t.Fatalf("TameMonster 2 failed: %v", err)
	}
	if inst2.CustomName != "goblin" {
		t.Errorf("expected default custom name 'goblin', got %q", inst2.CustomName)
	}

	summary, err = svc.GetSummary(ctx, "c1")
	if err != nil {
		t.Fatalf("GetSummary after second tame failed: %v", err)
	}
	if summary.BoxCount != 2 || len(summary.BoxMonsters) != 2 || len(summary.HomeMonsters) != 0 {
		t.Errorf("expected 2 monsters in box, got %d (list len %d)", summary.BoxCount, len(summary.BoxMonsters))
	}
}

func TestMonsterService_BringToHomeAndDeposit(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharacterRepo()
	monRepo := newMockMonsterRepo()
	charRepo.characters["c1"] = corecharacter.Character{ID: "c1", Name: "Hero", OverMonster: 0}

	svc, err := monster.NewService(charRepo, monRepo, socialtest.Monster(), monster.WithTransactionProvider(&mockTxProvider{}), monster.WithCharacterNames(charRepo))
	if err != nil {
		t.Fatal(err)
	}

	inst1, _ := svc.TameMonster(ctx, "c1", "slime", "スラりん")
	inst2, _ := svc.TameMonster(ctx, "c1", "slime", "スラりん2")

	// Bring to home
	homeInst, err := svc.BringToHome(ctx, "c1", inst1.ID)
	if err != nil {
		t.Fatalf("BringToHome failed: %v", err)
	}
	if homeInst.Location != monster.LocationHome {
		t.Errorf("expected location home, got %s", homeInst.Location)
	}
	// Legacy only matches boxed monsters for つれてく and home ones for あずける.
	if _, err := svc.BringToHome(ctx, "c1", inst1.ID); !errors.Is(err, monster.ErrInvalidLocation) {
		t.Errorf("bring home an at-home monster: %v", err)
	}
	if _, err := svc.DepositToBox(ctx, "c1", inst2.ID); !errors.Is(err, monster.ErrInvalidLocation) {
		t.Errorf("deposit a boxed monster: %v", err)
	}

	// Duplicate name check at home: rename inst2 to "スラりん" and try to bring to home
	_, _, err = svc.Rename(ctx, "c1", inst2.ID, "スラりん")
	if err != nil {
		t.Fatalf("Rename failed: %v", err)
	}
	_, err = svc.BringToHome(ctx, "c1", inst2.ID)
	if err != monster.ErrDuplicatePetNameAtHome {
		t.Errorf("expected ErrDuplicatePetNameAtHome, got %v", err)
	}

	// Rename back and bring to home
	_, _, err = svc.Rename(ctx, "c1", inst2.ID, "スラきち")
	if err != nil {
		t.Fatalf("Rename failed: %v", err)
	}
	_, err = svc.BringToHome(ctx, "c1", inst2.ID)
	if err != nil {
		t.Fatalf("BringToHome inst2 failed: %v", err)
	}

	// Summary check
	summary, err := svc.GetSummary(ctx, "c1")
	if err != nil {
		t.Fatalf("GetSummary failed: %v", err)
	}
	if summary.BoxCount != 0 || summary.HomeCount != 2 {
		t.Errorf("expected 0 box, 2 home, got box %d, home %d", summary.BoxCount, summary.HomeCount)
	}

	// Deposit inst1 back to box
	boxInst, err := svc.DepositToBox(ctx, "c1", inst1.ID)
	if err != nil {
		t.Fatalf("DepositToBox failed: %v", err)
	}
	if boxInst.Location != monster.LocationBox {
		t.Errorf("expected location box, got %s", boxInst.Location)
	}
}

func TestMonsterService_MaxCapacityLimits(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharacterRepo()
	monRepo := newMockMonsterRepo()
	charRepo.characters["c1"] = corecharacter.Character{ID: "c1", Name: "Hero", OverMonster: 0}

	svc, err := monster.NewService(charRepo, monRepo, socialtest.Monster(), monster.WithTransactionProvider(&mockTxProvider{}), monster.WithCharacterNames(charRepo))
	if err != nil {
		t.Fatal(err)
	}

	// Home capacity equals the box capacity (50 at tier 0)
	for i := 1; i <= 50; i++ {
		name := fmt.Sprintf("pet%d", i)
		inst, err := svc.TameMonster(ctx, "c1", "slime", name)
		if err != nil {
			t.Fatalf("TameMonster failed at %d: %v", i, err)
		}
		_, err = svc.BringToHome(ctx, "c1", inst.ID)
		if err != nil {
			t.Fatalf("BringToHome failed at %d: %v", i, err)
		}
	}

	// 51st pet cannot be brought home
	inst9, _ := svc.TameMonster(ctx, "c1", "slime", "pet51")
	_, err = svc.BringToHome(ctx, "c1", inst9.ID)
	if err != monster.ErrHomeFull {
		t.Errorf("expected ErrHomeFull, got %v", err)
	}

	// Fill box to 50 (inst9 is already 1st in box, add 49 more)
	for i := 1; i <= 49; i++ {
		name := fmt.Sprintf("box%d", i)
		_, err := svc.TameMonster(ctx, "c1", "slime", name)
		if err != nil {
			t.Fatalf("TameMonster failed at %d: %v", i, err)
		}
	}

	// 51st taming into box fails with ErrBoxFull
	_, err = svc.TameMonster(ctx, "c1", "slime", "box50")
	if err != monster.ErrBoxFull {
		t.Errorf("expected ErrBoxFull, got %v", err)
	}
	// あずける rejects a full box before looking at the target (farm.cgi azukeru).
	if _, err := svc.DepositToBox(ctx, "c1", inst9.ID); !errors.Is(err, monster.ErrBoxFull) {
		t.Errorf("deposit into a full box: %v", err)
	}
}

func TestMonsterService_SendAndRelease(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharacterRepo()
	monRepo := newMockMonsterRepo()
	charRepo.characters["c1"] = corecharacter.Character{ID: "c1", Name: "Alice"}
	charRepo.characters["c2"] = corecharacter.Character{ID: "c2", Name: "Bob"}

	svc, err := monster.NewService(charRepo, monRepo, socialtest.Monster(), monster.WithTransactionProvider(&mockTxProvider{}), monster.WithCharacterNames(charRepo))
	if err != nil {
		t.Fatal(err)
	}

	inst, err := svc.TameMonster(ctx, "c1", "dragon", "ドラごん")
	if err != nil {
		t.Fatalf("TameMonster failed: %v", err)
	}

	if sent, _, err := svc.SendMonster(ctx, "c1", "Alice", inst.ID); err != nil || sent.ID != inst.ID || sent.CharacterID != "c1" || !sent.CreatedAt.Equal(inst.CreatedAt) {
		t.Fatalf("SendMonster to self = %+v, %v, want same identity %+v", sent, err, inst)
	}

	// Cannot send to non-existent recipient
	_, _, err = svc.SendMonster(ctx, "c1", "Nobody", inst.ID)
	if err != (placelog.RecipientNotFoundError{Name: "Nobody"}) {
		t.Errorf("expected RecipientNotFoundError, got %v", err)
	}

	// Send to Bob
	sent, _, err := svc.SendMonster(ctx, "c1", "Bob", inst.ID)
	if err != nil || sent.ID != inst.ID || sent.CharacterID != "c2" {
		t.Fatalf("SendMonster = %+v, %v", sent, err)
	}

	// Verify Bob owns the dragon in box
	bobSummary, err := svc.GetSummary(ctx, "c2")
	if err != nil {
		t.Fatalf("GetSummary for Bob failed: %v", err)
	}
	if bobSummary.BoxCount != 1 || len(bobSummary.BoxMonsters) != 1 || bobSummary.BoxMonsters[0].CharacterID != "c2" {
		t.Errorf("unexpected Bob summary: %+v", bobSummary)
	}

	// Alice summary is empty
	aliceSummary, _ := svc.GetSummary(ctx, "c1")
	if aliceSummary.BoxCount != 0 {
		t.Errorf("expected Alice box 0, got %d", aliceSummary.BoxCount)
	}

	// Bob releases the dragon
	released, err := svc.ReleaseMonster(ctx, "c2", inst.ID)
	if err != nil || released.ID != inst.ID {
		t.Fatalf("ReleaseMonster = %+v, %v", released, err)
	}

	bobSummary, _ = svc.GetSummary(ctx, "c2")
	if bobSummary.BoxCount != 0 {
		t.Errorf("expected Bob box 0 after release, got %d", bobSummary.BoxCount)
	}
}

// Gift capacity counts the recipient's box against the sender's limit (legacy get_monster_c).
func TestMonsterService_SendCapacityUsesSenderLimit(t *testing.T) {
	recipientSetups := map[string]corecharacter.Character{
		"novice":  {JobLevel: 99, OverMonster: 0},
		"veteran": {JobLevel: 100, OverMonster: 5},
	}
	senders := []struct {
		name               string
		jobLevel, overTier int
		limit              int
	}{
		{"JL99/OM0", 99, 0, 50},
		{"JL99/OM5", 99, 5, 300},
		{"JL100/OM0", 100, 0, 100},
		{"JL100/OM5", 100, 5, 350},
	}
	for recipientName, recipient := range recipientSetups {
		for _, sender := range senders {
			for _, tc := range []struct {
				boxCount int
				wantErr  error
			}{{sender.limit - 1, nil}, {sender.limit, monster.RecipientBoxFullError{Name: "r"}}} {
				t.Run(fmt.Sprintf("%s to %s with %d", sender.name, recipientName, tc.boxCount), func(t *testing.T) {
					ctx := context.Background()
					charRepo := newMockCharacterRepo()
					monRepo := newMockMonsterRepo()
					charRepo.characters["s"] = corecharacter.Character{ID: "s", Name: "s", JobLevel: sender.jobLevel, OverMonster: sender.overTier}
					r := recipient
					r.ID, r.Name = "r", "r"
					charRepo.characters["r"] = r
					for i := 0; i < tc.boxCount; i++ {
						id := fmt.Sprintf("r%d", i)
						monRepo.monsters[id] = monster.MonsterInstance{ID: id, CharacterID: "r", MonsterID: "slime", CustomName: id, Location: monster.LocationBox}
					}
					monRepo.monsters["gift"] = monster.MonsterInstance{ID: "gift", CharacterID: "s", MonsterID: "slime", CustomName: "gift", Location: monster.LocationBox}
					svc, err := monster.NewService(charRepo, monRepo, socialtest.Monster(), monster.WithTransactionProvider(&mockTxProvider{}), monster.WithCharacterNames(charRepo))
					if err != nil {
						t.Fatal(err)
					}

					if _, _, err := svc.SendMonster(ctx, "s", "r", "gift"); !errors.Is(err, tc.wantErr) {
						t.Fatalf("SendMonster: got %v, want %v", err, tc.wantErr)
					}
					wantOwner := "r"
					if tc.wantErr != nil {
						wantOwner = "s"
					}
					if got := monRepo.monsters["gift"].CharacterID; got != wantOwner {
						t.Fatalf("gift owner = %s, want %s", got, wantOwner)
					}
				})
			}
		}
	}
}

func TestMonsterService_LocationAndOwnershipMatrix(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharacterRepo()
	monRepo := newMockMonsterRepo()
	charRepo.characters["c1"] = corecharacter.Character{ID: "c1", Name: "Alice", OverMonster: 0}
	charRepo.characters["c2"] = corecharacter.Character{ID: "c2", Name: "Bob", OverMonster: 0}

	svc, err := monster.NewService(charRepo, monRepo, socialtest.Monster(), monster.WithTransactionProvider(&mockTxProvider{}), monster.WithCharacterNames(charRepo))
	if err != nil {
		t.Fatal(err)
	}

	// Create a home pet for c1 and fill c1's box to capacity (50) to verify full-box bypass is blocked
	homePet, err := svc.TameMonster(ctx, "c1", "slime", "家スラ")
	if err != nil {
		t.Fatalf("TameMonster homePet failed: %v", err)
	}
	if _, err := svc.BringToHome(ctx, "c1", homePet.ID); err != nil {
		t.Fatalf("BringToHome failed: %v", err)
	}
	for i := 0; i < monster.BaseBoxCapacity; i++ {
		if _, err := svc.TameMonster(ctx, "c1", "slime", fmt.Sprintf("箱%d", i)); err != nil {
			t.Fatalf("TameMonster box fill %d failed: %v", i, err)
		}
	}

	// Verify DepositToBox fails with ErrBoxFull when box is full
	if _, err := svc.DepositToBox(ctx, "c1", homePet.ID); !errors.Is(err, monster.ErrBoxFull) {
		t.Fatalf("DepositToBox on full box: got %v, want %v", err, monster.ErrBoxFull)
	}
	boxed, err := monRepo.ListByCharacterIDAndLocation(ctx, "c1", monster.LocationBox)
	if err != nil || len(boxed) != monster.BaseBoxCapacity {
		t.Fatalf("full box: got %d monsters, %v", len(boxed), err)
	}
	if _, _, err := svc.SendMonster(ctx, "c1", "Alice", boxed[0].ID); !errors.Is(err, monster.RecipientBoxFullError{Name: "Alice"}) {
		t.Fatalf("SendMonster to self on full box: got %v", err)
	}

	// Create a boxed monster for c2
	otherBoxMon, err := svc.TameMonster(ctx, "c2", "goblin", "他箱ゴブ")
	if err != nil {
		t.Fatalf("TameMonster otherBoxMon failed: %v", err)
	}

	// 1. Owned LocationHome is rejected with ErrInvalidLocation across Rename, SendMonster, ReleaseMonster
	if _, _, err := svc.Rename(ctx, "c1", homePet.ID, "改名不可"); !errors.Is(err, monster.ErrInvalidLocation) {
		t.Fatalf("Rename on home pet: got %v, want %v", err, monster.ErrInvalidLocation)
	}
	if _, _, err := svc.SendMonster(ctx, "c1", "Bob", homePet.ID); !errors.Is(err, monster.ErrInvalidLocation) {
		t.Fatalf("SendMonster on home pet: got %v, want %v", err, monster.ErrInvalidLocation)
	}
	if _, err := svc.ReleaseMonster(ctx, "c1", homePet.ID); !errors.Is(err, monster.ErrInvalidLocation) {
		t.Fatalf("ReleaseMonster on home pet: got %v, want %v", err, monster.ErrInvalidLocation)
	}

	// Verify home pet state was not mutated
	storedHome, err := monRepo.FindByID(ctx, homePet.ID)
	if err != nil {
		t.Fatalf("FindByID homePet failed: %v", err)
	}
	if storedHome.CharacterID != "c1" || storedHome.Location != monster.LocationHome || storedHome.CustomName != "家スラ" {
		t.Fatalf("homePet state mutated after rejected ops: %+v", storedHome)
	}

	// 2. Unowned monster (both LocationHome and LocationBox) is rejected with ErrForbidden
	if _, _, err := svc.Rename(ctx, "c2", homePet.ID, "乗っ取り"); !errors.Is(err, monster.ErrForbidden) {
		t.Fatalf("Rename unowned home pet: got %v, want %v", err, monster.ErrForbidden)
	}
	if _, _, err := svc.Rename(ctx, "c1", otherBoxMon.ID, "乗っ取り"); !errors.Is(err, monster.ErrForbidden) {
		t.Fatalf("Rename unowned box monster: got %v, want %v", err, monster.ErrForbidden)
	}
	if _, _, err := svc.SendMonster(ctx, "c1", "Bob", otherBoxMon.ID); !errors.Is(err, monster.ErrForbidden) {
		t.Fatalf("SendMonster unowned box monster: got %v, want %v", err, monster.ErrForbidden)
	}
	if _, _, err := svc.SendMonster(ctx, "c1", "Alice", otherBoxMon.ID); !errors.Is(err, monster.ErrForbidden) {
		t.Fatalf("SendMonster unowned box monster to self: got %v, want %v", err, monster.ErrForbidden)
	}
	if _, err := svc.ReleaseMonster(ctx, "c1", otherBoxMon.ID); !errors.Is(err, monster.ErrForbidden) {
		t.Fatalf("ReleaseMonster unowned box monster: got %v, want %v", err, monster.ErrForbidden)
	}

	storedOther, err := monRepo.FindByID(ctx, otherBoxMon.ID)
	if err != nil {
		t.Fatalf("FindByID otherBoxMon failed: %v", err)
	}
	if storedOther.CharacterID != "c2" || storedOther.Location != monster.LocationBox || storedOther.CustomName != "他箱ゴブ" {
		t.Fatalf("otherBoxMon state mutated after rejected ops: %+v", storedOther)
	}
}

func TestMonsterService_GodHomeCompanions(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharacterRepo()
	monRepo := newMockMonsterRepo()
	compStore := newMockHomeCompanionStore()
	charRepo.characters["c1"] = corecharacter.Character{ID: "c1", Name: "Alice", OverMonster: 0}
	charRepo.characters["c2"] = corecharacter.Character{ID: "c2", Name: "Bob", OverMonster: 0}

	svc, err := monster.NewService(
		charRepo,
		monRepo, socialtest.Monster(),
		monster.WithTransactionProvider(&mockTxProvider{}),
		monster.WithHomeCompanionStore(compStore),
	)
	if err != nil {
		t.Fatal(err)
	}

	createdAt := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	compStore.companions["comp-ortega"] = monster.HomeCompanion{
		ID:          "comp-ortega",
		CharacterID: "c1",
		MonsterID:   "chr_029",
		CustomName:  "オルテガ",
		CreatedAt:   createdAt,
	}
	compStore.companions["comp-cat"] = monster.HomeCompanion{
		ID:          "comp-cat",
		CharacterID: "c1",
		MonsterID:   "monster-211",
		CustomName:  "白猫",
		CreatedAt:   createdAt,
	}

	// 1. GetSummary reflects God companions in HomeCount and HomeMonsters
	summaryAll, err := svc.GetSummary(ctx, "c1")
	if err != nil {
		t.Fatalf("GetSummary all failed: %v", err)
	}
	if summaryAll.HomeCount != 2 || summaryAll.BoxCount != 0 || len(summaryAll.BoxMonsters) != 0 || len(summaryAll.HomeMonsters) != 2 {
		t.Fatalf("unexpected GetSummary all: %+v", summaryAll)
	}
	for _, m := range summaryAll.HomeMonsters {
		if m.Location != monster.LocationHome {
			t.Fatalf("companion listed outside the home: %+v", m)
		}
	}

	// 2. Duplicate name collision against God companion at home is rejected
	dupMon, err := svc.TameMonster(ctx, "c1", "slime", "オルテガ")
	if err != nil {
		t.Fatalf("TameMonster dupMon failed: %v", err)
	}
	if _, err := svc.BringToHome(ctx, "c1", dupMon.ID); !errors.Is(err, monster.ErrDuplicatePetNameAtHome) {
		t.Fatalf("BringToHome colliding with God companion name: got %v, want %v", err, monster.ErrDuplicatePetNameAtHome)
	}

	// 3. Mixed capacity enforcement: 2 God companions + 48 character_monsters = 50 total -> 51st rejected with ErrHomeFull
	for i := 1; i <= 48; i++ {
		m, err := svc.TameMonster(ctx, "c1", "slime", fmt.Sprintf("ペット%d", i))
		if err != nil {
			t.Fatalf("TameMonster %d failed: %v", i, err)
		}
		if _, err := svc.BringToHome(ctx, "c1", m.ID); err != nil {
			t.Fatalf("BringToHome %d failed: %v", i, err)
		}
	}
	extraMon, err := svc.TameMonster(ctx, "c1", "slime", "ペット49")
	if err != nil {
		t.Fatalf("TameMonster extraMon failed: %v", err)
	}
	if _, err := svc.BringToHome(ctx, "c1", extraMon.ID); !errors.Is(err, monster.ErrHomeFull) {
		t.Fatalf("BringToHome 51st combined pet: got %v, want %v", err, monster.ErrHomeFull)
	}

	// 4. Unowned God companion deposit is rejected with ErrForbidden
	if _, err := svc.DepositToBox(ctx, "c2", "comp-ortega"); !errors.Is(err, monster.ErrForbidden) {
		t.Fatalf("DepositToBox unowned God companion: got %v, want %v", err, monster.ErrForbidden)
	}

	// 5. Full box blocks depositing a God companion without deleting it from home_members
	// Currently c1 has 2 monsters in box (dupMon, extraMon); add 48 more to reach 50
	var tempBoxIDs []string
	for i := 1; i <= 48; i++ {
		m, err := svc.TameMonster(ctx, "c1", "slime", fmt.Sprintf("箱満%d", i))
		if err != nil {
			t.Fatalf("TameMonster fill %d failed: %v", i, err)
		}
		tempBoxIDs = append(tempBoxIDs, m.ID)
	}
	if _, err := svc.DepositToBox(ctx, "c1", "comp-ortega"); !errors.Is(err, monster.ErrBoxFull) {
		t.Fatalf("DepositToBox God companion on full box: got %v, want %v", err, monster.ErrBoxFull)
	}
	if _, ok := compStore.companions["comp-ortega"]; !ok {
		t.Fatalf("comp-ortega was removed from HomeCompanionStore despite ErrBoxFull")
	}
	if _, err := monRepo.FindByID(ctx, "comp-ortega"); !errors.Is(err, monster.ErrMonsterNotFound) {
		t.Fatalf("comp-ortega should not exist in character_monsters after ErrBoxFull, got %v", err)
	}

	// Free one box slot
	if _, err := svc.ReleaseMonster(ctx, "c1", tempBoxIDs[0]); err != nil {
		t.Fatalf("ReleaseMonster failed: %v", err)
	}

	// 6. DepositToBox moves God companion from HomeCompanionStore to character_monsters (location=box),
	// preserving ID, CharacterID, MonsterID (icon), CustomName, and CreatedAt.
	deposited, err := svc.DepositToBox(ctx, "c1", "comp-ortega")
	if err != nil {
		t.Fatalf("DepositToBox comp-ortega failed: %v", err)
	}
	if deposited.ID != "comp-ortega" || deposited.CharacterID != "c1" || deposited.MonsterID != "chr_029" || deposited.CustomName != "オルテガ" || deposited.Location != monster.LocationBox || !deposited.CreatedAt.Equal(createdAt) {
		t.Fatalf("unexpected deposited companion: %+v", deposited)
	}
	if _, ok := compStore.companions["comp-ortega"]; ok {
		t.Fatalf("comp-ortega still present in HomeCompanionStore after DepositToBox")
	}

	// 7. BringToHome brings the deposited God companion back to home, preserving identity, icon, and ownership
	broughtBack, err := svc.BringToHome(ctx, "c1", "comp-ortega")
	if err != nil {
		t.Fatalf("BringToHome comp-ortega failed: %v", err)
	}
	if broughtBack.ID != "comp-ortega" || broughtBack.CharacterID != "c1" || broughtBack.MonsterID != "chr_029" || broughtBack.CustomName != "オルテガ" || broughtBack.Location != monster.LocationHome {
		t.Fatalf("unexpected broughtBack companion: %+v", broughtBack)
	}
}

func TestMonsterService_BoxEntryOrder(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharacterRepo()
	monRepo := newMockMonsterRepo()
	charRepo.characters["alice"] = corecharacter.Character{ID: "alice", Name: "Alice"}
	charRepo.characters["bob"] = corecharacter.Character{ID: "bob", Name: "Bob"}
	svc, err := monster.NewService(charRepo, monRepo, socialtest.Monster(), monster.WithTransactionProvider(&mockTxProvider{}), monster.WithCharacterNames(charRepo))
	if err != nil {
		t.Fatal(err)
	}

	boxIDs := func(charID string) []string {
		t.Helper()
		summary, err := svc.GetSummary(ctx, charID)
		if err != nil {
			t.Fatalf("GetSummary(%s): %v", charID, err)
		}
		var ids []string
		for _, m := range summary.BoxMonsters {
			ids = append(ids, m.ID)
		}
		return ids
	}

	// Older Alice monster gifted to Bob after Bob tames a newer monster appends to Bob's box.
	older := monster.MonsterInstance{
		ID: "m-older", CharacterID: "alice", MonsterID: "slime", CustomName: "古スラ",
		Location: monster.LocationBox, CreatedAt: time.Unix(100, 0).UTC(), UpdatedAt: time.Unix(100, 0).UTC(),
	}
	if err := monRepo.Save(ctx, older); err != nil {
		t.Fatal(err)
	}
	b1, err := svc.TameMonster(ctx, "bob", "slime", "ボブ1")
	if err != nil {
		t.Fatal(err)
	}
	b2, err := svc.TameMonster(ctx, "bob", "goblin", "ボブ2")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.SendMonster(ctx, "alice", "Bob", older.ID); err != nil {
		t.Fatal(err)
	}
	if got, want := boxIDs("bob"), []string{b1.ID, b2.ID, older.ID}; !slices.Equal(got, want) {
		t.Fatalf("after cross-char gift = %v, want %v", got, want)
	}

	// Self gift moves the selected entry to the end.
	if _, _, err := svc.SendMonster(ctx, "bob", "Bob", b1.ID); err != nil {
		t.Fatal(err)
	}
	if got, want := boxIDs("bob"), []string{b2.ID, older.ID, b1.ID}; !slices.Equal(got, want) {
		t.Fatalf("after self gift = %v, want %v", got, want)
	}

	// Rename keeps position.
	if _, _, err := svc.Rename(ctx, "bob", older.ID, "改名古"); err != nil {
		t.Fatal(err)
	}
	if got, want := boxIDs("bob"), []string{b2.ID, older.ID, b1.ID}; !slices.Equal(got, want) {
		t.Fatalf("after rename = %v, want %v", got, want)
	}

	// BringToHome and DepositToBox move the deposited entry to the end of the box.
	if _, err := svc.BringToHome(ctx, "bob", b2.ID); err != nil {
		t.Fatal(err)
	}
	if got, want := boxIDs("bob"), []string{older.ID, b1.ID}; !slices.Equal(got, want) {
		t.Fatalf("after bring home = %v, want %v", got, want)
	}
	if _, err := svc.DepositToBox(ctx, "bob", b2.ID); err != nil {
		t.Fatal(err)
	}
	if got, want := boxIDs("bob"), []string{older.ID, b1.ID, b2.ID}; !slices.Equal(got, want) {
		t.Fatalf("after deposit = %v, want %v", got, want)
	}

	// Release preserves remaining order.
	if _, err := svc.ReleaseMonster(ctx, "bob", b1.ID); err != nil {
		t.Fatal(err)
	}
	if got, want := boxIDs("bob"), []string{older.ID, b2.ID}; !slices.Equal(got, want) {
		t.Fatalf("after release = %v, want %v", got, want)
	}

	// Self gift at capacity makes no change.
	for i := len(boxIDs("bob")); i < monster.BaseBoxCapacity; i++ {
		if _, err := svc.TameMonster(ctx, "bob", "slime", fmt.Sprintf("枠%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	beforeFull := boxIDs("bob")
	if _, _, err := svc.SendMonster(ctx, "bob", "Bob", older.ID); !errors.Is(err, monster.RecipientBoxFullError{Name: "Bob"}) {
		t.Fatalf("self gift at capacity = %v, want RecipientBoxFullError", err)
	}
	if got := boxIDs("bob"); !slices.Equal(got, beforeFull) {
		t.Fatalf("order changed after full self gift: %v != %v", got, beforeFull)
	}
}

func TestListBoxMonsters_CanonicalizesIDs(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharacterRepo()
	monsterRepo := newMockMonsterRepo()
	_ = monsterRepo.Save(ctx, monster.MonsterInstance{ID: "m1", CharacterID: "hero", MonsterID: "ordinary-00-monster-29", Location: monster.LocationBox})
	_ = monsterRepo.Save(ctx, monster.MonsterInstance{ID: "m2", CharacterID: "hero", MonsterID: "ordinary-00-monster-38", Location: monster.LocationBox})
	_ = monsterRepo.Save(ctx, monster.MonsterInstance{ID: "m3", CharacterID: "hero", MonsterID: "unknown-id", Location: monster.LocationBox})
	_ = monsterRepo.Save(ctx, monster.MonsterInstance{ID: "m4", CharacterID: "hero", MonsterID: "ordinary-00-monster-29", Location: monster.LocationHome})

	base, err := stagedata.LoadSpeciesCatalog()
	if err != nil {
		t.Fatal(err)
	}
	species := base.WithoutAliases("ordinary-00-monster-38")

	svc, err := monster.NewService(charRepo, monsterRepo, socialtest.Monster(), monster.WithTransactionProvider(txtest.Passthrough{}), monster.WithSpeciesCatalog(species))
	if err != nil {
		t.Fatal(err)
	}
	got, err := svc.ListBoxMonsters(ctx, "hero")
	if err != nil {
		t.Fatalf("ListBoxMonsters failed: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("len = %d, want 3 (%+v)", len(got), got)
	}
	wantIDs := []string{"monster-001", "ordinary-00-monster-38", "unknown-id"}
	for i, want := range wantIDs {
		if got[i].MonsterID != want {
			t.Errorf("got[%d].MonsterID = %q, want %q", i, got[i].MonsterID, want)
		}
	}

	// Zero species catalog preserves stored IDs as-is.
	zeroSvc, err := monster.NewService(charRepo, monsterRepo, socialtest.Monster(), monster.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	zeroGot, err := zeroSvc.ListBoxMonsters(ctx, "hero")
	if err != nil {
		t.Fatalf("ListBoxMonsters (zero catalog) failed: %v", err)
	}
	if zeroGot[0].MonsterID != "ordinary-00-monster-29" {
		t.Errorf("zero catalog changed ID to %q", zeroGot[0].MonsterID)
	}
}

func TestListHomeMonsters(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharacterRepo()
	monsterRepo := newMockMonsterRepo()
	companions := newMockHomeCompanionStore()
	now := time.Now().UTC()

	_ = monsterRepo.Save(ctx, monster.MonsterInstance{ID: "box-1", CharacterID: "hero", MonsterID: "slime", Location: monster.LocationBox})
	_ = monsterRepo.Save(ctx, monster.MonsterInstance{ID: "home-1", CharacterID: "hero", MonsterID: "dragon", CustomName: "Draco", Location: monster.LocationHome, CreatedAt: now, UpdatedAt: now})
	companions.companions["comp-1"] = monster.HomeCompanion{ID: "comp-1", CharacterID: "hero", MonsterID: "npc-icon", CustomName: "Ortega", CreatedAt: now}

	svc, err := monster.NewService(charRepo, monsterRepo, socialtest.Monster(), monster.WithTransactionProvider(txtest.Passthrough{}), monster.WithHomeCompanionStore(companions))
	if err != nil {
		t.Fatal(err)
	}
	got, err := svc.ListHomeMonsters(ctx, "hero")
	if err != nil {
		t.Fatalf("ListHomeMonsters failed: %v", err)
	}
	if len(got) != 2 || got[0].ID != "home-1" || got[1].ID != "comp-1" || got[1].CustomName != "Ortega" || got[1].MonsterID != "npc-icon" || got[1].Location != monster.LocationHome {
		t.Fatalf("ListHomeMonsters = %+v", got)
	}

	// Nil companion store still returns home monsters.
	noCompSvc, err := monster.NewService(charRepo, monsterRepo, socialtest.Monster(), monster.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	gotNoComp, err := noCompSvc.ListHomeMonsters(ctx, "hero")
	if err != nil || len(gotNoComp) != 1 || gotNoComp[0].ID != "home-1" {
		t.Fatalf("ListHomeMonsters (no companions) = %+v, %v", gotNoComp, err)
	}

	// Companion store error propagates.
	wantErr := errors.New("companion read failed")
	companions.listErr = wantErr
	if _, err := svc.ListHomeMonsters(ctx, "hero"); !errors.Is(err, wantErr) {
		t.Fatalf("expected %v, got %v", wantErr, err)
	}
}
