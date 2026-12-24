package skill

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

type damageGemDraws struct {
	t     *testing.T
	draws []float64
	used  int
}

func (r *damageGemDraws) Float64() float64 {
	r.t.Helper()
	if r.used >= len(r.draws) {
		r.t.Fatal("unexpected damage gem draw")
	}
	v := r.draws[r.used]
	r.used++
	return v
}
func (r *damageGemDraws) Intn(int) int { r.t.Fatal("expected continuous damage draws"); return 0 }

func damageGemRegistryFixture() (corebattle.LifetimeState, corebattle.DamageContext, BattleDefinitions) {
	s, rc, d := rosterRegistryFixture()
	s.Actors[0].HP, s.Actors[0].MaxHP, s.Actors[0].MP, s.Actors[0].CMP = 100, 100, 80, 90
	s.Actors[0].Attack = 100
	c := rc.DamageContext
	c.Defeat = nativeDefeatContext(c.TargetContext)
	return s, c, d
}

func TestDamageGemInvocationSeparateCursor(t *testing.T) {
	s, owner, d := damageGemRegistryFixture()
	d.RegisterDamageGems(&owner)
	before := corebattle.TargetCursor{Source: "item159", ActorID: "self"}
	after := corebattle.TargetCursor{Source: "item159", ActorID: "enemy"}
	shared := owner
	shared.Cursor = before
	frame := corebattle.CallbackContext{TargetContext: owner.TargetContext, Arguments: []string{"enemy"}, Damage: &shared}
	owner.OnDamage = func(string, int) {
		if owner.Cursor != before {
			t.Fatalf("gem cursor = %+v, want %+v", owner.Cursor, before)
		}
		owner.Cursor = after
	}
	ops := []corebattle.CallbackInvocation{{Kind: "entry", EntryID: "gem_atk_1"}}
	if err := s.ApplyInvocations(&frame, d.Invocations, ops, &damageGemDraws{t: t, draws: []float64{0}}); err != nil {
		t.Fatal(err)
	}
	if shared.Cursor != after {
		t.Fatalf("frame cursor = %+v, want %+v", shared.Cursor, after)
	}
}

func TestDamageGemRegistrationExecutesEveryConcreteProducer(t *testing.T) {
	cases := []struct {
		id                   string
		source, damage, hits int
	}{
		{"gem_atk_1", 1, 63, 1}, {"gem_atk_2", 2, 81, 1},
		{"gem_sky_atk_1", 3, 112, 1}, {"gem_sky_atk_2", 4, 112, 1}, {"gem_burst_sky", 5, 126, 1},
		{"gem_combo_1", 6, 27, 3}, {"gem_combo_sky", 7, 27, 7},
		{"gem_combo_burst_sky", 8, 54, 2}, {"gem_dance_combo", 9, 27, 2},
		{"gem_all_atk_1", 10, 36, 1}, {"gem_all_atk_2", 11, 45, 1}, {"gem_all_atk_sky", 12, 72, 1},
		{"gem_magic_atk_1", 13, 45, 1}, {"gem_magic_atk_2", 14, 180, 1}, {"gem_magic_atk_sky", 15, 450, 1},
		{"gem_all_magic_1", 16, 45, 1}, {"gem_all_magic_sky", 17, 180, 1}, {"gem_all_breath_1", 18, 135, 1},
		{"gem_drain_hp_sky", 26, 180, 1}, {"gem_kamikaze_sky", 72, 90, 1}, {"gem_crisis_strike", 73, 3, 1},
	}
	if len(corebattle.DamageGemEntries()) != len(cases) {
		t.Fatal("incomplete entry registry")
	}
	for _, tc := range cases {
		t.Run(tc.id, func(t *testing.T) {
			for _, npc := range []bool{false, true} {
				s, c, d := damageGemRegistryFixture()
				s.Actors[0].NPC, c.ActorNPC = npc, npc
				if _, err := d.DamageGemAction(&s, &c, tc.id, "enemy", noArithmeticDraws{t}); !errors.Is(err, corebattle.ErrUnsupportedEffect) {
					t.Fatal(err)
				}
				d.RegisterDamageGems(&c)
				entry, err := d.DamageGemAction(&s, &c, tc.id, "enemy", noArithmeticDraws{t})
				if err != nil || entry.SourceID != tc.source || entry.Name == "" {
					t.Fatal(entry, err)
				}
				frame := corebattle.CallbackContext{TargetContext: c.TargetContext, Arguments: []string{"enemy", "tail"}}
				draws := []float64{0}
				if tc.source >= 6 && tc.source <= 9 {
					draws = make([]float64, 1+3*tc.hits)
				}
				if tc.source == 26 {
					draws = []float64{0, 0}
				}
				rng := &damageGemDraws{t: t, draws: draws}
				if err = d.Invocations.Entries[tc.id].Execute(&s, &frame, rng); err != nil {
					t.Fatal(err)
				}
				if s.Actors[1].HP != 1000-tc.damage*tc.hits || c.DamageCalls != tc.hits || rng.used != len(draws) {
					t.Fatal(tc, s, c, rng.used)
				}
				if s.Actors[0].MP != 80 || s.Actors[0].CMP != 90 {
					t.Fatal("CMP contribution charged as MP or early CMP", s)
				}
				wantArgs := []string{"tail"}
				if tc.source >= 6 && tc.source <= 12 || tc.source >= 16 && tc.source <= 18 {
					wantArgs = []string{"enemy", "tail"}
				}
				if !reflect.DeepEqual(frame.Arguments, wantArgs) {
					t.Fatal(tc, frame.Arguments)
				}
				if tc.source == 72 && s.Actors[0].HP != 0 {
					t.Fatal(s)
				}
			}
		})
	}
}

func TestDamageGemUnsupportedLaterSlotAndDelegationAreInert(t *testing.T) {
	s, c, d := damageGemRegistryFixture()
	d.RegisterDamageGems(&c)
	d.Invocations.Entries["random"] = corebattle.CallbackDefinition{Invocation: corebattle.CallbackInvocation{Kind: "random"}}
	d.Invocations.Entries["delegated"] = corebattle.CallbackDefinition{Invocation: corebattle.CallbackInvocation{Kind: "tool-84"}}
	s.Actors[0].Jobs.JobID = "job-01"
	d.Invocations.JobTables = map[int]corebattle.CallbackTable{1: {Variants: [][]corebattle.CallbackEntry{{{ID: "gem_kamikaze_sky", Name: "sacrifice"}}}}}
	defeat := c.Defeat
	lethalHP(&s, c.ActorID)
	before, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	frame := corebattle.CallbackContext{TargetContext: c.TargetContext, Arguments: []string{"enemy"}}
	for _, ids := range [][]string{{"gem_magic_atk_1"}, {"gem_magic_atk_1", "missing"}, {"random"}, {"delegated"}} {
		c.Defeat = defeat
		if len(ids) == 1 {
			c.Defeat = nil
		}
		// A delegated draw's missing context is found at execution, then rolled back.
		if ids[0] == "delegated" {
			if err := assertAtomicAfterUnknown(t, &s, &frame, d, ids...); !errors.Is(err, corebattle.ErrUnsupportedEffect) {
				t.Fatal(ids, err)
			}
			continue
		}
		if _, err := d.InvocationAction(&s, &frame, ids, noArithmeticDraws{t}); !errors.Is(err, corebattle.ErrUnsupportedEffect) {
			t.Fatal(ids, err)
		}
		var ops []corebattle.CallbackInvocation
		for _, id := range ids {
			ops = append(ops, corebattle.CallbackInvocation{Kind: "entry", EntryID: id})
		}
		if err := s.ApplyInvocations(&frame, d.Invocations, ops, noArithmeticDraws{t}); !errors.Is(err, corebattle.ErrUnsupportedEffect) {
			t.Fatal(ids, err)
		}
	}
	after, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) || c.DamageCalls != 0 || c.AreaDamageCalls != 0 {
		t.Fatal("rejected closure mutated state", s, c)
	}
	// A second slot after unknown damage runs against the actual state.
	c.Defeat = defeat
	assertAtomicAfterUnknown(t, &s, &frame, d, "gem_magic_atk_1", "gem_magic_atk_1")
}

func TestDamageGemRepeatAndReloadPreserveFactsWithoutReplaying(t *testing.T) {
	run := func(reload bool) corebattle.LifetimeState {
		s, c, d := damageGemRegistryFixture()
		for i := range 2 {
			if i > 0 && reload {
				data, err := json.Marshal(s)
				if err != nil {
					t.Fatal(err)
				}
				var saved corebattle.LifetimeState
				if err = json.Unmarshal(data, &saved); err != nil {
					t.Fatal(err)
				}
				s = saved
			}
			d = BattleDefinitions{}
			d.RegisterDamageGems(&c)
			frame := corebattle.CallbackContext{TargetContext: c.TargetContext, Arguments: []string{"enemy"}}
			ops, err := d.InvocationAction(&s, &frame, []string{"gem_magic_atk_1"}, noArithmeticDraws{t})
			if err != nil {
				t.Fatal(err)
			}
			rng := &damageGemDraws{t: t, draws: []float64{0}}
			if err = s.ApplyInvocations(&frame, d.Invocations, ops, rng); err != nil || rng.used != 1 {
				t.Fatal(err)
			}
		}
		if s.Actors[1].HP != 910 || c.DamageCalls != 2 || s.Actors[0].CMP != 90 {
			t.Fatal(s, c)
		}
		return s
	}
	if whole, resumed := run(false), run(true); !samePersisted(whole, resumed) {
		t.Fatal(whole, resumed)
	}
}

func TestDamageGemSacrificeUsesSharedAutomaticRevival(t *testing.T) {
	s, c, d := damageGemRegistryFixture()
	s.Actors[0].Temporary = corebattle.TemporaryRevival
	c.Defeat = nativeDefeatContext(c.TargetContext)
	d.RegisterDamageGems(&c)
	frame := corebattle.CallbackContext{TargetContext: c.TargetContext, Arguments: []string{"enemy"}}
	if err := d.Invocations.Entries["gem_kamikaze_sky"].Execute(&s, &frame, &damageGemDraws{t: t, draws: []float64{0, 0}}); err != nil || s.Actors[0].HP <= 0 || s.Actors[0].MP != 80 || s.Actors[0].CMP != 90 {
		t.Fatal(s, err)
	}
}

func TestDamageGemCustomMissingTargetDefaultsToActorBeforeConfusion(t *testing.T) {
	s, c, d := damageGemRegistryFixture()
	c.Custom = true
	s.Actors[0].Status = corebattle.StatusConfusion
	d.RegisterDamageGems(&c)
	frame := corebattle.CallbackContext{TargetContext: c.TargetContext}
	rng := &damageGemDraws{t: t, draws: []float64{0}}
	if err := d.Invocations.Entries["gem_magic_atk_1"].Execute(&s, &frame, rng); err != nil || s.Actors[0].HP != 55 || s.Actors[1].HP != 1000 || rng.used != 1 {
		t.Fatal(s, err, rng.used)
	}
}
