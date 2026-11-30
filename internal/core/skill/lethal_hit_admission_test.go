package skill

import (
	"encoding/json"
	"errors"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// Shared damage admission validates the defeat continuation of every hit that
// can kill; a hit that cannot kill needs no defeat owner.

func lethalHitSnapshot(t *testing.T, s corebattle.LifetimeState) string {
	t.Helper()
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestNPC98AreaBreathRejectsLethalDefeatBeforeMutation(t *testing.T) {
	failure := errors.New("rewards rejected")
	s, c, _ := npc98Fixture()
	s.Actors[1].HP = 1
	c.Defeat = rejectingDefeat(c.TargetContext, failure)
	before := lethalHitSnapshot(t, s)
	if err := s.ValidateNPCJob98(c, "npc-job-98-position-8", noArithmeticDraws{t}); !errors.Is(err, failure) {
		t.Fatal(err)
	}
	if err := s.ApplyNPCJob98(c, "npc-job-98-position-8", noArithmeticDraws{t}); !errors.Is(err, failure) {
		t.Fatal(err)
	}
	if lethalHitSnapshot(t, s) != before || c.DamageCalls != 0 || c.AreaDamageCalls != 0 {
		t.Fatal(s, c)
	}
	// The same breath cannot kill a full-HP enemy, so no defeat owner is needed.
	s, c, _ = npc98Fixture()
	c.Defeat = nil
	before = lethalHitSnapshot(t, s)
	if err := s.ValidateNPCJob98(c, "npc-job-98-position-8", noArithmeticDraws{t}); err != nil {
		t.Fatal(err)
	}
	if lethalHitSnapshot(t, s) != before || c.DamageCalls != 0 || c.AreaDamageCalls != 0 {
		t.Fatal(s, c)
	}
}

// Six 250 magic hits: one cannot kill a 1000 HP enemy, their sum can.
func TestNPC98RepeatedHitsCarryCumulativeDamageToDefeat(t *testing.T) {
	failure := errors.New("rewards rejected")
	single := corebattle.TargetEffect{TargetID: "enemy", Category: corebattle.CategoryMagic, Payload: corebattle.CallbackPayload{Number: 250}, Arguments: []string{"1"}}
	for _, row := range []struct {
		name   string
		hp     int
		reject bool
	}{{"cumulative-defeat", 1000, true}, {"survives-all", 100000, false}} {
		t.Run(row.name, func(t *testing.T) {
			s, c, _ := npc98Fixture()
			s.Actors[1].HP = row.hp
			c.Defeat = rejectingDefeat(c.TargetContext, failure)
			if err := s.ValidateDamage(&c.DamageContext, single, noArithmeticDraws{t}); err != nil {
				t.Fatal("a single hit is nonlethal:", err)
			}
			before := lethalHitSnapshot(t, s)
			err := s.ValidateNPCJob98(c, "npc-job-98-position-9", noArithmeticDraws{t})
			if row.reject != errors.Is(err, failure) || !row.reject && err != nil {
				t.Fatal(err)
			}
			if lethalHitSnapshot(t, s) != before || c.DamageCalls != 0 {
				t.Fatal(s, c)
			}
		})
	}
}

func TestNPC97StrikeRejectsLethalDefeatBeforeMutation(t *testing.T) {
	failure := errors.New("rewards rejected")
	for _, lethal := range []bool{true, false} {
		s, c, _ := npc97Fixture()
		c.Arguments = []string{"enemy"}
		if lethal {
			s.Actors[1].HP = 1
			c.Defeat = rejectingDefeat(c.TargetContext, failure)
		} else {
			c.Defeat = nil
		}
		before := lethalHitSnapshot(t, s)
		err := s.ValidateNPCJob97(c, "npc-job-97-position-5", noArithmeticDraws{t})
		if lethal != errors.Is(err, failure) || !lethal && err != nil {
			t.Fatal(lethal, err)
		}
		if lethalHitSnapshot(t, s) != before || c.DamageCalls != 0 || len(c.Arguments) != 1 {
			t.Fatal(lethal, s, c)
		}
	}
}

func TestBasicMagicRejectsLethalDefeatBeforeMutation(t *testing.T) {
	failure := errors.New("rewards rejected")
	for _, lethal := range []bool{true, false} {
		s, c, d := basicMagicFixture()
		if lethal {
			s.Actors[1].HP = 1
			c.Defeat = rejectingDefeat(c.TargetContext, failure)
		} else {
			c.Defeat = nil
		}
		before := lethalHitSnapshot(t, s)
		f := corebattle.CallbackContext{TargetContext: c.TargetContext, Arguments: []string{"enemy", "tail"}}
		_, err := d.InvocationAction(&s, &f, []string{"job-6-entry-5"}, noArithmeticDraws{t})
		if lethal != errors.Is(err, failure) || !lethal && err != nil {
			t.Fatal(lethal, err)
		}
		if lethalHitSnapshot(t, s) != before || c.DamageCalls != 0 {
			t.Fatal(lethal, s, c)
		}
	}
}
