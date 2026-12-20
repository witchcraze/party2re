package battle

import (
	"errors"
	"reflect"
	"testing"
)

func TestRevivalTargetHooksAndAbsorptionBeforeMPFormula(t *testing.T) {
	for _, tc := range []struct {
		name, id, status string
		tmp              TemporaryEffect
		target           string
		draws            []float64
		wantTarget       string
		wantHP, wantMP   int
	}{
		{"absorption before MP revival", "job-75-entry-5", "", TemporaryAbsorbMagic, "fallen", []float64{0}, "fallen", 30, 15},
		{"den absorption", "job-75-entry-5", "", TemporaryAbsorbMagic, "fallen", []float64{0}, "fallen", 1, 0},
		{"tool bypasses magic seal", "tool-6", StatusMagicSeal, "", "fallen", nil, "fallen", 101, 0},
		{"seal failed cure", "gem_revive_sky_2", StatusMagicSeal, "", "fallen", []float64{.25}, "fallen", 0, 0},
		{"seal successful cure", "gem_revive_sky_2", StatusMagicSeal, "", "fallen", []float64{.249}, "fallen", 101, 0},
		{"reflection to living caster", "gem_revive_sky_2", "", TemporaryReflectMagic, "fallen", nil, "fallen", 0, 0},
		{"confusion revives fallen enemy", "gem_revive_sky_2", StatusConfusion, "", "fallen", []float64{.9}, "dead_enemy", 101, 0},
		{"nonrevival last fallback", "job-50-entry-6", "", "", "fallen", nil, "fallen", 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, c := revivalFixture()
			s.actor("self").Status = StatusEffect(tc.status)
			s.actor("fallen").Temporary = tc.tmp
			if tc.name == "den absorption" {
				s.Fields.Default = "den"
			}
			rng := &targetRNG{t: t, draws: tc.draws}
			if _, err := s.ApplyRevival(&c, tc.id, tc.target, rng); err != nil || s.actor(tc.wantTarget).HP != tc.wantHP || s.actor(tc.wantTarget).MP != tc.wantMP {
				t.Fatal(s, err)
			}
			rng.done()
		})
	}
}

func TestRevivalNamedHelperPrecedenceAndRosterBridge(t *testing.T) {
	s, c := revivalFixture()
	s.actor("self").HP = 0
	s.actor("ally").Icon = nativeFormIcon("job-66", "")
	s.actor("enemy").RosterIdentity = "calling-66"
	s.actor("enemy").HP = 0
	if r, err := s.ApplyRevival(&c, "job-66-revive", "", &targetRNG{t: t}); err != nil || r.Applied {
		t.Fatal(r, err)
	}
	s.actor("enemy").RosterIdentity = ""
	rc := RosterContext{DamageContext: DamageContext{EffectContext: EffectContext{TargetContext: c.TargetContext}}}
	if r, err := s.ApplyRoster(&rc, "job-66-revive", "", &targetRNG{t: t}); err != nil || !r.Applied || r.HelperID != "ally" || s.actor("self").HP != 50 || s.actor("ally").HP != 50 {
		t.Fatal(s, r, err)
	}
}

// Job7.8's own defeat after its area deaths reuses automatic revival; the
// final MP write follows a prevented defeat.
func TestDeathSacrificeDefeatUsesAutomaticRevival(t *testing.T) {
	for _, ability := range []string{"pharaoh", "amulet"} {
		s, c := revivalFixture()
		a := s.actor("self")
		a.MP = 100
		if ability == "pharaoh" {
			a.Abilities = []string{"pharaoh"}
		} else {
			a.ItemDefinitionIDs = []string{"item-193"}
		}
		c.Defeat = nativeDefeatContext(c.TargetContext)
		c.Deaths = deathStatus(c.TargetContext)
		rng := &targetRNG{t: t, draws: []float64{.99}} // The living enemy survives its death roll.
		if _, err := s.ApplyRevival(&c, "job-7-entry-8", "", rng); err != nil {
			t.Fatal(err)
		}
		rng.done()
		wantHP := 101
		if ability == "amulet" {
			wantHP = 50
		}
		if a.HP != wantHP || a.MP != 1 || s.actor("enemy").HP != 100 {
			t.Fatal(s)
		}
		if ability == "amulet" && len(a.ConsumedItems) != 1 {
			t.Fatal(s)
		}
	}
}

func TestRevivalClosureErrorsStopBeforeFinalMPWrite(t *testing.T) {
	failure := errors.New("defeat failed")
	s, c := revivalFixture()
	// Self-defeat skips rewards; its equipment reset lacks the requester level.
	attack := 10
	s.actor("self").Gear.WeaponID, s.actor("self").Gear.WeaponAttack = "weapon-69", &attack
	c.Defeat = nativeDefeatContext(c.TargetContext)
	if _, err := s.ApplyRevival(&c, "gem_sacrifice_soul", "", &targetRNG{t: t}); !errors.Is(err, ErrUnsupportedEffect) || s.actor("self").MP != 3 {
		t.Fatal(s, err)
	}
	s.actor("self").Gear.WeaponID = ""
	// The area deaths' own defeat owner rejects the living enemy's reachable defeat.
	c.Deaths = deathStatus(c.TargetContext)
	c.Deaths.Defeat = rejectingDefeat(c.TargetContext, failure)
	before := reloadLifetime(t, s)
	if _, err := s.ApplyRevival(&c, "job-7-entry-8", "", &targetRNG{t: t}); !errors.Is(err, failure) || !reflect.DeepEqual(before, s) {
		t.Fatal(s, err)
	}
}
