package battle

import (
	"errors"
	"reflect"
	"slices"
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

type fixedDrawRNG struct {
	val   float64
	calls int
}

func (r *fixedDrawRNG) Float64() float64 { r.calls++; return r.val }
func (r *fixedDrawRNG) Intn(int) int     { r.calls++; return 0 }
func (r *fixedDrawRNG) IntN(n int) int   { return r.Intn(n) }

// insertRetainedBeforeEnemy places "old" before "enemy" in Actors so any
// member loop that still visits it also perturbs RNG draw order for "enemy".
func insertRetainedBeforeEnemy(s *LifetimeState, old LifetimeActor, contexts ...*TargetContext) {
	idx := len(s.Actors) - 1
	s.Actors = append(s.Actors[:idx], append([]LifetimeActor{old}, s.Actors[idx:]...)...)
	for _, c := range contexts {
		c.EnemyIDs = append(c.EnemyIDs, old.ID)
	}
}

func TestProvokeEffectsSkipRetainedEnemies(t *testing.T) {
	type step func(*LifetimeState, random.Generator) error
	for _, tc := range []struct {
		name  string
		build func() (LifetimeState, step, step)
	}{
		{"job74 provoke", func() (LifetimeState, step, step) {
			s, base := statusFixture()
			c := DuelCrownContext{DamageContext: DamageContext{EffectContext: base.EffectContext}}
			old := s.actor("enemy").Clone()
			old.ID, old.HP, old.Tension = "old", 50, 5
			insertRetainedBeforeEnemy(&s, old, &c.TargetContext)
			return s,
				func(s *LifetimeState, rng random.Generator) error {
					return s.ValidateDuelCrown(&c, "job-74-entry-0", rng)
				},
				func(s *LifetimeState, rng random.Generator) error { return s.ApplyDuelCrown(&c, "job-74-entry-0", rng) }
		}},
		{"job55 provoke", func() (LifetimeState, step, step) {
			s, base := statusFixture()
			c := TreatmentMischiefContext{DamageContext: DamageContext{EffectContext: base.EffectContext}}
			old := s.actor("enemy").Clone()
			old.ID, old.HP, old.Tension = "old", 50, 5
			insertRetainedBeforeEnemy(&s, old, &c.TargetContext)
			return s,
				func(s *LifetimeState, rng random.Generator) error {
					return s.ValidateTreatmentMischief(&c, "job-55-entry-3", rng)
				},
				func(s *LifetimeState, rng random.Generator) error {
					return s.ApplyTreatmentMischief(&c, "job-55-entry-3", rng)
				}
		}},
		{"job8 delegated provoke", func() (LifetimeState, step, step) {
			s, base := statusFixture()
			c := IncidentalJobContext{DamageContext: DamageContext{EffectContext: base.EffectContext}}
			old := s.actor("enemy").Clone()
			old.ID, old.HP, old.Tension = "old", 50, 5
			insertRetainedBeforeEnemy(&s, old, &c.TargetContext)
			return s,
				func(s *LifetimeState, rng random.Generator) error {
					return s.ValidateIncidentalJob(&c, "job-8-entry-5", rng)
				},
				func(s *LifetimeState, rng random.Generator) error {
					return s.ApplyIncidentalJob(&c, "job-8-entry-5", rng)
				}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, validate, apply := tc.build()
			for _, id := range []string{"ally", "enemy"} {
				s.actor(id).HP = 50
				s.actor(id).Tension = 1
			}
			// Control: while "old" is a member, Tension 5 without RequesterLevel rejects admission.
			if err := validate(&s, randomtest.NewDeterministic(1)); !errors.Is(err, ErrUnsupportedEffect) {
				t.Fatalf("member with tension 5 and nil RequesterLevel: got %v, want ErrUnsupportedEffect", err)
			}
			s.RetainedEnemyIDs = []string{"old"}
			before := s.callbackCopy()
			if err := validate(&s, randomtest.NewDeterministic(1)); err != nil || !reflect.DeepEqual(before, s) {
				t.Fatalf("retained enemy must be skipped by admission without mutation: err=%v", err)
			}
			rng := &fixedDrawRNG{val: 0.6}
			if err := apply(&s, rng); err != nil {
				t.Fatalf("apply: %v", err)
			}
			if got, want := *s.actor("old"), *before.actor("old"); !reflect.DeepEqual(got, want) {
				t.Fatalf("retained enemy changed:\n got %+v\nwant %+v", got, want)
			}
			if rng.calls != 2 {
				t.Fatalf("rng draws = %d, want 2 (active non-actor members only)", rng.calls)
			}
			for _, id := range []string{"ally", "enemy"} {
				if got := s.actor(id).Tension; got != 1.7 {
					t.Fatalf("active member %s tension = %v, want 1.7", id, got)
				}
			}
		})
	}
}

func TestIncidentalGagSkipsRetainedEnemies(t *testing.T) {
	s, base := statusFixture()
	c := IncidentalJobContext{DamageContext: DamageContext{EffectContext: base.EffectContext}}
	old := s.actor("enemy").Clone()
	old.ID, old.HP, old.Status, old.Tension = "old", 50, "", 3
	insertRetainedBeforeEnemy(&s, old, &c.TargetContext)
	for _, id := range []string{"ally", "enemy"} {
		s.actor(id).Status, s.actor(id).Tension = "", 2
	}

	// Control: while "old" is a member, gag afflicts it and consumes an extra draw.
	control := s.callbackCopy()
	controlRNG := &fixedDrawRNG{val: 0.5}
	if err := control.ApplyIncidentalJob(&c, "job-8-entry-7", controlRNG); err != nil {
		t.Fatalf("control apply: %v", err)
	}
	if control.actor("old").Status != StatusDofuu || control.actor("old").Tension != 1 {
		t.Fatalf("control expected old to be afflicted: %+v", *control.actor("old"))
	}

	s.RetainedEnemyIDs = []string{"old"}
	before := s.callbackCopy()
	if err := s.ValidateIncidentalJob(&c, "job-8-entry-7", randomtest.NewDeterministic(1)); err != nil || !reflect.DeepEqual(before, s) {
		t.Fatalf("admission mutated or failed: err=%v", err)
	}
	rng := &fixedDrawRNG{val: 0.5}
	if err := s.ApplyIncidentalJob(&c, "job-8-entry-7", rng); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if got, want := *s.actor("old"), *before.actor("old"); !reflect.DeepEqual(got, want) {
		t.Fatalf("retained enemy changed:\n got %+v\nwant %+v", got, want)
	}
	wantDraws := 1 + len(s.Actors) - 2 // 1 joke + active non-actor members (excluding actor and "old")
	if rng.calls != wantDraws || controlRNG.calls != wantDraws+1 {
		t.Fatalf("rng draws = %d (control %d), want %d (control %d)", rng.calls, controlRNG.calls, wantDraws, wantDraws+1)
	}
	for _, id := range []string{"ally", "enemy"} {
		if a := s.actor(id); a.Status != StatusDofuu || a.Tension != 1 {
			t.Fatalf("active member %s not afflicted: status=%q tension=%v", id, a.Status, a.Tension)
		}
	}
}

func TestTool214CopySkipsRetainedEnemies(t *testing.T) {
	t.Run("excludes retained enemy from candidate pool", func(t *testing.T) {
		s, base := statusFixture()
		actor := s.actor(base.ActorID).Clone()
		ally := s.actor("ally").Clone()
		ally.HP, ally.MaxHP, ally.Attack = 77, 120, 88
		enemy := s.actor("enemy").Clone()
		old := enemy.Clone()
		old.ID, old.HP, old.MaxHP, old.Attack = "old", 200, 200, 222
		// Place "old" right after actor so draw 0 picks it in control, and "ally" when retained.
		s.Actors = []LifetimeActor{actor, old, ally, enemy}
		c := TransformationContext{EffectContext: EffectContext{TargetContext: TargetContext{
			ActorID:  actor.ID,
			PartyIDs: []string{actor.ID, ally.ID},
			EnemyIDs: []string{enemy.ID, old.ID},
		}}}

		control := s.callbackCopy()
		res, err := control.ApplyTransformation(&c, "tool-214-copy", "", &fixedDrawRNG{val: 0})
		if err != nil || res.TargetID != "old" || !res.Applied {
			t.Fatalf("control copy: res=%+v err=%v", res, err)
		}

		s.RetainedEnemyIDs = []string{"old"}
		before := s.callbackCopy()
		if err := s.ValidateTransformation(&c, "tool-214-copy", "", randomtest.NewDeterministic(1)); err != nil || !reflect.DeepEqual(before, s) {
			t.Fatalf("admission mutated or failed: err=%v", err)
		}
		rng := &fixedDrawRNG{val: 0}
		res, err = s.ApplyTransformation(&c, "tool-214-copy", "", rng)
		if err != nil || !res.Applied || res.TargetID != "ally" {
			t.Fatalf("retained copy: res=%+v err=%v, want TargetID=ally Applied=true", res, err)
		}
		if rng.calls != 1 {
			t.Fatalf("rng draws = %d, want 1", rng.calls)
		}
		if got := s.actor(c.ActorID).Attack; got != 88 {
			t.Fatalf("copied Attack = %d, want 88 (ally)", got)
		}
	})

	t.Run("solo active member with retained enemy is no-op without RNG draw", func(t *testing.T) {
		s, base := statusFixture()
		actor := s.actor(base.ActorID).Clone()
		old := s.actor("enemy").Clone()
		old.ID, old.HP, old.MaxHP, old.Attack = "old", 200, 200, 222
		s.Actors = []LifetimeActor{actor, old}
		c := TransformationContext{EffectContext: EffectContext{TargetContext: TargetContext{
			ActorID:  actor.ID,
			PartyIDs: []string{actor.ID},
			EnemyIDs: []string{old.ID},
		}}}

		control := s.callbackCopy()
		res, err := control.ApplyTransformation(&c, "tool-214-copy", "", &fixedDrawRNG{val: 0})
		if err != nil || res.TargetID != "old" || !res.Applied {
			t.Fatalf("control solo copy: res=%+v err=%v", res, err)
		}

		s.RetainedEnemyIDs = []string{"old"}
		before := s.callbackCopy()
		rng := &fixedDrawRNG{val: 0}
		res, err = s.ApplyTransformation(&c, "tool-214-copy", "", rng)
		if err != nil || res.Applied || res.TargetID != "" || rng.calls != 0 {
			t.Fatalf("solo copy with retained enemy: res=%+v err=%v calls=%d", res, err, rng.calls)
		}
		if !reflect.DeepEqual(before, s) {
			t.Fatalf("state mutated on solo no-op")
		}
	})
}

func TestAutomaticRevivalSkipsRetainedEnemies(t *testing.T) {
	t.Run("admission ignores nil Gear on retained enemy", func(t *testing.T) {
		s, base := statusFixture()
		c := AutomaticRevivalContext{TargetContext: base.TargetContext}
		old := s.actor("enemy").Clone()
		old.ID, old.HP, old.Gear = "old", 0, nil
		s.Actors = append(s.Actors, old)
		c.EnemyIDs = append(c.EnemyIDs, old.ID)

		if err := s.ValidateAutomaticRevival(&c, "enemy", randomtest.NewDeterministic(1)); !errors.Is(err, ErrUnsupportedEffect) {
			t.Fatalf("member with nil Gear: got %v, want ErrUnsupportedEffect", err)
		}
		s.RetainedEnemyIDs = []string{"old"}
		before := s.callbackCopy()
		if err := s.ValidateAutomaticRevival(&c, "enemy", randomtest.NewDeterministic(1)); err != nil || !reflect.DeepEqual(before, s) {
			t.Fatalf("retained enemy must be skipped without mutation: err=%v", err)
		}
	})

	t.Run("execution skips weapon-37 armor-38 boost on retained enemy", func(t *testing.T) {
		s, base := statusFixture()
		c := AutomaticRevivalContext{TargetContext: base.TargetContext}
		s.actor("enemy").Attack = 100
		s.actor("ally").Attack = 100
		s.actor("ally").Gear = &BattleGearStats{WeaponID: "weapon-37", ArmorID: "armor-38"}
		old := s.actor("enemy").Clone()
		old.ID, old.HP, old.Attack = "old", 0, 100
		old.Gear = &BattleGearStats{WeaponID: "weapon-37", ArmorID: "armor-38"}
		s.Actors = append(s.Actors, old)
		c.EnemyIDs = append(c.EnemyIDs, old.ID)

		control := s.callbackCopy()
		if _, err := control.ApplyAutomaticRevival(&c, "enemy", randomtest.NewDeterministic(1)); err != nil {
			t.Fatalf("control apply: %v", err)
		}
		if control.actor("old").Attack != 150 {
			t.Fatalf("control expected old attack boost to 150, got %d", control.actor("old").Attack)
		}

		s.RetainedEnemyIDs = []string{"old"}
		before := s.callbackCopy()
		if _, err := s.ApplyAutomaticRevival(&c, "enemy", randomtest.NewDeterministic(1)); err != nil {
			t.Fatalf("apply: %v", err)
		}
		if got, want := *s.actor("old"), *before.actor("old"); !reflect.DeepEqual(got, want) {
			t.Fatalf("retained enemy changed:\n got %+v\nwant %+v", got, want)
		}
		if got := s.actor("ally").Attack; got != 150 {
			t.Fatalf("active ally attack = %d, want 150", got)
		}
	})
}

func TestMischiefDrawsSkipRetainedEnemies(t *testing.T) {
	for _, tc := range []struct {
		name  string
		id    string
		check func(a *LifetimeActor) bool
	}{
		{"job55 blindfold", "job-55-entry-0", func(a *LifetimeActor) bool { return a.Hit == 50 }},
		{"job55 gag", "job-55-entry-2", func(a *LifetimeActor) bool { return a.Status == StatusMagicSeal && a.Tension == 1 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, base := statusFixture()
			actor := s.actor(base.ActorID).Clone()
			actor.Hit, actor.Status, actor.Tension = 100, "", 2
			ally := s.actor("ally").Clone()
			ally.Hit, ally.Status, ally.Tension = 100, "", 2
			old := s.actor("enemy").Clone()
			old.ID, old.HP, old.Hit, old.Status, old.Tension = "old", 0, 100, "", 2
			// Place "old" at index 0 so draw 0 picks it in control, and actor when retained.
			s.Actors = []LifetimeActor{old, actor, ally}
			c := TreatmentMischiefContext{DamageContext: DamageContext{EffectContext: EffectContext{TargetContext: TargetContext{
				ActorID:  actor.ID,
				PartyIDs: []string{actor.ID, ally.ID},
				EnemyIDs: []string{old.ID},
			}}}}

			control := s.callbackCopy()
			if err := control.ApplyTreatmentMischief(&c, tc.id, &fixedDrawRNG{val: 0}); err != nil {
				t.Fatalf("control apply: %v", err)
			}
			if !tc.check(control.actor("old")) {
				t.Fatalf("control expected old to be selected: %+v", *control.actor("old"))
			}

			s.RetainedEnemyIDs = []string{"old"}
			before := s.callbackCopy()
			if err := s.ValidateTreatmentMischief(&c, tc.id, randomtest.NewDeterministic(1)); err != nil || !reflect.DeepEqual(before, s) {
				t.Fatalf("admission mutated or failed: err=%v", err)
			}
			rng := &fixedDrawRNG{val: 0}
			if err := s.ApplyTreatmentMischief(&c, tc.id, rng); err != nil {
				t.Fatalf("apply: %v", err)
			}
			if got, want := *s.actor("old"), *before.actor("old"); !reflect.DeepEqual(got, want) {
				t.Fatalf("retained enemy changed:\n got %+v\nwant %+v", got, want)
			}
			if rng.calls != 1 || !tc.check(s.actor(actor.ID)) {
				t.Fatalf("expected active member %s to be selected in 1 draw: calls=%d actor=%+v", actor.ID, rng.calls, *s.actor(actor.ID))
			}
		})
	}
}

func TestDuelFallbackSkipsRetainedEnemies(t *testing.T) {
	t.Run("fallback excludes retained enemy from candidates and execution", func(t *testing.T) {
		s, base := statusFixture()
		actor := s.actor(base.ActorID).Clone()
		actor.HP, actor.MaxHP, actor.Attack, actor.Hit = 100, 100, 50, 100
		ally := s.actor("ally").Clone()
		ally.HP, ally.MaxHP, ally.Attack, ally.Hit = 100, 100, 50, 100
		enemy := s.actor("enemy").Clone()
		enemy.HP = 0
		old := enemy.Clone()
		old.ID = "old"
		// Place "old" at index 0 so fallback draw 0 hits "old" in control, and "ally" when retained.
		s.Actors = []LifetimeActor{old, ally, actor, enemy}
		c := DuelCrownContext{
			DamageContext: DamageContext{EffectContext: EffectContext{TargetContext: TargetContext{
				ActorID:  actor.ID,
				PartyIDs: []string{ally.ID, actor.ID},
				EnemyIDs: []string{enemy.ID, old.ID},
			}}},
			Arguments: Arguments{enemy.ID},
		}

		controlIDs, err := s.duelCandidates(&c, enemy.ID)
		if err != nil {
			t.Fatalf("control duelCandidates: %v", err)
		}
		if !slices.Contains(controlIDs, "old") {
			t.Fatalf("control expected old in duelCandidates: %v", controlIDs)
		}

		s.RetainedEnemyIDs = []string{"old"}
		ids, err := s.duelCandidates(&c, enemy.ID)
		if err != nil {
			t.Fatalf("retained duelCandidates: %v", err)
		}
		if slices.Contains(ids, "old") || !slices.Contains(ids, ally.ID) {
			t.Fatalf("duelCandidates with retained enemy = %v, want ally without old", ids)
		}
		before := s.callbackCopy()
		if err := s.ValidateDuelCrown(&c, "job-74-entry-2", randomtest.NewDeterministic(1)); err != nil || !reflect.DeepEqual(before, s) {
			t.Fatalf("admission mutated or failed: err=%v", err)
		}
		// Execution draw 0 selects members[0] ("ally"), never "old".
		if err := s.ApplyDuelCrown(&c, "job-74-entry-2", &fixedDrawRNG{val: 0}); err != nil {
			t.Fatalf("apply: %v", err)
		}
		if got, want := *s.actor("old"), *before.actor("old"); !reflect.DeepEqual(got, want) {
			t.Fatalf("retained enemy changed:\n got %+v\nwant %+v", got, want)
		}
	})

	t.Run("fallback index beyond active members returns nil without panic", func(t *testing.T) {
		s, base := statusFixture()
		actor := s.actor(base.ActorID).Clone()
		actor.HP, actor.MaxHP, actor.Attack, actor.Hit = 100, 100, 50, 100
		old1 := s.actor("enemy").Clone()
		old1.ID, old1.HP = "old1", 0
		old2 := old1.Clone()
		old2.ID = "old2"
		s.Actors = []LifetimeActor{actor, old1, old2}
		s.RetainedEnemyIDs = []string{"old1", "old2"}
		c := DuelCrownContext{
			DamageContext: DamageContext{EffectContext: EffectContext{TargetContext: TargetContext{
				ActorID:  actor.ID,
				PartyIDs: []string{actor.ID},
				EnemyIDs: []string{"old1", "old2"},
			}}},
			Arguments: Arguments{"old1"},
		}

		before := s.callbackCopy()
		if err := s.ValidateDuelCrown(&c, "job-74-entry-2", randomtest.NewDeterministic(1)); err != nil || !reflect.DeepEqual(before, s) {
			t.Fatalf("admission with out-of-range fallback: err=%v", err)
		}
		// int(0.9 * 2) == 1 >= len(members) (1) -> no-op return nil.
		if err := s.ApplyDuelCrown(&c, "job-74-entry-2", &fixedDrawRNG{val: 0.9}); err != nil {
			t.Fatalf("apply with out-of-range fallback: %v", err)
		}
		if !reflect.DeepEqual(before, s) {
			t.Fatalf("state mutated on out-of-range duel fallback")
		}
	})
}
