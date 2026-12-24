package skill

import (
	"errors"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

func TestBasicMagicRestoresAfterRejectedDefeat(t *testing.T) {
	failure := errors.New("rewards rejected")
	s, c, d := basicMagicFixture()
	s.Actors[1].HP = 1
	c.Defeat = rejectingDefeat(c.TargetContext, failure)
	f := corebattle.CallbackContext{TargetContext: c.TargetContext, Arguments: []string{"enemy", "tail"}}
	if err := rejectedAction(t, &s, &f, d, "job-6-entry-5"); !errors.Is(err, failure) || c.DamageCalls != 0 {
		t.Fatal(err, s, c)
	}
}
