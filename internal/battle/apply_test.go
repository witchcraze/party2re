package battle_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/economy"
)

func TestApplyPostBattleResult_SingleCharacter_FullDepot_LostDrops(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()
	equipRepo := newMockEquipRepo()
	depotRepo := newMockDepotRepo()

	char := corecharacter.Character{
		ID:         "char-full-depot",
		Name:       "満杯勇者",
		JobID:      "job-warrior",
		Level:      1,
		Experience: 0,
		JobLevel:   1,
		Stats: corecharacter.Stats{
			HP:    100,
			MaxHP: 100,
		},
	}
	_ = charRepo.Update(ctx, char)

	// The occupied tool hand forces the treasure to the depot.
	inv, _ := coreinventory.New("char-full-depot")
	item1, _ := coreitem.NewInstance("item-dummy-1", 1)
	if err := inv.Add(item1); err != nil {
		t.Fatal(err)
	}
	_ = invRepo.Save(ctx, inv)

	// Depot full with items matching refreshed capacity for JobLevel
	depCap := depot.CalculateCapacity(char.JobLevel, 0, 0)
	dep, _ := depot.NewDepotWithCapacity("char-full-depot", char.JobLevel, 0, 0)
	for i := 0; i < depCap; i++ {
		depotItem, _ := coreitem.NewInstance(fmt.Sprintf("item-existing-in-depot-%d", i), 1)
		if err := dep.AddItem(depotItem); err != nil {
			t.Fatalf("failed to add item %d: %v", i, err)
		}
	}
	_ = depotRepo.Save(ctx, dep)

	txProv := &mockTxProvider{}
	txRunner, _ := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(txProv))

	svc := battle.NewService(
		battle.WithCharacterRepository(charRepo),
		battle.WithInventoryRepository(invRepo),
		battle.WithEquipmentRepository(equipRepo),
		battle.WithDepotRepository(depotRepo),
		battle.WithTransactionRunner(txRunner),
	)

	battleRes := corebattle.PartyBattleResult{
		Outcome:    corebattle.OutcomeWin,
		WinnerSide: "allies",
		RemainingHP: map[string]int{
			"char-full-depot": 100,
		},
		TotalReward: corebattle.Reward{
			Currency: 10,
		},
	}

	req := battle.ApplyPostBattleRequest{
		CharacterIDs:   []string{"char-full-depot"},
		BattleResult:   battleRes,
		RecipientDrops: map[string][]string{"char-full-depot": {"item-rare-drop"}},
	}

	resp, err := svc.ApplyPostBattleResult(ctx, req)
	if err != nil {
		t.Fatalf("ApplyPostBattleResult failed: %v", err)
	}

	// Inventory was full -> 0 inventory drops
	if len(resp.InventoryDrops["char-full-depot"]) != 0 {
		t.Errorf("expected 0 inventory drops, got %d", len(resp.InventoryDrops["char-full-depot"]))
	}
	// Depot was full -> 0 depot deliveries (must NOT falsely report item-rare-drop was delivered)
	if len(resp.DepotDeliveries["char-full-depot"]) != 0 {
		t.Errorf("expected 0 depot deliveries on full depot, got %d", len(resp.DepotDeliveries["char-full-depot"]))
	}
	// LostDrops must contain item-rare-drop
	lost := resp.LostDrops["char-full-depot"]
	if len(lost) != 1 || lost[0].DefinitionID != "item-rare-drop" {
		t.Errorf("expected 1 lost drop (item-rare-drop), got %+v", lost)
	}

	// Verify depot was not modified or corrupted
	savedDepot, _ := depotRepo.FindByCharacterID(ctx, "char-full-depot")
	if len(savedDepot.Items) != depCap {
		t.Errorf("depot items modified unexpectedly: %+v", savedDepot.Items)
	}
}

func TestApplyPostBattleResult_MultiCharacter_FullDepot_LostDrops(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()
	equipRepo := newMockEquipRepo()
	depotRepo := newMockDepotRepo()

	c1 := corecharacter.Character{
		ID:       "char-multi-1",
		Name:     "PartyLeader",
		JobID:    "job-warrior",
		Level:    1,
		Stats:    corecharacter.Stats{HP: 100, MaxHP: 100},
		JobLevel: 1,
	}
	c2 := corecharacter.Character{
		ID:       "char-multi-2",
		Name:     "PartyMember",
		JobID:    "job-mage",
		Level:    1,
		Stats:    corecharacter.Stats{HP: 80, MaxHP: 80},
		JobLevel: 1,
	}
	_ = charRepo.Update(ctx, c1)
	_ = charRepo.Update(ctx, c2)

	// c1 has an occupied tool hand and a full depot.
	inv1, _ := coreinventory.New("char-multi-1")
	i1, _ := coreitem.NewInstance("dummy-1", 1)
	if err := inv1.Add(i1); err != nil {
		t.Fatal(err)
	}
	_ = invRepo.Save(ctx, inv1)

	depCap1 := depot.CalculateCapacity(c1.JobLevel, 0, 0)
	dep1, _ := depot.NewDepotWithCapacity("char-multi-1", c1.JobLevel, 0, 0)
	for i := 0; i < depCap1; i++ {
		d, _ := coreitem.NewInstance(fmt.Sprintf("existing-depot-item-%d", i), 1)
		if err := dep1.AddItem(d); err != nil {
			t.Fatalf("failed to add item %d to dep1: %v", i, err)
		}
	}
	_ = depotRepo.Save(ctx, dep1)

	// c2 has an occupied tool hand and space in the depot.
	inv2, _ := coreinventory.New("char-multi-2")
	i3, _ := coreitem.NewInstance("dummy-3", 1)
	if err := inv2.Add(i3); err != nil {
		t.Fatal(err)
	}
	_ = invRepo.Save(ctx, inv2)

	dep2, _ := depot.NewDepot("char-multi-2")
	dep2.Capacity = 2
	_ = depotRepo.Save(ctx, dep2)

	txProv := &mockTxProvider{}
	svc := battle.NewService(
		battle.WithCharacterRepository(charRepo),
		battle.WithInventoryRepository(invRepo),
		battle.WithEquipmentRepository(equipRepo),
		battle.WithDepotRepository(depotRepo),
		battle.WithTransactionProvider(txProv),
	)

	battleRes := corebattle.PartyBattleResult{
		Outcome:    corebattle.OutcomeWin,
		WinnerSide: "allies",
		RemainingHP: map[string]int{
			"char-multi-1": 100,
			"char-multi-2": 80,
		},
		TotalReward: corebattle.Reward{
			Experience: 0,
			Currency:   20,
		},
	}

	req := battle.ApplyPostBattleRequest{
		CharacterIDs: []string{"char-multi-1", "char-multi-2"},
		BattleResult: battleRes,
		RecipientDrops: map[string][]string{
			"char-multi-1": {"drop-item-1"},
			"char-multi-2": {"drop-item-2"},
		},
	}

	resp, err := svc.ApplyPostBattleResult(ctx, req)
	if err != nil {
		t.Fatalf("ApplyPostBattleResult failed: %v", err)
	}

	// c1: full depot -> delivery must be 0, lost must be 1
	if len(resp.DepotDeliveries["char-multi-1"]) != 0 {
		t.Errorf("c1 expected 0 depot deliveries, got %d", len(resp.DepotDeliveries["char-multi-1"]))
	}
	if len(resp.LostDrops["char-multi-1"]) != 1 || resp.LostDrops["char-multi-1"][0].DefinitionID != "drop-item-1" {
		t.Errorf("c1 expected 1 lost drop (drop-item-1), got %+v", resp.LostDrops["char-multi-1"])
	}

	// c2: depot has space -> delivery must be 1, lost must be 0
	if len(resp.DepotDeliveries["char-multi-2"]) != 1 || resp.DepotDeliveries["char-multi-2"][0].DefinitionID != "drop-item-2" {
		t.Errorf("c2 expected 1 depot delivery (drop-item-2), got %+v", resp.DepotDeliveries["char-multi-2"])
	}
	if len(resp.LostDrops["char-multi-2"]) != 0 {
		t.Errorf("c2 expected 0 lost drops, got %d", len(resp.LostDrops["char-multi-2"]))
	}
}

func TestApplyPostBattleResult_NilDepotRepo_LostDrops(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()
	equipRepo := newMockEquipRepo()

	char := corecharacter.Character{
		ID:         "char-no-depot-svc",
		Name:       "倉庫無し勇者",
		JobID:      "job-warrior",
		Level:      1,
		Experience: 0,
		JobLevel:   1,
		Stats:      corecharacter.Stats{HP: 100, MaxHP: 100},
	}
	_ = charRepo.Update(ctx, char)

	// The occupied tool hand forces the treasure to the depot.
	inv, _ := coreinventory.New("char-no-depot-svc")
	item1, _ := coreitem.NewInstance("item-dummy-1", 1)
	_ = inv.Add(item1)
	_ = invRepo.Save(ctx, inv)

	txProv := &mockTxProvider{}
	txRunner, _ := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(txProv))

	// Service WITHOUT DepotRepository
	svc := battle.NewService(
		battle.WithCharacterRepository(charRepo),
		battle.WithInventoryRepository(invRepo),
		battle.WithEquipmentRepository(equipRepo),
		battle.WithTransactionRunner(txRunner),
	)

	battleRes := corebattle.PartyBattleResult{
		Outcome:    corebattle.OutcomeWin,
		WinnerSide: "allies",
		RemainingHP: map[string]int{
			"char-no-depot-svc": 100,
		},
		TotalReward: corebattle.Reward{
			Experience: 10,
			Currency:   10,
		},
	}

	req := battle.ApplyPostBattleRequest{
		CharacterIDs:   []string{"char-no-depot-svc"},
		BattleResult:   battleRes,
		RecipientDrops: map[string][]string{"char-no-depot-svc": {"item-overflow-drop"}},
	}

	resp, err := svc.ApplyPostBattleResult(ctx, req)
	if err != nil {
		t.Fatalf("ApplyPostBattleResult failed: %v", err)
	}

	// With nil depotRepo, overflow drop must NOT be reported as delivered to depot
	if len(resp.DepotDeliveries["char-no-depot-svc"]) != 0 {
		t.Errorf("expected 0 depot deliveries when depotRepo is nil, got %d", len(resp.DepotDeliveries["char-no-depot-svc"]))
	}
	// Must be recorded as LostDrops
	lost := resp.LostDrops["char-no-depot-svc"]
	if len(lost) != 1 || lost[0].DefinitionID != "item-overflow-drop" {
		t.Errorf("expected 1 lost drop (item-overflow-drop), got %+v", lost)
	}
}

func TestApplyPostBattleResult_ProgressionError_Propagated(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()
	equipRepo := newMockEquipRepo()

	// Level = 0 is invalid for progression (progression.ErrInvalidCharacterLevel)
	char := corecharacter.Character{
		ID:       "char-invalid-level",
		Name:     "無効勇者",
		JobID:    "job-warrior",
		Level:    0, // invalid level triggers progression error
		JobLevel: 1,
		Stats:    corecharacter.Stats{HP: 100, MaxHP: 100},
	}
	_ = charRepo.Update(ctx, char)

	txProv := &mockTxProvider{}
	svc := battle.NewService(
		battle.WithCharacterRepository(charRepo),
		battle.WithInventoryRepository(invRepo),
		battle.WithEquipmentRepository(equipRepo),
		battle.WithTransactionProvider(txProv),
	)

	battleRes := corebattle.PartyBattleResult{
		Outcome:    corebattle.OutcomeWin,
		WinnerSide: "allies",
		RemainingHP: map[string]int{
			"char-invalid-level": 100,
		},
		TotalReward: corebattle.Reward{
			Experience: 100,
			Currency:   50,
		},
	}

	req := battle.ApplyPostBattleRequest{
		CharacterIDs: []string{"char-invalid-level"},
		BattleResult: battleRes,
	}

	_, err := svc.ApplyPostBattleResult(ctx, req)
	if err == nil {
		t.Fatalf("expected progression error to be propagated, but got nil")
	}
}

func TestApplyPostBattleResult_RemainingStatus(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()
	equipRepo := newMockEquipRepo()

	char := corecharacter.Character{
		ID:       "char-status",
		Name:     "状態異常勇者",
		Level:    1,
		JobLevel: 1,
		Stats:    corecharacter.Stats{HP: 100, MaxHP: 100},
	}
	_ = charRepo.Update(ctx, char)

	txProv := &mockTxProvider{}
	svc := battle.NewService(
		battle.WithCharacterRepository(charRepo),
		battle.WithInventoryRepository(invRepo),
		battle.WithEquipmentRepository(equipRepo),
		battle.WithTransactionProvider(txProv),
	)

	battleRes := corebattle.PartyBattleResult{
		Outcome:    corebattle.OutcomeWin,
		WinnerSide: "allies",
		RemainingHP: map[string]int{
			"char-status": 50,
		},
		RemainingStatus: map[string]string{
			"char-status": "poison",
		},
	}

	req := battle.ApplyPostBattleRequest{
		CharacterIDs: []string{"char-status"},
		BattleResult: battleRes,
	}

	resp, err := svc.ApplyPostBattleResult(ctx, req)
	if err != nil {
		t.Fatalf("ApplyPostBattleResult failed: %v", err)
	}

	if resp.RemainingStatus == nil || resp.RemainingStatus["char-status"] != "poison" {
		t.Errorf("expected RemainingStatus to contain poison, got: %+v", resp.RemainingStatus)
	}
}

func TestApplyPostBattleResult_RecordMonsterDefeat(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()
	equipRepo := newMockEquipRepo()
	txProv := &mockTxProvider{}

	char1 := corecharacter.Character{
		ID:    "char-p1",
		Name:  "勇者",
		JobID: "job-01",
		Stats: corecharacter.Stats{HP: 100, MaxHP: 100},
	}
	char2 := corecharacter.Character{
		ID:    "char-p2",
		Name:  "魔法使い",
		JobID: "job-02",
		Stats: corecharacter.Stats{HP: 80, MaxHP: 80},
	}
	_ = charRepo.Update(ctx, char1)
	_ = charRepo.Update(ctx, char2)
	inv1, _ := coreinventory.New("char-p1")
	inv2, _ := coreinventory.New("char-p2")
	_ = invRepo.Save(ctx, inv1)
	_ = invRepo.Save(ctx, inv2)

	tamer := &mockMonsterTamer{}
	recorder := &mockMonsterDefeatRecorder{}

	svc := battle.NewService(
		battle.WithCharacterRepository(charRepo),
		battle.WithInventoryRepository(invRepo),
		battle.WithEquipmentRepository(equipRepo),
		battle.WithTransactionProvider(txProv),
		battle.WithMonsterTamer(tamer),
		battle.WithMonsterDefeatRecorder(recorder),
	)

	slime := battle.DefeatedMonsterRecord{
		MonsterID:        "monster-002",
		MonsterName:      "スライム",
		Habitat:          "迷いの森",
		Icon:             "mon/002.gif",
		Strong:           battle.Strong(15, 5, 12, 8, 6),
		HP:               15,
		MP:               5,
		Attack:           12,
		Defense:          8,
		Agility:          6,
		ExperienceReward: 10,
		GoldReward:       7,
	}

	// Only explicit PvE captures record a monster book entry, and only for RecipientCharacterID.
	req := battle.ApplyPostBattleRequest{
		CharacterIDs:         []string{"char-p1", "char-p2"},
		RecipientCharacterID: "char-p1",
		BattleResult: corebattle.PartyBattleResult{
			Outcome:     corebattle.OutcomeWin,
			RemainingHP: map[string]int{"char-p1": 90, "char-p2": 70},
		},
		ExplicitDefeats: []battle.ExplicitDefeat{
			{Monster: slime, Capture: true},
			{Monster: slime, Capture: false},
			{Monster: battle.DefeatedMonsterRecord{MonsterID: "char-enemy-01", MonsterName: "対戦相手"}, Capture: true, PvP: true},
		},
	}

	if _, err := svc.ApplyPostBattleResult(ctx, req); err != nil {
		t.Fatalf("ApplyPostBattleResult failed: %v", err)
	}

	if len(recorder.calls) != 1 {
		t.Fatalf("expected 1 recorder call, got %d: %v", len(recorder.calls), recorder.calls)
	}
	expectedCall := "char-p1:monster-002:スライム:迷いの森"
	if recorder.calls[0] != expectedCall {
		t.Errorf("call 0: want %q, got %q", expectedCall, recorder.calls[0])
	}
	if len(recorder.records) != 1 || recorder.records[0] != slime {
		t.Errorf("unexpected record snapshot: %+v", recorder.records)
	}

	// Box full must not record a monster book entry.
	recorder.calls = nil
	recorder.records = nil
	tamer.boxFull = true
	if _, err := svc.ApplyPostBattleResult(ctx, req); err != nil {
		t.Fatalf("ApplyPostBattleResult box full failed: %v", err)
	}
	if len(recorder.calls) != 0 {
		t.Errorf("expected 0 recorder calls when box is full, got %d", len(recorder.calls))
	}
}

func TestApplyPostBattleResult_RecordMonsterDefeat_Single_ErrorPropagated(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()
	equipRepo := newMockEquipRepo()
	txProv := &mockTxProvider{}
	txRunner, _ := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(txProv))

	char := corecharacter.Character{
		ID:    "char-single-err",
		Name:  "勇者",
		Level: 1,
		Money: 100,
		Stats: corecharacter.Stats{HP: 100, MaxHP: 100, MP: 50, MaxMP: 50},
	}
	_ = charRepo.Update(ctx, char)
	inv, _ := coreinventory.New("char-single-err")
	_ = invRepo.Save(ctx, inv)

	expectedErr := errors.New("monster book legend induction failed")
	recorder := &mockMonsterDefeatRecorder{err: expectedErr}

	svc := battle.NewService(
		battle.WithCharacterRepository(charRepo),
		battle.WithInventoryRepository(invRepo),
		battle.WithEquipmentRepository(equipRepo),
		battle.WithTransactionProvider(txProv),
		battle.WithTransactionRunner(txRunner),
		battle.WithMonsterTamer(&mockMonsterTamer{}),
		battle.WithMonsterDefeatRecorder(recorder),
	)

	req := battle.ApplyPostBattleRequest{
		CharacterIDs:         []string{"char-single-err"},
		RecipientCharacterID: "char-single-err",
		BattleResult: corebattle.PartyBattleResult{
			Outcome:     corebattle.OutcomeWin,
			RemainingHP: map[string]int{"char-single-err": 90},
			TotalReward: corebattle.Reward{Currency: 50, Experience: 30},
		},
		ExplicitDefeats: []battle.ExplicitDefeat{{
			Monster: battle.DefeatedMonsterRecord{MonsterID: "monster-001", MonsterName: "スライム", Habitat: "平原", HP: 10},
			Capture: true,
		}},
	}

	_, err := svc.ApplyPostBattleResult(ctx, req)
	if !errors.Is(err, expectedErr) {
		t.Fatalf("expected error %v, got %v", expectedErr, err)
	}

	// Verify rollback: character money was not updated
	c, _ := charRepo.FindByID(ctx, "char-single-err")
	if c.Money != 100 {
		t.Errorf("expected money to remain 100, got %d", c.Money)
	}
}

func TestApplyPostBattleResult_RecordMonsterDefeat_Multi_ErrorPropagated(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()
	equipRepo := newMockEquipRepo()
	txProv := &mockTxProvider{}

	char1 := corecharacter.Character{
		ID:    "char-m1",
		Name:  "勇者1",
		Level: 1,
		Money: 100,
		Stats: corecharacter.Stats{HP: 100, MaxHP: 100},
	}
	char2 := corecharacter.Character{
		ID:    "char-m2",
		Name:  "勇者2",
		Level: 1,
		Money: 200,
		Stats: corecharacter.Stats{HP: 80, MaxHP: 80},
	}
	_ = charRepo.Update(ctx, char1)
	_ = charRepo.Update(ctx, char2)
	inv1, _ := coreinventory.New("char-m1")
	inv2, _ := coreinventory.New("char-m2")
	_ = invRepo.Save(ctx, inv1)
	_ = invRepo.Save(ctx, inv2)

	expectedErr := errors.New("multi monster record failed")
	recorder := &mockMonsterDefeatRecorder{err: expectedErr}

	svc := battle.NewService(
		battle.WithCharacterRepository(charRepo),
		battle.WithInventoryRepository(invRepo),
		battle.WithEquipmentRepository(equipRepo),
		battle.WithTransactionProvider(txProv),
		battle.WithMonsterTamer(&mockMonsterTamer{}),
		battle.WithMonsterDefeatRecorder(recorder),
	)

	req := battle.ApplyPostBattleRequest{
		CharacterIDs:         []string{"char-m1", "char-m2"},
		RecipientCharacterID: "char-m1",
		BattleResult: corebattle.PartyBattleResult{
			Outcome:     corebattle.OutcomeWin,
			RemainingHP: map[string]int{"char-m1": 90, "char-m2": 70},
			TotalReward: corebattle.Reward{Currency: 100, Experience: 50},
		},
		ExplicitDefeats: []battle.ExplicitDefeat{{
			Monster: battle.DefeatedMonsterRecord{MonsterID: "monster-001", MonsterName: "スライム", Habitat: "平原", HP: 10},
			Capture: true,
		}},
	}

	_, err := svc.ApplyPostBattleResult(ctx, req)
	if !errors.Is(err, expectedErr) {
		t.Fatalf("expected error %v, got %v", expectedErr, err)
	}
}

func TestApplyPostBattleResult_ExplicitKillCounts(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()
	equipRepo := newMockEquipRepo()
	txProv := &mockTxProvider{}

	for _, id := range []string{"char-killer", "char-ally"} {
		_ = charRepo.Update(ctx, corecharacter.Character{
			ID:    id,
			Name:  id,
			Stats: corecharacter.Stats{HP: 100, MaxHP: 100},
		})
		inv, _ := coreinventory.New(id)
		_ = invRepo.Save(ctx, inv)
	}

	svc := battle.NewService(
		battle.WithCharacterRepository(charRepo),
		battle.WithInventoryRepository(invRepo),
		battle.WithEquipmentRepository(equipRepo),
		battle.WithTransactionProvider(txProv),
	)

	req := battle.ApplyPostBattleRequest{
		CharacterIDs:         []string{"char-killer", "char-ally"},
		RecipientCharacterID: "char-killer",
		BattleResult: corebattle.PartyBattleResult{
			Outcome:     corebattle.OutcomeWin,
			RemainingHP: map[string]int{"char-killer": 80, "char-ally": 100},
		},
		ExplicitDefeats: []battle.ExplicitDefeat{
			{StrongKill: true, PvP: false},
			{StrongKill: false, PvP: false},
			{StrongKill: true, PvP: true},
			{StrongKill: false, PvP: true},
		},
	}

	resp, err := svc.ApplyPostBattleResult(ctx, req)
	if err != nil {
		t.Fatalf("ApplyPostBattleResult failed: %v", err)
	}

	killer := resp.UpdatedCharacters["char-killer"]
	if killer.MonsterKills != 1 || killer.PvPWins != 1 {
		t.Errorf("killer counts = (MonsterKills=%d, PvPWins=%d), want (1, 1)", killer.MonsterKills, killer.PvPWins)
	}
	ally := resp.UpdatedCharacters["char-ally"]
	if ally.MonsterKills != 0 || ally.PvPWins != 0 {
		t.Errorf("non-recipient ally counts = (MonsterKills=%d, PvPWins=%d), want (0, 0)", ally.MonsterKills, ally.PvPWins)
	}

	// Single-character TransactionRunner path increments the same explicit counts.
	txRunner, err := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(txProv))
	if err != nil {
		t.Fatal(err)
	}
	soloSvc := battle.NewService(
		battle.WithCharacterRepository(charRepo),
		battle.WithInventoryRepository(invRepo),
		battle.WithEquipmentRepository(equipRepo),
		battle.WithTransactionRunner(txRunner),
	)
	respSolo, err := soloSvc.ApplyPostBattleResult(ctx, battle.ApplyPostBattleRequest{
		CharacterIDs:         []string{"char-killer"},
		RecipientCharacterID: "char-killer",
		BattleResult: corebattle.PartyBattleResult{
			Outcome:     corebattle.OutcomeDefeat,
			RemainingHP: map[string]int{"char-killer": 0},
		},
		ExplicitDefeats: []battle.ExplicitDefeat{
			{StrongKill: true, PvP: false},
			{StrongKill: true, PvP: true},
		},
	})
	if err != nil {
		t.Fatalf("solo ApplyPostBattleResult failed: %v", err)
	}
	solo := respSolo.UpdatedCharacters["char-killer"]
	if solo.MonsterKills != 2 || solo.PvPWins != 2 {
		t.Errorf("solo counts = (MonsterKills=%d, PvPWins=%d), want (2, 2)", solo.MonsterKills, solo.PvPWins)
	}
}

func TestApplyPostBattleResult_MaoCount_Unseal(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()
	equipRepo := newMockEquipRepo()
	txProv := &mockTxProvider{}

	char1 := corecharacter.Character{
		ID:       "char-unseal-1",
		Name:     "封印解除者1",
		MaoCount: 0,
		Stats: corecharacter.Stats{
			HP:    100,
			MaxHP: 100,
		},
	}
	char2 := corecharacter.Character{
		ID:       "char-unseal-2",
		Name:     "封印解除者2",
		MaoCount: 0,
		Stats: corecharacter.Stats{
			HP:    100,
			MaxHP: 100,
		},
	}
	_ = charRepo.Update(ctx, char1)
	_ = charRepo.Update(ctx, char2)

	inv1, _ := coreinventory.New("char-unseal-1")
	inv2, _ := coreinventory.New("char-unseal-2")
	_ = invRepo.Save(ctx, inv1)
	_ = invRepo.Save(ctx, inv2)

	svc := battle.NewService(
		battle.WithCharacterRepository(charRepo),
		battle.WithInventoryRepository(invRepo),
		battle.WithEquipmentRepository(equipRepo),
		battle.WithTransactionProvider(txProv),
	)

	// 1. Victory with explicit UnsealDemonKing = true
	reqUnseal := battle.ApplyPostBattleRequest{
		CharacterIDs: []string{"char-unseal-1", "char-unseal-2"},
		BattleResult: corebattle.PartyBattleResult{
			Outcome:     corebattle.OutcomeWin,
			RemainingHP: map[string]int{"char-unseal-1": 100, "char-unseal-2": 100},
		},
		UnsealDemonKing: true,
	}

	resp, err := svc.ApplyPostBattleResult(ctx, reqUnseal)
	if err != nil {
		t.Fatalf("ApplyPostBattleResult failed: %v", err)
	}

	if resp.UpdatedCharacters["char-unseal-1"].MaoCount != 1 {
		t.Errorf("expected char 1 MaoCount = 1, got %d", resp.UpdatedCharacters["char-unseal-1"].MaoCount)
	}
	if resp.UpdatedCharacters["char-unseal-2"].MaoCount != 1 {
		t.Errorf("expected char 2 MaoCount = 1, got %d", resp.UpdatedCharacters["char-unseal-2"].MaoCount)
	}

	// 2. Without UnsealDemonKing = true, MaoCount does not increment
	reqNoUnseal := battle.ApplyPostBattleRequest{
		CharacterIDs: []string{"char-unseal-1"},
		BattleResult: corebattle.PartyBattleResult{
			Outcome:     corebattle.OutcomeWin,
			RemainingHP: map[string]int{"char-unseal-1": 100},
		},
	}
	respNoUnseal, err := svc.ApplyPostBattleResult(ctx, reqNoUnseal)
	if err != nil {
		t.Fatalf("ApplyPostBattleResult negative unseal failed: %v", err)
	}
	if respNoUnseal.UpdatedCharacters["char-unseal-1"].MaoCount != 1 {
		t.Errorf("expected char 1 MaoCount to remain 1, got %d", respNoUnseal.UpdatedCharacters["char-unseal-1"].MaoCount)
	}

	// 3. Defeat after earned events: UnsealDemonKing = true applies even on defeat
	reqDefeatEarned := battle.ApplyPostBattleRequest{
		CharacterIDs: []string{"char-unseal-1"},
		BattleResult: corebattle.PartyBattleResult{
			Outcome:     corebattle.OutcomeDefeat,
			RemainingHP: map[string]int{"char-unseal-1": 0},
		},
		UnsealDemonKing: true,
	}
	respDefeat, err := svc.ApplyPostBattleResult(ctx, reqDefeatEarned)
	if err != nil {
		t.Fatalf("ApplyPostBattleResult defeat earned failed: %v", err)
	}
	if respDefeat.UpdatedCharacters["char-unseal-1"].MaoCount != 2 {
		t.Errorf("expected char 1 MaoCount = 2 after earned unseal on defeat, got %d", respDefeat.UpdatedCharacters["char-unseal-1"].MaoCount)
	}
}

type mockUnsealClockWriter struct {
	calls []time.Time
	err   error
}

func (m *mockUnsealClockWriter) SaveUnsealedAt(_ context.Context, unsealedAt time.Time) error {
	if m.err != nil {
		return m.err
	}
	m.calls = append(m.calls, unsealedAt)
	return nil
}

func TestApplyPostBattleResult_UnsealClock(t *testing.T) {
	ctx := context.Background()
	t1 := time.Date(2026, 11, 15, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(30 * time.Minute)
	now := t1

	t.Run("solo TransactionRunner", func(t *testing.T) {
		charRepo := newMockCharRepo()
		invRepo := newMockInvRepo()
		equipRepo := newMockEquipRepo()
		clock := &mockUnsealClockWriter{}
		_ = charRepo.Update(ctx, corecharacter.Character{ID: "solo-1", Name: "Solo", Stats: corecharacter.Stats{HP: 100, MaxHP: 100}})
		inv, _ := coreinventory.New("solo-1")
		_ = invRepo.Save(ctx, inv)

		txRunner, err := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(&mockTxProvider{}))
		if err != nil {
			t.Fatal(err)
		}
		svc := battle.NewService(
			battle.WithCharacterRepository(charRepo),
			battle.WithInventoryRepository(invRepo),
			battle.WithEquipmentRepository(equipRepo),
			battle.WithTransactionRunner(txRunner),
			battle.WithUnsealClockWriter(clock),
			battle.WithNowFunc(func() time.Time { return now }),
		)

		// Non-unseal leaves clock untouched
		if _, err := svc.ApplyPostBattleResult(ctx, battle.ApplyPostBattleRequest{
			CharacterIDs: []string{"solo-1"},
			BattleResult: corebattle.PartyBattleResult{Outcome: corebattle.OutcomeWin, RemainingHP: map[string]int{"solo-1": 100}},
		}); err != nil {
			t.Fatal(err)
		}
		if len(clock.calls) != 0 {
			t.Fatalf("expected 0 clock writes for non-unseal, got %d", len(clock.calls))
		}

		// Unseal writes timestamp
		resp, err := svc.ApplyPostBattleResult(ctx, battle.ApplyPostBattleRequest{
			CharacterIDs:    []string{"solo-1"},
			BattleResult:    corebattle.PartyBattleResult{Outcome: corebattle.OutcomeWin, RemainingHP: map[string]int{"solo-1": 100}},
			UnsealDemonKing: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		if resp.UpdatedCharacters["solo-1"].MaoCount != 1 {
			t.Fatalf("expected MaoCount=1, got %d", resp.UpdatedCharacters["solo-1"].MaoCount)
		}
		if len(clock.calls) != 1 || !clock.calls[0].Equal(t1) {
			t.Fatalf("clock calls = %v, want [%v]", clock.calls, t1)
		}

		// Clock save error aborts settlement
		clock.err = errors.New("clock write failed")
		if _, err := svc.ApplyPostBattleResult(ctx, battle.ApplyPostBattleRequest{
			CharacterIDs:    []string{"solo-1"},
			BattleResult:    corebattle.PartyBattleResult{Outcome: corebattle.OutcomeWin, RemainingHP: map[string]int{"solo-1": 100}},
			UnsealDemonKing: true,
		}); err == nil {
			t.Fatal("expected error when SaveUnsealedAt fails")
		}
	})

	t.Run("multi-character TransactionProvider", func(t *testing.T) {
		charRepo := newMockCharRepo()
		invRepo := newMockInvRepo()
		equipRepo := newMockEquipRepo()
		clock := &mockUnsealClockWriter{}
		now = t2
		for _, id := range []string{"p-1", "p-2"} {
			_ = charRepo.Update(ctx, corecharacter.Character{ID: id, Name: id, Stats: corecharacter.Stats{HP: 100, MaxHP: 100}})
			inv, _ := coreinventory.New(id)
			_ = invRepo.Save(ctx, inv)
		}
		svc := battle.NewService(
			battle.WithCharacterRepository(charRepo),
			battle.WithInventoryRepository(invRepo),
			battle.WithEquipmentRepository(equipRepo),
			battle.WithTransactionProvider(&mockTxProvider{}),
			battle.WithUnsealClockWriter(clock),
			battle.WithNowFunc(func() time.Time { return now }),
		)

		resp, err := svc.ApplyPostBattleResult(ctx, battle.ApplyPostBattleRequest{
			CharacterIDs:    []string{"p-1", "p-2"},
			BattleResult:    corebattle.PartyBattleResult{Outcome: corebattle.OutcomeWin, RemainingHP: map[string]int{"p-1": 100, "p-2": 100}},
			UnsealDemonKing: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		if resp.UpdatedCharacters["p-1"].MaoCount != 1 || resp.UpdatedCharacters["p-2"].MaoCount != 1 {
			t.Fatalf("expected MaoCount=1 for all members, got %+v", resp.UpdatedCharacters)
		}
		if len(clock.calls) != 1 || !clock.calls[0].Equal(t2) {
			t.Fatalf("expected single clock write [%v], got %v", t2, clock.calls)
		}
	})
}
