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

type seqDrawRNG struct {
	vals []float64
	idx  int
}

func (r *seqDrawRNG) Float64() float64 {
	if r.idx >= len(r.vals) {
		return 0
	}
	v := r.vals[r.idx]
	r.idx++
	return v
}
func (r *seqDrawRNG) Intn(int) int   { return 0 }
func (r *seqDrawRNG) IntN(n int) int { return r.Intn(n) }

func TestFiniteChaosSkipsRetainedEnemies(t *testing.T) {
	for _, tc := range []struct {
		name  string
		draws []float64
		setup func(*LifetimeState)
		check func(t *testing.T, a *LifetimeActor)
	}{
		{
			name:  "branch 0 temporary",
			draws: []float64{0.1, 0.0},
			setup: func(s *LifetimeState) {
				for i := range s.Actors {
					s.Actors[i].HP, s.Actors[i].Temporary = 50, ""
				}
			},
			check: func(t *testing.T, a *LifetimeActor) {
				if a.Temporary != TemporaryDouble {
					t.Fatalf("actor %s Temporary = %q, want %q", a.ID, a.Temporary, TemporaryDouble)
				}
			},
		},
		{
			name:  "branch 1 status and tension",
			draws: []float64{0.9, 0.1, 0.0},
			setup: func(s *LifetimeState) {
				for i := range s.Actors {
					s.Actors[i].HP, s.Actors[i].Status, s.Actors[i].Tension = 50, "", 3
				}
			},
			check: func(t *testing.T, a *LifetimeActor) {
				if a.Status != StatusConfusion || a.Tension != 1 {
					t.Fatalf("actor %s Status=%q Tension=%v, want confusion/1", a.ID, a.Status, a.Tension)
				}
			},
		},
		{
			name:  "branch 2 full heal and revival",
			draws: []float64{0.9, 0.9, 0.1},
			setup: func(s *LifetimeState) {
				for i := range s.Actors {
					s.Actors[i].HP, s.Actors[i].MaxHP = 0, 100
				}
			},
			check: func(t *testing.T, a *LifetimeActor) {
				if a.HP != a.MaxHP {
					t.Fatalf("actor %s HP = %d, want %d", a.ID, a.HP, a.MaxHP)
				}
			},
		},
		{
			name:  "branch 3 agility zero",
			draws: []float64{0.9, 0.9, 0.9, 0.1},
			setup: func(s *LifetimeState) {
				for i := range s.Actors {
					s.Actors[i].Agility = 40
				}
			},
			check: func(t *testing.T, a *LifetimeActor) {
				if a.Agility != 0 {
					t.Fatalf("actor %s Agility = %d, want 0", a.ID, a.Agility)
				}
			},
		},
		{
			name:  "branch 4 hp to 1",
			draws: []float64{0.9, 0.9, 0.9, 0.9, 0.1},
			setup: func(s *LifetimeState) {
				for i := range s.Actors {
					s.Actors[i].HP, s.Actors[i].MaxHP = 50, 100
				}
			},
			check: func(t *testing.T, a *LifetimeActor) {
				if a.HP != 1 {
					t.Fatalf("actor %s HP = %d, want 1", a.ID, a.HP)
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, base := statusFixture()
			addRetainedEnemy(&s, &base.TargetContext)
			tc.setup(&s)

			control := s.callbackCopy()
			control.applyFiniteChaos(&seqDrawRNG{vals: tc.draws})
			tc.check(t, control.actor("old"))

			s.RetainedEnemyIDs = []string{"old"}
			before := s.callbackCopy()
			s.applyFiniteChaos(&seqDrawRNG{vals: tc.draws})
			if got, want := *s.actor("old"), *before.actor("old"); !reflect.DeepEqual(got, want) {
				t.Fatalf("retained enemy changed:\n got %+v\nwant %+v", got, want)
			}
			for _, id := range []string{"ally", "enemy"} {
				tc.check(t, s.actor(id))
			}
		})
	}
}

func TestArithmeticSkipsRetainedEnemies(t *testing.T) {
	t.Run("ValidateArithmetic skips retained enemy when Defeat is nil", func(t *testing.T) {
		s, base := statusFixture()
		for i := range s.Actors {
			s.Actors[i].MP = 7 // not divisible by 5
		}
		old := s.actor("enemy").Clone()
		old.ID, old.HP, old.MP = "old", 50, 10
		s.Actors = append(s.Actors, old)
		base.EnemyIDs = append(base.EnemyIDs, old.ID)
		c := ArithmeticContext{TargetContext: base.TargetContext}

		if err := s.ValidateArithmetic(&c, "job-31-death", "", randomtest.NewDeterministic(1)); !errors.Is(err, ErrUnsupportedEffect) {
			t.Fatalf("member eligible without Defeat: got %v, want ErrUnsupportedEffect", err)
		}
		s.RetainedEnemyIDs = []string{"old"}
		before := s.callbackCopy()
		if err := s.ValidateArithmetic(&c, "job-31-death", "", randomtest.NewDeterministic(1)); err != nil || !reflect.DeepEqual(before, s) {
			t.Fatalf("retained enemy must be skipped by ValidateArithmetic without mutation: err=%v", err)
		}
	})

	t.Run("ApplyArithmetic skips retained enemy on revive", func(t *testing.T) {
		s, base := statusFixture()
		s.actor("ally").HP, s.actor("ally").MaxHP, s.actor("ally").MP = 0, 100, 9
		old := s.actor("enemy").Clone()
		old.ID, old.HP, old.MaxHP, old.MP = "old", 0, 100, 9
		s.Actors = append(s.Actors, old)
		base.EnemyIDs = append(base.EnemyIDs, old.ID)
		c := ArithmeticContext{TargetContext: base.TargetContext, Divisor: 3}

		control := s.callbackCopy()
		res, err := control.ApplyArithmetic(&c, "job-72-revive", "", randomtest.NewDeterministic(1))
		if err != nil || control.actor("old").HP != 100 {
			t.Fatalf("control expected old revived: err=%v hp=%d res=%+v", err, control.actor("old").HP, res)
		}

		s.RetainedEnemyIDs = []string{"old"}
		before := s.callbackCopy()
		res, err = s.ApplyArithmetic(&c, "job-72-revive", "", randomtest.NewDeterministic(1))
		if err != nil {
			t.Fatalf("ApplyArithmetic: %v", err)
		}
		if got, want := *s.actor("old"), *before.actor("old"); !reflect.DeepEqual(got, want) {
			t.Fatalf("retained enemy changed:\n got %+v\nwant %+v", got, want)
		}
		if s.actor("ally").HP != 100 {
			t.Fatalf("active ally HP = %d, want 100", s.actor("ally").HP)
		}
		for _, app := range res.Applications {
			if app.TargetID == "old" {
				t.Fatalf("retained enemy appeared in Applications: %+v", res.Applications)
			}
		}
	})
}

func TestDeathRouletteSkipsRetainedEnemies(t *testing.T) {
	setup := func() (LifetimeState, TargetContext) {
		s, base := statusFixture()
		actor := s.actor(base.ActorID).Clone()
		actor.HP, actor.MaxHP, actor.Defense = 1000, 1000, 1000
		ally := s.actor("ally").Clone()
		ally.HP, ally.MaxHP, ally.Defense = 1000, 1000, 1000
		old := s.actor("enemy").Clone()
		old.ID, old.HP, old.MaxHP, old.Defense = "old", 50, 50, 10
		// Place "old" at index 0 so draw 0 selects it in control, and actor when retained.
		s.Actors = []LifetimeActor{old, actor, ally}
		tc := TargetContext{
			ActorID:  actor.ID,
			PartyIDs: []string{actor.ID, ally.ID},
			EnemyIDs: []string{old.ID},
		}
		return s, tc
	}

	t.Run("job-31-entry-1 admission and execution", func(t *testing.T) {
		s, tc := setup()
		cNoDefeat := TimeMixedMagicContext{DamageContext: DamageContext{EffectContext: EffectContext{TargetContext: tc}}}
		if err := s.ValidateTimeMixedMagic(&cNoDefeat, "job-31-entry-1", randomtest.NewDeterministic(1)); !errors.Is(err, ErrUnsupportedEffect) {
			t.Fatalf("control admission without Defeat: got %v, want ErrUnsupportedEffect", err)
		}
		s.RetainedEnemyIDs = []string{"old"}
		before := s.callbackCopy()
		if err := s.ValidateTimeMixedMagic(&cNoDefeat, "job-31-entry-1", randomtest.NewDeterministic(1)); err != nil || !reflect.DeepEqual(before, s) {
			t.Fatalf("retained admission mutated or failed: err=%v", err)
		}

		control, _ := setup()
		defeat := DefeatContext{
			EquipmentResetContext: EquipmentResetContext{TargetContext: tc},
			Rewards: &DefeatRewards{
				Validate: func(*LifetimeState, TargetContext, string) error { return nil },
				Apply:    func(*LifetimeState, TargetContext, string) error { return nil },
			},
		}
		cControl := TimeMixedMagicContext{DamageContext: DamageContext{EffectContext: EffectContext{TargetContext: tc}, Defeat: &defeat}}
		if err := control.ApplyTimeMixedMagic(&cControl, "job-31-entry-1", &fixedDrawRNG{val: 0}); err != nil {
			t.Fatalf("control apply: %v", err)
		}
		if control.actor("old").HP != 0 {
			t.Fatalf("control expected old defeated, got HP=%d", control.actor("old").HP)
		}

		if err := s.ApplyTimeMixedMagic(&cNoDefeat, "job-31-entry-1", &fixedDrawRNG{val: 0}); err != nil {
			t.Fatalf("retained apply: %v", err)
		}
		if got, want := *s.actor("old"), *before.actor("old"); !reflect.DeepEqual(got, want) {
			t.Fatalf("retained enemy changed:\n got %+v\nwant %+v", got, want)
		}
	})

	t.Run("job-46-entry-3 admission and execution", func(t *testing.T) {
		s, tc := setup()
		cNoDefeat := TreatmentChanceContext{
			DamageContext: DamageContext{EffectContext: EffectContext{TargetContext: tc}},
			Status:        StatusContext{EffectContext: EffectContext{TargetContext: tc}},
		}
		if err := s.ValidateTreatmentChance(&cNoDefeat, "job-46-entry-3", randomtest.NewDeterministic(1)); !errors.Is(err, ErrUnsupportedEffect) {
			t.Fatalf("control admission without Defeat: got %v, want ErrUnsupportedEffect", err)
		}
		s.RetainedEnemyIDs = []string{"old"}
		before := s.callbackCopy()
		if err := s.ValidateTreatmentChance(&cNoDefeat, "job-46-entry-3", randomtest.NewDeterministic(1)); err != nil || !reflect.DeepEqual(before, s) {
			t.Fatalf("retained admission mutated or failed: err=%v", err)
		}

		if err := s.ApplyTreatmentChance(&cNoDefeat, "job-46-entry-3", &fixedDrawRNG{val: 0}); err != nil {
			t.Fatalf("retained apply: %v", err)
		}
		if got, want := *s.actor("old"), *before.actor("old"); !reflect.DeepEqual(got, want) {
			t.Fatalf("retained enemy changed:\n got %+v\nwant %+v", got, want)
		}
	})
}

func TestNPCJob506ClearAllSkipsRetainedEnemies(t *testing.T) {
	s, base := statusFixture()
	addRetainedEnemy(&s, &base.TargetContext)
	for i := range s.Actors {
		s.Actors[i].Temporary = TemporaryDefense
	}
	s.actor(base.ActorID).NPC = true
	dmg := DamageContext{EffectContext: base.EffectContext}
	dmg.ActorNPC = true
	def := NPCJob506Definition("npc-job-506-position-1")
	cc := CallbackContext{TargetContext: base.TargetContext, Damage: &dmg}

	control := s.callbackCopy()
	if err := def.Execute(&control, &cc, randomtest.NewDeterministic(1)); err != nil {
		t.Fatalf("control execute: %v", err)
	}
	if control.actor("old").Temporary != "" {
		t.Fatalf("control expected old temporary cleared, got %q", control.actor("old").Temporary)
	}

	s.RetainedEnemyIDs = []string{"old"}
	before := s.callbackCopy()
	if err := def.Validate(&s, &cc); err != nil || !reflect.DeepEqual(before, s) {
		t.Fatalf("admission mutated or failed: err=%v", err)
	}
	if err := def.Execute(&s, &cc, randomtest.NewDeterministic(1)); err != nil {
		t.Fatalf("execute: %v", err)
	}
	if got, want := s.actor("old").Temporary, TemporaryDefense; got != want {
		t.Fatalf("retained enemy Temporary = %q, want %q", got, want)
	}
	for _, id := range []string{"ally", "enemy"} {
		if got := s.actor(id).Temporary; got != "" {
			t.Fatalf("active member %s Temporary = %q, want empty", id, got)
		}
	}
}

func TestNPCJob404ShadowCallAdmissionSkipsRetainedEnemies(t *testing.T) {
	s, base := statusFixture()
	old := s.actor("enemy").Clone()
	old.ID, old.HP = "old", 0
	old.Jobs.SP = -1 // invalid helper SP rejects validateHelper
	s.Actors = append(s.Actors, old)
	base.EnemyIDs = append(base.EnemyIDs, old.ID)
	s.actor(base.ActorID).NPC = true
	reqLevel := 10
	dmg := DamageContext{EffectContext: base.EffectContext}
	dmg.ActorNPC = true
	dmg.RequesterLevel = &reqLevel
	roster := RosterContext{DamageContext: dmg}
	def := NPCJob404Definition("npc-job-404-shadow-call", &roster)
	cc := CallbackContext{TargetContext: base.TargetContext, Damage: &dmg}

	if err := def.Validate(&s, &cc); !errors.Is(err, ErrInvalidParticipant) {
		t.Fatalf("member with invalid Jobs.SP: got %v, want ErrInvalidParticipant", err)
	}
	s.RetainedEnemyIDs = []string{"old"}
	before := s.callbackCopy()
	if err := def.Validate(&s, &cc); err != nil || !reflect.DeepEqual(before, s) {
		t.Fatalf("retained enemy must be skipped on random fallback without mutation: err=%v", err)
	}
	// Explicit retained target still resolves via actor(target) in execution, so admission must reject it.
	ccExplicit := CallbackContext{TargetContext: base.TargetContext, Damage: &dmg, Arguments: []string{"old"}}
	if err := def.Validate(&s, &ccExplicit); !errors.Is(err, ErrInvalidParticipant) {
		t.Fatalf("explicit retained target with invalid Jobs.SP: got %v, want ErrInvalidParticipant", err)
	}
}

func TestNPCJob405MembersSkipsRetainedEnemies(t *testing.T) {
	s, base := statusFixture()
	addRetainedEnemy(&s, &base.TargetContext)

	controlCount := s.npc405Members(base.ActorID)
	s.RetainedEnemyIDs = []string{"old"}
	retainedCount := s.npc405Members(base.ActorID)

	if controlCount != len(s.Actors)-1 || retainedCount != controlCount-1 {
		t.Fatalf("npc405Members control=%d retained=%d, want %d and %d", controlCount, retainedCount, len(s.Actors)-1, len(s.Actors)-2)
	}
}

func TestRecoveryGem69SkipsRetainedEnemies(t *testing.T) {
	s, base := statusFixture()
	addRetainedEnemy(&s, &base.TargetContext)
	for i := range s.Actors {
		s.Actors[i].Tension = 5
	}

	control := s.callbackCopy()
	if _, err := control.ApplyRecoveryStatGem(69, &base.EffectContext, "", randomtest.NewDeterministic(1)); err != nil {
		t.Fatalf("control apply: %v", err)
	}
	if control.actor("old").Tension != 1 {
		t.Fatalf("control expected old tension reset to 1, got %v", control.actor("old").Tension)
	}

	s.RetainedEnemyIDs = []string{"old"}
	before := s.callbackCopy()
	if err := s.ValidateRecoveryStatGems([]int{69}, &base.EffectContext, "", randomtest.NewDeterministic(1)); err != nil || !reflect.DeepEqual(before, s) {
		t.Fatalf("admission mutated or failed: err=%v", err)
	}
	apps, err := s.ApplyRecoveryStatGem(69, &base.EffectContext, "", randomtest.NewDeterministic(1))
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if got, want := *s.actor("old"), *before.actor("old"); !reflect.DeepEqual(got, want) {
		t.Fatalf("retained enemy changed:\n got %+v\nwant %+v", got, want)
	}
	for _, app := range apps {
		if app.TargetID == "old" {
			t.Fatalf("retained enemy appeared in Applications: %+v", apps)
		}
	}
	for _, id := range []string{"ally", "enemy"} {
		if got := s.actor(id).Tension; got != 1 {
			t.Fatalf("active member %s Tension = %v, want 1", id, got)
		}
	}

	t.Run("ValidateRecoveryStatGems case 69 skips retained enemy projection", func(t *testing.T) {
		s2, base2 := statusFixture()
		addRetainedEnemy(&s2, &base2.TargetContext)
		s2.actor("old").HP, s2.actor("old").Tension = 50, 5
		// Act from the enemy side so case 74 can target same-team "old" directly.
		ec := EffectContext{TargetContext: TargetContext{
			ActorID:  "enemy",
			PartyIDs: base2.EnemyIDs,
			EnemyIDs: base2.PartyIDs,
		}}
		// Control: while "old" is a member, case 69 resets its projected tension to 1 so follow-up 74 succeeds without RequesterLevel.
		if err := s2.ValidateRecoveryStatGems([]int{69, 74}, &ec, "old", randomtest.NewDeterministic(1)); err != nil {
			t.Fatalf("control admission [69, 74]: got %v, want nil", err)
		}
		s2.RetainedEnemyIDs = []string{"old"}
		before2 := s2.callbackCopy()
		// With "old" retained, case 69 leaves its projected tension at 5 so follow-up 74 rejects without RequesterLevel.
		if err := s2.ValidateRecoveryStatGems([]int{69, 74}, &ec, "old", randomtest.NewDeterministic(1)); !errors.Is(err, ErrUnsupportedEffect) || !reflect.DeepEqual(before2, s2) {
			t.Fatalf("retained admission [69, 74]: got %v, want ErrUnsupportedEffect without mutation", err)
		}
	})
}

func TestValidateInspectionSkipsRetainedEnemies(t *testing.T) {
	s, base := statusFixture()
	inspection := make(map[string]InspectionContent, len(s.Actors))
	for _, a := range s.Actors {
		inspection[a.ID] = InspectionContent{Empty: true}
	}
	addRetainedEnemy(&s, &base.TargetContext)
	c := OrdinaryToolContext{
		DamageContext: DamageContext{EffectContext: base.EffectContext},
		Inspection:    inspection,
	}

	if err := s.ValidateOrdinaryTool(&c, "job-7-entry-4", randomtest.NewDeterministic(1)); !errors.Is(err, ErrUnsupportedEffect) {
		t.Fatalf("member missing Inspection metadata: got %v, want ErrUnsupportedEffect", err)
	}
	s.RetainedEnemyIDs = []string{"old"}
	before := s.callbackCopy()
	if err := s.ValidateOrdinaryTool(&c, "job-7-entry-4", randomtest.NewDeterministic(1)); err != nil || !reflect.DeepEqual(before, s) {
		t.Fatalf("retained enemy must be skipped by validateInspection without mutation: err=%v", err)
	}
	// Explicit retained target still resolves via actor(target) in inspectMember, so admission must reject it.
	cExplicit := c
	cExplicit.Arguments = []string{"old"}
	if err := s.ValidateOrdinaryTool(&cExplicit, "job-7-entry-4", randomtest.NewDeterministic(1)); !errors.Is(err, ErrUnsupportedEffect) {
		t.Fatalf("explicit retained target missing Inspection metadata: got %v, want ErrUnsupportedEffect", err)
	}
	// job-78-entry-1 fallback path (empty target) skips retained enemies, while item-name search inspects all c.EnemyIDs.
	if err := s.ValidateOrdinaryTool(&c, "job-78-entry-1", randomtest.NewDeterministic(1)); err != nil || !reflect.DeepEqual(before, s) {
		t.Fatalf("job-78-entry-1 fallback must skip retained enemy without mutation: err=%v", err)
	}
	cSearch := c
	cSearch.Arguments = []string{"item-1"}
	if err := s.ValidateOrdinaryTool(&cSearch, "job-78-entry-1", randomtest.NewDeterministic(1)); !errors.Is(err, ErrUnsupportedEffect) {
		t.Fatalf("job-78-entry-1 search with missing retained Inspection metadata: got %v, want ErrUnsupportedEffect", err)
	}
	cSearch.Inspection = map[string]InspectionContent{"old": {Empty: true}}
	for k, v := range c.Inspection {
		cSearch.Inspection[k] = v
	}
	if err := s.ValidateOrdinaryTool(&cSearch, "job-78-entry-1", randomtest.NewDeterministic(1)); err != nil || !reflect.DeepEqual(before, s) {
		t.Fatalf("job-78-entry-1 search with valid retained Inspection metadata: err=%v", err)
	}
}

func TestGeneratedCallbackSkipsRetainedEnemies(t *testing.T) {
	s, c, d := invocationFixture()
	addGeneratedCallback(&d)
	s.actor("self").Jobs.JobID = "job-82"
	s.actor("self").Attack = 5 - len(s.Actors)
	s.actor("self").Defense = 0
	s.actor("self").Agility = 0
	s.actor("self").MP = 20

	var executed []string
	for _, id := range []string{"job5-idx2", "job6-idx0"} {
		d.Entries[id] = CallbackDefinition{
			Validate: d.Entries["noop"].Validate,
			Execute: func(_ *LifetimeState, _ *CallbackContext, _ random.Generator) error {
				executed = append(executed, id)
				return nil
			},
		}
	}
	d.JobTables[5] = invocationTable(
		CallbackEntry{ID: "noop"},
		CallbackEntry{ID: "noop"},
		CallbackEntry{ID: "job5-idx2", Name: "job5", MPCost: 10},
	)
	d.JobTables[6] = invocationTable(
		CallbackEntry{ID: "job6-idx0", Name: "job6", MPCost: 10},
		CallbackEntry{ID: "noop"},
		CallbackEntry{ID: "noop"},
	)

	// Baseline without retained enemy: sum = 5 -> job 5, entry index 5%3 = 2.
	gotBase, err := s.generatedCallback(&c, d)
	if err != nil || gotBase.ID != "job5-idx2" {
		t.Fatalf("baseline generatedCallback: got (%+v, %v), want job5-idx2", gotBase, err)
	}

	// Control: adding an active enemy shifts sum to 6 -> job 6, entry index 6%3 = 0.
	addRetainedEnemy(&s, &c.TargetContext)
	gotActive, err := s.generatedCallback(&c, d)
	if err != nil || gotActive.ID != "job6-idx0" {
		t.Fatalf("active enemy generatedCallback: got (%+v, %v), want job6-idx0", gotActive, err)
	}

	// Marking "old" as retained restores sum = 5 -> job 5, entry index 2.
	s.RetainedEnemyIDs = []string{"old"}
	gotRetained, err := s.generatedCallback(&c, d)
	if err != nil || gotRetained.ID != "job5-idx2" {
		t.Fatalf("retained enemy generatedCallback: got (%+v, %v), want job5-idx2", gotRetained, err)
	}
	if err := s.ApplyInvocations(&c, d, []CallbackInvocation{{Kind: "tool-84"}}, &targetRNG{t: t, draws: []float64{0}}); err != nil {
		t.Fatalf("ApplyInvocations with retained enemy: %v", err)
	}
	if !reflect.DeepEqual(executed, []string{"job5-idx2"}) {
		t.Fatalf("executed callbacks = %v, want [job5-idx2]", executed)
	}
}

func TestEnemySummonCapSkipsRetainedEnemies(t *testing.T) {
	s, c := rosterFixture()
	for len(s.Actors) < 9 {
		id := string(rune('a' + len(s.Actors)))
		s.Actors = append(s.Actors, LifetimeActor{Participant: Participant{ID: id, TeamID: "party", HP: 1}})
		c.PartyIDs = append(c.PartyIDs, id)
	}
	addRetainedEnemy(&s, &c.TargetContext)
	s.RetainedEnemyIDs = []string{"old"}
	if len(s.Actors) != 10 || len(s.appendMemberIDs(nil)) != 9 {
		t.Fatalf("setup mismatch: len(Actors)=%d, active=%d", len(s.Actors), len(s.appendMemberIDs(nil)))
	}

	// With 9 active members and 1 retained enemy, admission must not hit the 10-member cap early.
	c.EnemyPool = nil
	if err := s.ValidateRoster(&c, "tool-78", "", &targetRNG{t: t}); !errors.Is(err, ErrUnsupportedEffect) {
		t.Fatalf("ValidateRoster with 9 active + 1 retained and empty pool: got %v, want ErrUnsupportedEffect", err)
	}

	// With a valid EnemyPool, summoning adds the 10th active member instead of emitting NarrateNothing.
	c.EnemyPool = []LifetimeActor{enemySummonPayload()}
	if err := s.ValidateRoster(&c, "tool-78", "", &targetRNG{t: t}); err != nil {
		t.Fatalf("ValidateRoster with 9 active + 1 retained: %v", err)
	}
	r, err := s.ApplyRoster(&c, "tool-78", "", &targetRNG{t: t, draws: []float64{0, 0}})
	if err != nil || !r.Applied || len(s.appendMemberIDs(nil)) != 10 || len(s.Actors) != 11 {
		t.Fatalf("ApplyRoster with 9 active + 1 retained: r=%+v err=%v active=%d total=%d", r, err, len(s.appendMemberIDs(nil)), len(s.Actors))
	}
	for _, n := range s.TakeNarration() {
		if n.Kind == NarrateNothing {
			t.Fatalf("unexpected NarrateNothing when summoning 10th active member: %+v", n)
		}
	}

	// At 10 active members (plus 1 retained), summoning hits the cap and emits NarrateNothing.
	c.EnemyPool = nil
	if err := s.ValidateRoster(&c, "tool-78", "", &targetRNG{t: t}); err != nil {
		t.Fatalf("ValidateRoster at 10 active members: got %v, want nil", err)
	}
	r, err = s.ApplyRoster(&c, "tool-78", "", &targetRNG{t: t})
	if err != nil || r.Applied || len(s.appendMemberIDs(nil)) != 10 {
		t.Fatalf("ApplyRoster at 10 active members: r=%+v err=%v active=%d", r, err, len(s.appendMemberIDs(nil)))
	}
	if narr := s.TakeNarration(); len(narr) != 1 || narr[0].Kind != NarrateNothing {
		t.Fatalf("expected NarrateNothing at 10 active members, got %+v", narr)
	}
}
