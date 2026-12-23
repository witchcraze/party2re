package battle

import (
	"errors"
	"reflect"
	"testing"
)

func TestDefeatResetFinalStrikeAndAsymmetricInheritance(t *testing.T) {
	for _, dying := range []string{"self", "enemy"} {
		s, c := statusFixture()
		if dying == "self" {
			s.Actors = s.Actors[:4]
			c.EnemyIDs = []string{"enemy"}
		}
		dc := nativeDefeatContext(c.TargetContext)
		a := s.actor(dying)
		a.Attack = 900
		a.Gear.AccessoryID = "item-212"
		a.ItemDefinitionIDs = []string{"item-212"}
		inheritor := "fallen"
		if dying == "enemy" {
			inheritor = "dead_enemy"
		}
		h := s.actor(inheritor)
		h.ItemDefinitionIDs = []string{"item-212"}
		h.Gear.AccessoryID = "item-212"
		h.Attack, h.Defense, h.Agility = 950, 950, 950
		target := "enemy"
		if dying == "enemy" {
			target = "self"
		}
		s.actor(target).Defense = 0
		rewards := 0
		dc.Rewards.Apply = func(*LifetimeState, TargetContext, string) error { rewards++; return nil }
		rng := &targetRNG{t: t, draws: []float64{0, 0}}
		r, err := s.ApplyDefeat(dc, dying, rng)
		want := 999
		if dying == "enemy" {
			want = 1050
		}
		if err != nil || !r.Defeated || r.FinalStrike == nil || r.FinalStrike.Amount != 67 || s.actor(target).HP != 33 || a.Attack != 100 || a.HP != 0 || h.HP != 0 || h.Attack != want || h.Defense != want || h.Agility != want {
			t.Fatal(s, r, err)
		}
		rng.done()
		if rewards != map[bool]int{true: 0, false: 1}[dying == "self"] {
			t.Fatal(rewards)
		}
	}
}

func TestDefeatRevivalOrderConsumptionAndSecondCurseDeath(t *testing.T) {
	for _, tc := range []struct {
		name, accessory string
		tmp             TemporaryEffect
		abilities       []string
		mp              int
		tension         float64
		hp, transfer    int
		draws           []float64
	}{
		{"temporary", "item-193", TemporaryRevival, []string{"pharaoh"}, 80, 8, 10, 0, []float64{0}},
		{"pharaoh", "item-193", "", []string{"pharaoh"}, 80, 8, 101, 0, nil},
		{"shield", "item-161", "", nil, 0, 8, 50, 50, nil},
		{"amulet", "item-193", "", nil, 0, 1, 50, 50, nil},
		{"curse", "item-260", "", nil, 0, 1, 30, 50, nil},
		{"cursed again", "item-260", "", []string{"cursed"}, 0, 1, 0, 50, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, c := statusFixture()
			dc := nativeDefeatContext(c.TargetContext)
			a := s.actor("self")
			a.Attack = 100
			a.Gear.AccessoryID = tc.accessory
			a.ItemDefinitionIDs = []string{tc.accessory}
			a.Temporary, a.Abilities, a.MP, a.Tension = tc.tmp, tc.abilities, tc.mp, tc.tension
			raw := 0
			h := s.actor("fallen")
			h.Gear = &BattleGearStats{WeaponID: "weapon-37", ArmorID: "armor-38", WeaponAttack: &raw}
			h.Attack = 0
			rng := &targetRNG{t: t, draws: tc.draws}
			r, err := s.ApplyDefeat(dc, a.ID, rng)
			if err != nil || a.HP != tc.hp || h.Attack != tc.transfer || r.Prevented != (tc.hp > 0) {
				t.Fatal(s, r, err)
			}
			rng.done()
			if tc.name == "amulet" {
				if len(a.ConsumedItems) != 1 || a.Gear.AccessoryID != "" || a.Status != StatusDofuu {
					t.Fatal(a)
				}
			}
			if tc.name == "curse" {
				if a.Attack != 400 || a.Defense != 400 || a.Agility != 400 || !hasAbility(a.Abilities, "cursed") {
					t.Fatal(a)
				}
				s = reloadLifetime(t, s)
				if r, err := s.ApplyDefeat(dc, "self", &targetRNG{t: t}); err != nil || r.Prevented || s.actor("self").HP != 0 {
					t.Fatal(s, r, err)
				}
			}
		})
	}
}

func TestDefeatRewardAndFortressReachabilityAndFailures(t *testing.T) {
	for _, tc := range []struct {
		name, dying, snapshot   string
		npc, anti, revive, fail bool
		want                    []string
	}{
		{"snapshot fortress current other", "enemy", "fortress", false, false, false, false, []string{"reward", "fortress"}},
		{"new fortress no snapshot", "enemy", "", false, false, false, false, []string{"reward"}},
		{"anti suppresses", "enemy", "fortress", false, true, false, false, []string{"reward"}},
		{"NPC guard", "enemy", "fortress", true, false, false, false, nil},
		{"self guard", "self", "fortress", false, false, false, false, nil},
		{"revival guard", "enemy", "fortress", false, false, true, false, nil},
		{"reward failure", "enemy", "fortress", false, false, false, true, []string{"reward"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, c := statusFixture()
			dc := nativeDefeatContext(c.TargetContext)
			dc.FieldAtLoad = tc.snapshot
			s.Fields.Default = "other"
			if tc.anti {
				s.Fields.AntiTurns = 1
			}
			s.actor("self").NPC = tc.npc
			if tc.revive {
				s.actor(tc.dying).ItemDefinitionIDs = []string{"item-161"}
				s.actor(tc.dying).Tension = 8
			}
			var order []string
			failure := errors.New("reward failed")
			dc.Rewards.Apply = func(*LifetimeState, TargetContext, string) error {
				order = append(order, "reward")
				if tc.fail {
					return failure
				}
				return nil
			}
			dc.Fortress = &DefeatRewards{Validate: func(*LifetimeState, TargetContext, string) error { return nil }, Apply: func(*LifetimeState, TargetContext, string) error { order = append(order, "fortress"); return nil }}
			_, err := s.ApplyDefeat(dc, tc.dying, &targetRNG{t: t})
			if !reflect.DeepEqual(order, tc.want) || (tc.fail && !errors.Is(err, failure)) || (!tc.fail && err != nil) {
				t.Fatal(order, err)
			}
		})
	}
}

func TestDefeatRejectsMissingContextBeforeEffects(t *testing.T) {
	for _, kind := range []string{"raw weapon", "fallen110", "fortress context", "tool category"} {
		s, c := statusFixture()
		dc := nativeDefeatContext(c.TargetContext)
		switch kind {
		case "raw weapon":
			s.actor("enemy").Gear.WeaponID = "weapon-1"
		case "fallen110":
			s.actor("enemy").Gear.AccessoryID = "item-110"
		case "fortress context":
			dc.FieldAtLoad = "fortress"
		case "tool category":
			dc.ToolCategory.Source = "physical"
			s.actor("enemy").ItemDefinitionIDs = []string{"item-212"}
			s.actor("enemy").Gear.AccessoryID = "item-212"
		}
		before := reloadLifetime(t, s)
		if _, err := s.ApplyDefeat(dc, "enemy", &targetRNG{t: t}); !errors.Is(err, ErrUnsupportedEffect) || !reflect.DeepEqual(before, s) {
			t.Fatal(kind, s, err)
		}
	}
}

func TestDeathMarkAndFinalStrikeToolCategory(t *testing.T) {
	s, c := statusFixture()
	dc := nativeDefeatContext(c.TargetContext)
	s.actor("enemy").Temporary = TemporaryDeathMark
	if _, err := s.ApplyDefeat(dc, "enemy", &targetRNG{t: t}); err != nil || s.actor("enemy").Temporary != TemporaryDeathMark {
		t.Fatal(s, err)
	}
	s, c = statusFixture()
	s.Actors = s.Actors[:4]
	c.EnemyIDs = []string{"enemy"}
	dc = nativeDefeatContext(c.TargetContext)
	s.actor("self").ItemDefinitionIDs = []string{"item-212"}
	s.actor("self").Gear.AccessoryID = "item-212"
	s.actor("enemy").ItemDefinitionIDs = []string{"item-162"}
	s.actor("enemy").Defense = 100
	dc.ToolCategory = ToolCategoryContext{Source: "job77", SavedAttack: 500}
	rng := &targetRNG{t: t, draws: []float64{0, 0}}
	r, err := s.ApplyDefeat(dc, "self", rng)
	if err != nil || r.FinalStrike == nil || r.FinalStrike.Amount != 27 {
		t.Fatal(r, err)
	}
	rng.done()
}

// A final strike that finds nobody still fells a blank name: the damage roll,
// both lines and one credited defeat, but no member changes.
func TestFinalStrikeWithoutTarget(t *testing.T) {
	for _, tc := range []struct {
		name, dying string
		setup       func(*LifetimeState, *StatusContext)
		draws       []float64
		rewarded    []string
	}{
		{name: "no enemies", dying: "self", setup: func(s *LifetimeState, c *StatusContext) { s.Actors, c.EnemyIDs = s.Actors[:3], nil }, draws: []float64{0}, rewarded: []string{""}},
		{name: "fallen enemy", dying: "self", draws: []float64{.9, 0}, rewarded: []string{""}},
		{name: "ally of the actor", dying: "ally", draws: []float64{.9, 0}, rewarded: []string{"", "ally"}},
		{name: "npc actor", dying: "self", setup: func(s *LifetimeState, _ *StatusContext) { s.actor("self").NPC = true }, draws: []float64{.9, 0}},
		{name: "confused under the boss field", dying: "enemy", setup: func(s *LifetimeState, _ *StatusContext) {
			s.SpecialBossField, s.actor("self").Status = true, StatusConfusion
		}, draws: []float64{.34, 0}, rewarded: []string{"", "enemy"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, c := statusFixture()
			if tc.setup != nil {
				tc.setup(&s, &c)
			}
			a := s.actor(tc.dying)
			a.ItemDefinitionIDs, a.Gear.AccessoryID = []string{"item-212"}, "item-212"
			before := reloadLifetime(t, s)
			var rewarded []string
			dc := rewardedDefeat(c.TargetContext, func(id string) error { rewarded = append(rewarded, id); return nil })
			rng := &targetRNG{t: t, draws: tc.draws}
			r, err := s.ApplyDefeat(dc, tc.dying, rng)
			if err != nil || !r.Defeated || r.FinalStrike != nil || !reflect.DeepEqual(rewarded, tc.rewarded) {
				t.Fatal(r, err, rewarded)
			}
			rng.done()
			for i := range s.Actors {
				if s.Actors[i].ID != tc.dying && !reflect.DeepEqual(before.Actors[i], s.Actors[i]) {
					t.Fatalf("%+v\nbecame %+v", before.Actors[i], s.Actors[i])
				}
			}
			// Base attack 100: (150 × 0.5) × 0.9.
			want := []Narration{{Kind: NarrateLastStrike, Target: tc.dying}, {Kind: NarrateDamage, Amount: 67}, {Kind: NarrateDefeated}}
			if facts := s.TakeNarration(); !reflect.DeepEqual(facts, want) {
				t.Fatalf("%+v", facts)
			}
		})
	}
}

// Fallen item212 wearers strike each other until the confused actor is struck:
// that reset ends the confusion, and the next strike finds only fallen enemies.
func TestFinalStrikeChainEndsAtTheActor(t *testing.T) {
	s, c := statusFixture()
	for i := range s.Actors {
		a := &s.Actors[i]
		a.HP, a.ItemDefinitionIDs, a.Gear.AccessoryID = 0, []string{"item-212"}, "item-212"
	}
	s.actor("self").Status = StatusConfusion
	var rewarded []string
	dc := rewardedDefeat(c.TargetContext, func(id string) error { rewarded = append(rewarded, id); return nil })
	// An enemy's strike picks once and a party member's twice under confusion;
	// a damage roll follows each.
	rng := &targetRNG{t: t, draws: []float64{
		.9, 0, // enemy strikes dead_enemy
		.5, 0, // dead_enemy strikes ally
		.9, 0, 0, // ally strikes self
		.9, 0, // self, no longer confused, strikes nobody
	}}
	if _, err := s.ApplyDefeat(dc, "enemy", rng); err != nil {
		t.Fatal(err)
	}
	rng.done()
	if want := []string{"", "ally", "dead_enemy", "enemy"}; !reflect.DeepEqual(rewarded, want) || s.actor("self").Status != "" {
		t.Fatal(rewarded, s.actor("self"))
	}
}
