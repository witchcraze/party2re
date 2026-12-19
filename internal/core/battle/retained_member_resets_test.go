package battle

import (
	"errors"
	"reflect"
	"testing"

	"github.com/witchcraze/party2re/internal/core/random"
	"github.com/witchcraze/party2re/internal/testutil/randomtest"
)

// addRetainedEnemy appends a fallen old enemy kept only for enemy targeting.
// Its out-of-range weapon seal makes only an equipment reset reject, so a
// member loop that still visits it fails admission.
func addRetainedEnemy(s *LifetimeState, contexts ...*TargetContext) {
	old := s.actor("enemy").Clone()
	old.ID, old.HP, old.MP, old.WeaponSeal, old.Status = "old", 0, 0, 13, StatusSleep
	s.Actors = append(s.Actors, old)
	for _, c := range contexts {
		c.EnemyIDs = append(c.EnemyIDs, old.ID)
	}
}

// Replaced enemies leave @members (party2/lib/_skill.cgi いてつくはどう,
// オーロラフェンス, ラストバーン; party2/lib/_data.cgi 時の砂 via
// reset_status_all), so every all-member reset skips RetainedEnemyIDs in both
// admission and execution.
func TestAllMemberResetsSkipRetainedEnemies(t *testing.T) {
	type step func(*LifetimeState, random.Generator) error
	for _, tc := range []struct {
		name  string
		build func() (LifetimeState, step, step)
	}{
		{"job48 high-power reset", func() (LifetimeState, step, step) {
			s, reset := resetFixture()
			c := HighPowerContext{DamageContext: DamageContext{EffectContext: EffectContext{TargetContext: reset.TargetContext}}, EquipmentReset: &reset}
			addRetainedEnemy(&s, &c.TargetContext, &reset.TargetContext)
			validate := func(s *LifetimeState, rng random.Generator) error {
				return s.ValidateHighPower(&c, "job-48-entry-5", rng)
			}
			apply := func(s *LifetimeState, rng random.Generator) error { return s.ApplyHighPower(&c, "job-48-entry-5", rng) }
			return s, validate, apply
		}},
		{"tool87 member reset", func() (LifetimeState, step, step) {
			s, reset := resetFixture()
			c := OrdinaryToolContext{DamageContext: DamageContext{EffectContext: EffectContext{TargetContext: reset.TargetContext}}, EquipmentReset: &reset}
			addRetainedEnemy(&s, &c.TargetContext, &reset.TargetContext)
			validate := func(s *LifetimeState, rng random.Generator) error { return s.ValidateOrdinaryTool(&c, "tool-87", rng) }
			apply := func(s *LifetimeState, rng random.Generator) error { return s.ApplyOrdinaryTool(&c, "tool-87", rng) }
			return s, validate, apply
		}},
		{"job84 burn field", func() (LifetimeState, step, step) {
			s, c := namedFieldFixture()
			addRetainedEnemy(&s, &c.TargetContext, &c.Death.TargetContext)
			validate := func(s *LifetimeState, rng random.Generator) error {
				return s.ValidateNamedField(&c, "job-84-entry-4", rng)
			}
			apply := func(s *LifetimeState, rng random.Generator) error {
				return s.ApplyNamedField(&c, "job-84-entry-4", rng)
			}
			return s, validate, apply
		}},
		{"job35 effect dispel", func() (LifetimeState, step, step) {
			s, reset := resetFixture()
			c := StatusContext{EffectContext: EffectContext{TargetContext: reset.TargetContext}}
			addRetainedEnemy(&s, &c.TargetContext, &reset.TargetContext)
			validate := func(s *LifetimeState, rng random.Generator) error {
				return s.ValidateStatusEntry(&c, &reset, "job-35-entry-1", "", rng)
			}
			apply := func(s *LifetimeState, rng random.Generator) error {
				_, err := s.ApplyStatusEntry(&c, &reset, "job-35-entry-1", "", rng)
				return err
			}
			return s, validate, apply
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, validate, apply := tc.build()
			for _, id := range []string{"ally", "enemy"} {
				s.actor(id).Temporary = TemporaryDefense
			}
			s.actor("ally").HP = 50
			// Control: while "old" is still a member, its reset rejects admission.
			if err := validate(&s, randomtest.NewDeterministic(1)); !errors.Is(err, ErrUnsupportedEffect) {
				t.Fatalf("member with invalid seal: got %v, want ErrUnsupportedEffect", err)
			}
			s.RetainedEnemyIDs = []string{"old"}
			before := s.callbackCopy()
			if err := validate(&s, randomtest.NewDeterministic(1)); err != nil || !reflect.DeepEqual(before, s) {
				t.Fatalf("retained enemy must be skipped by admission without mutation: err=%v", err)
			}
			if err := apply(&s, randomtest.NewDeterministic(1)); err != nil {
				t.Fatalf("apply: %v", err)
			}
			if got, want := *s.actor("old"), *before.actor("old"); !reflect.DeepEqual(got, want) {
				t.Fatalf("retained enemy changed:\n got %+v\nwant %+v", got, want)
			}
			for _, id := range []string{"ally", "enemy"} {
				if a := s.actor(id); a.Temporary != "" {
					t.Fatalf("active member %s was not reset: temporary=%q", id, a.Temporary)
				}
			}
		})
	}
}
