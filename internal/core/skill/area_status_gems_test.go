package skill

import (
	"fmt"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

func statusLoadRegistry(enemies, absorbers int) (corebattle.LifetimeState, corebattle.CallbackContext, BattleDefinitions, *corebattle.StatusContext) {
	s := corebattle.LifetimeState{Actors: []corebattle.LifetimeActor{{Participant: corebattle.Participant{ID: "self", TeamID: "party", HP: 100, MaxHP: 100, CMP: 20, Gear: &corebattle.BattleGearStats{}}, Tension: 1}}}
	f := corebattle.CallbackContext{TargetContext: corebattle.TargetContext{ActorID: "self", PartyIDs: []string{"self"}, Custom: true}, Arguments: []string{"self", "tail"}}
	for i := range enemies {
		id := fmt.Sprintf("enemy-%d", i)
		a := corebattle.LifetimeActor{Participant: corebattle.Participant{ID: id, TeamID: "enemy", HP: 100, MaxHP: 100, MaxMP: 1000, Gear: &corebattle.BattleGearStats{}}, NPC: true, Tension: 1}
		if i < absorbers {
			a.Temporary = corebattle.TemporaryAbsorbMagic
		}
		s.Actors = append(s.Actors, a)
		f.EnemyIDs = append(f.EnemyIDs, id)
	}
	c := &corebattle.StatusContext{EffectContext: corebattle.EffectContext{TargetContext: f.TargetContext}}
	var d BattleDefinitions
	d.RegisterStatuses(c, nil)
	d.RegisterDefenseGems()
	return s, f, d, c
}

func TestAreaStatusGemsInSequence(t *testing.T) {
	s, f, d, c := statusLoadRegistry(5, 0)
	ops, err := d.InvocationAction(&s, &f, []string{"gem_inflict_poison", "gem_inflict_sleep", "gem_guard_1"}, noArithmeticDraws{t})
	if err != nil {
		t.Fatal(err)
	}
	rng := &damageGemDraws{t: t, draws: []float64{0, 0, 0, 0, 0, .99, .99, .99, .99, .99}}
	if err = s.ApplyInvocations(&f, d.Invocations, ops, rng); err != nil || rng.used != 10 || s.Actors[0].CMP != 20 {
		t.Fatal(err, rng.used, c)
	}
	for _, a := range s.Actors[1:] {
		if a.Status != corebattle.StatusDeadlyPoison {
			t.Fatal(a)
		}
	}
}

func TestAreaDeathGemAgainstAbsorbingEnemiesContinues(t *testing.T) {
	s, f, d, c := statusLoadRegistry(3, 3)
	defeats := 0
	c.Defeat = &corebattle.DefeatContext{EquipmentResetContext: corebattle.EquipmentResetContext{TargetContext: f.TargetContext}, Rewards: &corebattle.DefeatRewards{
		Validate: func(*corebattle.LifetimeState, corebattle.TargetContext, string) error { return nil },
		Apply:    func(*corebattle.LifetimeState, corebattle.TargetContext, string) error { defeats++; return nil },
	}}
	ops, err := d.InvocationAction(&s, &f, []string{"gem_instant_death_sky", "gem_guard_1"}, noArithmeticDraws{t})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyInvocations(&f, d.Invocations, ops, constantDraws(0)); err != nil || defeats != 3 || s.Actors[0].Temporary != corebattle.TemporaryDefense {
		t.Fatal(err, defeats, s)
	}
	for _, a := range s.Actors[1:] {
		if a.HP != 0 {
			t.Fatal(a)
		}
	}
}
