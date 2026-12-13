package battle_test

import (
	"context"
	"testing"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/skill"
)

func newTestProductionBattleService(charRepo *mockCharRepo) *battle.Service {
	invRepo := newMockInvRepo()
	equipRepo := newMockEquipRepo()
	depotRepo := newMockDepotRepo()
	return battle.NewService(
		battle.WithCharacterRepository(charRepo),
		battle.WithInventoryRepository(invRepo),
		battle.WithEquipmentRepository(equipRepo),
		battle.WithDepotRepository(depotRepo),
		battle.WithSkillProvider(skill.InitialCatalog()),
		battle.WithBattleDefinitions(skill.ProductionBattleDefinitions()),
	)
}

func TestProductionSkillWiringAndGates(t *testing.T) {
	ctx := context.Background()

	// 1. Current Job SP gates (before, equal to, after)
	t.Run("current job SP gates", func(t *testing.T) {
		charRepo := newMockCharRepo()
		svc := newTestProductionBattleService(charRepo)

		// job-05 heal-30 (SP 6)
		for sp, wantCount := range map[int]int{5: 0, 6: 1, 7: 1} {
			charID := "hero-priest"
			charRepo.characters[charID] = corecharacter.Character{
				ID:    charID,
				Name:  "Priest",
				JobID: "job-05",
				SP:    sp,
				Stats: corecharacter.Stats{HP: 100, MaxHP: 100, MP: 20, Attack: 10, Defense: 10},
			}
			p, err := svc.BuildParticipant(ctx, charID)
			if err != nil {
				t.Fatalf("BuildParticipant(SP=%d) error = %v", sp, err)
			}
			if len(p.Skills) != wantCount {
				t.Fatalf("SP=%d: expected %d skills, got %d (%v)", sp, wantCount, len(p.Skills), p.Skills)
			}
			if wantCount == 1 {
				sk := p.Skills[0]
				if sk.ID != "job-5-entry-3" || sk.Name != "heal-30" || sk.Kind != corebattle.ActionKindHeal ||
					sk.Power != 30 || sk.MPCost != 3 || sk.TargetScope != corebattle.TargetScopeSingleAlly {
					t.Fatalf("unexpected skill payload: %+v", sk)
				}
			}
		}

		// job-06 magic-20 (SP 1) and magic-wave-25 (SP 8)
		for sp, wantIDs := range map[int][]string{
			0: nil,
			1: {"job-6-entry-1"},
			7: {"job-6-entry-1"},
			8: {"job-6-entry-3", "job-6-entry-1"},
			9: {"job-6-entry-3", "job-6-entry-1"},
		} {
			charID := "hero-mage"
			charRepo.characters[charID] = corecharacter.Character{
				ID:    charID,
				Name:  "Mage",
				JobID: "job-06",
				SP:    sp,
				Stats: corecharacter.Stats{HP: 100, MaxHP: 100, MP: 20, Attack: 10, Defense: 10},
			}
			p, err := svc.BuildParticipant(ctx, charID)
			if err != nil {
				t.Fatalf("BuildParticipant(SP=%d) error = %v", sp, err)
			}
			if len(p.Skills) != len(wantIDs) {
				t.Fatalf("SP=%d: expected %d skills, got %d (%v)", sp, len(wantIDs), len(p.Skills), p.Skills)
			}
			for i, wantID := range wantIDs {
				if p.Skills[i].ID != wantID {
					t.Fatalf("SP=%d: skill[%d] = %s, want %s", sp, i, p.Skills[i].ID, wantID)
				}
			}
		}
	})

	// 2. Previous Job SP gates: current SP must NEVER substitute for previous SP
	t.Run("previous job SP gates and isolation", func(t *testing.T) {
		charRepo := newMockCharRepo()
		svc := newTestProductionBattleService(charRepo)

		// Character is currently job-01 (warrior) with high current SP (100)
		// Old job is job-05 (priest, heal-30 req SP 6)
		for oldSP, wantCount := range map[int]int{5: 0, 6: 1, 7: 1} {
			charID := "hero-ex-priest"
			charRepo.characters[charID] = corecharacter.Character{
				ID:       charID,
				Name:     "ExPriest",
				JobID:    "job-01",
				SP:       100, // current SP 100 must not unlock previous job-05 skill!
				OldJobID: "job-05",
				OldSP:    oldSP,
				Stats:    corecharacter.Stats{HP: 100, MaxHP: 100, MP: 20, Attack: 10, Defense: 10},
			}
			p, err := svc.BuildParticipant(ctx, charID)
			if err != nil {
				t.Fatalf("BuildParticipant(OldSP=%d) error = %v", oldSP, err)
			}
			if len(p.Skills) != wantCount {
				t.Fatalf("OldSP=%d: expected %d skills, got %d (%v)", oldSP, wantCount, len(p.Skills), p.Skills)
			}
			if wantCount == 1 && p.Skills[0].ID != "job-5-entry-3" {
				t.Fatalf("expected job-5-entry-3, got %s", p.Skills[0].ID)
			}
		}

		// Old job is job-06 (mage) with OldSP 7 (magic-20 unlocked, magic-wave-25 locked)
		charRepo.characters["ex-mage-7"] = corecharacter.Character{
			ID:       "ex-mage-7",
			JobID:    "job-01",
			SP:       50,
			OldJobID: "job-06",
			OldSP:    7,
			Stats:    corecharacter.Stats{HP: 100, MaxHP: 100, MP: 20, Attack: 10, Defense: 10},
		}
		p, err := svc.BuildParticipant(ctx, "ex-mage-7")
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Skills) != 1 || p.Skills[0].ID != "job-6-entry-1" {
			t.Fatalf("expected [job-6-entry-1], got %v", p.Skills)
		}
	})

	// 3. Duplicate candidate deduplication (重複候補)
	t.Run("duplicate candidates deduplication", func(t *testing.T) {
		charRepo := newMockCharRepo()
		svc := newTestProductionBattleService(charRepo)

		// Character changed job from job-05 to job-05, SP 10 and OldSP 10
		charRepo.characters["dup-priest"] = corecharacter.Character{
			ID:       "dup-priest",
			Name:     "DupPriest",
			JobID:    "job-05",
			SP:       10,
			OldJobID: "job-05",
			OldSP:    10,
			Stats:    corecharacter.Stats{HP: 100, MaxHP: 100, MP: 20, Attack: 10, Defense: 10},
		}
		p, err := svc.BuildParticipant(ctx, "dup-priest")
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Skills) != 1 {
			t.Fatalf("expected exactly 1 skill due to deduplication, got %d (%v)", len(p.Skills), p.Skills)
		}
		if p.Skills[0].ID != "job-5-entry-3" {
			t.Fatalf("expected job-5-entry-3, got %s", p.Skills[0].ID)
		}
	})

	// 4. Combined current and previous job skills order
	t.Run("combined current and previous skills in order", func(t *testing.T) {
		charRepo := newMockCharRepo()
		svc := newTestProductionBattleService(charRepo)

		// Current job-06 (SP 10 -> magic-20, magic-wave-25), Old job-05 (OldSP 10 -> heal-30)
		charRepo.characters["mage-priest"] = corecharacter.Character{
			ID:       "mage-priest",
			Name:     "MagePriest",
			JobID:    "job-06",
			SP:       10,
			OldJobID: "job-05",
			OldSP:    10,
			Stats:    corecharacter.Stats{HP: 100, MaxHP: 100, MP: 20, Attack: 10, Defense: 10},
		}
		p, err := svc.BuildParticipant(ctx, "mage-priest")
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Skills) != 3 {
			t.Fatalf("expected 3 skills, got %d (%v)", len(p.Skills), p.Skills)
		}
		wantOrder := []string{"job-6-entry-3", "job-6-entry-1", "job-5-entry-3"}
		for i, id := range wantOrder {
			if p.Skills[i].ID != id {
				t.Errorf("skill[%d] = %s, want %s", i, p.Skills[i].ID, id)
			}
		}
	})
}
