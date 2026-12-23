package skill

import (
	"testing"

	"github.com/witchcraze/party2re/internal/core/battle"
)

// Exercise response discovery, selection, isolated execution and returned
// consumptions together. The fallen target does not cause its own cast to loop.
func TestNPCOperationFallenBraceletCommits(t *testing.T) {
	s, op := runNPCFixture(t)
	wearer := &s.Actors[1]
	wearer.HP = 1
	wearer.SetHeldTool("item-110")
	op.Defeat.Deaths = &battle.StatusContext{EffectContext: op.Damage.EffectContext, Defeat: op.Defeat}
	out, err := ApplyNPCOperation(&s, op, NPCDefaultSeed(), registerNPCFixture, &npcSelectionRNG{value: .5})
	if err != nil || out.Choice.ID != "npc-normal-attack" || s.Actors[1].HP != 0 || s.Actors[0].HP <= 0 || len(out.Consumed[wearer.ID]) != 1 || out.Consumed[wearer.ID][0].ID != "item-110" || !s.HasNarration(battle.NarrateItemShattered) {
		t.Fatalf("response=%+v, hp=%d/%d, error=%v", out, s.Actors[0].HP, s.Actors[1].HP, err)
	}
}
