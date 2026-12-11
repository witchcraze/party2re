package battle

import (
	"fmt"
	"reflect"
	"testing"
)

func narratedKinds(s *LifetimeState) []string {
	var got []string
	for _, n := range s.TakeNarration() {
		got = append(got, fmt.Sprintf("%s:%s:%s", n.Kind, n.Actor, n.Target))
	}
	return got
}

// skill_59's summon joins a new helper and fails while the helper is listed.
func TestCallingSummonNarratesJoinThenFailure(t *testing.T) {
	s, c := rosterFixture()
	r, err := s.ApplyRoster(&c, "job-59-summon", "", fixedFloatRNG{})
	if err != nil {
		t.Fatal(err)
	}
	s.actor(r.HelperID).HP = 0
	if _, err := s.ApplyRoster(&c, "job-59-summon", "", fixedFloatRNG{}); err != nil {
		t.Fatal(err)
	}
	want := []string{"helper_joined::" + r.HelperID, "helper_failed::" + r.HelperID}
	if got := narratedKinds(&s); !reflect.DeepEqual(got, want) {
		t.Fatal(got)
	}
}

// skill_64's possession echoes the helper's own attack order, not skill_53's
// puppet line, before the possessed enemy attacks.
func TestPossessionEchoesTheHelpersAttackOrder(t *testing.T) {
	s, c := rosterFixture()
	helper := addRosterHelper(t, &s, &c, 64)
	admitRosterDamage(&s, &c)
	if _, err := s.ApplyRoster(&c, "job-64-special", "enemy", fixedFloatRNG{}); err != nil {
		t.Fatal(err)
	}
	n := s.TakeNarration()
	want := []Narration{{Kind: NarrateOrder, Actor: helper, Name: "possess"}, {Kind: NarrateOrder, Actor: helper, Name: "attack"}}
	if len(n) < 3 || !reflect.DeepEqual(n[:2], want) {
		t.Fatal(n)
	}
}

// skill_72's leaves report each member they change; skill_31's death and
// gravity share them, and a leaf without a divisor fails its chant.
func TestArithmeticNarratesEachChangedMember(t *testing.T) {
	for _, tc := range []struct {
		id      string
		divisor int
		want    []string
	}{
		{"job-31-gravity", 4, []string{"hp_quartered::self", "hp_quartered::ally", "hp_quartered::enemy"}},
		{"job-31-death", 5, []string{"died::self", "died::ally", "died::enemy"}},
		{"job-72-death", 4, []string{"died::self", "died::ally", "died::enemy"}},
		{"job-72-damage", 4, []string{"damage::self", "defeated::self", "damage::ally", "defeated::ally", "damage::enemy", "defeated::enemy"}},
		{"job-72-heal", 4, []string{"healed::self", "healed::ally", "healed::enemy"}},
		{"job-72-reflect", 4, []string{"magic_wall::self", "magic_wall::ally", "magic_wall::enemy"}},
		{"job-72-revive", 4, []string{"revival::fallen", "revival::dead_enemy"}},
		{"job-72-heal", 0, []string{"chant_failed::"}},
	} {
		s, c := arithmeticFixture()
		c.Divisor = tc.divisor
		c.Defeat = rewardedDefeat(c.TargetContext, func(string) error { return nil })
		if _, err := s.ApplyArithmetic(&c, tc.id, "", fixedFloatRNG{}); err != nil {
			t.Fatal(tc.id, err)
		}
		if got := narratedKinds(&s); !reflect.DeepEqual(got, tc.want) {
			t.Fatal(tc.id, tc.divisor, got)
		}
	}
}
