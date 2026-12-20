package skill

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	battle "github.com/witchcraze/party2re/internal/core/battle"
)

// ff97fc5:party2/lib/_skill.cgi:7639–7752.
func TestNPC444PoolKeepsSourceOrderSPAndMP(t *testing.T) {
	for _, row := range []struct {
		sp, mp int
		costs  []int
	}{
		{99, 75, nil},
		{0, 76, []int{76}},
		{99, 100, []int{76, 88, 94}},
		{100, 26, []int{26}},
		{100, 98, []int{76, 88, 94, 26}},
		{100, 99, []int{76, 88, 94, 26, 99}},
	} {
		for _, jobs := range []battle.BattleJobs{
			{JobID: "job-444", SP: row.sp, OldJobID: "starter"},
			{JobID: "starter", OldJobID: "job-444", OldSP: row.sp},
		} {
			s, f, d := npc50xFixture(t)
			s.Actors[0].Jobs, s.Actors[0].MP = jobs, row.mp
			choices, err := d.NPCChoices(&s, &f, NPCDefaultSeed(), noArithmeticDraws{t})
			if err != nil {
				t.Fatal(jobs, err)
			}
			var costs []int
			for _, choice := range choices {
				if slices.ContainsFunc(battle.NPCJobEntries(444), func(e battle.CallbackEntry) bool { return e.ID == choice.ID }) {
					costs = append(costs, choice.MPCost)
				}
			}
			if !slices.Equal(costs, row.costs) {
				t.Fatalf("%+v MP %d: costs %v, want %v", jobs, row.mp, costs, row.costs)
			}
		}
	}
}

// npc444Alone leaves the caster as its side's only listed member.
func npc444Alone(s *battle.LifetimeState, f *battle.CallbackContext) {
	f.PartyIDs, f.MemberOnlyIDs = []string{s.Actors[0].ID}, []string{s.Actors[2].ID}
}

// Hits are 100 × 0.8 × 0.9, then × 0.85. The bind reaches a player above 999 HP,
// whom death does not; a lone caster rolls death again at 40%.
func TestNPC444DystopiaStripsBindsAndKills(t *testing.T) {
	for _, row := range []struct {
		name   string
		alone  bool
		draws  []float64
		hp     [2]int
		status [2]string
	}{
		{"bind", false, []float64{0, 0, .39, .4, .05}, [2]int{1928, 839}, [2]string{battle.StatusDofuu, ""}},
		{"death", false, []float64{0, 0, .4, .39, .04}, [2]int{1928, 0}, [2]string{}},
		{"lone caster misses", true, []float64{0, 0, .4, .4, .05, .41}, [2]int{1928, 839}, [2]string{}},
		{"lone caster kills", true, []float64{0, 0, .4, .4, .05, .4}, [2]int{1928, 0}, [2]string{}},
	} {
		t.Run(row.name, func(t *testing.T) {
			s, f, d := npc50xFixture(t)
			if row.alone {
				npc444Alone(&s, &f)
			}
			s.Actors[3].HP = 900
			s.Actors[1].Temporary, s.Actors[3].Temporary = battle.TemporaryOneHitDefense, battle.TemporaryRevival
			executeNPC408(t, &s, &f, d, "npc-job-444-position-0", row.draws...)
			a, b := s.Actors[1], s.Actors[3]
			if [2]int{a.HP, b.HP} != row.hp || [2]string{string(a.Status), string(b.Status)} != row.status || a.Temporary != "" || b.Temporary != "" {
				t.Fatalf("HP %d/%d status %q/%q temporary %q/%q", a.HP, b.HP, a.Status, b.Status, a.Temporary, b.Temporary)
			}
			if f.Damage.AdditionalEffect {
				t.Fatal("additional effect outlived the body")
			}
		})
	}
}

// 46 = (140 × 0.5 − 60 × 0.3) × 0.9. A mark replaces the recipient's effect, so
// neither a guard nor a revival stands against the second hit.
func TestNPC444CalamityMarksAndCurses(t *testing.T) {
	const mark = battle.TemporaryDeathMark
	for _, row := range []struct {
		name      string
		hp        int
		temporary battle.TemporaryEffect
		draws     []float64
		want      [2]int
		marks     [2]battle.TemporaryEffect
		status    [2]string
		tension   float64
	}{
		{"same recipient", 2000, battle.TemporaryDefense, []float64{0, 0, 0, 0, .34, .33}, [2]int{1939, 2000}, [2]battle.TemporaryEffect{mark}, [2]string{battle.StatusKinju}, 3},
		{"same recipient spared", 2000, "", []float64{0, 0, 0, 0, .34, .34}, [2]int{1908, 2000}, [2]battle.TemporaryEffect{mark}, [2]string{}, 3},
		{"different recipients", 2000, "", []float64{0, 0, .5, 0, .33}, [2]int{1954, 1954}, [2]battle.TemporaryEffect{mark, mark}, [2]string{battle.StatusKinju}, 1.7},
		{"revival is replaced", 80, battle.TemporaryRevival, []float64{0, 0, 0, 0, .34, .33}, [2]int{0, 2000}, [2]battle.TemporaryEffect{mark}, [2]string{battle.StatusKinju}, 3},
		{"first hit fells", 40, "", []float64{0, 0, .5, 0, .33}, [2]int{0, 1954}, [2]battle.TemporaryEffect{mark, mark}, [2]string{battle.StatusKinju}, 1.7},
		{"one blocked", 2000, battle.TemporaryOneHitDefense, []float64{0, .5, 0, 0}, [2]int{2000, 1954}, [2]battle.TemporaryEffect{"", mark}, [2]string{}, 1.7},
	} {
		t.Run(row.name, func(t *testing.T) {
			s, f, d := npc50xFixture(t)
			s.Actors[1].HP, s.Actors[1].Temporary, s.Actors[1].Tension = row.hp, row.temporary, 1
			executeNPC408(t, &s, &f, d, "npc-job-444-position-1", row.draws...)
			encoded, err := json.Marshal(s)
			if err != nil {
				t.Fatal(err)
			}
			s = battle.LifetimeState{}
			if err := json.Unmarshal(encoded, &s); err != nil {
				t.Fatal(err)
			}
			a, b := s.Actors[1], s.Actors[3]
			if [2]int{a.HP, b.HP} != row.want || [2]battle.TemporaryEffect{a.Temporary, b.Temporary} != row.marks || [2]string{string(a.Status), string(b.Status)} != row.status || s.Actors[0].Tension != row.tension {
				t.Fatalf("HP %d/%d temporary %q/%q status %q/%q tension %v", a.HP, b.HP, a.Temporary, b.Temporary, a.Status, b.Status, s.Actors[0].Tension)
			}
		})
	}

	t.Run("both blocked", func(t *testing.T) {
		s, f, d := npc50xFixture(t)
		s.Actors[1].Temporary, s.Actors[3].Temporary = battle.TemporaryOneHitDefense, battle.TemporaryOneHitDefense
		executeNPC408(t, &s, &f, d, "npc-job-444-position-1", 0, .5, 0, 0)
		if a, b := s.Actors[1], s.Actors[3]; a.Temporary != "" || b.Temporary != "" || a.Status != "" || b.Status != "" || s.Actors[0].Tension != 3 {
			t.Fatalf("%+v %+v tension %v", a, b, s.Actors[0].Tension)
		}
	})
}

// A phantom's area hits are 109 = (280 × 0.5 − 18) × 0.9 and 90; the caster's are
// 64 = (180 × 0.5 − 18) × 0.9, healing it by 34 = 64 × 0.6 × 0.9 and never the
// phantom.
func TestNPC444WaltzHealsOnlyTheCaster(t *testing.T) {
	for _, row := range []struct {
		name, ally string
		alone      bool
		draws      []float64
		damage     [2]int
		hp         int
	}{
		{"phantom", "Lord@ファントムA", false, []float64{0, 0, 0, 0, 0, .5, 0, 0}, [2]int{109 + 64, 90 + 64}, 568},
		{"no phantom", "Other@ファントムA", false, []float64{0, 0, 0, .5, 0, 0}, [2]int{64, 64}, 568},
		{"alone", "Lord@ファントムA", true, []float64{0, 0, 0, 0, 0, 0, 0, 0, 0, .5, 0, 0}, [2]int{192, 64}, 636},
	} {
		t.Run(row.name, func(t *testing.T) {
			s, f, d := npc50xFixture(t)
			if row.alone {
				npc444Alone(&s, &f)
			}
			s.Actors[0].Name, s.Actors[2].Name = "Lord", row.ally
			s.Actors[0].HP, s.Actors[2].HP, s.Actors[2].Attack = 500, 100, 200
			executeNPC408(t, &s, &f, d, "npc-job-444-position-2", row.draws...)
			if got := [2]int{2000 - s.Actors[1].HP, 2000 - s.Actors[3].HP}; got != row.damage || s.Actors[0].HP != row.hp || s.Actors[2].HP != 100 {
				t.Fatalf("damage %v, caster %d, ally %d", got, s.Actors[0].HP, s.Actors[2].HP)
			}
		})
	}
}

func TestNPC444VagueFear(t *testing.T) {
	s, f, d := npc50xFixture(t)
	s.Actors[0].HP = 50
	executeNPC408(t, &s, &f, d, "npc-job-444-position-3", 0)
	if a := s.Actors[0]; a.Attack != 150 || a.HP != 950 || a.Temporary != battle.TemporaryPhantom {
		t.Fatalf("%+v", a)
	}
}

// Reset stats total 200; half of one enemy's loss raises attack and strikes both
// for up to 700 × 0.9, then × 0.85.
func TestNPC444ExtinctionConvertsLostStats(t *testing.T) {
	for _, row := range []struct {
		name    string
		attack  int
		draws   []float64
		gain    int
		damage  [2]int
		partner int
	}{
		{"lost stats", 500, []float64{0, 0}, 200, [2]int{180, 153}, 100},
		{"another's gain does not offset", 500, []float64{0, 0}, 200, [2]int{180, 153}, 20},
		{"damage is capped", 3000, []float64{0, 0}, 1450, [2]int{630, 535}, 100},
		{"a point lost rounds away", 101, nil, 0, [2]int{}, 100},
		{"nothing lost", 20, nil, 0, [2]int{}, 100},
	} {
		t.Run(row.name, func(t *testing.T) {
			s, f, d := npc50xFixture(t)
			s.Fields = battle.LifetimeFields{Temporary: "burn", Turns: 3, Default: "phantom"}
			s.Actors[0].Status, s.Actors[2].Status = battle.StatusMagicSeal, battle.StatusPoison
			a := &s.Actors[1]
			a.Attack, a.Tension, a.Status, a.Temporary = row.attack, 3, battle.StatusPoison, battle.TemporaryOneHitDefense
			s.Actors[3].Attack = row.partner
			executeNPC408(t, &s, &f, d, "npc-job-444-position-4", row.draws...)
			a = &s.Actors[1]
			if got := [2]int{2000 - a.HP, 2000 - s.Actors[3].HP}; got != row.damage || s.Actors[0].Attack != 100+row.gain {
				t.Fatalf("damage %v attack %d", got, s.Actors[0].Attack)
			}
			if a.Attack != 100 || a.Tension != 3 || a.Status != "" || a.Temporary != "" || s.Actors[0].Status != "" || s.Actors[2].Status != "" {
				t.Fatalf("enemy %+v, party statuses %q/%q", a, s.Actors[0].Status, s.Actors[2].Status)
			}
			if s.Fields != (battle.LifetimeFields{AntiTurns: 20, Default: "phantom"}) {
				t.Fatalf("fields %+v", s.Fields)
			}
		})
	}
}

// An unsupported reset that any hit, death or reset can reach rejects the body.
func TestNPC444UnsupportedResetRejectsWholeBody(t *testing.T) {
	for _, row := range []struct {
		name, id  string
		hp        int
		temporary battle.TemporaryEffect
	}{
		{"death tail", "npc-job-444-position-0", 900, ""},
		{"second hit", "npc-job-444-position-1", 80, ""}, // two hits of up to 62
		{"second hit past a replaced guard", "npc-job-444-position-1", 63, battle.TemporaryStrongDefense},
		{"caster hits", "npc-job-444-position-2", 120, ""}, // two hits of up to 86
		{"reset", "npc-job-444-position-4", 2000, ""},
	} {
		t.Run(row.name, func(t *testing.T) {
			s, f, d := npc50xFixture(t)
			a := &s.Actors[1]
			a.HP, a.Gear.AccessoryID, a.Temporary = row.hp, "item-110", row.temporary
			before, _ := json.Marshal(s)
			op := battle.CallbackInvocation{Kind: "entry", EntryID: row.id}
			if err := s.ApplyInvocations(&f, d.Invocations, []battle.CallbackInvocation{op}, noArithmeticDraws{t}); !errors.Is(err, battle.ErrUnsupportedEffect) {
				t.Fatal(err)
			}
			after, _ := json.Marshal(s)
			if string(after) != string(before) || f.Damage.DamageCalls != 0 || f.Damage.AdditionalEffect || f.Defeat.Cursor != (battle.TargetCursor{}) {
				t.Fatal("rejection changed state or context")
			}
			if row.id == "npc-job-444-position-4" {
				a.Gear.AccessoryID = ""
			}
			a.HP = 2000
			if err := d.Invocations.Entries[row.id].Validate(&s, &f); err != nil {
				t.Fatal("supported body rejected", err)
			}
		})
	}
}
