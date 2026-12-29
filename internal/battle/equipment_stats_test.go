package battle_test

import (
	"context"
	"testing"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreequipment "github.com/witchcraze/party2re/internal/core/equipment"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	corejob "github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/core/random"
)

type mockRNG struct {
	random.Generator
	val int
}

func (m mockRNG) Intn(max int) int { return min(m.val, max-1) }

type fixedFloatRNG struct {
	v float64
}

func (r fixedFloatRNG) Float64() float64 { return r.v }
func (r fixedFloatRNG) Intn(n int) int   { return min(n-1, int(r.v*float64(n))) }

func buildEntryActor(
	t *testing.T,
	char corecharacter.Character,
	weaponDefID, armorDefID, accDefID string,
	rng battle.Option,
) corebattle.LifetimeActor {
	t.Helper()
	ctx := context.Background()
	charRepo, invRepo, equipRepo := newMockCharRepo(), newMockInvRepo(), newMockEquipRepo()
	if err := charRepo.Update(ctx, char); err != nil {
		t.Fatal(err)
	}
	inv, err := coreinventory.New(char.ID)
	if err != nil {
		t.Fatal(err)
	}
	equip, err := coreequipment.New(char.ID)
	if err != nil {
		t.Fatal(err)
	}
	if weaponDefID != "" {
		w, err := coreitem.NewInstance(weaponDefID, 1)
		if err != nil {
			t.Fatal(err)
		}
		if err := inv.Add(w); err != nil {
			t.Fatal(err)
		}
		equip.Slots[coreitem.SlotMainHand] = w.ID
	}
	if armorDefID != "" {
		a, err := coreitem.NewInstance(armorDefID, 1)
		if err != nil {
			t.Fatal(err)
		}
		if err := inv.Add(a); err != nil {
			t.Fatal(err)
		}
		equip.Slots[coreitem.SlotBody] = a.ID
	}
	if accDefID != "" {
		acc, err := coreitem.NewInstance(accDefID, 1)
		if err != nil {
			t.Fatal(err)
		}
		if err := inv.Add(acc); err != nil {
			t.Fatal(err)
		}
		equip.Slots[coreitem.SlotAccessory] = acc.ID
	}
	if err := invRepo.Save(ctx, inv); err != nil {
		t.Fatal(err)
	}
	if err := equipRepo.Save(ctx, equip); err != nil {
		t.Fatal(err)
	}
	opts := []battle.Option{
		battle.WithCharacterRepository(charRepo),
		battle.WithInventoryRepository(invRepo),
		battle.WithEquipmentRepository(equipRepo),
		battle.WithJobHistoryRepository(&historyReadStub{err: corejob.ErrCharacterJobNotFound}),
	}
	if rng == nil {
		rng = battle.WithRandomSource(nil) // table draws take their midpoint
	}
	opts = append(opts, rng)
	svc := newService(t, opts...)
	actor, err := svc.BuildLifetimeActor(ctx, char.ID, "")
	if err != nil {
		t.Fatalf("BuildLifetimeActor failed: %v", err)
	}
	return actor
}

func applyReset(t *testing.T, actor corebattle.LifetimeActor, level int, rng fixedFloatRNG) corebattle.LifetimeActor {
	t.Helper()
	actor.TeamID = "party"
	seals, err := battle.BuildWeaponSealTable(actor.Participant, rng)
	if err != nil {
		t.Fatalf("BuildWeaponSealTable: %v", err)
	}
	state := corebattle.LifetimeState{
		Actors: []corebattle.LifetimeActor{
			actor,
			{Participant: corebattle.Participant{ID: "npc", TeamID: "npc", HP: 100, Gear: &corebattle.BattleGearStats{}}, NPC: true},
		},
	}
	resetCtx := corebattle.EquipmentResetContext{
		TargetContext:  corebattle.TargetContext{ActorID: "npc", PartyIDs: []string{"npc"}, EnemyIDs: []string{actor.ID}},
		RequesterLevel: &level,
		Seals:          &seals,
	}
	if err := state.ApplyEquipmentReset(&resetCtx, actor.ID, rng); err != nil {
		t.Fatalf("ApplyEquipmentReset: %v", err)
	}
	return state.Actors[0]
}

// Entry rows apply only plain table weapon and armor values (quest.cgi:1182-1188).
// Kind-3 accessories, weapon seals and weapon 69-71 revisions apply only on reset_status.
func TestEquipmentStats_EntryRowVersusReset(t *testing.T) {
	t.Run("accessory and seal deferred until reset (repro)", func(t *testing.T) {
		char := corecharacter.Character{
			ID:         "char-repro",
			Name:       "封印挑戦者",
			Level:      50,
			JobID:      "job-01",
			WeaponSeal: 2, // 牙: AT +30, weight +20
			Stats: corecharacter.Stats{
				HP:      100,
				MaxHP:   100,
				Attack:  100,
				Defense: 100,
				Agility: 200,
			},
		}
		// weapon-36: AT +90, weight r(100) -> 50 with nil RNG; item-123: AT +40.
		entry := buildEntryActor(t, char, "weapon-36", "", "item-123", nil)
		if entry.Attack != 190 || entry.Defense != 100 || entry.Agility != 150 {
			t.Fatalf("entry stats = (AT %d, DF %d, AG %d), want (190, 100, 150)", entry.Attack, entry.Defense, entry.Agility)
		}
		after := applyReset(t, entry, char.Level, fixedFloatRNG{v: 0.5})
		if after.Attack != 260 || after.Defense != 100 || after.Agility != 130 {
			t.Fatalf("reset stats = (AT %d, DF %d, AG %d), want (260, 100, 130)", after.Attack, after.Defense, after.Agility)
		}
	})

	t.Run("stat-changing weapon seals 1-6 apply only after reset", func(t *testing.T) {
		// weapon-40: AT 150, weight 75. Base AT 100, DF 100, AG 100 -> entry (250, 100, 25).
		tests := []struct {
			name        string
			sealID      int
			wantResetAT int
			wantResetAG int
		}{
			{"Seal 1 (爪)", 1, 260, 25},
			{"Seal 2 (牙)", 2, 280, 5},
			{"Seal 3 (竜)", 3, 280, 0}, // 25 - 30 floored to 0 on reset
			{"Seal 4 (羽)", 4, 250, 35},
			{"Seal 5 (翼)", 5, 240, 55},
			{"Seal 6 (鳳)", 6, 230, 50}, // fixedFloatRNG{0.5} -> PhoenixWeight = -25
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				char := corecharacter.Character{
					ID:         "char-seal",
					Name:       "刻印戦士",
					Level:      50,
					JobID:      "job-01",
					WeaponSeal: tc.sealID,
					Stats:      corecharacter.Stats{HP: 100, MaxHP: 100, Attack: 100, Defense: 100, Agility: 100},
				}
				entry := buildEntryActor(t, char, "weapon-40", "", "", nil)
				if entry.Attack != 250 || entry.Defense != 100 || entry.Agility != 25 {
					t.Fatalf("entry = (AT %d, DF %d, AG %d), want (250, 100, 25)", entry.Attack, entry.Defense, entry.Agility)
				}
				after := applyReset(t, entry, char.Level, fixedFloatRNG{v: 0.5})
				if after.Attack != tc.wantResetAT || after.Agility != tc.wantResetAG {
					t.Fatalf("after reset = (AT %d, AG %d), want (%d, %d)", after.Attack, after.Agility, tc.wantResetAT, tc.wantResetAG)
				}
			})
		}
	})

	t.Run("weapons 69 to 71 revisions and awakening accessories apply only after reset", func(t *testing.T) {
		tests := []struct {
			name        string
			level       int
			weaponDefID string
			accDefID    string
			wantEntryAT int
			wantEntryAG int
			wantResetAT int
			wantResetDF int
			wantResetAG int
		}{
			// weapon-69: table AT = r(120) = 60 (nil RNG), wt 40; reset adds int(min(99,lv)*1.5).
			{"weapon-69 Lv40", 40, "weapon-69", "", 160, 60, 220, 100, 60},
			{"weapon-69 Lv120 cap 99", 120, "weapon-69", "", 160, 60, 308, 100, 60},
			// weapon-70: table AT = r(160) = 80 (nil RNG), wt 50; reset adds min(99,lv)*2.
			{"weapon-70 Lv40", 40, "weapon-70", "", 180, 50, 260, 100, 50},
			// weapon-71: table AT = int(100*(0.75+0.25)) = 100 (nil RNG), wt 60.
			// On reset with fixedFloatRNG{0.5}: awakened component = int(100*(1.5+0.25)) = 175.
			{"weapon-71 alone Lv40", 40, "weapon-71", "", 200, 40, 150, 100, 40},
			{"weapon-71 alone Lv60", 60, "weapon-71", "", 200, 40, 170, 100, 40},
			{"weapon-71 alone Lv80", 80, "weapon-71", "", 200, 40, 200, 100, 40},
			{"weapon-71 + item-158 Lv40", 40, "weapon-71", battle.ItemExAmulet, 200, 40, 187, 100, 40},
			{"weapon-71 + item-158 Lv60", 60, "weapon-71", battle.ItemExAmulet, 200, 40, 222, 100, 40},
			{"weapon-71 + item-158 Lv80", 80, "weapon-71", battle.ItemExAmulet, 200, 40, 275, 100, 40},
			{"weapon-71 + item-240 Lv80", 80, "weapon-71", battle.ItemAwakeningRuby, 200, 40, 275, 80, 20},
			{"weapon-71 + item-241 Lv80", 80, "weapon-71", battle.ItemAwakeningSapphire, 200, 40, 275, 130, 20},
			{"weapon-71 + item-242 Lv80", 80, "weapon-71", battle.ItemAwakeningEmerald, 200, 40, 275, 80, 70},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				char := corecharacter.Character{
					ID:    "char-wea",
					Name:  "勇者エクス",
					Level: tc.level,
					JobID: "job-01",
					Stats: corecharacter.Stats{HP: 100, MaxHP: 100, Attack: 100, Defense: 100, Agility: 100},
				}
				entry := buildEntryActor(t, char, tc.weaponDefID, "", tc.accDefID, nil)
				if entry.Attack != tc.wantEntryAT || entry.Defense != 100 || entry.Agility != tc.wantEntryAG {
					t.Fatalf("entry = (AT %d, DF %d, AG %d), want (%d, 100, %d)",
						entry.Attack, entry.Defense, entry.Agility, tc.wantEntryAT, tc.wantEntryAG)
				}
				after := applyReset(t, entry, char.Level, fixedFloatRNG{v: 0.5})
				if after.Attack != tc.wantResetAT || after.Defense != tc.wantResetDF || after.Agility != tc.wantResetAG {
					t.Fatalf("after reset = (AT %d, DF %d, AG %d), want (%d, %d, %d)",
						after.Attack, after.Defense, after.Agility, tc.wantResetAT, tc.wantResetDF, tc.wantResetAG)
				}
			})
		}
	})
}

// The combat hand is recorded in Gear.AccessoryID for reset_status, while the
// entry row itself adds no kind-3 accessory bonus (quest.cgi:1182-1188).
func TestEquipmentStats_HeldItemIsTheCombatHand(t *testing.T) {
	char := corecharacter.Character{ID: "held", Level: 30, Stats: corecharacter.Stats{HP: 100, MaxHP: 100, Attack: 100, Defense: 100, Agility: 100}}
	for _, tc := range []struct {
		name, held string
		slot       coreitem.Slot
	}{
		{"slotless bracelet", "item-119", ""},
		{"shield in off-hand", "item-161", coreitem.SlotOffHand},
		{"unlinked slot accessory", "item-117", ""},
		{"empty hand", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inv := coreinventory.Inventory{CharacterID: char.ID, Items: []coreitem.Instance{{ID: "weapon", DefinitionID: "weapon-01", Quantity: 1}}}
			equip := coreequipment.Equipment{CharacterID: char.ID, Slots: map[coreitem.Slot]string{coreitem.SlotMainHand: "weapon"}}
			if tc.held != "" {
				inv.Items = append(inv.Items, coreitem.Instance{ID: "hand", DefinitionID: tc.held, Quantity: 1})
			}
			if tc.slot != "" {
				equip.Slots[tc.slot] = "hand"
			}
			got := battle.CalculateEquipmentStats(char, inv, equip, nil)
			if got.Gear.AccessoryID != tc.held || got.DefenseBonus != 0 || got.Gear.WeaponID != "weapon-01" {
				t.Fatalf("got accessory %q defense %d weapon %q", got.Gear.AccessoryID, got.DefenseBonus, got.Gear.WeaponID)
			}
		})
	}
}
