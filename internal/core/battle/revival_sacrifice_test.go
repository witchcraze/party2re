package battle

import (
	"errors"
	"github.com/witchcraze/party2re/internal/core/random"
	"reflect"
	"testing"
)

func TestSacrificeGemAdmitsMissingContextOnlyWhenUnreachable(t *testing.T) {
	s, c := revivalFixture()
	s.actor("self").Abilities = []string{"pharaoh"}
	s.actor("self").MP = 81
	c.Defeat = &DefeatContext{EquipmentResetContext: EquipmentResetContext{TargetContext: c.TargetContext}, Rewards: &DefeatRewards{
		Validate: func(*LifetimeState, TargetContext, string) error { return ErrUnsupportedEffect },
		Apply:    func(*LifetimeState, TargetContext, string) error { t.Fatal("validation called Apply"); return nil },
	}}
	if err := s.ValidateRevival(&c, "gem_sacrifice_soul", "", &targetRNG{t: t}); err != nil || s.actor("fallen").HP != 0 {
		t.Fatal(err, s)
	}
	s.actor("self").Gear.AccessoryID = "item-110"
	before := s.callbackCopy()
	if _, err := s.ApplyRevival(&c, "gem_sacrifice_soul", "", &targetRNG{t: t}); !errors.Is(err, ErrUnsupportedEffect) || !reflect.DeepEqual(before, s) {
		t.Fatal("unsupported reset ran after healing", err, s)
	}
}

// Every sacrifice body admits its own defeat through the shared owner: item212's
// last strike against a listed fallen enemy is unrepresented, so it rejects
// before any restoration, while the same body without item212 stays accepted.
func TestSacrificeBodiesAdmitTheirDefeatContinuation(t *testing.T) {
	for _, id := range []string{"gem_sacrifice_soul", "job-3-entry-6", "job-14-entry-4", "job-17-entry-4", "job-76-entry-3", "job-50-entry-6", "job-7-entry-8"} {
		for _, strike := range []bool{true, false} {
			s, c := revivalFixture()
			c.Defeat = nativeDefeatContext(c.TargetContext)
			c.Deaths = &RevivalDeathCallbacks{
				Validate: func(*LifetimeState, TargetContext, CallbackCategory, float64) error { return nil },
				Execute:  func(*LifetimeState, TargetContext, CallbackCategory, float64, random.Generator) error { return nil },
			}
			if strike {
				s.actor("self").Gear.AccessoryID = "item-212"
				s.actor("self").ItemDefinitionIDs = []string{"item-212"}
			}
			before := reloadLifetime(t, s)
			err := s.ValidateRevival(&c, id, "ally", &targetRNG{t: t})
			if strike && !errors.Is(err, ErrUnsupportedEffect) || !strike && err != nil || !reflect.DeepEqual(before, s) {
				t.Fatal(id, strike, err, s)
			}
		}
	}
}
