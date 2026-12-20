package battle

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

func TestActorEffectDecoding(t *testing.T) {
	var a LifetimeActor
	for _, data := range []string{`{"Status":"defense"}`, `{"temporary":"sleep"}`} {
		if err := json.Unmarshal([]byte(data), &a); !errors.Is(err, ErrUnsupportedEffect) {
			t.Errorf("decoding %s got %v", data, err)
		}
	}
	if err := json.Unmarshal([]byte(`{"Status":"confusion","temporary":"evil"}`), &a); err != nil || a.Status != StatusConfusion || a.Temporary != TemporaryEvil {
		t.Fatalf("restored status %q, temporary %q, err %v", a.Status, a.Temporary, err)
	}
}

func TestUnknownStatusRejectedBeforeDraw(t *testing.T) {
	s, c := statusFixture()
	e := TargetEffect{TargetID: "enemy", Payload: CallbackPayload{Symbol: "unknown"}}
	if _, err := s.ApplyStatus(&c, e, 100, false, false, &targetRNG{t: t}); !errors.Is(err, ErrUnsupportedEffect) {
		t.Fatalf("unknown status got %v", err)
	}
}

func TestUnknownStatusWithoutEnemies(t *testing.T) {
	for _, convert := range []bool{false, true} {
		s, c := statusFixture()
		s.Actors = s.Actors[:len(c.PartyIDs)]
		c.EnemyIDs = nil
		c.Item195Activated = true
		c.targetResources = func(TargetResolution) { t.Fatal("unexpected resource update") }
		a := s.actor(c.ActorID)
		if convert {
			a.Abilities = []string{"seal_kotowari"}
			c.symbolicConversion = true
		}
		before := a.Clone()
		e := TargetEffect{Category: CategoryPhysical, Payload: CallbackPayload{Symbol: "unknown"}}
		rng := &targetRNG{t: t}
		if _, err := s.ApplyAreaStatus(&c, e, 100, false, false, rng); !errors.Is(err, ErrUnsupportedEffect) {
			t.Errorf("area status (convert=%t) got %v", convert, err)
		}
		if _, err := s.ApplyStatus(&c, e, 100, false, false, rng); !errors.Is(err, ErrUnsupportedEffect) {
			t.Errorf("single status (convert=%t) got %v", convert, err)
		}
		if !reflect.DeepEqual(*a, before) {
			t.Fatalf("actor changed on rejection (convert=%t)", convert)
		}
	}
}

func statusFixture() (LifetimeState, StatusContext) {
	s, c := revivalFixture()
	for i := range s.Actors {
		s.Actors[i].BaseStats = BattleBaseStats{100, 100, 100}
		s.Actors[i].Gear = &BattleGearStats{}
	}
	return s, StatusContext{EffectContext: EffectContext{TargetContext: c.TargetContext}}
}

func TestStatusDeathProbabilityAndImmunityBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name               string
		death, npc, bypass bool
		hp, maxHP, defense int
		chance, draw       float64
		applied            bool
	}{
		{"status equality", false, false, false, 999, 1000, 999, 0, 0, false},
		{"death equality", true, false, false, 999, 1000, 999, 0, 0, true},
		{"player current HP", false, false, false, 999, 1000, 999, 100, 0, true},
		{"player immune", false, false, false, 1000, 1000, 999, 100, 0, false},
		{"player bypass", false, false, true, 1000, 1000, 1000, 100, 0, true},
		{"NPC maximum HP", false, true, true, 1, 1000, 999, 100, 0, false},
		{"NPC defense", false, true, true, 1, 999, 1000, 100, 0, false},
		{"death current HP", true, true, true, 1, 1000, 999, 100, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, c := statusFixture()
			target := s.actor("enemy")
			target.HP, target.MaxHP, target.BaseStats.Defense, target.NPC = tc.hp, tc.maxHP, tc.defense, tc.npc
			c.Defeat = &DefeatContext{EquipmentResetContext: EquipmentResetContext{TargetContext: c.TargetContext}, Rewards: &DefeatRewards{
				Validate: func(*LifetimeState, TargetContext, string) error { return nil },
				Apply:    func(*LifetimeState, TargetContext, string) error { return nil },
			}}
			draws := []float64{}
			immune := statusImmune(target, tc.bypass, tc.death, "")
			if !immune {
				draws = append(draws, tc.draw)
			}
			rng := &targetRNG{t: t, draws: draws}
			e := TargetEffect{TargetID: "enemy", Payload: CallbackPayload{Symbol: StatusSleep}}
			r, err := s.ApplyStatus(&c, e, tc.chance, tc.bypass, tc.death, rng)
			if err != nil || r.Applied != tc.applied || (tc.applied && !tc.death && target.Status != StatusSleep) || (tc.applied && tc.death && target.HP != 0) {
				t.Fatal(r, target, err)
			}
			rng.done()
		})
	}
}

func TestStatusUnavailableDefeatRejectsBeforeDrawsOrMutation(t *testing.T) {
	s, c := statusFixture()
	s.actor("self").Status = StatusMagicSeal
	before := reloadLifetime(t, s)
	rng := &targetRNG{t: t}
	_, err := s.ApplyStatus(&c, TargetEffect{TargetID: "enemy", Category: CategoryMagic, Payload: CallbackPayload{Symbol: "death"}}, 20, false, true, rng)
	if !errors.Is(err, ErrUnsupportedEffect) || !reflect.DeepEqual(before, s) {
		t.Fatal(s, err)
	}
}

func TestAbilityCureSpecificThenGeneralAndPoisonVariants(t *testing.T) {
	for _, status := range []string{StatusPoison, StatusDeadlyPoison, StatusVirulentPoison, StatusParalyze, StatusSleep, StatusConfusion, StatusDofuu, StatusPhysicalSeal, StatusMagicSeal, StatusDanceSeal} {
		for _, specific := range []bool{false, true} {
			a := LifetimeActor{Participant: Participant{Status: StatusEffect(status), Abilities: []string{"poison1", "paralysis1", "sleep1", "confusion1", "sealed1", "attack_sealed1", "magic_sealed1", "state1"}}}
			draws := []float64{.5, .199}
			if specific {
				draws = []float64{.499}
			}
			if status == StatusDanceSeal {
				draws = []float64{.199}
			}
			rng := &targetRNG{t: t, draws: draws}
			if cured, err := a.ApplyAbilityCure(rng); err != nil || a.Status != "" || len(cured) != 1 || cured[0].Status != status {
				t.Fatal(a, err)
			}
			rng.done()
		}
	}
}

func TestWithStatusCopiesEffectFactsToNextEffect(t *testing.T) {
	t.Run("copies counters cursor and flag on success and error", func(t *testing.T) {
		for _, wantErr := range []error{nil, errors.New("boom")} {
			defeat := nativeDefeatContext(TargetContext{ActorID: "self"})
			effect := EffectContext{
				TargetContext: TargetContext{ActorID: "self", PhantomTargetID: "enemy"},
				TensionCalls:  1,
			}
			err := withStatus(&effect, defeat, func(sc *StatusContext) error {
				if sc.Defeat != defeat || sc.TensionCalls != 1 || sc.PhantomTargetID != "enemy" {
					t.Fatalf("bridge did not inherit context: %+v", sc)
				}
				sc.TensionCalls++
				sc.DamageCalls++
				sc.AdditionalEffect = true
				sc.Item195Activated = true
				sc.PhantomTargetID = "next"
				return wantErr
			})
			if !errors.Is(err, wantErr) {
				t.Fatalf("err = %v, want %v", err, wantErr)
			}
			if effect.TensionCalls != 2 || effect.DamageCalls != 1 || !effect.AdditionalEffect || !effect.Item195Activated || effect.PhantomTargetID != "next" {
				t.Fatalf("effect facts not copied back: %+v", effect)
			}
		}
	})

	t.Run("counter and flag written in status call affect caller next effect", func(t *testing.T) {
		s, base := statusFixture()
		s.actor("self").ItemDefinitionIDs = []string{"item-239"}
		effect := base.EffectContext
		rng := &targetRNG{t: t}
		if err := withStatus(&effect, nil, func(sc *StatusContext) error {
			if _, err := s.ApplyPartyCure(sc, TargetEffect{Category: CategoryMagic, Payload: CallbackPayload{Symbol: StatusSleep}}, rng); err != nil {
				return err
			}
			sc.DamageCalls++
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		rng.done()
		if !effect.AdditionalEffect || effect.DamageCalls != 1 {
			t.Fatalf("caller did not receive status updates: %+v", effect)
		}
		v, _, err := s.ModifyEffect(&effect, TargetEffect{TargetID: "ally", Category: CategoryMagic, Payload: CallbackPayload{Number: 100}}, ModifierHPHealing, "", &targetRNG{t: t})
		if err != nil {
			t.Fatal(err)
		}
		if v != 0 {
			t.Fatalf("next effect did not observe DamageCalls from bridged status call: got %v, want 0", v)
		}
	})
}
