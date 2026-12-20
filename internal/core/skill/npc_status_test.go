package skill

import (
	"errors"
	"fmt"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

func registerNPCStatusForTest(d *BattleDefinitions) {
	for _, job := range []int{88, 90, 91, 92, 93, 94} {
		registerNPCJobForTest(d, job, corebattle.NPCStatusDefinition)
	}
}

func npcStatusFixture() (corebattle.LifetimeState, *corebattle.DamageContext, BattleDefinitions) {
	s, c, _ := npcOrderedFixture()
	s.Actors[0].MaxHP = 999
	s.Actors[1].HP, s.Actors[1].MaxHP = 800, 999
	c.Defeat = &corebattle.DefeatContext{}
	var d BattleDefinitions
	registerNPCStatusForTest(&d)
	return s, c, d
}

func executeNPCStatus(t *testing.T, s *corebattle.LifetimeState, c *corebattle.DamageContext, d BattleDefinitions, job, pos int, args []string, draws ...float64) {
	t.Helper()
	f := corebattle.CallbackContext{TargetContext: c.TargetContext, Arguments: args, Damage: c, Defeat: c.Defeat}
	ops, err := d.InvocationAction(s, &f, []string{fmt.Sprintf("npc-job-%d-position-%d", job, pos)}, noArithmeticDraws{t})
	if err != nil {
		t.Fatal(err)
	}
	rng := &damageGemDraws{t: t, draws: draws}
	if err := s.ApplyInvocations(&f, d.Invocations, ops, rng); err != nil {
		t.Fatal(err)
	}
	if rng.used != len(draws) {
		t.Fatal(rng.used, draws)
	}
}

// Independent vectors: ff97fc5:_skill.cgi:7043–7178. Costs are metadata,
// applied after the intrinsic callback by the ordinary NPC consumer.
func TestNPCStatusAllPositions(t *testing.T) {
	for _, row := range []struct {
		job, pos, sp, mp, hp int
		status               string
		draws                []float64
	}{
		{88, 0, 5, 12, 800, corebattle.StatusDofuu, []float64{0}},
		{88, 1, 20, 24, 665, "", []float64{0}},
		{88, 2, 60, 15, 800, "", []float64{0}},
		{88, 3, 110, 38, 800, "", nil},
		{90, 0, 10, 4, 751, corebattle.StatusDeadlyPoison, []float64{0, 0}},
		{90, 1, 20, 6, 778, corebattle.StatusDeadlyPoison, []float64{0, 0}},
		{90, 2, 30, 8, 800, corebattle.StatusDeadlyPoison, []float64{0}},
		{91, 0, 10, 8, 746, corebattle.StatusParalyze, []float64{0, 0}},
		{91, 1, 20, 11, 764, corebattle.StatusParalyze, []float64{0, 0}},
		{91, 2, 30, 9, 800, corebattle.StatusParalyze, []float64{0}},
		{92, 0, 10, 8, 800, corebattle.StatusSleep, []float64{0}},
		{92, 1, 20, 15, 764, corebattle.StatusSleep, []float64{0, 0}},
		{92, 2, 30, 9, 800, corebattle.StatusSleep, []float64{0}},
		{93, 0, 10, 14, 0, "", []float64{0}},
		{93, 1, 20, 32, 0, "", []float64{0}},
		{93, 2, 30, 24, 0, "", []float64{0}},
		{93, 3, 40, 42, 200, corebattle.StatusDeadlyPoison, []float64{0}},
		{94, 0, 10, 1, 0, "", []float64{0}},
		{94, 1, 20, 0, 800, "", []float64{0}},
	} {
		t.Run(fmt.Sprintf("%d/%d", row.job, row.pos), func(t *testing.T) {
			s, c, d := npcStatusFixture()
			entry := d.Invocations.JobTables[row.job].Variants[0][row.pos]
			if entry.ID != fmt.Sprintf("npc-job-%d-position-%d", row.job, row.pos) || entry.RequiredSP != row.sp || entry.MPCost != row.mp || entry.Extended {
				t.Fatal(entry)
			}
			c.Defeat = nativeDefeatContext(c.TargetContext)
			executeNPCStatus(t, &s, c, d, row.job, row.pos, []string{"enemy", "tail"}, row.draws...)
			if s.Actors[1].HP != row.hp || string(s.Actors[1].Status) != row.status || s.Actors[0].CMP != 90 {
				t.Fatal(s.Actors, c)
			}
			if row.job == 94 && row.pos == 0 {
				if s.Actors[0].HP != 0 || s.Actors[0].MP != 1 {
					t.Fatal(s.Actors[0])
				}
			} else if s.Actors[0].MP != 80 {
				t.Fatal(s.Actors[0])
			}
			if row.job == 94 && row.pos == 1 && s.Actors[0].Status != corebattle.StatusSleep {
				t.Fatal(s.Actors[0])
			}
			// Non-NPC actors are rejected by npcBody.
			s, c, d = npcStatusFixture()
			s.Actors[0].NPC, c.ActorNPC = false, false
			f := corebattle.CallbackContext{TargetContext: c.TargetContext, Arguments: []string{"enemy", "tail"}, Damage: c, Defeat: c.Defeat}
			if _, err := d.InvocationAction(&s, &f, []string{entry.ID}, noArithmeticDraws{t}); !errors.Is(err, corebattle.ErrUnsupportedEffect) {
				t.Fatal(err)
			}
		})
	}
}
