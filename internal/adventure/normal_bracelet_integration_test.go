package adventure_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/witchcraze/party2re/internal/adventure"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// Submit a normal player command with a ready NPC. A reached lethal reply
// must commit, consume the real held instance and not turn a player into an
// enemy. A lost-response retry must not replay either the cast or the debit.
func TestCommandNPCDefeatsBraceletWearer(t *testing.T) {
	f, _ := assetRunCombat(t, 1)
	actor := f.actors[0]
	grantHeldTo(t, f, 0, "item-110")
	foe := runEnemy("responder", 900)
	foe.Attack, foe.Hit = 500, 100
	cmd := combatRoom(t, f, actor, func(r *adventure.NormalRun) {
		a := r.Actor(actor.ID)
		a.Attack, a.HP, a.Defense = 1, 1, 0
		if a.Gear.AccessoryID != "item-110" {
			t.Fatalf("fixture did not equip the bracelet: %+v", a)
		}
	}, foe)
	cmd = combatCommand(cmd, "bracelet-reply", "attack", foe.ID, "")
	receipt, err := f.svc.Command(t.Context(), cmd)
	if err != nil {
		t.Fatal(err)
	}
	r := readStockRoom(t, f, cmd.RunID)
	a := r.Actor(actor.ID)
	if a == nil || a.HP != 0 || !slices.Equal(r.Roster, []string{actor.ID}) || !slices.Equal(r.Enemies, []string{foe.ID}) || r.Actor(foe.ID).HP <= 0 || len(heldItems(t, f, 0)) != 0 || len(a.ConsumedItems) != 1 || a.ConsumedItems[0].ID != "item-110" || a.Gear.AccessoryID != "item-110" || a.HeldToolID == nil || *a.HeldToolID != "" {
		t.Fatalf("unexpected post-response state: roster=%v, enemies=%v, wearer=%+v", r.Roster, r.Enemies, a)
	}
	var breaks int
	for _, row := range r.Log {
		for _, event := range row.Narration {
			if event.Kind == corebattle.NarrateItemShattered {
				breaks++
			}
		}
	}
	if breaks != 1 {
		t.Fatalf("break narration count %d", breaks)
	}
	f.restart(t)
	replay, err := f.svc.Command(t.Context(), cmd)
	if err != nil || !reflect.DeepEqual(receipt, replay) || len(heldItems(t, f, 0)) != 0 {
		t.Fatal("receipt replay changed committed outcome", err)
	}
}
