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
