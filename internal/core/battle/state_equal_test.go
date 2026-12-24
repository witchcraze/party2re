package battle

import (
	"reflect"
	"testing"
)

func TestLifetimeStateEqualFieldGuards(t *testing.T) {
	// Guard against adding fields to structs compared by state_equal.go without
	// updating the typed equality helpers.
	checks := []struct {
		name string
		got  int
		want int
	}{
		{"LifetimeState", reflect.TypeFor[LifetimeState]().NumField(), 12},
		{"LifetimeActor", reflect.TypeFor[LifetimeActor]().NumField(), 29},
		{"Participant", reflect.TypeFor[Participant]().NumField(), 21},
		{"BattleGearStats", reflect.TypeFor[BattleGearStats]().NumField(), 7},
		{"EndProcessing", reflect.TypeFor[EndProcessing]().NumField(), 3},
		{"StatusContext", reflect.TypeFor[StatusContext]().NumField(), 2},
		{"EffectContext", reflect.TypeFor[EffectContext]().NumField(), 13},
		{"TargetContext", reflect.TypeFor[TargetContext]().NumField(), 13},
		{"Narration", reflect.TypeFor[Narration]().NumField(), 13},
		{"npcResponseFacts", reflect.TypeFor[npcResponseFacts]().NumField(), 3},
	}
	for _, tc := range checks {
		if tc.got != tc.want {
			t.Errorf("%s field count = %d, want %d; update state_equal.go and this test", tc.name, tc.got, tc.want)
		}
	}
}

func TestLifetimeStateEqualMatchesReflectDeepEqual(t *testing.T) {
	base := func() LifetimeState {
		return LifetimeState{
			Actors: []LifetimeActor{
				{
					Participant: Participant{
						ID:                "p1",
						Name:              "Alice",
						TeamID:            "party",
						HP:                120,
						MaxHP:             200,
						MP:                40,
						MaxMP:             80,
						CMP:               10,
						MaxCMP:            50,
						Attack:            60,
						Defense:           50,
						Agility:           30,
						BaseStats:         BattleBaseStats{Attack: 55, Defense: 45, Agility: 25},
						Gear:              &BattleGearStats{ArmorDefense: 12, WeaponID: "weapon-01", WeaponAttack: new(30)},
						Abilities:         []string{"a1"},
						Status:            StatusPoison,
						ItemDefinitionIDs: []string{"item-158"},
					},
					Jobs:          BattleJobs{JobID: "job-50", SP: 100},
					OriginalJobs:  BattleJobs{JobID: "job-01", SP: 20},
					JobHistory:    map[string]*int{"job-50": new(100), "job-01": nil},
					NPCLoadout:    &NPCLoadout{Source: "s", Gems: [3]string{"g1"}},
					Custom:        &CustomLoadout{Name: "c", Gems: [3]string{"g1"}, Cost: 5},
					Tension:       1.5,
					Extended:      ExtendedFlame,
					ExtendedTurns: 2,
					ConsumedItems: []ConsumedItem{{ID: "item-001", Quantity: 1}},
					HeldToolID:    new("item-085"),
				},
			},
			Fields:            LifetimeFields{Temporary: "cosmic", Turns: 3},
			SkillBans:         map[string]int{"job-1": 2},
			SkillHistory:      map[string]map[string]bool{"party": {"s1": true}},
			StoredToolHistory: map[string]map[string]bool{"party": {"item-085": true}},
			RetainedEnemyIDs:  []string{"e9"},
			narration:         []Narration{{Kind: NarrateToolUsed, Item: "item-085", Stats: &InspectedStats{HP: 10}, Reward: &Reward{Experience: 5}}},
		}
	}

	a, b := base(), base()
	if !lifetimeStateEqual(&a, &b) || !reflect.DeepEqual(a, b) {
		t.Fatal("identical states should be equal")
	}

	mutations := []struct {
		name string
		fn   func(*LifetimeState)
	}{
		{"actor HP", func(s *LifetimeState) { s.Actors[0].HP = 119 }},
		{"gear weapon attack", func(s *LifetimeState) { *s.Actors[0].Gear.WeaponAttack = 31 }},
		{"nil vs empty abilities", func(s *LifetimeState) { s.Actors[0].Abilities = []string{} }},
		{"job history nil vs zero", func(s *LifetimeState) { s.Actors[0].JobHistory["job-01"] = new(0) }},
		{"held tool value", func(s *LifetimeState) { *s.Actors[0].HeldToolID = "" }},
		{"skill bans", func(s *LifetimeState) { s.SkillBans["job-1"] = 1 }},
		{"skill history", func(s *LifetimeState) { s.SkillHistory["party"]["s2"] = true }},
		{"stored tool history", func(s *LifetimeState) { s.StoredToolHistory["party"] = nil }},
		{"retained enemy ids", func(s *LifetimeState) { s.RetainedEnemyIDs = nil }},
		{"narration reward", func(s *LifetimeState) { s.narration[0].Reward.Currency = 1 }},
		{"fields", func(s *LifetimeState) { s.Fields.Turns = 2 }},
	}
	for _, m := range mutations {
		x, y := base(), base()
		m.fn(&y)
		if got, want := lifetimeStateEqual(&x, &y), reflect.DeepEqual(x, y); got != want {
			t.Errorf("%s: lifetimeStateEqual=%v, reflect.DeepEqual=%v", m.name, got, want)
		}
	}
}
