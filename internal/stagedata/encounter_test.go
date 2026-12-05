package stagedata_test

import (
	"math"
	"slices"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/stagedata"
)

func TestEncounterGroupCountBounds(t *testing.T) {
	pool := []corebattle.LifetimeActor{{Participant: corebattle.Participant{ID: "slime", Name: "Slime", HP: 10}}}
	rollMax := math.Nextafter(1, 0)
	wantBounds := map[int][2]int{
		1: {1, 4},
		2: {1, 4},
		3: {1, 5},
		4: {1, 5},
	}
	for party := 1; party <= 4; party++ {
		for i, r := range []float64{0, rollMax} {
			draws := []float64{r}
			group := stagedata.EncounterGroup(pool, nil, party, 1, func() float64 {
				if len(draws) == 0 {
					return 0
				}
				v := draws[0]
				draws = draws[1:]
				return v
			}, nil)
			if len(group) != wantBounds[party][i] {
				t.Errorf("party %d rand %v: got %d members, want %d", party, r, len(group), wantBounds[party][i])
			}
		}
	}
}

func TestScaleEncounterActorStatBoundsAndOrder(t *testing.T) {
	rollMax := math.Nextafter(1, 0)
	template := corebattle.LifetimeActor{
		Participant: corebattle.Participant{
			ID:      "src",
			Name:    "Golem",
			HP:      1000,
			MP:      300,
			Attack:  100,
			Defense: 200,
			Agility: 50,
			CMP:     40,
			MaxMP:   900,
			BaseStats: corebattle.BattleBaseStats{
				Attack: 70,
			},
		},
		NPCLoadout: &corebattle.NPCLoadout{
			Gems:     [3]string{"a", "a", "b"},
			GemCosts: [3]int{27, 27, 16},
		},
	}

	for _, tc := range []struct {
		party    int
		strength float64
		r        float64
		want     [6]int // hp, mp, attack, defense, agility, cmp
	}{
		{party: 1, strength: 1, r: 0, want: [6]int{800, 240, 80, 160, 40, 32}},
		{party: 1, strength: 1, r: rollMax, want: [6]int{1099, 329, 109, 219, 54, 43}},
		{party: 2, strength: 1, r: 0, want: [6]int{900, 270, 90, 180, 45, 36}},
		{party: 2, strength: 1, r: rollMax, want: [6]int{1200, 360, 120, 240, 60, 48}},
		{party: 3, strength: 1, r: 0, want: [6]int{1000, 300, 100, 200, 50, 40}},
		{party: 3, strength: 1, r: rollMax, want: [6]int{1300, 390, 130, 260, 65, 52}},
		{party: 4, strength: 1, r: 0, want: [6]int{1100, 330, 110, 220, 55, 44}},
		{party: 4, strength: 1, r: rollMax, want: [6]int{1400, 420, 140, 280, 70, 56}},
		{party: 1, strength: 1.5, r: 0, want: [6]int{1200, 360, 120, 240, 60, 48}},
	} {
		// Verify exact draw order: hp, mp, attack, defense, agility, cmp.
		idx := 0
		draws := []float64{tc.r, 0, tc.r, 0, tc.r, 0}
		if tc.r == 0 {
			draws = []float64{0, rollMax, 0, rollMax, 0, rollMax}
		}
		// All-uniform pass checks bounds for every stat.
		allUniform := stagedata.ScaleEncounterActor(template, tc.party, tc.strength, func() float64 { return tc.r })
		got := [6]int{allUniform.HP, allUniform.MP, allUniform.Attack, allUniform.Defense, allUniform.Agility, allUniform.CMP}
		if got != tc.want {
			t.Errorf("party %d strength %v r %v: got %v, want %v", tc.party, tc.strength, tc.r, got, tc.want)
		}
		if allUniform.MaxHP != allUniform.HP || allUniform.MaxMP != 900 || allUniform.MaxCMP != allUniform.CMP {
			t.Errorf("party %d maxima mismatch: %d/%d/%d", tc.party, allUniform.MaxHP, allUniform.MaxMP, allUniform.MaxCMP)
		}
		if allUniform.BaseStats.Attack != 70 || allUniform.BaseStats.Defense != allUniform.Defense || allUniform.BaseStats.Agility != allUniform.Agility {
			t.Errorf("party %d base stats mismatch: %+v", tc.party, allUniform.BaseStats)
		}
		if !allUniform.NPC || allUniform.Hit != 95 || allUniform.Tension != 1 || allUniform.NPCLoadout.CustomCost != 84 {
			t.Errorf("party %d defaults mismatch: %+v", tc.party, allUniform)
		}

		// Alternating pass proves HP is drawn first and MP second, etc.
		alternating := stagedata.ScaleEncounterActor(template, tc.party, tc.strength, func() float64 {
			v := draws[idx]
			idx++
			return v
		})
		if tc.r == 0 {
			if alternating.HP != tc.want[0] || alternating.MP == tc.want[1] || alternating.Attack != tc.want[2] {
				t.Errorf("party %d alternating order mismatch: hp=%d mp=%d atk=%d", tc.party, alternating.HP, alternating.MP, alternating.Attack)
			}
		} else {
			if alternating.HP != tc.want[0] || alternating.MP == tc.want[1] || alternating.Attack != tc.want[2] {
				t.Errorf("party %d alternating order mismatch: hp=%d mp=%d atk=%d", tc.party, alternating.HP, alternating.MP, alternating.Attack)
			}
		}
	}

	if template.MaxHP != 0 || template.NPCLoadout.CustomCost != 0 {
		t.Fatalf("ScaleEncounterActor mutated template: %+v %+v", template, template.NPCLoadout)
	}
}

func TestEncounterGroupAppearsAndFallback(t *testing.T) {
	pool := []corebattle.LifetimeActor{
		{Participant: corebattle.Participant{ID: "a", HP: 100}},
		{Participant: corebattle.Participant{ID: "b", HP: 100}},
	}
	appears := []int{1, 99}
	ints := []int{0, 1, 0}
	group := stagedata.EncounterGroup(pool, appears, 4, 1, func() float64 { return 0.5 }, func(n int) int {
		v := ints[0]
		ints = ints[1:]
		return v % n
	})
	var ids []string
	for _, a := range group {
		ids = append(ids, a.ID)
	}
	if !slices.Equal(ids, []string{"b", "a", "b"}) {
		t.Fatalf("weighted draw with out-of-range fallback = %v, want [b a b]", ids)
	}
}
