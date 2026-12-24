package battle

import (
	"testing"
)

func TestDoubleTailUsesIndependentDrawForAnyTarget(t *testing.T) {
	s, c := rosterFixture()
	addRosterHelper(t, &s, &c, 67)
	admitRosterDamage(&s, &c)
	rng := &targetRNG{t: t, draws: []float64{0, .5}}
	r, err := s.ApplyRoster(&c, "job-67-double-tail", "", rng)
	if err != nil || r.Effects[0].Amount != 135 || s.actor("enemy").Temporary != TemporaryDouble || c.AreaDamageCalls != 0 || !c.AdditionalEffect {
		t.Fatal(r, err, c)
	}
	rng.done()
	if n := s.TakeNarration(); n[len(n)-1] != (Narration{Kind: NarrateDoused, Target: "enemy"}) {
		t.Fatal(n)
	}
	// A guarded hit returns nobody, so the roll douses a blank name.
	s.actor("enemy").Temporary = TemporaryOneHitDefense
	hp := s.actor("enemy").HP
	rng = &targetRNG{t: t, draws: []float64{.5}}
	if _, err := s.ApplyRoster(&c, "job-67-double-tail", "", rng); err != nil || s.actor("enemy").HP != hp || s.actor("enemy").Temporary != "" {
		t.Fatal(err, s.actor("enemy"))
	}
	rng.done()
	if n := s.TakeNarration(); n[len(n)-1] != (Narration{Kind: NarrateDoused}) {
		t.Fatal(n)
	}
}

func TestVenomComposesDamageStatusAndGrowthInSourceOrder(t *testing.T) {
	s, c := rosterFixture()
	id := addRosterHelper(t, &s, &c, 87)
	admitRosterDamage(&s, &c)
	s.actor(id).SummonForm = 1
	s.actor("enemy").MaxHP = 999
	rng := &targetRNG{t: t, draws: []float64{0, 0, 0, 0, 0, .9, 0, 0, 0, 0, 0, 0, 0}}
	r, err := s.ApplyRoster(&c, "job-87-venom", "", rng)
	if err != nil || len(r.Effects) != 2 || s.actor("enemy").HP != 784 || s.actor("enemy").Status != StatusParalyze || s.actor(id).SummonForm != 2 || c.AreaDamageCalls != 0 {
		t.Fatal(r, err, s.Actors)
	}
	rng.done()
}

func TestVenomBossThresholdSkipsStatusRollAndRedirectSkipsTail(t *testing.T) {
	for _, boss := range []bool{false, true} {
		s, c := rosterFixture()
		id := addRosterHelper(t, &s, &c, 87)
		s.actor(id).SummonForm = 2
		admitRosterDamage(&s, &c)
		if boss {
			s.actor("enemy").MaxHP = 1000
		} else {
			s.actor("enemy").MaxHP = 999
			s.actor("enemy").BaseStats.Defense = 1000
		}
		rng := &targetRNG{t: t, draws: []float64{.5, 0, 0}}
		r, err := s.ApplyRoster(&c, "job-87-venom", "", rng)
		if err != nil || len(r.Effects) != 1 || s.actor("enemy").Status != StatusPoison {
			t.Fatal(r, err, s.Actors)
		}
		rng.done()
	}
	s, c := rosterFixture()
	id := addRosterHelper(t, &s, &c, 87)
	s.actor(id).SummonForm = 2
	admitRosterDamage(&s, &c)
	s.actor("enemy").Temporary = TemporaryReflectBreath
	// Redirected hits never run either target-status tail, even at the threshold.
	rng := &targetRNG{t: t, draws: []float64{.5, 0}}
	r, err := s.ApplyRoster(&c, "job-87-venom", "", rng)
	if err != nil || len(r.Effects) != 1 || r.Effects[0].TargetID != "player" || s.actor("enemy").Status != "" {
		t.Fatal(r, err)
	}
	rng.done()
}
