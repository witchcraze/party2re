package battle

import (
	"errors"
	"reflect"
	"testing"

	"github.com/witchcraze/party2re/internal/core/random"
)

// The registrations bind whole job tables, so a table entry without a body must fail.
func TestJobSkillsRefuseAnEntryWithoutABody(t *testing.T) {
	for name, apply := range map[string]func(*LifetimeState, DamageContext, random.Generator) error{
		"AdvancedMagic": func(s *LifetimeState, d DamageContext, rng random.Generator) error {
			return s.ApplyAdvancedMagic(&AdvancedMagicContext{DamageContext: d}, "job-0-entry-99", rng)
		},
		"BaseGuard": func(s *LifetimeState, d DamageContext, rng random.Generator) error {
			return s.ApplyBaseGuard(&BaseGuardContext{DamageContext: d}, "job-0-entry-99", rng)
		},
		"BasicMagic": func(s *LifetimeState, d DamageContext, rng random.Generator) error {
			return s.ApplyBasicMagic(&BasicMagicContext{DamageContext: d}, "job-0-entry-99", rng)
		},
		"BeastClone": func(s *LifetimeState, d DamageContext, rng random.Generator) error {
			return s.ApplyBeastClone(&BeastCloneContext{DamageContext: d}, "job-0-entry-99", rng)
		},
		"ControlClimax": func(s *LifetimeState, d DamageContext, rng random.Generator) error {
			return s.ApplyControlClimax(&ControlClimaxContext{DamageContext: d}, "job-0-entry-99", rng)
		},
		"CounterReset": func(s *LifetimeState, d DamageContext, rng random.Generator) error {
			return s.ApplyCounterReset(&CounterResetContext{DamageContext: d}, "job-0-entry-99", rng)
		},
		"DualAgility": func(s *LifetimeState, d DamageContext, rng random.Generator) error {
			return s.ApplyDualAgility(&DualAgilityContext{DamageContext: d}, "job-0-entry-99", rng)
		},
		"DuelCrown": func(s *LifetimeState, d DamageContext, rng random.Generator) error {
			return s.ApplyDuelCrown(&DuelCrownContext{DamageContext: d}, "job-0-entry-99", rng)
		},
		"GuardianHealing": func(s *LifetimeState, d DamageContext, rng random.Generator) error {
			return s.ApplyGuardianHealing(&GuardianHealingContext{DamageContext: d}, "job-0-entry-99", rng)
		},
		"HighPower": func(s *LifetimeState, d DamageContext, rng random.Generator) error {
			return s.ApplyHighPower(&HighPowerContext{DamageContext: d}, "job-0-entry-99", rng)
		},
		"HybridBreath": func(s *LifetimeState, d DamageContext, rng random.Generator) error {
			return s.ApplyHybridBreath(&HybridBreathContext{DamageContext: d}, "job-0-entry-99", rng)
		},
		"IncidentalJob": func(s *LifetimeState, d DamageContext, rng random.Generator) error {
			return s.ApplyIncidentalJob(&IncidentalJobContext{DamageContext: d}, "job-0-entry-99", rng)
		},
		"LateBreathSong": func(s *LifetimeState, d DamageContext, rng random.Generator) error {
			return s.ApplyLateBreathSong(&LateBreathSongContext{DamageContext: d}, "job-0-entry-99", rng)
		},
		"MachineFamiliar": func(s *LifetimeState, d DamageContext, rng random.Generator) error {
			return s.ApplyMachineFamiliar(&MachineFamiliarContext{DamageContext: d}, "job-0-entry-99", rng)
		},
		"Martial": func(s *LifetimeState, d DamageContext, rng random.Generator) error {
			return s.ApplyMartial(&MartialContext{DamageContext: d}, "job-0-entry-99", rng)
		},
		"ProtectiveMagic": func(s *LifetimeState, d DamageContext, rng random.Generator) error {
			return s.ApplyProtectiveMagic(&ProtectiveMagicContext{DamageContext: d}, "job-0-entry-99", rng)
		},
		"Ranged": func(s *LifetimeState, d DamageContext, rng random.Generator) error {
			return s.ApplyRanged(&RangedContext{DamageContext: d}, "job-0-entry-99", rng)
		},
		"RecoilDarkState": func(s *LifetimeState, d DamageContext, rng random.Generator) error {
			return s.ApplyRecoilDarkState(&RecoilDarkStateContext{DamageContext: d}, "job-0-entry-99", rng)
		},
		"RitualDance": func(s *LifetimeState, d DamageContext, rng random.Generator) error {
			return s.ApplyRitualDance(&RitualDanceContext{DamageContext: d}, "job-0-entry-99", rng)
		},
		"SongDanceDrain": func(s *LifetimeState, d DamageContext, rng random.Generator) error {
			return s.ApplySongDanceDrain(&SongDanceDrainContext{DamageContext: d}, "job-0-entry-99", rng)
		},
		"TimeMixedMagic": func(s *LifetimeState, d DamageContext, rng random.Generator) error {
			return s.ApplyTimeMixedMagic(&TimeMixedMagicContext{DamageContext: d}, "job-0-entry-99", rng)
		},
		"TreatmentChance": func(s *LifetimeState, d DamageContext, rng random.Generator) error {
			return s.ApplyTreatmentChance(&TreatmentChanceContext{DamageContext: d}, "job-0-entry-99", rng)
		},
		"TreatmentMischief": func(s *LifetimeState, d DamageContext, rng random.Generator) error {
			return s.ApplyTreatmentMischief(&TreatmentMischiefContext{DamageContext: d}, "job-0-entry-99", rng)
		},
		"WeaponWeatherStance": func(s *LifetimeState, d DamageContext, rng random.Generator) error {
			return s.ApplyWeaponWeatherStance(&WeaponWeatherStanceContext{DamageContext: d}, "job-0-entry-99", rng)
		},
	} {
		t.Run(name, func(t *testing.T) {
			s, c := damageFixture()
			before, _ := damageFixture()
			if err := apply(&s, c, &targetRNG{t: t}); !errors.Is(err, ErrUnsupportedEffect) || !reflect.DeepEqual(s, before) {
				t.Fatal(err)
			}
		})
	}
}
