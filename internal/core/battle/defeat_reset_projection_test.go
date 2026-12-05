package battle

import (
	"math"
	"reflect"
	"testing"
)

func TestDefeatResetProjectionBoundsIndependentStatDraws(t *testing.T) {
	for _, accessory := range []string{"item-115", "item-145", "item-147", "item-159", "item-187"} {
		t.Run(accessory, func(t *testing.T) {
			s, c := finalStrikeFixture()
			a := s.actor("enemy")
			a.Gear.AccessoryID, a.ItemDefinitionIDs = accessory, []string{accessory}
			a.Jobs.JobID = "job-01"
			a.Temporary = TemporaryRevival
			before := reloadLifetime(t, s)
			states, prevented, err := s.projectDefeatResetBranches(c, "enemy")
			if err != nil || !prevented || !reflect.DeepEqual(before, s) {
				t.Fatal(states, err)
			}
			for _, draw := range []float64{0, math.Nextafter(1, 0)} {
				p := reloadLifetime(t, s)
				draws := []float64{.9}
				switch accessory {
				case "item-115", "item-147":
					draws = append(draws, draw)
				case "item-159":
					draws = append(draws, draw, math.Nextafter(1, 0)-draw, draw)
				}
				rng := &targetRNG{t: t, draws: draws}
				auto := AutomaticRevivalContext{TargetContext: c.TargetContext, Reset: func(id string) error { return p.ApplyEquipmentReset(&c.EquipmentResetContext, id, rng) }}
				if _, err := p.ApplyAutomaticRevival(&auto, "enemy", rng); err != nil {
					t.Fatal(err)
				}
				rng.done()
				actual := p.actor("enemy")
				covered := false
				for _, state := range states {
					bound := state.State.actor("enemy")
					if bound.Temporary == actual.Temporary && bound.Attack >= actual.Attack && bound.Defense <= actual.Defense && bound.HP > 0 && bound.HP <= actual.HP {
						covered = true
					}
				}
				if !covered {
					t.Fatal("runtime outcome outside projection", accessory, actual, states)
				}
			}
		})
	}
}

func TestDefeatResetProjectionKeepsAllManaAndZeroHPRevivalOutcomes(t *testing.T) {
	for _, maxHP := range []int{6, 101} {
		s, c := finalStrikeFixture()
		a := s.actor("enemy")
		a.MaxHP, a.MP, a.MaxMP, a.Temporary = maxHP, 0, 100, TemporaryRevival
		a.Gear.AccessoryID, a.ItemDefinitionIDs = "item-111", []string{"item-111"}
		states, _, err := s.projectDefeatResetBranches(c, "enemy")
		if err != nil {
			t.Fatal(err)
		}
		for _, prefix := range []float64{0, .9} {
			for i := 0; i < 9; i++ {
				p := reloadLifetime(t, s)
				draws := []float64{prefix}
				if maxHP != 6 || prefix != 0 {
					draws = append(draws, (float64(i)+.5)/9)
				}
				rng := &targetRNG{t: t, draws: draws}
				auto := AutomaticRevivalContext{TargetContext: c.TargetContext, Reset: func(id string) error { return p.ApplyEquipmentReset(&c.EquipmentResetContext, id, rng) }}
				if _, err := p.ApplyAutomaticRevival(&auto, "enemy", rng); err != nil {
					t.Fatal(err)
				}
				rng.done()
				actual, covered := p.actor("enemy"), false
				for _, state := range states {
					bound := state.State.actor("enemy")
					if bound.MP == actual.MP && (bound.HP > 0) == (actual.HP > 0) && bound.HP <= actual.HP {
						covered = true
					}
				}
				if !covered {
					t.Fatal("missing mana/living continuation", maxHP, actual, states)
				}
			}
		}
	}
}

func TestDefeatResetProjectionCoversIndependentAccessoryAndAwakenedWeaponDraws(t *testing.T) {
	for _, accessory := range []string{"item-115", "item-147", "item-251", "item-252", "item-253", "item-254", "item-255"} {
		t.Run(accessory, func(t *testing.T) {
			s, c := statusFixture()
			a := s.actor("enemy")
			a.BaseStats = BattleBaseStats{100, 100, 100}
			a.HP, a.MaxHP, a.MP, a.MaxMP = 100, 101, 80, 100
			a.Abilities = []string{"pharaoh"}
			s.actor("self").Extended = ExtendedAwakening
			power, level := 100, 99
			a.Gear = &BattleGearStats{WeaponID: "weapon-71", WeaponAttack: &power, AccessoryID: accessory}
			a.ItemDefinitionIDs = []string{"weapon-71", accessory}
			dc := &DefeatContext{EquipmentResetContext: EquipmentResetContext{TargetContext: c.TargetContext, RequesterLevel: &level}}
			states, _, err := s.projectDefeatResetBranches(dc, "enemy")
			if err != nil {
				t.Fatal(err)
			}
			maxAttack := 0
			for _, state := range states {
				maxAttack = max(maxAttack, state.State.actor("enemy").Attack)
			}

			// The accessory draw and awakened weapon-71 draw are independent.
			// This high weapon roll reaches 295 after the accessory consumes its
			// own draw; every real continuation must fit the pure projection.
			p := reloadLifetime(t, s)
			rng := &targetRNG{t: t, draws: []float64{.9, .9}}
			auto := AutomaticRevivalContext{TargetContext: dc.TargetContext, Reset: func(id string) error {
				return p.ApplyEquipmentReset(&dc.EquipmentResetContext, id, rng)
			}}
			result, err := p.ApplyAutomaticRevival(&auto, "enemy", rng)
			if err != nil || !result.Prevented {
				t.Fatal(result, err)
			}
			rng.done()
			actual := p.actor("enemy")
			if actual.Attack != 295 || maxAttack < actual.Attack {
				t.Fatalf("projection max attack=%d, actual=%d", maxAttack, actual.Attack)
			}
		})
	}
}

func TestProjectEquipmentResetSpaceAndDeterministicSinglePass(t *testing.T) {
	for _, tc := range []struct {
		name             string
		targetID         string
		hp               int
		accessory        string
		weapon           string
		selfAwakened     bool
		canHealAccessory bool
		wantValues       int
		wantMasks        int
	}{
		{name: "plain", targetID: "enemy", hp: 100, canHealAccessory: true, wantValues: 1, wantMasks: 1},
		{name: "deterministic_accessory_and_weapon69", targetID: "enemy", hp: 100, accessory: "item-120", weapon: "weapon-69", canHealAccessory: true, wantValues: 1, wantMasks: 1},
		{name: "unawakened_weapon71", targetID: "enemy", hp: 100, weapon: "weapon-71", canHealAccessory: true, wantValues: 1, wantMasks: 1},
		{name: "self_awakened_weapon71_cleared_by_self_reset", targetID: "self", hp: 100, weapon: "weapon-71", selfAwakened: true, canHealAccessory: true, wantValues: 1, wantMasks: 1},
		{name: "actor_awakened_weapon71_on_enemy", targetID: "enemy", hp: 100, weapon: "weapon-71", selfAwakened: true, canHealAccessory: true, wantValues: 1, wantMasks: 2},
		{name: "target_item158_weapon71", targetID: "self", hp: 100, accessory: "item-158", weapon: "weapon-71", canHealAccessory: true, wantValues: 1, wantMasks: 2},
		{name: "item251_without_weapon71", targetID: "enemy", hp: 100, accessory: "item-251", canHealAccessory: true, wantValues: 1, wantMasks: 1},
		{name: "item251_with_awakened_weapon71", targetID: "enemy", hp: 100, accessory: "item-251", weapon: "weapon-71", selfAwakened: true, canHealAccessory: true, wantValues: 1, wantMasks: 4},
		{name: "item115_only", targetID: "enemy", hp: 100, accessory: "item-115", canHealAccessory: true, wantValues: 1, wantMasks: 2},
		{name: "item147_with_awakened_weapon71", targetID: "enemy", hp: 100, accessory: "item-147", weapon: "weapon-71", selfAwakened: true, canHealAccessory: true, wantValues: 1, wantMasks: 4},
		{name: "item159_only", targetID: "enemy", hp: 100, accessory: "item-159", canHealAccessory: true, wantValues: 1, wantMasks: 8},
		{name: "item159_with_awakened_weapon71", targetID: "enemy", hp: 100, accessory: "item-159", weapon: "weapon-71", selfAwakened: true, canHealAccessory: true, wantValues: 1, wantMasks: 16},
		{name: "item111_living", targetID: "enemy", hp: 100, accessory: "item-111", canHealAccessory: true, wantValues: 9, wantMasks: 1},
		{name: "item111_living_awakened_weapon71", targetID: "enemy", hp: 100, accessory: "item-111", weapon: "weapon-71", selfAwakened: true, canHealAccessory: true, wantValues: 9, wantMasks: 2},
		{name: "item111_fallen", targetID: "enemy", hp: 0, accessory: "item-111", canHealAccessory: false, wantValues: 1, wantMasks: 1},
		{name: "item111_fallen_awakened_weapon71", targetID: "enemy", hp: 0, accessory: "item-111", weapon: "weapon-71", selfAwakened: true, canHealAccessory: false, wantValues: 1, wantMasks: 2},
		{name: "item247_living", targetID: "enemy", hp: 100, accessory: "item-247", canHealAccessory: true, wantValues: 3, wantMasks: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := statusFixture()
			if tc.selfAwakened {
				s.actor("self").Extended = ExtendedAwakening
			}
			target := s.actor(tc.targetID)
			target.HP = tc.hp
			target.Gear.AccessoryID = tc.accessory
			target.Gear.WeaponID = tc.weapon
			values, masks := s.equipmentResetProjectionSpace("self", tc.targetID, tc.canHealAccessory)
			if len(values) != tc.wantValues || masks != tc.wantMasks {
				t.Fatalf("got (%d values, %d masks), want (%d, %d)", len(values), masks, tc.wantValues, tc.wantMasks)
			}
		})
	}

	s, c := statusFixture()
	level := 99
	wantCursor := TargetCursor{Source: "item150", ActorID: "ally"}
	reset := EquipmentResetContext{TargetContext: c.TargetContext, RequesterLevel: &level, Cursor: wantCursor}
	s.actor("enemy").Gear.AccessoryID = "item-120"
	s.actor("enemy").Gear.WeaponID = "weapon-69"
	power := 30
	s.actor("enemy").Gear.WeaponAttack = &power
	rng := &targetRNG{t: t}
	states, cursor, err := s.projectEquipmentReset(reset, "enemy", rng)
	if err != nil || len(states) != 1 || cursor != wantCursor {
		t.Fatalf("states=%d cursor=%+v err=%v", len(states), cursor, err)
	}
	rng.done()
	wantState := reloadLifetime(t, s)
	wantChild := reset
	if err := wantState.ApplyEquipmentReset(&wantChild, "enemy", &targetRNG{t: t}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(states[0], wantState) || cursor != wantChild.Cursor {
		t.Fatalf("projected state/cursor mismatch: got (%+v, %+v), want (%+v, %+v)", states[0], cursor, wantState, wantChild.Cursor)
	}
}

func TestProjectEquipmentResetMatchesBruteForceAndAppliedDraws(t *testing.T) {
	accessories := []string{"", "item-120", "item-111", "item-112", "item-115", "item-147", "item-158", "item-159", "item-240", "item-247", "item-251"}
	weapons := []string{"", "weapon-69", "weapon-70", "weapon-71"}
	for _, accessory := range accessories {
		for _, weapon := range weapons {
			for _, hp := range []int{0, 990} {
				for _, targetID := range []string{"enemy", "self"} {
					for _, selfExt := range []ExtendedEffect{"", ExtendedAwakening} {
						s, c := statusFixture()
						s.actor("self").Extended = selfExt
						target := s.actor(targetID)
						target.HP = hp
						target.BaseStats = BattleBaseStats{Attack: 100, Defense: 100, Agility: 100}
						target.Gear.AccessoryID = accessory
						target.Gear.WeaponID = weapon
						if weapon != "" {
							power := 40
							target.Gear.WeaponAttack = &power
						}
						level := 99
						reset := EquipmentResetContext{TargetContext: c.TargetContext, RequesterLevel: &level, Cursor: TargetCursor{Source: "item150", ActorID: "ally"}}
						before := reloadLifetime(t, s)
						rng := &targetRNG{t: t}
						gotStates, gotCursor, err := s.projectEquipmentReset(reset, targetID, rng)
						if err != nil || !reflect.DeepEqual(before, s) {
							t.Fatalf("%s/%s/hp=%d/%s/ext=%s: err=%v", accessory, weapon, hp, targetID, selfExt, err)
						}
						rng.done()

						// Compare against full 16-mask brute force with HP-aware values.
						refValues := []float64{0}
						if hp > 0 {
							switch accessory {
							case "item-111", "item-112":
								refValues = make([]float64, 9)
								for i := range refValues {
									refValues[i] = (float64(i) + .5) / 9
								}
							case "item-247":
								refValues = []float64{0, .5, math.Nextafter(1, 0)}
							}
						}
						var wantStates []LifetimeState
						wantCursor := reset.Cursor
						for _, v := range refValues {
							for mask := range 16 {
								p, child := s.callbackCopy(), reset
								draw := &damageResetDraws{bits: mask}
								if len(refValues) > 1 {
									val := v
									draw.first = &val
								}
								if err := p.ApplyEquipmentReset(&child, targetID, draw); err != nil {
									t.Fatal(err)
								}
								wantCursor = child.Cursor
								wantStates = appendDefeatState(wantStates, p)
							}
						}
						if gotCursor != wantCursor || len(gotStates) != len(wantStates) {
							t.Fatalf("%s/%s/hp=%d/%s/ext=%s: got %d states cursor=%+v, want %d cursor=%+v",
								accessory, weapon, hp, targetID, selfExt, len(gotStates), gotCursor, len(wantStates), wantCursor)
						}
						for _, want := range wantStates {
							found := false
							for _, got := range gotStates {
								if reflect.DeepEqual(got, want) {
									found = true
									break
								}
							}
							if !found {
								t.Fatalf("%s/%s/hp=%d/%s/ext=%s: missing brute-force state", accessory, weapon, hp, targetID, selfExt)
							}
						}
					}
				}
			}
		}
	}
}

func TestDefeatResetProjectionFallenHealAccessoryWithAwakenedWeapon(t *testing.T) {
	s, c := statusFixture()
	a := s.actor("enemy")
	a.BaseStats = BattleBaseStats{Attack: 100, Defense: 100, Agility: 100}
	a.HP, a.MP, a.MaxMP = 0, 0, 100
	power, level := 100, 99
	a.Gear = &BattleGearStats{WeaponID: "weapon-71", WeaponAttack: &power, AccessoryID: "item-111"}
	a.ItemDefinitionIDs = []string{"weapon-71", "item-111"}
	s.actor("self").Extended = ExtendedAwakening
	dc := &DefeatContext{EquipmentResetContext: EquipmentResetContext{TargetContext: c.TargetContext, RequesterLevel: &level}}
	states, prevented, err := s.projectDefeatResetBranches(dc, "enemy")
	if err != nil || prevented {
		t.Fatal(prevented, err)
	}
	maxAttack := 0
	for _, state := range states {
		maxAttack = max(maxAttack, state.State.actor("enemy").Attack)
	}
	p := reloadLifetime(t, s)
	rng := &targetRNG{t: t, draws: []float64{math.Nextafter(1, 0)}}
	if err := p.ApplyEquipmentReset(&dc.EquipmentResetContext, "enemy", rng); err != nil {
		t.Fatal(err)
	}
	rng.done()
	if actual := p.actor("enemy").Attack; maxAttack < actual {
		t.Fatalf("projection max attack=%d, actual=%d", maxAttack, actual)
	}
}
