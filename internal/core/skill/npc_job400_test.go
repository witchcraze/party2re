package skill

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	battle "github.com/witchcraze/party2re/internal/core/battle"
)

// ff97fc5:party2/lib/_skill.cgi:7535–7638.
func TestNPC400PoolKeepsSourceOrderSPAndMP(t *testing.T) {
	for _, row := range []struct {
		sp, mp int
		costs  []int
	}{
		{0, 41, nil},
		{0, 42, []int{42}},
		{99, 150, []int{42, 44, 48}},
		{100, 149, []int{42, 44, 48, 64, 80}},
		{100, 150, []int{42, 44, 48, 64, 150, 80}},
	} {
		for _, jobs := range []battle.BattleJobs{
			{JobID: "job-400", SP: row.sp, OldJobID: "starter"},
			{JobID: "starter", OldJobID: "job-400", OldSP: row.sp},
		} {
			s, f, d := npc50xFixture(t)
			s.Actors[0].Jobs, s.Actors[0].MP = jobs, row.mp
			choices, err := d.NPCChoices(&s, &f, NPCDefaultSeed(), noArithmeticDraws{t})
			if err != nil {
				t.Fatal(jobs, err)
			}
			var costs []int
			for _, choice := range choices {
				if slices.ContainsFunc(battle.NPCJobEntries(400), func(e battle.CallbackEntry) bool { return e.ID == choice.ID }) {
					costs = append(costs, choice.MPCost)
				}
			}
			if !slices.Equal(costs, row.costs) {
				t.Fatalf("%+v MP %d: costs %v, want %v", jobs, row.mp, costs, row.costs)
			}
		}
	}
}

// The scythe's 54 is 100 × 0.6 × 0.9. Attack gains the requested drain, even
// past the MP floor; a fallen pick leaves one unaimed hit without a drain.
func TestNPC400ScytheBypassesTemporaryAndDrains(t *testing.T) {
	for _, row := range []struct {
		name          string
		hp, mp, maxMP int
		temporary     battle.TemporaryEffect
		draws         []float64
		wantHP        [2]int
		wantMP        int
		wantAttack    int
		wantTemporary battle.TemporaryEffect
	}{
		{"guard", 2000, 100, 100, battle.TemporaryOneHitDefense, []float64{0, 0}, [2]int{1946, 2000}, 90, 110, battle.TemporaryOneHitDefense},
		{"large drain is rolled", 2000, 2000, 2000, "", []float64{0, 0, .5}, [2]int{1946, 2000}, 1875, 225, ""},
		{"floored drain", 2000, 21, 100, "", []float64{0, 0}, [2]int{1946, 2000}, 20, 102, ""},
		{"revival does not trigger", 50, 100, 100, battle.TemporaryRevival, []float64{0, 0}, [2]int{0, 2000}, 100, 100, ""},
		{"fallen pick", 0, 100, 100, "", []float64{0, .5, 0}, [2]int{0, 1946}, 100, 100, ""},
	} {
		t.Run(row.name, func(t *testing.T) {
			s, f, d := npc50xFixture(t)
			for _, i := range []int{1, 3} {
				s.Actors[i].MP, s.Actors[i].MaxMP = row.mp, row.maxMP
			}
			s.Actors[1].HP, s.Actors[1].Temporary = row.hp, row.temporary
			executeNPC408(t, &s, &f, d, "npc-job-400-position-0", row.draws...)
			a, b := s.Actors[1], s.Actors[3]
			if [2]int{a.HP, b.HP} != row.wantHP || a.MP != row.wantMP || b.MP != row.mp || s.Actors[0].Attack != row.wantAttack || a.Temporary != row.wantTemporary {
				t.Fatalf("HP %d/%d MP %d/%d attack %d temporary %q", a.HP, b.HP, a.MP, b.MP, s.Actors[0].Attack, a.Temporary)
			}
		})
	}
}

func TestNPC400CrossTensionFollowsRecipients(t *testing.T) {
	miss := []float64{0, .99}
	first, second := npcDraws([]float64{0}, npcHit), npcDraws([]float64{.5}, npcHit)
	for _, row := range []struct {
		name    string
		draws   []float64
		damage  [2]int // 46 = (140 × 0.5 − 60 × 0.3) × 0.9
		tension float64
	}{
		{"same recipient", npcDraws(first, first), [2]int{92, 0}, 3},
		{"different recipients", npcDraws(first, second), [2]int{46, 46}, 1.7},
		{"one miss", npcDraws(miss, second), [2]int{0, 46}, 1.7},
		{"two misses", npcDraws(miss, miss), [2]int{}, 1},
	} {
		t.Run(row.name, func(t *testing.T) {
			s, f, d := npc50xFixture(t)
			executeNPC408(t, &s, &f, d, "npc-job-400-position-1", row.draws...)
			if got := [2]int{2000 - s.Actors[1].HP, 2000 - s.Actors[3].HP}; got != row.damage || s.Actors[0].Tension != row.tension {
				t.Fatalf("damage %v tension %v", got, s.Actors[0].Tension)
			}
		})
	}
}

// The caster strikes once per enemy for 51 = (150 × 0.5 − 18) × 0.9, after each
// of its named phantoms, fallen or not, for 118 = (300 × 0.5 − 18) × 0.9.
func TestNPC400PhantomDanceCountsNamedPhantoms(t *testing.T) {
	for _, row := range []struct {
		ally   string
		draws  []float64
		damage [2]int
	}{
		{"Lord@ファントムA", []float64{0, 0, .5, 0, .5, 0}, [2]int{118, 102}},
		{"Other@ファントムA", []float64{.5, 0, .5, 0}, [2]int{0, 102}},
	} {
		s, f, d := npc50xFixture(t)
		s.Actors[0].Name, s.Actors[2].Name = "Lord", row.ally
		s.Actors[2].HP, s.Actors[2].Attack = 0, 200
		if !slices.Contains(f.PartyIDs, s.Actors[2].ID) {
			t.Fatal("fixture ally left the party", f.PartyIDs)
		}
		executeNPC408(t, &s, &f, d, "npc-job-400-position-2", row.draws...)
		if got := [2]int{2000 - s.Actors[1].HP, 2000 - s.Actors[3].HP}; got != row.damage {
			t.Fatalf("%s: damage %v, want %v", row.ally, got, row.damage)
		}
	}
}

func TestNPC400MistAndApocalypse(t *testing.T) {
	s, f, d := npc50xFixture(t)
	s.Actors[0].HP, s.Actors[0].Temporary = 100, battle.TemporaryNullAttack
	executeNPC408(t, &s, &f, d, "npc-job-400-position-3", 0)
	if a := s.Actors[0]; a.HP != 820 || a.Status != battle.StatusDofuu || a.Temporary != battle.TemporaryReduceAttack { // 800 × 0.9
		t.Fatalf("mist %+v", a)
	}

	for _, row := range []struct {
		name, sealed string
		draws        []float64
		damage       [2]int // 350 × 0.9, then × 0.85
		status       [2]string
		tension      [2]float64
	}{
		{"one in three", "", []float64{0, 0, .33, .34}, [2]int{315, 267}, [2]string{battle.StatusKinju, battle.StatusPoison}, [2]float64{1, 3}},
		{"sealed magic still curses", battle.StatusMagicSeal, []float64{.5, .34, 0}, [2]int{}, [2]string{battle.StatusPoison, battle.StatusKinju}, [2]float64{3, 1}},
	} {
		t.Run(row.name, func(t *testing.T) {
			s, f, d := npc50xFixture(t)
			s.Actors[0].Status = battle.StatusEffect(row.sealed)
			for _, i := range []int{1, 3} {
				s.Actors[i].Status, s.Actors[i].Tension = battle.StatusPoison, 3
			}
			executeNPC408(t, &s, &f, d, "npc-job-400-position-4", row.draws...)
			a, b := s.Actors[1], s.Actors[3]
			if [2]int{2000 - a.HP, 2000 - b.HP} != row.damage || [2]string{string(a.Status), string(b.Status)} != row.status || [2]float64{a.Tension, b.Tension} != row.tension {
				t.Fatalf("HP %d/%d status %q/%q tension %v/%v", a.HP, b.HP, a.Status, b.Status, a.Tension, b.Tension)
			}
		})
	}
}

// Reset stats total 200, so the loss is 240 minus the former total.
func TestNPC400ZeroFakeDamagesByLostStats(t *testing.T) {
	for _, row := range []struct {
		name             string
		hp, attack, want int
	}{
		{"unchanged stats", 2000, 100, 1960},
		{"lowered stats", 2000, 20, 1880},
		{"raised stats", 2000, 150, 2000},
		{"leaves one HP", 30, 100, 1},
	} {
		t.Run(row.name, func(t *testing.T) {
			s, f, d := npc50xFixture(t)
			s.Fields = battle.LifetimeFields{Temporary: "burn", Turns: 3, Default: "phantom"}
			a := &s.Actors[1]
			a.HP, a.Attack, a.Tension, a.Status, a.Temporary = row.hp, row.attack, 3, battle.StatusPoison, battle.TemporaryDouble
			executeNPC408(t, &s, &f, d, "npc-job-400-position-5")
			a = &s.Actors[1]
			if a.HP != row.want || a.Attack != 100 || a.Tension != 3 || a.Status != "" || a.Temporary != "" {
				t.Fatalf("enemy %+v", a)
			}
			if s.Fields != (battle.LifetimeFields{AntiTurns: 11, Default: "phantom"}) {
				t.Fatalf("fields %+v", s.Fields)
			}
		})
	}
}

// A later hit's unsupported reset rejects the body; the scythe's lifted guard
// does not hide one.
func TestNPC400UnsupportedResetRejectsWholeBody(t *testing.T) {
	for id, hp := range map[string]int{
		"npc-job-400-position-0": 70,
		"npc-job-400-position-1": 80,  // two hits of up to 62
		"npc-job-400-position-2": 100, // two hits of up to 68
		"npc-job-400-position-4": 400,
		"npc-job-400-position-5": 2000,
	} {
		t.Run(id, func(t *testing.T) {
			s, f, d := npc50xFixture(t)
			a := &s.Actors[1]
			a.HP, a.Gear.AccessoryID = hp, "item-110"
			if id == "npc-job-400-position-0" {
				a.Temporary = battle.TemporaryOneHitDefense
			}
			before, _ := json.Marshal(s)
			op := battle.CallbackInvocation{Kind: "entry", EntryID: id}
			if err := s.ApplyInvocations(&f, d.Invocations, []battle.CallbackInvocation{op}, noArithmeticDraws{t}); !errors.Is(err, battle.ErrUnsupportedEffect) {
				t.Fatal(err)
			}
			after, _ := json.Marshal(s)
			if string(after) != string(before) || f.Damage.DamageCalls != 0 || f.Damage.AdditionalEffect {
				t.Fatal("rejection changed state or context")
			}
			if id == "npc-job-400-position-5" {
				a.Gear.AccessoryID = ""
			}
			a.HP = 2000
			if err := d.Invocations.Entries[id].Validate(&s, &f); err != nil {
				t.Fatal("supported body rejected", err)
			}
		})
	}
}
