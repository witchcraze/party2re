package skill

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"

	battle "github.com/witchcraze/party2re/internal/core/battle"
)

// npc50xFixture is a full-health NPC with round stats facing two 2000-HP players.
func npc50xFixture(t *testing.T) (battle.LifetimeState, battle.CallbackContext, BattleDefinitions) {
	t.Helper()
	s, f, d := npc408Fixture(t)
	for i := range s.Actors {
		a := &s.Actors[i]
		a.Attack, a.Defense, a.Agility = 100, 60, 40
		a.BaseStats = battle.BattleBaseStats{Attack: 100, Defense: 60, Agility: 40}
		a.Hit, a.Tension = 95, 1
	}
	s.Actors[0].HP, s.Actors[0].MaxHP, s.Actors[0].MP, s.Actors[0].MaxMP = 1000, 1000, 100, 100
	f.Damage.GuaranteedHit = false
	return s, f, d
}

// A physical hit lands on hit draw 0 and evasion draw .5, then rolls 0.9.
var npcHit = []float64{0, .5, 0}

func npcDraws(parts ...[]float64) []float64 { return slices.Concat(parts...) }

// ff97fc5:party2/lib/_skill.cgi:7414–7422,8375–8439,8735–8794.
func TestNPC50xPoolsKeepSourceOrderSPAndMP(t *testing.T) {
	for _, row := range []struct {
		job    string
		sp, mp int
		costs  []int
	}{
		{"job-100", 0, 98, nil},
		{"job-100", 0, 99, []int{99, 99}},
		{"job-501", 9, 100, nil},
		{"job-501", 10, 100, []int{33}},
		{"job-501", 150, 100, []int{33, 22, 40, 26}},
		{"job-501", 200, 66, []int{33, 22, 40, 26}},
		{"job-501", 200, 67, []int{33, 22, 40, 26, 67}},
		{"job-502", 49, 100, []int{16}},
		{"job-502", 100, 100, []int{16, 24, 22}},
		{"job-505", 0, 29, nil},
		{"job-505", 0, 30, []int{30}},
		{"job-505", 0, 66, []int{40, 43, 30}},
		{"job-505", 0, 99, []int{40, 43, 99, 67, 30}},
		{"job-506", 0, 0, []int{0, 0}},
		{"job-507", 0, 0, []int{0, 0, 0, 0}},
	} {
		s, f, d := npc50xFixture(t)
		a := &s.Actors[0]
		a.Jobs.JobID, a.Jobs.SP, a.MP = row.job, row.sp, row.mp
		choices, err := d.NPCChoices(&s, &f, NPCDefaultSeed(), noArithmeticDraws{t})
		if err != nil {
			t.Fatal(row, err)
		}
		var costs []int
		for _, choice := range choices {
			if choice.ID != "npc-normal-attack" {
				costs = append(costs, choice.MPCost)
			}
		}
		if !slices.Equal(costs, row.costs) {
			t.Fatalf("%+v: costs %v", row, costs)
		}
	}
}

func TestNPC50xStrikesAndAreas(t *testing.T) {
	for _, row := range []struct {
		id    string
		draws []float64
		want  [2]int // damage to the first and second player
	}{
		{"npc-job-501-position-0", []float64{0, 0}, [2]int{225, 0}},                                                                    // 250 × 0.9
		{"npc-job-501-position-3", npcDraws([]float64{.5}, npcHit), [2]int{0, 73}},                                                     // (200 × 0.5 − 60 × 0.3) × 0.9
		{"npc-job-501-position-4", []float64{0, 0}, [2]int{378, 321}},                                                                  // 420, then × 0.85
		{"npc-job-502-position-0", npcDraws([]float64{0}, npcHit), [2]int{135, 0}},                                                     // 150 × 0.9
		{"npc-job-506-position-0", npcDraws(npcHit, npcHit), [2]int{64, 52}},                                                           // (180 × 0.5 − 18) × 0.9
		{"npc-job-507-position-2", npcDraws(npcHit, npcHit), [2]int{43, 36}},                                                           // 60 × 0.8 × 0.9
		{"npc-job-100-position-1", npcDraws([]float64{0}, npcHit), [2]int{599, 0}},                                                     // 666 × 0.9
		{"npc-job-502-position-2", npcDraws([]float64{0, 0}, npcHit, npcHit, []float64{.5}, npcHit, npcHit), [2]int{54 + 81, 45 + 68}}, // 60, then 90
	} {
		t.Run(row.id, func(t *testing.T) {
			s, f, d := npc50xFixture(t)
			executeNPC408(t, &s, &f, d, row.id, row.draws...)
			if got := [2]int{2000 - s.Actors[1].HP, 2000 - s.Actors[3].HP}; got != row.want {
				t.Fatalf("damage %v, want %v", got, row.want)
			}
			wantTmp := battle.TemporaryEffect("")
			if row.id == "npc-job-502-position-0" {
				wantTmp = battle.TemporaryDouble
			}
			if s.Actors[0].Temporary != wantTmp {
				t.Fatalf("temporary %q", s.Actors[0].Temporary)
			}
			if row.id == "npc-job-506-position-0" && (s.Actors[1].Defense != 48 || s.Actors[3].Defense != 48) {
				t.Fatalf("defense %d/%d", s.Actors[1].Defense, s.Actors[3].Defense)
			}
		})
	}
}

func TestNPC100GrudgeUsesRequesterKills(t *testing.T) {
	for _, row := range []struct {
		kills, damage int
		draws         []float64
	}{{500, 45, npcDraws([]float64{0}, npcHit)}, {0, 0, []float64{0}}} {
		s, f, _ := npc50xFixture(t)
		var d BattleDefinitions
		d.RegisterNPCCallbacks(PlayerCallbackContexts{RequesterKills: row.kills}, &f)
		executeNPC408(t, &s, &f, d, "npc-job-100-position-0", row.draws...)
		if got := 2000 - s.Actors[1].HP; got != row.damage {
			t.Fatalf("%d kills dealt %d, want %d", row.kills, got, row.damage)
		}
	}
}

func TestNPC501ChargeAndBarrier(t *testing.T) {
	for _, row := range []struct {
		draw, tension float64
	}{{.49, 1.7}, {.5, 1}} {
		s, f, d := npc50xFixture(t)
		executeNPC408(t, &s, &f, d, "npc-job-501-position-1", row.draw)
		if a := s.Actors[0]; a.Attack != 150 || a.Tension != row.tension {
			t.Fatalf("draw %v: attack %d tension %v", row.draw, a.Attack, a.Tension)
		}
	}
	s, f, d := npc50xFixture(t)
	executeNPC408(t, &s, &f, d, "npc-job-501-position-2")
	if a := s.Actors[0]; a.Extended != battle.ExtendedInterception || a.ExtendedTurns != 3 || a.Temporary != battle.TemporaryDefense {
		t.Fatalf("barrier %q %d %q", a.Extended, a.ExtendedTurns, a.Temporary)
	}
}

// Each chase hit draws its own 30 + rand(30). The recoil is int(hits × 7.5% of
// MaxHP + 1) and the paralysis is unconditional. A fallen pick leaves an empty
// record, which ends the chase after one hit on a fresh random target.
func TestNPC502ChaseStopsWhenItsPickFalls(t *testing.T) {
	hit := npcDraws([]float64{0}, npcHit) // 30 × 0.9 = 27
	for _, row := range []struct {
		name       string
		hp         int
		draws      []float64
		victims    [2]int
		hpAfterUse int
	}{
		{"survives ten hits", 2000, npcDraws([]float64{0}, hit, hit, hit, hit, hit, hit, hit, hit, hit, hit), [2]int{2000 - 270, 2000}, 1000 - 751},
		{"falls on the second hit", 50, npcDraws([]float64{0}, hit, hit), [2]int{0, 2000}, 1000 - 151},
		{"fallen pick", 0, npcDraws([]float64{0, 0, .5}, npcHit), [2]int{0, 2000 - 27}, 1000 - 76},
	} {
		t.Run(row.name, func(t *testing.T) {
			s, f, d := npc50xFixture(t)
			s.Actors[1].HP = row.hp
			executeNPC408(t, &s, &f, d, "npc-job-502-position-1", row.draws...)
			if got := [2]int{s.Actors[1].HP, s.Actors[3].HP}; got != row.victims || s.Actors[0].HP != row.hpAfterUse || s.Actors[0].Status != battle.StatusParalyze {
				t.Fatalf("victims %v actor HP %d status %q", got, s.Actors[0].HP, s.Actors[0].Status)
			}
		})
	}
}

func TestNPC506StanceClearsEveryTemporary(t *testing.T) {
	for _, row := range []struct{ hit, want int }{{75, 78}, {98, 100}, {150, 100}} {
		s, f, d := npc50xFixture(t)
		s.Actors[0].HP, s.Actors[0].Hit = 500, row.hit
		for i := range s.Actors {
			s.Actors[i].Temporary = battle.TemporaryDefense
		}
		draws := make([]float64, len(f.PartyIDs)) // one healing roll each
		executeNPC408(t, &s, &f, d, "npc-job-506-position-1", draws...)
		a := s.Actors[0]
		if a.Hit != row.want || a.Attack != 115 || a.HP != 545 { // 1000 × 0.05 × 0.9
			t.Fatalf("hit %d attack %d HP %d", a.Hit, a.Attack, a.HP)
		}
		for _, a := range s.Actors {
			if a.Temporary != "" {
				t.Fatalf("%s kept %q", a.ID, a.Temporary)
			}
		}
	}
}

func TestNPC507SupportBodies(t *testing.T) {
	// The seal ignores the HP immunity that stops the attack-down.
	s, f, d := npc50xFixture(t)
	s.Actors[3].HP, s.Actors[3].Status = 900, battle.StatusPoison
	executeNPC408(t, &s, &f, d, "npc-job-507-position-0", 0)
	if s.Actors[1].Attack != 100 || s.Actors[3].Attack != 80 || s.Actors[1].Status != battle.StatusMagicSeal || s.Actors[3].Status != battle.StatusMagicSeal {
		t.Fatalf("jamming %+v %+v", s.Actors[1], s.Actors[3])
	}
	s, f, d = npc50xFixture(t)
	executeNPC408(t, &s, &f, d, "npc-job-507-position-0", .75)
	if s.Actors[1].Hit != 76 || s.Actors[3].Hit != 76 { // 95 − int(95 × 0.2)
		t.Fatalf("hit %d/%d", s.Actors[1].Hit, s.Actors[3].Hit)
	}

	s, f, d = npc50xFixture(t)
	executeNPC408(t, &s, &f, d, "npc-job-507-position-1", 0)
	if a := s.Actors[0]; f.PartyIDs[0] != a.ID || a.Defense != 150 || a.Temporary != battle.TemporaryOneHitDefense {
		t.Fatalf("shield %+v", a)
	}

	s, f, d = npc50xFixture(t)
	s.Actors[0].HP = 500
	executeNPC408(t, &s, &f, d, "npc-job-507-position-3", 0, 0)
	if s.Actors[0].HP != 590 {
		t.Fatalf("repair HP %d", s.Actors[0].HP)
	}
}

// Every hit a body can reach is admitted before any draw: each HP is survivable
// by the body's first hit but not by its last, whose reset is unsupported.
func TestNPC50xLethalUnsupportedDefeatRejectsWholeBody(t *testing.T) {
	for id, hp := range map[string]int{
		"npc-job-100-position-1": 600,
		"npc-job-501-position-0": 250,
		"npc-job-501-position-3": 80,
		"npc-job-501-position-4": 400,
		"npc-job-502-position-0": 150,
		"npc-job-502-position-1": 400, // ten hits of up to 72
		"npc-job-502-position-2": 300, // three areas of up to 144
		"npc-job-506-position-0": 70,
		"npc-job-507-position-2": 50,
	} {
		t.Run(id, func(t *testing.T) {
			s, f, d := npc50xFixture(t)
			s.Actors[1].HP, s.Actors[1].Gear.AccessoryID = hp, "item-110"
			before, _ := json.Marshal(s)
			op := battle.CallbackInvocation{Kind: "entry", EntryID: id}
			if err := s.ApplyInvocations(&f, d.Invocations, []battle.CallbackInvocation{op}, noArithmeticDraws{t}); !errors.Is(err, battle.ErrUnsupportedEffect) {
				t.Fatal(err)
			}
			after, _ := json.Marshal(s)
			if string(after) != string(before) || f.Damage.DamageCalls != 0 || f.Damage.AreaDamageCalls != 0 {
				t.Fatal("rejection changed state or counters")
			}
			s.Actors[1].HP = 2000
			if err := d.Invocations.Entries[id].Validate(&s, &f); err != nil {
				t.Fatal("survivable body rejected", err)
			}
		})
	}
}

// Confused under the special boss field, both checks can keep an absent name:
// the shield shows on a blank name and the repair heals nobody.
func TestNPC507SupportWithoutTarget(t *testing.T) {
	for id, want := range map[string][]battle.NarrationKind{
		"npc-job-507-position-1": {battle.NarrateShield}, "npc-job-507-position-3": nil,
	} {
		s, f, d := npc50xFixture(t)
		s.SpecialBossField, s.Actors[0].Status = true, battle.StatusConfusion
		before := make([]battle.LifetimeActor, len(s.Actors))
		for i := range s.Actors {
			before[i] = s.Actors[i].Clone()
		}
		executeNPC408(t, &s, &f, d, id, .34, .34)
		var got []battle.NarrationKind
		for _, n := range s.TakeNarration() {
			if n.Target != "" {
				t.Error(id, n)
			}
			got = append(got, n.Kind)
		}
		if !slices.Equal(got, want) || !reflect.DeepEqual(before, s.Actors) {
			t.Errorf("%s: %v\n%+v\n%+v", id, got, before, s.Actors)
		}
	}
}
