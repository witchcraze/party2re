package battle

import (
	"reflect"
	"testing"
)

func TestNamedFieldCosmicSingleCounterAreaAndAntiReads(t *testing.T) {
	for _, row := range []struct {
		count, area, anti, want int
		draws                   []float64
	}{
		{0, 0, 0, 108, []float64{0}}, {1, 0, 0, 205, []float64{0, 0, 0}}, {1, 1, 0, 108, []float64{0}}, {1, 0, 1, 205, []float64{0, 0, 0}},
	} {
		s, c := namedFieldFixture()
		c.DamageContext.Defeat = c.Death
		s.Fields = LifetimeFields{Default: "cosmic", AntiTurns: row.anti}
		s.actor("enemy").HP = 1000
		c.DamageCalls, c.AreaDamageCalls = row.count, row.area
		rng := &targetRNG{t: t, draws: row.draws}
		if _, err := s.ApplyDamage(&c.DamageContext, dualAgilityEffect("enemy", 100, CategoryMagic, true), rng); err != nil || s.actor("enemy").HP != 1000-row.want || c.DamageCalls != row.count+1 {
			t.Fatal(row, err, s, c)
		}
		rng.done()
	}
}

func TestNamedFieldAntlionIndependentRollsAndZeroSkips(t *testing.T) {
	for _, row := range []struct {
		state, defense float64
		wantState      string
		wantDF         int
	}{
		{0, 0, StatusDofuu, 120}, {0, .5, StatusDofuu, 150}, {1.0 / 3, 0, "", 120}, {1.0 / 3, .5, "", 150},
	} {
		s, c := namedFieldFixture()
		c.Defeat = nativeDefeatContext(c.TargetContext)
		s.actor("enemy").HP = 1000
		s.Fields.Default = "antlion"
		rng := &targetRNG{t: t, draws: []float64{0, row.state, row.defense}}
		if _, err := s.ApplyDamage(&c.DamageContext, dualAgilityEffect("enemy", 100, CategoryMagic, true), rng); err != nil || string(s.actor("self").Status) != row.wantState || s.actor("self").Defense != row.wantDF {
			t.Fatal(row, err, s)
		}
		rng.done()
		if _, err := s.ApplyDamage(&c.DamageContext, dualAgilityEffect("enemy", 0, CategoryMagic, true), &targetRNG{t: t}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestNamedFieldBurnCompleteBodyAndMissingResetGate(t *testing.T) {
	s, c := namedFieldFixture()
	s.actor("enemy").HP, s.actor("enemy").MaxHP = 1000, 1000
	s.actor("dead_enemy").HP, s.actor("dead_enemy").MaxHP = 1000, 1000
	s.actor("ally").HP = 100
	s.actor("self").Jobs.JobID = "job-84"
	c.RequesterIcon = s.actor("self").Icon
	c.RequesterGender = "female"
	want := TargetCursor{Source: "item150", ActorID: "ally"}
	c.Cursor = want
	rng := &targetRNG{t: t, draws: []float64{0, 0}}
	if err := s.ApplyNamedField(&c, "job-84-entry-4", rng); err != nil || s.actor("enemy").HP != 676 || s.actor("ally").HP != 1 || s.actor("self").Tension != 1.7 || s.Fields.Turns != 5 || c.AreaDamageCalls != 1 || s.actor("self").Icon != nativeFormIcon("job-84-ex", "female") {
		t.Fatal(err, s, c)
	}
	if c.Cursor != want || c.Death.Cursor != want {
		t.Fatal(c.Cursor, c.Death.Cursor)
	}
	rng.done()
}

func TestNamedFieldGraveDefeatCursor(t *testing.T) {
	s, roster := rosterFixture()
	addRosterHelper(t, &s, &roster, 64)
	a := s.actor("enemy")
	a.Attack, a.BaseStats.Attack, a.Agility = 100, 100, 100
	victim := a.Clone()
	victim.ID, victim.HP = "victim", 1
	victim.Gear.AccessoryID = "item-159"
	victim.ItemDefinitionIDs = []string{"item-159"}
	s.Actors = append(s.Actors, victim)
	roster.EnemyIDs = append(roster.EnemyIDs, victim.ID)
	c := NamedFieldContext{DamageContext: roster.DamageContext, Arguments: []string{"enemy"}, Death: nativeDefeatContext(roster.TargetContext)}
	c.GuaranteedHit = true
	rng := &playerOperationRNG{values: []float64{0, 0}}
	if err := s.ApplyNamedField(&c, "job-64-grave", rng); err != nil {
		t.Fatal(err)
	}
	want := TargetCursor{Source: "item159", ActorID: victim.ID}
	if s.actor(victim.ID).HP > 0 || c.Cursor != want || c.Death.Cursor != want || c.Defeat != nil || c.shareCursor {
		t.Fatal(s.actor(victim.ID).HP, c.Cursor, c.Death.Cursor, c.Defeat, c.shareCursor)
	}
}

func TestNamedFieldGraveCompletePossessionBody(t *testing.T) {
	s, roster := rosterFixture()
	addRosterHelper(t, &s, &roster, 64)
	s.actor("enemy").Attack, s.actor("enemy").Agility = 100, 100
	s.actor("enemy").BaseStats.Attack = 100
	s.actor("enemy").HP = 10000
	c := NamedFieldContext{DamageContext: roster.DamageContext, Arguments: []string{"enemy"}, Death: nativeDefeatContext(roster.TargetContext)}
	// Field, independent branch, then for each normal helper: roster target,
	// critical check, hit and evasion checks, damage roll.
	rng := &targetRNG{t: t, draws: []float64{0, 0, 0, .5, 0, 0, .5, 0, 0, .5, 0, 0, .5, 0}}
	if err := s.ApplyNamedField(&c, "job-64-grave", rng); err != nil || s.Fields.Temporary != "grave" || s.Fields.Turns != 6 || c.ActorID != "player" || c.DamageCalls != 2 || s.actor("enemy").Status != StatusConfusion {
		t.Fatal(err, s, c)
	}
	rng.done()
}

// A possession without a target strikes twice as a blank name: the struck
// member's reaction shows, but a powerless attack changes nobody.
func TestNamedFieldGraveWithoutTarget(t *testing.T) {
	s, roster := rosterFixture()
	addRosterHelper(t, &s, &roster, 64)
	struck := s.actor("enemy").Clone()
	struck.ID, struck.Temporary = "struck", TemporaryReflectAttack
	s.actor("enemy").HP = 0
	s.Actors = append(s.Actors, struck)
	roster.EnemyIDs = append(roster.EnemyIDs, struck.ID)
	c := NamedFieldContext{DamageContext: roster.DamageContext, Arguments: []string{"enemy"}, Death: nativeDefeatContext(roster.TargetContext)}
	before := s.callbackCopy()
	// Field, independent branch, then one enemy pick for each strike.
	rng := &targetRNG{t: t, draws: []float64{0, 0, .9, 0}}
	if err := s.ApplyNamedField(&c, "job-64-grave", rng); err != nil || c.ActorID != "player" || c.DamageCalls != 0 || !reflect.DeepEqual(before.Actors, s.Actors) {
		t.Fatal(err, c, s.Actors)
	}
	rng.done()
	var kinds []NarrationKind
	for _, n := range s.TakeNarration() {
		kinds = append(kinds, n.Kind)
	}
	if want := []NarrationKind{NarrateGhostFlood, NarrateHaunted, NarrateReflect, NarrateStatus}; !reflect.DeepEqual(kinds, want) {
		t.Fatal(kinds)
	}
}
