package boss_test

import (
	"context"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/boss"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreequipment "github.com/witchcraze/party2re/internal/core/equipment"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/runhost"
)

// Sealing room joiners start with quest.cgi:1182-1189's entry row (base + plain
// table weapon/armor, plus kind-4 vitality maxima) and receive kind-3 accessory,
// weapon seal and weapon 69-71 bonuses only after a reset_status runs.
func TestSealingJoinerUsesEntryRowUntilReset(t *testing.T) {
	ctx := context.Background()
	f := newSealFixture(t, fixedRNG{v: 0.4}, boss.BossMonster{
		Name:    "強敵",
		HP:      900000,
		Defense: 900000,
		Attack:  5000,
		Agility: 1,
	})
	runID := f.open(t)

	hero := f.hero(t)
	hero.Level = 50
	hero.WeaponSeal = 2 // 牙: AT +30, weight +20
	hero.Stats = corecharacter.Stats{
		HP:      100,
		MaxHP:   100,
		MP:      50,
		MaxMP:   50,
		Attack:  100,
		Defense: 100,
		Agility: 200,
	}
	if err := f.chars.Update(ctx, hero); err != nil {
		t.Fatal(err)
	}

	inv, err := coreinventory.New(hero.ID)
	if err != nil {
		t.Fatal(err)
	}
	wea, err := coreitem.NewInstance("weapon-36", 1) // AT +90, weight r(100)
	if err != nil {
		t.Fatal(err)
	}
	acc, err := coreitem.NewInstance("item-123", 1) // AT +40 (kind 3)
	if err != nil {
		t.Fatal(err)
	}
	if err := inv.Add(wea); err != nil {
		t.Fatal(err)
	}
	if err := inv.Add(acc); err != nil {
		t.Fatal(err)
	}
	if err := f.invs.Save(ctx, inv); err != nil {
		t.Fatal(err)
	}

	equip, err := coreequipment.New(hero.ID)
	if err != nil {
		t.Fatal(err)
	}
	equip.Slots[coreitem.SlotMainHand] = wea.ID
	equip.Slots[coreitem.SlotAccessory] = acc.ID
	equips, err := database.NewEquipmentRepository(f.db)
	if err != nil {
		t.Fatal(err)
	}
	if err := equips.Save(ctx, equip); err != nil {
		t.Fatal(err)
	}

	f.join(t, hero, runID)

	joined := f.room(t).Actor(hero.ID)
	if joined == nil || joined.Gear == nil || joined.Gear.WeaponAttack == nil {
		t.Fatalf("joined actor missing gear: %+v", joined)
	}
	wantEntryAT := 100 + *joined.Gear.WeaponAttack
	wantEntryAG := 200 - joined.Gear.WeaponWeight
	if joined.Attack != wantEntryAT || joined.Defense != 100 || joined.Agility != wantEntryAG {
		t.Fatalf("joined entry stats = (AT %d, DF %d, AG %d), want (%d, 100, %d)",
			joined.Attack, joined.Defense, joined.Agility, wantEntryAT, wantEntryAG)
	}

	// Lower HP to 1 so the boss's response defeats the joiner and runs reset_status.
	f.editRun(t, runID, func(r *boss.Run) {
		r.Actor(hero.ID).HP = 1
	})
	before := f.room(t)
	f.clock.Add(13 * time.Second)
	if _, err := f.svc.Command(ctx, runhost.Command{
		PlayerID: hero.PlayerID,
		ActorID:  hero.ID,
		RunID:    runID,
		ID:       id.New(),
		Version:  before.Version,
		Action:   "attack",
		TargetID: before.Leader,
	}); err != nil {
		t.Fatalf("sealing command failed: %v", err)
	}

	after := f.room(t).Actor(hero.ID)
	wantResetAT := wantEntryAT + 40 + 30 // item-123 (+40) + seal 2 (+30)
	wantResetAG := wantEntryAG - 20      // seal 2 weight (+20)
	if after.HP != 0 || after.Attack != wantResetAT || after.Defense != 100 || after.Agility != wantResetAG {
		t.Fatalf("after reset = (HP %d, AT %d, DF %d, AG %d), want (0, %d, 100, %d)",
			after.HP, after.Attack, after.Defense, after.Agility, wantResetAT, wantResetAG)
	}
}
