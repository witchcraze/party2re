package battle_test

import (
	"context"
	"errors"
	"testing"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreequipment "github.com/witchcraze/party2re/internal/core/equipment"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/economy"
)

type mockMonsterTamer struct {
	calls   []string
	inTx    []bool
	boxFull bool
	err     error
	fn      func(ctx context.Context, characterID, monsterID, customName string, callIndex int) error
}

type tameTxMarkerKey struct{}

type markingTxProvider struct {
	committed  int
	rolledBack int
}

func (m *markingTxProvider) RunInTx(ctx context.Context, fn func(context.Context) error) error {
	txCtx := context.WithValue(ctx, tameTxMarkerKey{}, true)
	if err := fn(txCtx); err != nil {
		m.rolledBack++
		return err
	}
	m.committed++
	return nil
}

func (m *mockMonsterTamer) TameMonster(ctx context.Context, characterID, monsterID, customName string) error {
	idx := len(m.calls)
	m.calls = append(m.calls, characterID+":"+monsterID+":"+customName)
	m.inTx = append(m.inTx, ctx.Value(tameTxMarkerKey{}) == true)
	if m.fn != nil {
		return m.fn(ctx, characterID, monsterID, customName, idx)
	}
	if m.boxFull {
		return battle.ErrMonsterBoxFull
	}
	return m.err
}

type mockBlessingProvider struct {
	blessing battle.Blessing
	err      error
	calls    int
}

func (m *mockBlessingProvider) GetActiveBlessing(ctx context.Context, characterID string) (battle.Blessing, error) {
	m.calls++
	if m.err != nil {
		return battle.BlessingNone, m.err
	}
	return m.blessing, nil
}

type mockMonsterDefeatRecorder struct {
	calls   []string
	records []battle.DefeatedMonsterRecord
	err     error
}

func (m *mockMonsterDefeatRecorder) RecordMonsterDefeat(ctx context.Context, characterID string, record battle.DefeatedMonsterRecord) error {
	if m.err != nil {
		return m.err
	}
	m.calls = append(m.calls, characterID+":"+record.MonsterID+":"+record.MonsterName+":"+record.Habitat)
	m.records = append(m.records, record)
	return nil
}

func TestStrongAndIsStrong(t *testing.T) {
	// strong(p) = int(mhp + mmp + at + df * 0.5 + ag)
	// Example: mhp=100, mmp=50, at=30, df=20, ag=10 -> 100 + 50 + 30 + 10 + 10 = 200
	s := battle.Strong(100, 50, 30, 20, 10)
	if s != 200 {
		t.Fatalf("expected 200, got %d", s)
	}

	// is_strong: strong(enemy) > strong(player) * 0.5
	// If player strong = 200, half = 100.
	// Enemy strong = 101 -> is_strong true.
	if !battle.IsStrongEnemy(101, 200) {
		t.Errorf("expected true when enemyStrong=101 > 100")
	}
	// Enemy strong = 100 -> is_strong false.
	if battle.IsStrongEnemy(100, 200) {
		t.Errorf("expected false when enemyStrong=100 <= 100")
	}
	// Enemy strong = 50 -> is_strong false.
	if battle.IsStrongEnemy(50, 200) {
		t.Errorf("expected false when enemyStrong=50 <= 100")
	}
}

func TestCalculateTamePar(t *testing.T) {
	tests := []struct {
		name               string
		isStrong           bool
		jobID              string
		hasMonsterFood     bool
		hasMonsterBlessing bool
		hasDragonRulerSet  bool
		isCaptured         bool
		expectedPar        float64
	}{
		{
			name:        "base weak enemy, standard job",
			isStrong:    false,
			jobID:       "job-01",
			expectedPar: 2.0,
		},
		{
			name:        "strong enemy, non-tamer drops to 1.0",
			isStrong:    true,
			jobID:       "job-01",
			expectedPar: 1.0,
		},
		{
			name:        "strong enemy, monster tamer (job-12) stays 2.0",
			isStrong:    true,
			jobID:       "job-12",
			expectedPar: 2.0,
		},
		{
			name:           "weak enemy + monster food (item-077)",
			isStrong:       false,
			jobID:          "job-01",
			hasMonsterFood: true,
			expectedPar:    4.0, // 2 + 2
		},
		{
			name:               "weak enemy + monster blessing",
			isStrong:           false,
			jobID:              "job-01",
			hasMonsterBlessing: true,
			expectedPar:        2.5, // 2 + 0.5
		},
		{
			name:              "weak enemy + dragon ruler set (weapon-36 + armor-39)",
			isStrong:          false,
			jobID:             "job-01",
			hasDragonRulerSet: true,
			expectedPar:       2.5, // 2 + 0.5
		},
		{
			name:        "weak enemy + captured state ('捕縛')",
			isStrong:    false,
			jobID:       "job-01",
			isCaptured:  true,
			expectedPar: 6.0, // 2 + 4
		},
		{
			name:               "strong enemy + tamer + food + blessing + gear + captured",
			isStrong:           true,
			jobID:              "job-12",
			hasMonsterFood:     true,
			hasMonsterBlessing: true,
			hasDragonRulerSet:  true,
			isCaptured:         true,
			expectedPar:        9.0, // 2 + 2 + 0.5 + 0.5 + 4
		},
		{
			name:               "strong enemy + non-tamer + food + blessing + gear + captured",
			isStrong:           true,
			jobID:              "job-01",
			hasMonsterFood:     true,
			hasMonsterBlessing: true,
			hasDragonRulerSet:  true,
			isCaptured:         true,
			expectedPar:        8.0, // 1 + 2 + 0.5 + 0.5 + 4
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := battle.CalculateTamePar(
				tt.isStrong,
				tt.jobID,
				tt.hasMonsterFood,
				tt.hasMonsterBlessing,
				tt.hasDragonRulerSet,
				tt.isCaptured,
			)
			if got != tt.expectedPar {
				t.Errorf("got par = %v, expected %v", got, tt.expectedPar)
			}
		})
	}
}

func TestCleanMonsterName(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"@スライムA", "スライム"},
		{"スライムB", "スライム"},
		{"スライム", "スライム"},
		{"@ドラゴン", "ドラゴン"},
		{"ドットスライムC", "ドットスライム"},
		{"ハイヒーラースライム", "ハイヒーラースライム"},
	}

	for _, tt := range tests {
		got := battle.CleanMonsterName(tt.input)
		if got != tt.expected {
			t.Errorf("CleanMonsterName(%q) = %q, expected %q", tt.input, got, tt.expected)
		}
	}
}

func TestPostBattleExplicitCaptureSuccess(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()
	equipRepo := newMockEquipRepo()
	txProv := &mockTxProvider{}
	tamer := &mockMonsterTamer{}
	recorder := &mockMonsterDefeatRecorder{}

	_ = charRepo.Update(ctx, corecharacter.Character{
		ID:    "c1",
		Name:  "アレックス",
		JobID: "job-01",
		Stats: corecharacter.Stats{MaxHP: 100, MaxMP: 50, Attack: 30, Defense: 20, Agility: 10},
	})
	inv, _ := coreinventory.New("c1")
	_ = invRepo.Save(ctx, inv)
	equip, _ := coreequipment.New("c1")
	_ = equipRepo.Save(ctx, equip)

	svc := battle.NewService(
		battle.WithCharacterRepository(charRepo),
		battle.WithInventoryRepository(invRepo),
		battle.WithEquipmentRepository(equipRepo),
		battle.WithTransactionProvider(txProv),
	)
	svc.SetMonsterTamer(tamer)
	svc.SetMonsterDefeatRecorder(recorder)

	resp, err := svc.ApplyPostBattleResult(ctx, battle.ApplyPostBattleRequest{
		CharacterIDs:         []string{"c1"},
		RecipientCharacterID: "c1",
		BattleResult:         corebattle.PartyBattleResult{Outcome: corebattle.OutcomeWin, RemainingHP: map[string]int{"c1": 100}},
		ExplicitDefeats: []battle.ExplicitDefeat{{
			Monster: battle.DefeatedMonsterRecord{MonsterID: "monster-002", MonsterName: "スライム"},
			Capture: true,
		}},
	})
	if err != nil {
		t.Fatalf("ApplyPostBattleResult failed: %v", err)
	}

	tames, ok := resp.MonsterTames["c1"]
	if !ok || len(tames) != 1 {
		t.Fatalf("expected 1 tame result for c1, got %v", tames)
	}
	res := tames[0]
	if !res.Success || res.BoxFull || res.MonsterID != "monster-002" || res.MonsterName != "スライム" || res.TamerName != "アレックス" {
		t.Errorf("unexpected tame result: %+v", res)
	}
	if len(tamer.calls) != 1 || tamer.calls[0] != "c1:monster-002:スライム" {
		t.Errorf("unexpected tamer calls: %v", tamer.calls)
	}
	if len(recorder.calls) != 1 {
		t.Errorf("unexpected recorder calls: %v", recorder.calls)
	}
}

func TestPostBattleExplicitCaptureBoxFull(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()
	equipRepo := newMockEquipRepo()
	txProv := &mockTxProvider{}
	tamer := &mockMonsterTamer{boxFull: true}

	_ = charRepo.Update(ctx, corecharacter.Character{
		ID:    "c1",
		Name:  "アレックス",
		JobID: "job-01",
		Stats: corecharacter.Stats{MaxHP: 100, MaxMP: 50, Attack: 30, Defense: 20, Agility: 10},
	})
	inv, _ := coreinventory.New("c1")
	_ = invRepo.Save(ctx, inv)
	equip, _ := coreequipment.New("c1")
	_ = equipRepo.Save(ctx, equip)

	svc := battle.NewService(
		battle.WithCharacterRepository(charRepo),
		battle.WithInventoryRepository(invRepo),
		battle.WithEquipmentRepository(equipRepo),
		battle.WithTransactionProvider(txProv),
	)
	svc.SetMonsterTamer(tamer)

	resp, err := svc.ApplyPostBattleResult(ctx, battle.ApplyPostBattleRequest{
		CharacterIDs:         []string{"c1"},
		RecipientCharacterID: "c1",
		BattleResult:         corebattle.PartyBattleResult{Outcome: corebattle.OutcomeWin, RemainingHP: map[string]int{"c1": 100}},
		ExplicitDefeats: []battle.ExplicitDefeat{{
			Monster: battle.DefeatedMonsterRecord{MonsterID: "monster-002", MonsterName: "スライム"},
			Capture: true,
		}},
	})
	if err != nil {
		t.Fatalf("ApplyPostBattleResult failed: %v", err)
	}

	tames, ok := resp.MonsterTames["c1"]
	if !ok || len(tames) != 1 || tames[0].Success || !tames[0].BoxFull || tames[0].TamerName != "アレックス" {
		t.Fatalf("expected BoxFull result for c1, got %+v", tames)
	}
}

func TestPostBattleExplicitCapture_MultiCharacterPartyRecipientOnly(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()
	equipRepo := newMockEquipRepo()
	txProv := &mockTxProvider{}
	tamer := &mockMonsterTamer{}
	recorder := &mockMonsterDefeatRecorder{}

	for _, id := range []string{"c1", "c2"} {
		_ = charRepo.Update(ctx, corecharacter.Character{
			ID:    id,
			Name:  "Hero-" + id,
			JobID: "job-01",
			Stats: corecharacter.Stats{MaxHP: 100, MaxMP: 50, Attack: 30, Defense: 20, Agility: 10},
		})
		inv, _ := coreinventory.New(id)
		_ = invRepo.Save(ctx, inv)
		equip, _ := coreequipment.New(id)
		_ = equipRepo.Save(ctx, equip)
	}

	svc := battle.NewService(
		battle.WithCharacterRepository(charRepo),
		battle.WithInventoryRepository(invRepo),
		battle.WithEquipmentRepository(equipRepo),
		battle.WithTransactionProvider(txProv),
	)
	svc.SetMonsterTamer(tamer)
	svc.SetMonsterDefeatRecorder(recorder)

	resp, err := svc.ApplyPostBattleResult(ctx, battle.ApplyPostBattleRequest{
		CharacterIDs:         []string{"c1", "c2"},
		RecipientCharacterID: "c2",
		BattleResult: corebattle.PartyBattleResult{
			Outcome:     corebattle.OutcomeWin,
			RemainingHP: map[string]int{"c1": 100, "c2": 100},
		},
		ExplicitDefeats: []battle.ExplicitDefeat{{
			Monster: battle.DefeatedMonsterRecord{MonsterID: "monster-010", MonsterName: "ドラゴン"},
			Capture: true,
		}},
	})
	if err != nil {
		t.Fatalf("ApplyPostBattleResult failed: %v", err)
	}

	if len(resp.MonsterTames["c1"]) != 0 {
		t.Errorf("expected 0 tames for c1, got %v", resp.MonsterTames["c1"])
	}
	tames2 := resp.MonsterTames["c2"]
	if len(tames2) != 1 || !tames2[0].Success || tames2[0].MonsterID != "monster-010" {
		t.Fatalf("expected 1 successful tame for c2, got %+v", tames2)
	}
	if len(tamer.calls) != 1 || tamer.calls[0] != "c2:monster-010:ドラゴン" {
		t.Errorf("unexpected tamer calls: %v", tamer.calls)
	}
}

func TestPostBattleExplicitCaptureStorageError(t *testing.T) {
	storageErr := errors.New("monster storage unavailable")

	for _, route := range []string{"single runner", "multi provider"} {
		for _, scenario := range []string{"first fails", "second fails after success", "second fails after box full", "canceled"} {
			t.Run(route+"/"+scenario, func(t *testing.T) {
				ctx := context.Background()
				charRepo := newMockCharRepo()
				invRepo := newMockInvRepo()
				equipRepo := newMockEquipRepo()
				txProv := &markingTxProvider{}

				ids := []string{"c1"}
				if route == "multi provider" {
					ids = append(ids, "c2")
				}
				for _, id := range ids {
					_ = charRepo.Update(ctx, corecharacter.Character{
						ID:    id,
						Name:  "テイマー-" + id,
						JobID: "job-01",
						Money: 100,
						Stats: corecharacter.Stats{HP: 100, MaxHP: 100, MaxMP: 50, Attack: 30, Defense: 20, Agility: 10},
					})
					inv, _ := coreinventory.New(id)
					_ = invRepo.Save(ctx, inv)
					equip, _ := coreequipment.New(id)
					_ = equipRepo.Save(ctx, equip)
				}

				wantErr := storageErr
				if scenario == "canceled" {
					wantErr = context.Canceled
				}

				tamer := &mockMonsterTamer{
					fn: func(_ context.Context, _, _, _ string, idx int) error {
						switch scenario {
						case "first fails", "canceled":
							return wantErr
						case "second fails after success":
							if idx == 0 {
								return nil
							}
							return wantErr
						case "second fails after box full":
							if idx == 0 {
								return battle.ErrMonsterBoxFull
							}
							return wantErr
						default:
							return nil
						}
					},
				}

				opts := []battle.Option{
					battle.WithCharacterRepository(charRepo),
					battle.WithInventoryRepository(invRepo),
					battle.WithEquipmentRepository(equipRepo),
				}
				if route == "single runner" {
					runner, err := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(txProv))
					if err != nil {
						t.Fatal(err)
					}
					opts = append(opts, battle.WithTransactionRunner(runner))
				} else {
					opts = append(opts, battle.WithTransactionProvider(txProv))
				}

				svc := battle.NewService(opts...)
				svc.SetMonsterTamer(tamer)
				defeats := []battle.ExplicitDefeat{{
					Monster: battle.DefeatedMonsterRecord{MonsterID: "monster-002", MonsterName: "スライム"},
					Capture: true,
				}}
				if scenario == "second fails after success" || scenario == "second fails after box full" {
					defeats = append(defeats, battle.ExplicitDefeat{
						Monster: battle.DefeatedMonsterRecord{MonsterID: "monster-003", MonsterName: "ゴブリン"},
						Capture: true,
					})
				}

				resp, err := svc.ApplyPostBattleResult(ctx, battle.ApplyPostBattleRequest{
					CharacterIDs:         ids,
					RecipientCharacterID: ids[0],
					BattleResult: corebattle.PartyBattleResult{
						Outcome:     corebattle.OutcomeWin,
						RemainingHP: map[string]int{"c1": 50, "c2": 60},
						TotalReward: corebattle.Reward{Currency: 250},
					},
					ExplicitDefeats: defeats,
				})
				if !errors.Is(err, wantErr) {
					t.Fatalf("error = %v, want %v", err, wantErr)
				}
				if len(resp.MonsterTames) != 0 || len(resp.UpdatedCharacters) != 0 {
					t.Fatalf("expected empty response on failure, got %+v", resp)
				}
				if txProv.committed != 0 || txProv.rolledBack != 1 {
					t.Fatalf("expected committed=0 rolledBack=1, got committed=%d rolledBack=%d", txProv.committed, txProv.rolledBack)
				}
				for i, inTx := range tamer.inTx {
					if !inTx {
						t.Fatalf("tamer call %d executed outside transaction boundary", i)
					}
				}
				if route == "single runner" {
					saved, _ := charRepo.FindByID(ctx, "c1")
					if saved.Money != 100 || saved.Stats.HP != 100 {
						t.Fatalf("single runner character mutated despite rollback: %+v", saved)
					}
				}
			})
		}
	}
}

func TestPostBattleExplicitCaptureBoxFullFollowedBySuccess(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()
	equipRepo := newMockEquipRepo()
	txProv := &markingTxProvider{}
	runner, err := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(txProv))
	if err != nil {
		t.Fatal(err)
	}

	_ = charRepo.Update(ctx, corecharacter.Character{
		ID:    "c1",
		Name:  "アレックス",
		JobID: "job-01",
		Stats: corecharacter.Stats{HP: 100, MaxHP: 100, MaxMP: 50, Attack: 30, Defense: 20, Agility: 10},
	})
	inv, _ := coreinventory.New("c1")
	_ = invRepo.Save(ctx, inv)
	equip, _ := coreequipment.New("c1")
	_ = equipRepo.Save(ctx, equip)

	tamer := &mockMonsterTamer{
		fn: func(_ context.Context, _, _, _ string, idx int) error {
			if idx == 0 {
				return battle.ErrMonsterBoxFull
			}
			return nil
		},
	}

	svc := battle.NewService(
		battle.WithCharacterRepository(charRepo),
		battle.WithInventoryRepository(invRepo),
		battle.WithEquipmentRepository(equipRepo),
		battle.WithTransactionRunner(runner),
	)
	svc.SetMonsterTamer(tamer)

	resp, err := svc.ApplyPostBattleResult(ctx, battle.ApplyPostBattleRequest{
		CharacterIDs:         []string{"c1"},
		RecipientCharacterID: "c1",
		BattleResult: corebattle.PartyBattleResult{
			Outcome:     corebattle.OutcomeWin,
			RemainingHP: map[string]int{"c1": 90},
		},
		ExplicitDefeats: []battle.ExplicitDefeat{
			{Monster: battle.DefeatedMonsterRecord{MonsterID: "monster-002", MonsterName: "スライム"}, Capture: true},
			{Monster: battle.DefeatedMonsterRecord{MonsterID: "monster-003", MonsterName: "ゴブリン"}, Capture: true},
		},
	})
	if err != nil {
		t.Fatalf("expected nil error on BoxFull + Success, got %v", err)
	}
	if txProv.committed != 1 || txProv.rolledBack != 0 {
		t.Fatalf("expected committed=1 rolledBack=0, got committed=%d rolledBack=%d", txProv.committed, txProv.rolledBack)
	}
	tames := resp.MonsterTames["c1"]
	if len(tames) != 2 {
		t.Fatalf("expected 2 tame results, got %+v", tames)
	}
	if !tames[0].BoxFull || tames[0].Success {
		t.Errorf("expected first result BoxFull=true Success=false, got %+v", tames[0])
	}
	if !tames[1].Success || tames[1].BoxFull {
		t.Errorf("expected second result Success=true BoxFull=false, got %+v", tames[1])
	}
}

func TestExplicitCaptureWithoutMonsterTamer(t *testing.T) {
	setup := func(t *testing.T, multi bool) (*battle.Service, *markingTxProvider, []string) {
		t.Helper()
		ctx := context.Background()
		charRepo := newMockCharRepo()
		invRepo := newMockInvRepo()
		equipRepo := newMockEquipRepo()
		txProv := &markingTxProvider{}
		ids := []string{"c1"}
		if multi {
			ids = []string{"c1", "c2"}
		}
		for _, cid := range ids {
			_ = charRepo.Update(ctx, corecharacter.Character{
				ID:    cid,
				Name:  "Hero-" + cid,
				JobID: "job-01",
				Stats: corecharacter.Stats{HP: 100, MaxHP: 100},
			})
			inv, _ := coreinventory.New(cid)
			_ = invRepo.Save(ctx, inv)
			equip, _ := coreequipment.New(cid)
			_ = equipRepo.Save(ctx, equip)
		}
		opts := []battle.Option{
			battle.WithCharacterRepository(charRepo),
			battle.WithInventoryRepository(invRepo),
			battle.WithEquipmentRepository(equipRepo),
		}
		if multi {
			opts = append(opts, battle.WithTransactionProvider(txProv))
		} else {
			runner, err := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(txProv))
			if err != nil {
				t.Fatal(err)
			}
			opts = append(opts, battle.WithTransactionRunner(runner))
		}
		return battle.NewService(opts...), txProv, ids
	}

	captureReq := func(ids []string, capture bool) battle.ApplyPostBattleRequest {
		return battle.ApplyPostBattleRequest{
			CharacterIDs:         ids,
			RecipientCharacterID: ids[0],
			RecipientRewards:     map[string]corebattle.Reward{ids[0]: {}},
			BattleResult: corebattle.PartyBattleResult{
				Outcome:     corebattle.OutcomeWin,
				RemainingHP: map[string]int{ids[0]: 100},
			},
			ExplicitDefeats: []battle.ExplicitDefeat{{
				Monster: battle.DefeatedMonsterRecord{MonsterID: "monster-002", MonsterName: "スライム"},
				Capture: capture,
			}},
		}
	}

	for _, multi := range []bool{false, true} {
		name := "single"
		if multi {
			name = "multi"
		}
		t.Run(name+"/missing_tamer_rejects_capture", func(t *testing.T) {
			svc, txProv, ids := setup(t, multi)
			_, err := svc.ApplyPostBattleResult(context.Background(), captureReq(ids, true))
			if !errors.Is(err, battle.ErrMonsterTamerNotConfigured) || !errors.Is(err, battle.ErrInvalidRequest) {
				t.Fatalf("error = %v, want ErrMonsterTamerNotConfigured wrapping ErrInvalidRequest", err)
			}
			if txProv.committed != 0 || txProv.rolledBack != 1 {
				t.Fatalf("expected rollback, got committed=%d rolledBack=%d", txProv.committed, txProv.rolledBack)
			}
		})
		t.Run(name+"/missing_tamer_allows_non_capture", func(t *testing.T) {
			svc, txProv, ids := setup(t, multi)
			if _, err := svc.ApplyPostBattleResult(context.Background(), captureReq(ids, false)); err != nil {
				t.Fatalf("unexpected error without capture: %v", err)
			}
			if txProv.committed != 1 || txProv.rolledBack != 0 {
				t.Fatalf("expected commit, got committed=%d rolledBack=%d", txProv.committed, txProv.rolledBack)
			}
		})
		t.Run(name+"/configured_tamer_succeeds", func(t *testing.T) {
			svc, txProv, ids := setup(t, multi)
			tamer := &mockMonsterTamer{}
			svc.SetMonsterTamer(tamer)
			resp, err := svc.ApplyPostBattleResult(context.Background(), captureReq(ids, true))
			if err != nil {
				t.Fatalf("unexpected error with tamer: %v", err)
			}
			if len(tamer.calls) != 1 || len(resp.MonsterTames[ids[0]]) != 1 || !resp.MonsterTames[ids[0]][0].Success {
				t.Fatalf("expected 1 tame call and result, calls=%v tames=%+v", tamer.calls, resp.MonsterTames)
			}
			if txProv.committed != 1 || txProv.rolledBack != 0 {
				t.Fatalf("expected commit, got committed=%d rolledBack=%d", txProv.committed, txProv.rolledBack)
			}
		})
	}
}

func TestExplicitCaptureResolvesCanonicalSpeciesID(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()
	equipRepo := newMockEquipRepo()
	_ = charRepo.Update(ctx, corecharacter.Character{
		ID:    "c1",
		Name:  "Tamer",
		JobID: "job-12",
		Stats: corecharacter.Stats{HP: 100, MaxHP: 100},
	})
	inv, _ := coreinventory.New("c1")
	_ = invRepo.Save(ctx, inv)
	equip, _ := coreequipment.New("c1")
	_ = equipRepo.Save(ctx, equip)

	cases := []struct {
		name   string
		record battle.DefeatedMonsterRecord
		wantID string
	}{
		{
			name: "legacy icon overrides empty species and encounter id",
			record: battle.DefeatedMonsterRecord{
				MonsterID:   "king-01-boss-1",
				SpeciesID:   "",
				Icon:        "mon/042.gif",
				MonsterName: "ボス",
			},
			wantID: "monster-042",
		},
		{
			name: "legacy icon overrides pre-transform species id",
			record: battle.DefeatedMonsterRecord{
				MonsterID:   "king-01-boss-1",
				SpeciesID:   "monster-001",
				Icon:        "mon/042.gif",
				MonsterName: "変身ボス",
			},
			wantID: "monster-042",
		},
		{
			name: "non-legacy icon falls back to species id",
			record: battle.DefeatedMonsterRecord{
				MonsterID:   "nm10-slime",
				SpeciesID:   "monster-002",
				Icon:        "assets/images/placeholders/battle/monster-default.svg",
				MonsterName: "スライム",
			},
			wantID: "monster-002",
		},
		{
			name: "missing icon and species id falls back to monster id",
			record: battle.DefeatedMonsterRecord{
				MonsterID:   "monster-003",
				MonsterName: "ゴブリン",
			},
			wantID: "monster-003",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tamer := &mockMonsterTamer{}
			svc := battle.NewService(
				battle.WithCharacterRepository(charRepo),
				battle.WithInventoryRepository(invRepo),
				battle.WithEquipmentRepository(equipRepo),
			)
			svc.SetMonsterTamer(tamer)
			resp, err := svc.ApplyPostBattleResult(ctx, battle.ApplyPostBattleRequest{
				CharacterIDs:         []string{"c1"},
				RecipientCharacterID: "c1",
				BattleResult: corebattle.PartyBattleResult{
					Outcome:     corebattle.OutcomeWin,
					RemainingHP: map[string]int{"c1": 100},
				},
				ExplicitDefeats: []battle.ExplicitDefeat{{
					Monster: tc.record,
					Capture: true,
				}},
			})
			if err != nil {
				t.Fatalf("ApplyPostBattleResult error: %v", err)
			}
			wantCall := "c1:" + tc.wantID + ":" + tc.record.MonsterName
			if len(tamer.calls) != 1 || tamer.calls[0] != wantCall {
				t.Fatalf("TameMonster calls = %v, want [%q]", tamer.calls, wantCall)
			}
			if got := resp.MonsterTames["c1"]; len(got) != 1 || got[0].MonsterID != tc.wantID {
				t.Fatalf("MonsterTames = %+v, want MonsterID %q", got, tc.wantID)
			}
		})
	}
}
