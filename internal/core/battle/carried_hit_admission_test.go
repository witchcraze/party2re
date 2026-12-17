package battle

import (
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/witchcraze/party2re/internal/core/random"
)

func TestMultiHitAdmissionReadsStatsAfterSelfRevival(t *testing.T) {
	type check func(random.Generator) error
	type entry struct {
		name  string
		stat  BattleStat
		setup func(*LifetimeState, DamageContext) (check, check, func() int)
	}
	entries := []entry{
		{"job-10-entry-8", StatAgility, func(s *LifetimeState, d DamageContext) (check, check, func() int) {
			c := BeastCloneContext{DamageContext: d}
			return func(r random.Generator) error { return s.ValidateBeastClone(&c, "job-10-entry-8", r) },
				func(r random.Generator) error { return s.ApplyBeastClone(&c, "job-10-entry-8", r) },
				func() int { return c.DamageCalls }
		}},
		{"job-12-entry-7", StatAttack, func(s *LifetimeState, d DamageContext) (check, check, func() int) {
			c := BeastCloneContext{DamageContext: d}
			return func(r random.Generator) error { return s.ValidateBeastClone(&c, "job-12-entry-7", r) },
				func(r random.Generator) error { return s.ApplyBeastClone(&c, "job-12-entry-7", r) },
				func() int { return c.DamageCalls }
		}},
		{"job-14-entry-5", StatAttack, func(s *LifetimeState, d DamageContext) (check, check, func() int) {
			c := SongDanceDrainContext{DamageContext: d}
			return func(r random.Generator) error { return s.ValidateSongDanceDrain(&c, "job-14-entry-5", r) },
				func(r random.Generator) error { return s.ApplySongDanceDrain(&c, "job-14-entry-5", r) },
				func() int { return c.DamageCalls }
		}},
		{"npc-job-97-position-0", StatAttack, func(s *LifetimeState, d DamageContext) (check, check, func() int) {
			s.actor(d.ActorID).NPC, d.ActorNPC = true, true
			def := NPCJob97Definition("npc-job-97-position-0")
			f := CallbackContext{TargetContext: d.TargetContext, Damage: &d, Defeat: d.Defeat}
			cat := CallbackCatalog{Entries: map[string]CallbackDefinition{"npc-job-97-position-0": def}}
			op := []CallbackInvocation{{Kind: "entry", EntryID: "npc-job-97-position-0"}}
			return func(r random.Generator) error { return def.Validate(s, &f) },
				func(r random.Generator) error { return s.ApplyInvocations(&f, cat, op, r) },
				func() int { return d.DamageCalls }
		}},
		{"npc-job-97-position-1", StatAttack, func(s *LifetimeState, d DamageContext) (check, check, func() int) {
			s.actor(d.ActorID).NPC, d.ActorNPC = true, true
			def := NPCJob97Definition("npc-job-97-position-1")
			f := CallbackContext{TargetContext: d.TargetContext, Damage: &d, Defeat: d.Defeat}
			cat := CallbackCatalog{Entries: map[string]CallbackDefinition{"npc-job-97-position-1": def}}
			op := []CallbackInvocation{{Kind: "entry", EntryID: "npc-job-97-position-1"}}
			return func(r random.Generator) error { return def.Validate(s, &f) },
				func(r random.Generator) error { return s.ApplyInvocations(&f, cat, op, r) },
				func() int { return d.DamageCalls }
		}},
		{"job-4-entry-7", StatAttack, func(s *LifetimeState, d DamageContext) (check, check, func() int) {
			c := MartialContext{DamageContext: d}
			return func(r random.Generator) error { return s.ValidateMartial(&c, "job-4-entry-7", r) },
				func(r random.Generator) error { return s.ApplyMartial(&c, "job-4-entry-7", r) },
				func() int { return c.DamageCalls }
		}},
		{"job-23-entry-3", StatAgility, func(s *LifetimeState, d DamageContext) (check, check, func() int) {
			c := MartialContext{DamageContext: d}
			return func(r random.Generator) error { return s.ValidateMartial(&c, "job-23-entry-3", r) },
				func(r random.Generator) error { return s.ApplyMartial(&c, "job-23-entry-3", r) },
				func() int { return c.DamageCalls }
		}},
		{"job-2-entry-6", StatAgility, func(s *LifetimeState, d DamageContext) (check, check, func() int) {
			c := BaseGuardContext{DamageContext: d}
			return func(r random.Generator) error { return s.ValidateBaseGuard(&c, "job-2-entry-6", r) },
				func(r random.Generator) error { return s.ApplyBaseGuard(&c, "job-2-entry-6", r) },
				func() int { return c.DamageCalls }
		}},
	}
	for _, id := range []string{"job-11-entry-7", "job-54-entry-5"} {
		entries = append(entries, entry{id, StatAttack, func(s *LifetimeState, d DamageContext) (check, check, func() int) {
			c := RangedContext{DamageContext: d}
			return func(r random.Generator) error { return s.ValidateRanged(&c, id, r) },
				func(r random.Generator) error { return s.ApplyRanged(&c, id, r) },
				func() int { return c.DamageCalls }
		}})
	}
	for _, stat := range []BattleStat{StatDefense, StatAgility} {
		entries = append(entries, entry{"job-30-entry-8/" + string(stat), stat, func(s *LifetimeState, d DamageContext) (check, check, func() int) {
			c := TimeMixedMagicContext{DamageContext: d}
			return func(r random.Generator) error { return s.ValidateTimeMixedMagic(&c, "job-30-entry-8", r) },
				func(r random.Generator) error { return s.ApplyTimeMixedMagic(&c, "job-30-entry-8", r) },
				func() int { return c.DamageCalls }
		}})
	}
	for _, id := range []int{6, 7, 8, 9} {
		entries = append(entries, entry{fmt.Sprintf("gem-%d", id), StatAttack, func(s *LifetimeState, d DamageContext) (check, check, func() int) {
			return func(r random.Generator) error { return s.ValidateDamageGem(id, &d, "", r) },
				func(r random.Generator) error { _, err := s.ApplyDamageGem(id, &d, "", r); return err },
				func() int { return d.DamageCalls }
		}})
	}
	for _, repeat := range []string{"seal", "follow-up"} {
		entries = append(entries, entry{"normal/" + repeat, StatAttack, func(s *LifetimeState, d DamageContext) (check, check, func() int) {
			if repeat == "seal" {
				s.actor(d.ActorID).Abilities = []string{"seal_shinsoku"}
			} else {
				s.actor(d.ActorID).ItemDefinitionIDs = []string{"item-147"}
				s.actor(d.ActorID).Gear.AccessoryID = "item-147"
			}
			return func(r random.Generator) error { return s.ValidateNormalAttack(&d, "enemy", r) },
				func(r random.Generator) error { _, err := s.ApplyNormalAttack(&d, "enemy", r); return err },
				func() int { return d.DamageCalls }
		}})
	}
	for _, tc := range entries {
		t.Run(tc.name, func(t *testing.T) {
			s, d := damageFixture()
			self, enemy := s.actor("self"), s.actor("enemy")
			self.HP, self.Attack, self.Defense, self.Agility = 1, 10, 0, 10
			self.BaseStats = BattleBaseStats{Attack: 10, Defense: 0, Agility: 10}
			switch tc.stat {
			case StatAttack:
				self.BaseStats.Attack = 500
			case StatDefense:
				self.BaseStats.Defense = 500
			case StatAgility:
				self.BaseStats.Agility = 500
			}
			self.Temporary, self.Status = TemporaryRevival, StatusConfusion
			enemy.HP, enemy.MaxHP, enemy.Defense = 100, 100, 0
			s.Actors = []LifetimeActor{*self, *enemy}
			d.PartyIDs, d.EnemyIDs = []string{"self"}, []string{"enemy"}
			d.GuaranteedHit = true
			denied := errors.New("defeat reward refused")
			d.Defeat = rejectingDefeat(d.TargetContext, denied)
			validate, apply, calls := tc.setup(&s, d)
			wantErr := denied
			if s.actor("self").NPC {
				s.actor("enemy").Gear = &BattleGearStats{AccessoryID: "item-110"}
				wantErr = ErrUnsupportedEffect
			}
			before := reloadLifetime(t, s)
			rng := &targetRNG{t: t}
			if err := validate(rng); !errors.Is(err, wantErr) {
				t.Fatalf("validation = %v, want %v", err, wantErr)
			}
			if err := apply(rng); !errors.Is(err, wantErr) || calls() != 0 || !reflect.DeepEqual(s, before) {
				t.Fatalf("rejected execution = %v, calls = %d, state = %+v", err, calls(), s)
			}
			rng.done()

			s.actor("enemy").Gear = &BattleGearStats{}
			admitDamage(&d)
			_, apply, calls = tc.setup(&s, d)
			if err := apply(fixedFloatRNG{0}); err != nil || s.actor("self").HP <= 0 || s.actor("enemy").HP != 0 || calls() < 2 {
				t.Fatalf("admitted execution = %v, calls = %d, HP = %d/%d", err, calls(), s.actor("self").HP, s.actor("enemy").HP)
			}

			if (tc.stat != StatAttack && tc.stat != StatAgility) || tc.name == "normal/seal" || tc.name == "normal/follow-up" || tc.name == "job-30-entry-8/agility" {
				return
			}
			for _, revive := range []bool{false, true} {
				s, d = damageFixture()
				self, enemy := s.actor("self"), s.actor("enemy")
				self.HP = 1
				self.Attack, self.BaseStats.Attack = 500, 10
				self.Agility, self.BaseStats.Agility = 500, 10
				if revive {
					self.Temporary = TemporaryRevival
				}
				enemy.Temporary = TemporaryReflectAttack
				if tc.name == "gem-9" || tc.name == "job-14-entry-5" {
					enemy.Temporary = TemporaryReflectDance
				}
				s.Actors = []LifetimeActor{*self, *enemy}
				d.PartyIDs, d.EnemyIDs = []string{"self"}, []string{"enemy"}
				d.GuaranteedHit = true
				admitDamage(&d)
				validate, apply, calls = tc.setup(&s, d)
				before = reloadLifetime(t, s)
				if err := validate(rng); err != nil || calls() != 0 || !reflect.DeepEqual(s, before) {
					t.Fatalf("revive=%t: validation = %v, calls = %d", revive, err, calls())
				}
				err := apply(fixedFloatRNG{0})
				gotStat := s.actor("self").Attack
				if tc.stat == StatAgility {
					gotStat = s.actor("self").Agility
				}
				if err != nil || gotStat != 10 ||
					(revive && (s.actor("self").HP <= 0 || calls() < 2)) ||
					(!revive && (s.actor("self").HP != 0 || calls() != 1)) {
					t.Fatalf("revive=%t: execution = %v, calls = %d, actor = %+v", revive, err, calls(), s.actor("self"))
				}
				rng.done()
			}
		})
	}
}

func TestDamageCarryPreservesAgilityAlternatives(t *testing.T) {
	s, c := damageFixture()
	lower := s.callbackCopy()
	lower.actor("self").Agility = 1
	s.carryDamage(&c, []damageContinuation{{State: s.callbackCopy(), Context: c}, {State: lower, Context: c}})
	paths := c.carriedRevivalPaths(s.actor("self"))
	if len(paths) != 2 || paths[0].actor.Agility != 150 || paths[1].actor.Agility != 1 {
		t.Fatalf("carried agility alternatives = %+v", paths)
	}
}

func TestMultiHitAdmissionSurvivingRevivalNPCItem110AndFallenStop(t *testing.T) {
	type hooks struct {
		validate func(*LifetimeState, DamageContext, random.Generator) error
		apply    func(*LifetimeState, DamageContext, random.Generator) (int, error)
	}
	statEntries := []struct {
		name string
		stat BattleStat
		npc  bool
		make func() hooks
	}{
		{"job-10-entry-8", StatAgility, false, func() hooks {
			return hooks{
				func(s *LifetimeState, d DamageContext, r random.Generator) error {
					c := BeastCloneContext{DamageContext: d}
					return s.ValidateBeastClone(&c, "job-10-entry-8", r)
				},
				func(s *LifetimeState, d DamageContext, r random.Generator) (int, error) {
					c := BeastCloneContext{DamageContext: d}
					err := s.ApplyBeastClone(&c, "job-10-entry-8", r)
					return c.DamageCalls, err
				},
			}
		}},
		{"job-12-entry-7", StatAttack, false, func() hooks {
			return hooks{
				func(s *LifetimeState, d DamageContext, r random.Generator) error {
					c := BeastCloneContext{DamageContext: d}
					return s.ValidateBeastClone(&c, "job-12-entry-7", r)
				},
				func(s *LifetimeState, d DamageContext, r random.Generator) (int, error) {
					c := BeastCloneContext{DamageContext: d}
					err := s.ApplyBeastClone(&c, "job-12-entry-7", r)
					return c.DamageCalls, err
				},
			}
		}},
		{"job-14-entry-5", StatAttack, false, func() hooks {
			return hooks{
				func(s *LifetimeState, d DamageContext, r random.Generator) error {
					c := SongDanceDrainContext{DamageContext: d}
					return s.ValidateSongDanceDrain(&c, "job-14-entry-5", r)
				},
				func(s *LifetimeState, d DamageContext, r random.Generator) (int, error) {
					c := SongDanceDrainContext{DamageContext: d}
					err := s.ApplySongDanceDrain(&c, "job-14-entry-5", r)
					return c.DamageCalls, err
				},
			}
		}},
		{"npc-job-97-position-0", StatAttack, true, func() hooks {
			def := NPCJob97Definition("npc-job-97-position-0")
			cat := CallbackCatalog{Entries: map[string]CallbackDefinition{"npc-job-97-position-0": def}}
			op := []CallbackInvocation{{Kind: "entry", EntryID: "npc-job-97-position-0"}}
			return hooks{
				func(s *LifetimeState, d DamageContext, r random.Generator) error {
					d.ActorNPC = true
					f := CallbackContext{TargetContext: d.TargetContext, Damage: &d, Defeat: d.Defeat}
					return def.Validate(s, &f)
				},
				func(s *LifetimeState, d DamageContext, r random.Generator) (int, error) {
					d.ActorNPC = true
					f := CallbackContext{TargetContext: d.TargetContext, Damage: &d, Defeat: d.Defeat}
					err := s.ApplyInvocations(&f, cat, op, r)
					return d.DamageCalls, err
				},
			}
		}},
		{"npc-job-97-position-1", StatAttack, true, func() hooks {
			def := NPCJob97Definition("npc-job-97-position-1")
			cat := CallbackCatalog{Entries: map[string]CallbackDefinition{"npc-job-97-position-1": def}}
			op := []CallbackInvocation{{Kind: "entry", EntryID: "npc-job-97-position-1"}}
			return hooks{
				func(s *LifetimeState, d DamageContext, r random.Generator) error {
					d.ActorNPC = true
					f := CallbackContext{TargetContext: d.TargetContext, Damage: &d, Defeat: d.Defeat}
					return def.Validate(s, &f)
				},
				func(s *LifetimeState, d DamageContext, r random.Generator) (int, error) {
					d.ActorNPC = true
					f := CallbackContext{TargetContext: d.TargetContext, Damage: &d, Defeat: d.Defeat}
					err := s.ApplyInvocations(&f, cat, op, r)
					return d.DamageCalls, err
				},
			}
		}},
	}
	denied := errors.New("defeat reward refused")
	for _, tc := range statEntries {
		t.Run(tc.name+"/surviving-revival", func(t *testing.T) {
			s, d := damageFixture()
			self, enemy := s.actor("self"), s.actor("enemy")
			self.NPC = tc.npc
			self.HP = 1
			self.Attack, self.BaseStats.Attack = 10, 10
			self.Agility, self.BaseStats.Agility = 10, 10
			if tc.stat == StatAgility {
				self.Agility = 500
			} else {
				self.Attack = 500
			}
			self.Temporary, self.Status = TemporaryRevival, StatusConfusion
			enemy.HP, enemy.MaxHP, enemy.Defense = 400, 400, 0
			wantErr := denied
			if tc.npc {
				enemy.Gear = &BattleGearStats{AccessoryID: "item-110"}
				wantErr = ErrUnsupportedEffect
			}
			s.Actors = []LifetimeActor{*self, *enemy}
			d.PartyIDs, d.EnemyIDs = []string{"self"}, []string{"enemy"}
			d.GuaranteedHit = true
			d.Defeat = rejectingDefeat(d.TargetContext, denied)
			h := tc.make()
			before := reloadLifetime(t, s)
			rng := &targetRNG{t: t}
			if err := h.validate(&s, d, rng); !errors.Is(err, wantErr) {
				t.Fatalf("validation = %v, want %v", err, wantErr)
			}
			if !reflect.DeepEqual(s, before) {
				t.Fatal("validation mutated state")
			}
			rng.done()
		})
		if tc.npc {
			t.Run(tc.name+"/npc-post-reset-item110", func(t *testing.T) {
				s, d := damageFixture()
				self, enemy := s.actor("self"), s.actor("enemy")
				self.NPC = true
				self.HP, self.Attack, self.BaseStats.Attack = 1, 10, 500
				self.Temporary, self.Status = TemporaryRevival, StatusConfusion
				enemy.HP, enemy.MaxHP, enemy.Defense = 100, 100, 0
				enemy.Gear = &BattleGearStats{AccessoryID: "item-110"}
				s.Actors = []LifetimeActor{*self, *enemy}
				d.PartyIDs, d.EnemyIDs = []string{"self"}, []string{"enemy"}
				d.GuaranteedHit = true
				admitDamage(&d)
				h := tc.make()
				before := reloadLifetime(t, s)
				rng := &targetRNG{t: t}
				if err := h.validate(&s, d, rng); !errors.Is(err, ErrUnsupportedEffect) {
					t.Fatalf("validation = %v, want %v", err, ErrUnsupportedEffect)
				}
				if calls, err := h.apply(&s, d, rng); !errors.Is(err, ErrUnsupportedEffect) || calls != 0 || !reflect.DeepEqual(s, before) {
					t.Fatalf("execution = %v, calls = %d", err, calls)
				}
				rng.done()
			})
		}
	}

	stopEntries := []struct {
		name    string
		reflect TemporaryEffect
		npc     bool
		make    func() hooks
	}{
		{"job-10-entry-8", TemporaryReflectAttack, false, statEntries[0].make},
		{"job-12-entry-7", TemporaryReflectAttack, false, statEntries[1].make},
		{"job-14-entry-5", TemporaryReflectDance, false, statEntries[2].make},
		{"npc-job-97-position-0", TemporaryReflectAttack, true, statEntries[3].make},
		{"npc-job-97-position-1", TemporaryReflectAttack, true, statEntries[4].make},
		{"npc-job-98-position-9", TemporaryReflectMagic, true, func() hooks {
			def := NPCJob98Definition("npc-job-98-position-9")
			cat := CallbackCatalog{Entries: map[string]CallbackDefinition{"npc-job-98-position-9": def}}
			op := []CallbackInvocation{{Kind: "entry", EntryID: "npc-job-98-position-9"}}
			return hooks{
				func(s *LifetimeState, d DamageContext, r random.Generator) error {
					d.ActorNPC = true
					f := CallbackContext{TargetContext: d.TargetContext, Damage: &d, Defeat: d.Defeat}
					return def.Validate(s, &f)
				},
				func(s *LifetimeState, d DamageContext, r random.Generator) (int, error) {
					d.ActorNPC = true
					f := CallbackContext{TargetContext: d.TargetContext, Damage: &d, Defeat: d.Defeat}
					err := s.ApplyInvocations(&f, cat, op, r)
					return d.DamageCalls, err
				},
			}
		}},
		{"job-29-entry-2", TemporaryReflectMagic, false, func() hooks {
			return hooks{
				func(s *LifetimeState, d DamageContext, r random.Generator) error {
					c := TimeMixedMagicContext{DamageContext: d}
					return s.ValidateTimeMixedMagic(&c, "job-29-entry-2", r)
				},
				func(s *LifetimeState, d DamageContext, r random.Generator) (int, error) {
					c := TimeMixedMagicContext{DamageContext: d}
					err := s.ApplyTimeMixedMagic(&c, "job-29-entry-2", r)
					return c.DamageCalls, err
				},
			}
		}},
		{"job-29-entry-6", TemporaryReflectMagic, false, func() hooks {
			return hooks{
				func(s *LifetimeState, d DamageContext, r random.Generator) error {
					c := TimeMixedMagicContext{DamageContext: d}
					return s.ValidateTimeMixedMagic(&c, "job-29-entry-6", r)
				},
				func(s *LifetimeState, d DamageContext, r random.Generator) (int, error) {
					c := TimeMixedMagicContext{DamageContext: d}
					err := s.ApplyTimeMixedMagic(&c, "job-29-entry-6", r)
					return c.DamageCalls, err
				},
			}
		}},
		{"job-30-entry-7", TemporaryReflectMagic, false, func() hooks {
			return hooks{
				func(s *LifetimeState, d DamageContext, r random.Generator) error {
					c := TimeMixedMagicContext{DamageContext: d}
					return s.ValidateTimeMixedMagic(&c, "job-30-entry-7", r)
				},
				func(s *LifetimeState, d DamageContext, r random.Generator) (int, error) {
					c := TimeMixedMagicContext{DamageContext: d}
					err := s.ApplyTimeMixedMagic(&c, "job-30-entry-7", r)
					return c.DamageCalls, err
				},
			}
		}},
	}
	for _, tc := range stopEntries {
		t.Run(tc.name+"/fallen-stop", func(t *testing.T) {
			s, d := damageFixture()
			self, enemy := s.actor("self"), s.actor("enemy")
			self.NPC = tc.npc
			self.HP, self.Attack, self.Agility = 1, 500, 200
			self.ItemDefinitionIDs = []string{"item-212"}
			enemy.HP, enemy.MaxHP, enemy.Defense = 500, 500, 0
			enemy.Temporary = tc.reflect
			if tc.npc {
				enemy.Gear = &BattleGearStats{AccessoryID: "item-110"}
			}
			s.Actors = []LifetimeActor{*self, *enemy}
			d.PartyIDs, d.EnemyIDs = []string{"self"}, []string{"enemy"}
			d.GuaranteedHit = true
			d.Defeat = rejectingDefeat(d.TargetContext, denied)
			h := tc.make()
			before := reloadLifetime(t, s)
			rng := &targetRNG{t: t}
			if err := h.validate(&s, d, rng); err != nil {
				t.Fatalf("validation = %v", err)
			}
			if !reflect.DeepEqual(s, before) {
				t.Fatal("validation mutated state")
			}
			rng.done()
			if calls, err := h.apply(&s, d, fixedFloatRNG{0}); err != nil || s.actor("self").HP != 0 || s.actor("enemy").HP <= 0 || calls != 1 {
				t.Fatalf("execution = %v, calls = %d, self.HP = %d, enemy.HP = %d", err, calls, s.actor("self").HP, s.actor("enemy").HP)
			}

			// Fallen actor at entry admits and executes zero hits.
			s, d = damageFixture()
			s.actor("self").NPC = tc.npc
			s.actor("self").HP = 0
			d.GuaranteedHit = true
			d.Defeat = rejectingDefeat(d.TargetContext, denied)
			before = reloadLifetime(t, s)
			if err := h.validate(&s, d, rng); err != nil || !reflect.DeepEqual(s, before) {
				t.Fatalf("fallen entry validation = %v", err)
			}
			rng.done()
			if calls, err := h.apply(&s, d, fixedFloatRNG{0}); err != nil || calls != 0 {
				t.Fatalf("fallen entry execution = %v, calls = %d", err, calls)
			}
		})
	}
}

func TestRosterBarrageCarriesHelperAgilityAndActorDeath(t *testing.T) {
	const id = "job-65-barrage"
	denied := errors.New("defeat reward refused")

	// 1. Confused hit redirected to helper revives/resets helper Agility (10 -> 500), making later hits lethal.
	s, c := rosterFixture()
	helperID := addRosterHelper(t, &s, &c, 65)
	player, helper, enemy := s.actor("player"), s.actor(helperID), s.actor("enemy")
	player.Status = StatusConfusion
	helper.HP, helper.Agility, helper.Defense, helper.BaseStats.Agility = 1, 10, 0, 500
	helper.Temporary = TemporaryRevival
	enemy.HP, enemy.MaxHP, enemy.Defense = 100, 100, 0
	c.GuaranteedHit = true
	c.Defeat = rejectingDefeat(c.TargetContext, denied)
	before := reloadLifetime(t, s)
	rng := &targetRNG{t: t}
	if err := s.ValidateRoster(&c, id, "", rng); !errors.Is(err, denied) {
		t.Fatalf("post-reset validation = %v, want %v", err, denied)
	}
	if _, err := s.ApplyRoster(&c, id, "", rng); !errors.Is(err, denied) || c.DamageCalls != 0 || !reflect.DeepEqual(s, before) {
		t.Fatalf("post-reset rejected execution = %v, calls = %d", err, c.DamageCalls)
	}
	rng.done()

	admitRosterDamage(&s, &c)
	s.actor("player").HP, s.actor("player").MaxHP = 2000, 2000
	// Hit count draw 0 -> 3 hits; each confused non-self hit draws target twice plus damage variance, and TemporaryRevival draws once.
	applyRNG := &targetRNG{t: t, draws: []float64{0, .9, .9, 0, 0, .5, .5, 0, .5, .5, 0}}
	if _, err := s.ApplyRoster(&c, id, "", applyRNG); err != nil || s.actor(helperID).Agility != 500 || s.actor("enemy").HP != 0 || c.DamageCalls < 2 {
		t.Fatalf("post-reset execution = %v, helper AG = %d, enemy HP = %d, calls = %d", err, s.actor(helperID).Agility, s.actor("enemy").HP, c.DamageCalls)
	}
	applyRNG.done()

	// 2. Unspent-revival path on helper retains higher Agility (500) even when reset path lowers it (500 -> 10).
	s, c = rosterFixture()
	helperID = addRosterHelper(t, &s, &c, 65)
	s.actor("player").Status = StatusConfusion
	helper = s.actor(helperID)
	helper.HP, helper.Agility, helper.BaseStats.Agility = 1, 500, 10
	helper.Temporary = TemporaryRevival
	enemy = s.actor("enemy")
	enemy.HP, enemy.MaxHP, enemy.Defense = 900, 900, 0
	c.GuaranteedHit = true
	c.Defeat = rejectingDefeat(c.TargetContext, denied)
	before = reloadLifetime(t, s)
	if err := s.ValidateRoster(&c, id, "", rng); !errors.Is(err, denied) || !reflect.DeepEqual(s, before) {
		t.Fatalf("surviving-revival validation = %v, want %v", err, denied)
	}
	rng.done()

	// Dead helper without revival carries its post-defeat reset Agility (10 -> 500) across mixed living/dead paths while effect actor survives.
	for _, enemyHP := range []int{100, 900} {
		s, c = rosterFixture()
		helperID = addRosterHelper(t, &s, &c, 65)
		s.actor("player").Status = StatusConfusion
		helper = s.actor(helperID)
		helper.HP, helper.Agility, helper.Defense, helper.BaseStats.Agility = 1, 10, 0, 500
		enemy = s.actor("enemy")
		enemy.HP, enemy.MaxHP, enemy.Defense = enemyHP, enemyHP, 0
		c.GuaranteedHit = true
		c.Defeat = nativeDefeatContext(c.TargetContext)
		c.Defeat.Rewards.Validate = func(_ *LifetimeState, _ TargetContext, targetID string) error {
			if targetID == "enemy" {
				return denied
			}
			return nil
		}
		before = reloadLifetime(t, s)
		if err := s.ValidateRoster(&c, id, "", rng); !errors.Is(err, denied) || !reflect.DeepEqual(s, before) {
			t.Fatalf("dead-helper reset validation (enemyHP=%d) = %v, want %v", enemyHP, err, denied)
		}
		if _, err := s.ApplyRoster(&c, id, "", rng); !errors.Is(err, denied) || c.DamageCalls != 0 || !reflect.DeepEqual(s, before) {
			t.Fatalf("dead-helper reset rejected execution (enemyHP=%d) = %v, calls = %d", enemyHP, err, c.DamageCalls)
		}
		rng.done()
	}

	admitRosterDamage(&s, &c)
	s.actor("player").HP, s.actor("player").MaxHP = 2000, 2000
	// Hit count draw 0 -> 3 hits: hit 1 kills helper (.9, .9, 0 -> AG=500, HP=0), hits 2-3 hit enemy (.5, .5, 0 each).
	deadHelperRNG := &targetRNG{t: t, draws: []float64{0, .9, .9, 0, .5, .5, 0, .5, .5, 0}}
	if _, err := s.ApplyRoster(&c, id, "", deadHelperRNG); err != nil || s.actor(helperID).HP != 0 || s.actor(helperID).Agility != 500 || s.actor("enemy").HP != 0 || c.DamageCalls != 3 {
		t.Fatalf("dead-helper execution = %v, helper HP/AG = %d/%d, enemy HP = %d, calls = %d", err, s.actor(helperID).HP, s.actor(helperID).Agility, s.actor("enemy").HP, c.DamageCalls)
	}
	deadHelperRNG.done()

	// 3. Reflected first hit defeating the effect actor stops subsequent hits without triggering second item-212 strike.
	s, c = rosterFixture()
	helperID = addRosterHelper(t, &s, &c, 65)
	player, helper, enemy = s.actor("player"), s.actor(helperID), s.actor("enemy")
	player.HP, player.Attack = 1, 200
	player.ItemDefinitionIDs = []string{"item-212"}
	helper.Agility = 250
	enemy.HP, enemy.MaxHP, enemy.Defense = 500, 500, 0
	enemy.Temporary = TemporaryReflectAttack
	c.GuaranteedHit = true
	c.Defeat = rejectingDefeat(c.TargetContext, denied)
	before = reloadLifetime(t, s)
	if err := s.ValidateRoster(&c, id, "", rng); err != nil || !reflect.DeepEqual(s, before) {
		t.Fatalf("actor-death validation = %v", err)
	}
	rng.done()
	if _, err := s.ApplyRoster(&c, id, "", fixedFloatRNG{0}); err != nil || s.actor("player").HP != 0 || s.actor("enemy").HP <= 0 || c.DamageCalls != 1 {
		t.Fatalf("actor-death execution = %v, player.HP = %d, enemy.HP = %d, calls = %d", err, s.actor("player").HP, s.actor("enemy").HP, c.DamageCalls)
	}

	// 4. Entry guards: fallen helper and already-fallen actor emit zero hits.
	s, c = rosterFixture()
	helperID = addRosterHelper(t, &s, &c, 65)
	s.actor(helperID).HP = 0
	c.GuaranteedHit = true
	c.Defeat = rejectingDefeat(c.TargetContext, denied)
	if err := s.ValidateRoster(&c, id, "", rng); err != nil {
		t.Fatalf("fallen helper validation = %v", err)
	}
	if r, err := s.ApplyRoster(&c, id, "", rng); err != nil || r.Applied || c.DamageCalls != 0 {
		t.Fatalf("fallen helper execution = %+v %v calls=%d", r, err, c.DamageCalls)
	}
	rng.done()

	s, c = rosterFixture()
	helperID = addRosterHelper(t, &s, &c, 65)
	s.actor("player").HP = 0
	s.actor(helperID).HP = 50
	c.GuaranteedHit = true
	c.Defeat = rejectingDefeat(c.TargetContext, denied)
	if err := s.ValidateRoster(&c, id, "", rng); err != nil {
		t.Fatalf("fallen actor validation = %v", err)
	}
	rng.done()
	countRNG := &targetRNG{t: t, draws: []float64{0}}
	if r, err := s.ApplyRoster(&c, id, "", countRNG); err != nil || r.Applied || c.DamageCalls != 0 {
		t.Fatalf("fallen actor execution = %+v %v calls=%d", r, err, c.DamageCalls)
	}
	countRNG.done()
}
