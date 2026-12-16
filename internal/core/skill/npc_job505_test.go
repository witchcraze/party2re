package skill

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	battle "github.com/witchcraze/party2re/internal/core/battle"
)

// Item 144 boosts both damage and hit reduction by 30% (_skill.cgi:10124–10129).
func TestNPC505Attacks(t *testing.T) {
	s, f, d := npc50xFixture(t)
	s.Actors[0].ItemDefinitionIDs = []string{"item-144"}
	executeNPC408(t, &s, &f, d, "npc-job-505-position-1", 0, 0)
	for _, i := range []int{1, 3} {
		if a := s.Actors[i]; a.HP != 1813 || a.Hit != 71 {
			t.Fatal(a)
		}
	}
	for _, count := range []int{4, 5} {
		s, f, d = npc50xFixture(t)
		draws := make([]float64, 1+2*count)
		draws[0] = float64(count-4) * .5
		executeNPC408(t, &s, &f, d, "npc-job-505-position-2", draws...)
		if s.Actors[1].HP != 2000-63*count || s.Actors[3].HP != 2000-53*count {
			t.Fatalf("%d waves: %d, %d", count, s.Actors[1].HP, s.Actors[3].HP)
		}
	}

	s, f, d = npc50xFixture(t)
	f.Damage.GuaranteedHit = true
	s.Actors[1].Status = battle.StatusPoison
	executeNPC408(t, &s, &f, d, "npc-job-505-position-3", 0, 0, .5, .9, 0, .49, .9, 0, .49)
	if s.Actors[1].HP != 1937 || s.Actors[1].Status != battle.StatusMagicSeal || s.Actors[3].HP != 1874 || s.Actors[3].Status != "" {
		t.Fatal(s.Actors)
	}
	if facts := s.TakeNarration(); len(facts) != 4 || facts[1].Kind != battle.NarrateStatusBecame || facts[1].Status != battle.StatusMagicSeal {
		t.Fatal(facts)
	}
}

func TestNPC505WholeBodyAdmission(t *testing.T) {
	for _, row := range []struct {
		id     string
		hp     int
		reject bool
	}{
		{"npc-job-505-position-0", 1, false},
		{"npc-job-505-position-1", 180, true},
		{"npc-job-505-position-2", 400, true}, // fifth wave
		{"npc-job-505-position-3", 230, true}, // third hit
		{"npc-job-505-position-4", 235, true}, // possible death, no roster
		{"npc-job-505-position-4", 241, false},
	} {
		s, f, d := npc50xFixture(t)
		s.Actors[1].HP = row.hp
		if row.id != "npc-job-505-position-4" {
			s.Actors[1].Gear.AccessoryID = "item-110"
		}
		f.Defeat = nativeDefeatContext(f.TargetContext)
		before, _ := json.Marshal(s)
		err := d.Invocations.Entries[row.id].Validate(&s, &f)
		after, _ := json.Marshal(s)
		if row.reject != errors.Is(err, battle.ErrUnsupportedEffect) || (!row.reject && err != nil) || string(before) != string(after) || f.Damage.DamageCalls != 0 {
			t.Fatalf("%+v: %v", row, err)
		}
	}
}

func TestNPC505CurseBeforeAction(t *testing.T) {
	s, f, d := npc50xFixture(t)
	executeNPC408(t, &s, &f, d, "npc-job-505-position-0")
	if s.Actors[0].Curse != 3 {
		t.Fatal(s.Actors[0])
	}
	s.TakeNarration()
	s.Actors[0].Jobs.JobID = "starter"
	s.Actors[1].HP = 100
	s.Actors[3].Temporary = battle.TemporaryOneHitDefense
	f.Damage.GuaranteedHit = true
	op := battle.NPCOperation{Damage: *f.Damage, Defeat: nativeDefeatContext(f.TargetContext)}
	got, err := ApplyNPCOperation(&s, op, NPCDefaultSeed(), registerNPCFixture, lowDraws{})
	if err != nil || !got.NormalAction || s.Actors[0].Curse != 0 || !slices.Equal(got.Target.EnemyIDs, []string{"second"}) ||
		!slices.Equal(got.Target.MemberOnlyIDs, []string{"enemy"}) || len(got.Defeats) != 1 || s.Actors[3].HP >= 2000-306*2 {
		t.Fatal(got, s.Actors, err)
	}
	facts := s.TakeNarration()
	if facts[0].Kind != battle.NarrateCurseReleased || facts[1].Amount != 360 || !slices.ContainsFunc(facts, func(n battle.Narration) bool { return n.Kind == battle.NarrateCurseEnded }) {
		t.Fatal(facts)
	}
}

func TestNPC505CurseWipeAndRejection(t *testing.T) {
	s, op := runNPCFixture(t)
	s.Actors[0].Curse, s.Actors[0].Jobs.JobID = 2, "job-999"
	s.Actors[1].HP, s.Actors[1].Temporary = 10, battle.TemporaryOneHitDefense
	s.Actors[1].Gear.AccessoryID = "item-110"
	op.Defeat = nativeDefeatContext(op.Damage.TargetContext)
	before, _ := json.Marshal(s)
	_, err := ApplyNPCOperation(&s, op, NPCDefaultSeed(), registerNPCFixture, noArithmeticDraws{t})
	after, _ := json.Marshal(s)
	if !errors.Is(err, battle.ErrUnsupportedEffect) || string(before) != string(after) {
		t.Fatal(err, s.Actors)
	}
	s.Actors[1].Gear.AccessoryID = ""
	got, err := ApplyNPCOperation(&s, op, NPCDefaultSeed(), registerNPCFixture, lowDraws{})
	if err != nil || got.NormalAction || len(got.Target.EnemyIDs) != 0 || len(got.Defeats) != 1 || s.Actors[0].Curse != 0 {
		t.Fatal(got, s.Actors, err)
	}
}

func TestNPC505SpecterReloadAndAbsorption(t *testing.T) {
	s, f, _ := npc50xFixture(t)
	s.Actors[0].Abilities = []string{"pharaoh"}
	s.Actors[0].HP, s.Actors[0].Status = 100, battle.StatusSabaku
	s.Actors[1].HP, s.Actors[1].MaxMP, s.Actors[1].Attack, s.Actors[1].Icon = 180, 80, 7, "hero"
	f.Damage.RequesterLevel = new(40)
	f.Defeat = nativeDefeatContext(f.TargetContext)
	var d BattleDefinitions
	d.RegisterNPCCallbacks(PlayerCallbackContexts{Roster: &battle.RosterContext{}}, &f)
	executeNPC408(t, &s, &f, d, "npc-job-505-position-4", 0, 0, .999, 0, 0, 0, 0, 0)
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var saved battle.LifetimeState
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	if len(saved.Actors) != 5 || len(f.PartyIDs) != 3 || saved.Actors[3].HP != 1847 {
		t.Fatal(saved.Actors, f.PartyIDs)
	}
	sp := saved.Actors[4]
	if !sp.NPC || sp.Name != "霊魂Z" || sp.Icon != "hero" || sp.HP != 9 || sp.MP != 72 || sp.Attack != 270 || sp.Defense != 162 || sp.Agility != 108 ||
		!slices.Equal(sp.Abilities, []string{"specter"}) || sp.ExperienceReward != 20 || sp.GoldReward != 10 {
		t.Fatal(sp)
	}
	op := battle.NPCOperation{Damage: *f.Damage, Defeat: f.Defeat}
	op.Damage.ActorID, op.Damage.PartyIDs = sp.ID, f.PartyIDs
	op.Damage.EnemyIDs, op.Damage.MemberOnlyIDs = []string{"second"}, []string{"enemy"}
	op.Damage.GuaranteedHit = true
	got, err := ApplyNPCOperation(&saved, op, NPCDefaultSeed(), registerNPCFixture, lowDraws{})
	a := saved.Actors[0]
	if err != nil || !got.NormalAction || saved.Actors[3].HP >= 1847 || saved.Actors[4].HP != 0 || a.Status != "" || a.Attack != 200 || a.HP != 730 ||
		len(got.Defeats) != 1 || got.Defeats[0].TargetID != sp.ID {
		t.Fatal(got, saved.Actors, err)
	}
	s.TakeNarration()
	s.Actors[0].HP = 0
	noDefeat := op
	noDefeat.Defeat = nil
	if _, err := ApplyNPCOperation(&s, noDefeat, NPCDefaultSeed(), registerNPCFixture, noArithmeticDraws{t}); !errors.Is(err, battle.ErrUnsupportedEffect) || s.Actors[0].Status != battle.StatusSabaku || s.Actors[4].HP != 9 {
		t.Fatal(err, s.Actors)
	}
	got, err = ApplyNPCOperation(&s, op, NPCDefaultSeed(), registerNPCFixture, lowDraws{})
	a = s.Actors[0]
	facts := s.TakeNarration()
	if err != nil || !got.NormalAction || s.Actors[3].HP >= 1847 || a.HP != 0 || a.Status != "" || a.Attack != 100 ||
		s.Actors[4].HP != 0 || s.Actors[4].Attack != 270 || len(got.Defeats) != 1 || got.Defeats[0].TargetID != sp.ID ||
		!slices.ContainsFunc(facts, func(n battle.Narration) bool {
			return n.Kind == battle.NarrateSpecterAbsorbed && n.Actor == sp.ID && n.Target == a.ID
		}) ||
		!slices.ContainsFunc(facts, func(n battle.Narration) bool {
			return n.Kind == battle.NarrateStatUp && n.Target == sp.ID && n.Stat == battle.StatAttack && n.Amount == 270
		}) ||
		!slices.ContainsFunc(facts, func(n battle.Narration) bool {
			return n.Kind == battle.NarrateHealed && n.Target == sp.ID && n.Stat == battle.StatHP && n.Amount == 630
		}) {
		t.Fatal(got, s.Actors, facts, err)
	}
}

func TestNPC505CurseAdmitsFollowingActionBeforeDrawing(t *testing.T) {
	s, op := runNPCFixture(t)
	s.Actors[0].Curse = 1
	s.Actors[1].HP, s.Actors[1].Temporary = 10, battle.TemporaryOneHitDefense
	s.Actors[1].Gear.AccessoryID = "item-110"
	// The curse consumes the guard, exposing the lethal normal attack.
	_, err := ApplyNPCOperation(&s, op, NPCDefaultSeed(), registerNPCFixture, noArithmeticDraws{t})
	if !errors.Is(err, battle.ErrUnsupportedEffect) || s.Actors[0].Curse != 1 || s.Actors[1].Temporary != battle.TemporaryOneHitDefense || len(s.TakeNarration()) != 0 {
		t.Fatal(err, s.Actors)
	}
}

func TestNPC505SpecterTailAfterSleep(t *testing.T) {
	s, op := runNPCFixture(t)
	s.Actors[0].Abilities, s.Actors[0].Status = []string{"specter"}, battle.StatusSleep
	s.Actors[2].Abilities = []string{"pharaoh"}
	s.Actors[2].Status = battle.StatusPoison
	op.Defeat = nil
	if _, err := ApplyNPCOperation(&s, op, NPCDefaultSeed(), registerNPCFixture, noArithmeticDraws{t}); !errors.Is(err, battle.ErrUnsupportedEffect) || s.Actors[2].Status != battle.StatusPoison {
		t.Fatal(err, s.Actors)
	}
	op.Defeat = nativeDefeatContext(op.Damage.TargetContext)
	got, err := ApplyNPCOperation(&s, op, NPCDefaultSeed(), registerNPCFixture, highDraws{})
	if err != nil || got.NormalAction || s.Actors[0].HP != 0 || s.Actors[2].Status != "" || !s.HasNarration(battle.NarrateSpecterAbsorbed) {
		t.Fatal(err, got, s.Actors)
	}
}

func TestNPC505NecromancyRevivalAndNameCollision(t *testing.T) {
	for _, revive := range []bool{true, false} {
		s, f, _ := npc50xFixture(t)
		s.Actors[1].HP, s.Actors[3].HP = 1, 1
		s.Actors[3].BaseStats.Attack = 50
		if revive {
			s.Actors[3].Temporary = battle.TemporaryRevival
		}
		f.Damage.RequesterLevel = new(40)
		f.Defeat = nativeDefeatContext(f.TargetContext)
		var d BattleDefinitions
		d.RegisterNPCCallbacks(PlayerCallbackContexts{Roster: &battle.RosterContext{}}, &f)
		entry := battle.CallbackInvocation{Kind: "entry", EntryID: "npc-job-505-position-4"}
		if err := s.ApplyInvocations(&f, d.Invocations, []battle.CallbackInvocation{entry}, lowDraws{}); err != nil {
			t.Fatal(err)
		}
		wantAttack := 135 // Both letters are A. The second summon overwrites the first.
		if revive {
			wantAttack = 270
		}
		if len(s.Actors) != 5 || len(f.PartyIDs) != 3 || s.Actors[4].Attack != wantAttack || (s.Actors[3].HP > 0) != revive {
			t.Fatal(revive, s.Actors)
		}
	}
}

func TestNPC505CurseCasterDeathStillActs(t *testing.T) {
	setup := func(jobID string) (battle.LifetimeState, battle.NPCOperation) {
		s, f, _ := npc50xFixture(t)
		s.Actors[0].Abilities = []string{"pharaoh"}
		s.Actors[0].Curse = 1
		s.Actors[0].HP, s.Actors[0].MP, s.Actors[0].MaxMP = 50, 25, 100
		s.Actors[0].Jobs.JobID = jobID
		s.Actors[1].HP, s.Actors[1].Attack = 100, 200
		s.Actors[1].ItemDefinitionIDs = []string{"item-212"}
		s.Actors[2].HP = 0
		f.Damage.GuaranteedHit = true
		return s, battle.NPCOperation{Damage: *f.Damage, Defeat: nativeDefeatContext(f.TargetContext)}
	}

	// Preflight must still validate the post-curse continuation when curse-phase item-212 fells the caster.
	s, op := setup("job-999")
	before, _ := json.Marshal(s)
	_, err := ApplyNPCOperation(&s, op, NPCDefaultSeed(), registerNPCFixture, noArithmeticDraws{t})
	after, _ := json.Marshal(s)
	if !errors.Is(err, battle.ErrUnsupportedEffect) || string(before) != string(after) {
		t.Fatalf("preflight: err=%v actors=%+v", err, s.Actors)
	}

	// Matching _npc_action.cgi:137, the caster still executes &npc_action while @enemys >= 1.
	s, op = setup("starter")
	got, err := ApplyNPCOperation(&s, op, NPCDefaultSeed(), registerNPCFixture, lowDraws{})
	if err != nil || !got.NormalAction || got.Choice.ID != "npc-normal-attack" || s.Actors[0].HP != 0 || s.Actors[0].Curse != 0 ||
		!slices.Equal(got.Target.EnemyIDs, []string{"second"}) ||
		!slices.Equal(got.Target.MemberOnlyIDs, []string{"enemy"}) ||
		len(got.Defeats) != 2 || got.Defeats[0].TargetID != "enemy" || got.Defeats[1].TargetID != "self" ||
		s.Actors[3].HP >= 2000 {
		t.Fatalf("post-curse: err=%v got=%+v actors=%+v", err, got, s.Actors)
	}
}
