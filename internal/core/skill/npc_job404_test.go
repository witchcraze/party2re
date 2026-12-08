package skill

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	battle "github.com/witchcraze/party2re/internal/core/battle"
)

// npc404Fixture makes the NPC ally the phantom when present is set.
func npc404Fixture(t *testing.T, present bool) (battle.LifetimeState, battle.CallbackContext, BattleDefinitions) {
	t.Helper()
	s, f, _ := npc50xFixture(t)
	level := 40
	f.Damage.RequesterLevel = &level
	if present {
		s.Actors[2].RosterIdentity = "phantom"
	}
	var d BattleDefinitions
	d.RegisterNPCCallbacks(PlayerCallbackContexts{Roster: &battle.RosterContext{}}, &f)
	return s, f, d
}

// ff97fc5:party2/lib/_skill.cgi:8123–8246. A fallen phantom still counts.
func TestNPC404TableFollowsPhantomPresence(t *testing.T) {
	for _, row := range []struct {
		present bool
		hp      int
		sp, mp  int
		want    string
	}{
		{false, 0, 4, 999, ""},
		{false, 0, 5, 9, ""},
		{false, 0, 999, 10, "シャドウコール"},
		{true, 100, 19, 999, ""},
		{true, 100, 20, 999, "シャドウアウト"},
		{true, 100, 59, 13, "シャドウアウト ファントムストーク"},
		{true, 100, 60, 24, "シャドウアウト ファントムストーク スイッチトリック"},
		{true, 100, 149, 25, "シャドウアウト ファントムストーク スイッチトリック ヴェインフォース"},
		{true, 100, 150, 43, "シャドウアウト ファントムストーク スイッチトリック ヴェインフォース"},
		{true, 0, 150, 44, "シャドウアウト ファントムストーク スイッチトリック ヴェインフォース イリュージョンペイン"},
	} {
		for _, jobs := range []battle.BattleJobs{
			{JobID: "job-404", SP: row.sp, OldJobID: "starter"},
			{JobID: "starter", OldJobID: "job-404", OldSP: row.sp},
		} {
			s, f, d := npc404Fixture(t, row.present)
			s.Actors[0].Jobs, s.Actors[0].MP, s.Actors[2].HP = jobs, row.mp, row.hp
			choices, err := d.NPCChoices(&s, &f, nil, noArithmeticDraws{t})
			if row.want != "" && err != nil {
				t.Fatal(row, err)
			}
			var names []string
			for _, choice := range choices {
				if strings.HasPrefix(choice.ID, "npc-job-404-") {
					names = append(names, BindingLabel(choice.CallbackBinding, false))
				}
			}
			if got := strings.Join(names, " "); got != row.want {
				t.Fatalf("%+v: %q", row, got)
			}
		}
	}
}

// The caster's base attack 100 caps every copied stat at 200, whatever its
// current attack; a 0 draw rolls 0.9.
func TestNPC404ShadowCallCopiesAnyMember(t *testing.T) {
	for _, row := range []struct {
		name   string
		member float64
		target int
		held   string
		want   [5]int
	}{
		{"player", .25, 1, "", [5]int{500, 90, 200, 200, 45}},
		{"own side, fallen", .5, 2, "", [5]int{270, 90, 200, 200, 45}},
		{"requester's item 165", .25, 1, "item-165", [5]int{500, 108, 200, 200, 54}},
	} {
		t.Run(row.name, func(t *testing.T) {
			s, f, _ := npc404Fixture(t, false)
			var d BattleDefinitions
			d.RegisterNPCCallbacks(PlayerCallbackContexts{Roster: &battle.RosterContext{RequesterItemID: row.held}}, &f)
			s.Actors[0].Attack = 10
			jobs := battle.BattleJobs{JobID: "job-05", SP: 30, OldSP: 7}
			y := &s.Actors[row.target]
			y.Jobs, y.MaxMP, y.BaseStats = jobs, 100, battle.BattleBaseStats{Attack: 300, Defense: 400, Agility: 50}
			y.Attack, y.Defense, y.Agility = 1, 1, 1 // only base stats are copied
			if row.target == 2 {
				y.HP, y.MaxHP = 0, 300
			}
			executeNPC408(t, &s, &f, d, "npc-job-404-shadow-call", row.member, 0, 0, 0, 0, 0)
			n := s.Actors[len(s.Actors)-1]
			got := [5]int{n.HP, n.MP, n.Attack, n.Defense, n.Agility}
			if got != row.want || n.MaxHP != n.HP || n.BaseStats != (battle.BattleBaseStats{Attack: n.Attack, Defense: n.Defense, Agility: n.Agility}) {
				t.Fatalf("phantom %+v, want %v", n, row.want)
			}
			if n.Jobs != jobs || !n.NPC || n.TeamID != s.Actors[0].TeamID || n.ExperienceReward != 20 || n.GoldReward != 10 || !slices.Contains(f.PartyIDs, n.ID) {
				t.Fatalf("phantom %+v sides %+v", n, f.TargetContext)
			}

			// A second call draws its member and fails.
			before, _ := json.Marshal(s)
			executeNPC408(t, &s, &f, d, "npc-job-404-shadow-call", 0)
			if after, _ := json.Marshal(s); string(after) != string(before) {
				t.Fatal("second call changed the battle")
			}
		})
	}
}

func TestNPC404PhantomBodies(t *testing.T) {
	for _, row := range []struct {
		name, id string
		setup    func(a, n *battle.LifetimeActor)
		draws    []float64
		check    func(s *battle.LifetimeState) bool
	}{
		{"out", "0", nil, nil, func(s *battle.LifetimeState) bool {
			return s.Actors[2].HP == 0 && s.Actors[0].Temporary == battle.TemporaryStrongDefense
		}},
		{"out fallen", "0", func(_, n *battle.LifetimeActor) { n.HP = 0 }, nil, func(s *battle.LifetimeState) bool {
			return s.Actors[0].Temporary == ""
		}},
		// (200 × 1.5 × 0.5 − 60 × 0.3) × 0.9, from a fallen phantom too
		{"stalk", "1", func(_, n *battle.LifetimeActor) { n.Attack, n.HP = 200, 0 }, []float64{0, 0}, func(s *battle.LifetimeState) bool {
			return s.Actors[1].HP == 2000-118 && s.Actors[3].HP == 2000
		}},
		// int(200 × 0.3) = 60 leaves the phantom; 60 × 2 × 0.9 heals the caster
		{"switch", "2", func(a, n *battle.LifetimeActor) { n.Attack, a.HP = 200, 100 }, []float64{0}, func(s *battle.LifetimeState) bool {
			a, n := s.Actors[0], s.Actors[2]
			return n.Attack == 140 && a.HP == 208 && a.Temporary == battle.TemporaryCover && n.Temporary == battle.TemporaryCovering
		}},
		{"switch by the phantom", "2", func(a, n *battle.LifetimeActor) {
			a.RosterIdentity, n.RosterIdentity, a.Attack, a.HP = "phantom", "", 200, 100
		}, []float64{0}, func(s *battle.LifetimeState) bool {
			a := s.Actors[0]
			return a.Attack == 140 && a.HP == 208 && a.Temporary == battle.TemporaryCovering
		}},
		{"force", "3", func(a, _ *battle.LifetimeActor) { a.Attack = 101 }, nil, func(s *battle.LifetimeState) bool {
			return s.Actors[0].Attack == 51 && s.Actors[2].Attack == 170
		}},
		{"force caps at 999", "3", func(_, n *battle.LifetimeActor) { n.Attack, n.BaseStats.Attack = 900, 600 }, nil, func(s *battle.LifetimeState) bool {
			return s.Actors[0].Attack == 50 && s.Actors[2].Attack == 999
		}},
		{"force at the cap", "3", func(_, n *battle.LifetimeActor) { n.Attack, n.BaseStats.Attack = 1000, 600 }, nil, func(s *battle.LifetimeState) bool {
			return s.Actors[0].Attack == 50 && s.Actors[2].Attack == 1000
		}},
		// A fallen ally target falls back to the caster.
		{"force fallen", "3", func(_, n *battle.LifetimeActor) { n.HP = 0 }, nil, func(s *battle.LifetimeState) bool {
			return s.Actors[0].Attack == 120 && s.Actors[2].Attack == 100
		}},
		// 280 × 0.9 and × 0.85, then 140 × 0.9 healed
		{"pain", "4", func(_, n *battle.LifetimeActor) { n.Attack = 200 }, []float64{0, 0, 0, 0}, func(s *battle.LifetimeState) bool {
			return s.Actors[1].HP == 2000-252+126 && s.Actors[3].HP == 2000-214+126
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			s, f, d := npc404Fixture(t, true)
			sides := f.TargetContext
			if row.setup != nil {
				row.setup(&s.Actors[0], &s.Actors[2])
			}
			executeNPC408(t, &s, &f, d, "npc-job-404-position-"+row.id, row.draws...)
			if !row.check(&s) || !slices.Equal(f.PartyIDs, sides.PartyIDs) || !slices.Equal(f.EnemyIDs, sides.EnemyIDs) || s.Actors[1].TeamID == s.Actors[0].TeamID {
				t.Fatalf("%+v", s.Actors)
			}

			s, f, d = npc404Fixture(t, false)
			before, _ := json.Marshal(s)
			executeNPC408(t, &s, &f, d, "npc-job-404-position-"+row.id)
			if after, _ := json.Marshal(s); string(after) != string(before) {
				t.Fatal("effect without a phantom")
			}
		})
	}
}

// The source heals by recoloring each survivor to the caster's side, so a
// covered enemy's own cover is ignored and the phantom's takes the heal.
func TestNPC404PainHealsSurvivorsAcrossSides(t *testing.T) {
	for _, row := range []struct {
		name string
		edit func(s *battle.LifetimeState)
		want [3]int // enemy, phantom, second enemy
	}{
		{"fallen", func(s *battle.LifetimeState) { s.Actors[3].HP = 100 }, [3]int{1874, 100, 0}},
		{"own cover", func(s *battle.LifetimeState) {
			s.Actors[1].Temporary, s.Actors[3].Temporary = battle.TemporaryCover, battle.TemporaryCovering
		}, [3]int{2000, 100, 2000 - 252 - 214 + 126}},
		{"phantom cover", func(s *battle.LifetimeState) {
			s.Actors[1].Temporary, s.Actors[2].Temporary = battle.TemporaryCover, battle.TemporaryCovering
		}, [3]int{2000 - 252, 226, 2000 - 214 + 126}},
	} {
		t.Run(row.name, func(t *testing.T) {
			s, f, d := npc404Fixture(t, true)
			s.Actors[2].Attack, s.Actors[2].HP, s.Actors[2].MaxHP = 200, 100, 1000
			row.edit(&s)
			rng := &npcSelectionRNG{}
			op := battle.CallbackInvocation{Kind: "entry", EntryID: "npc-job-404-position-4"}
			if err := s.ApplyInvocations(&f, d.Invocations, []battle.CallbackInvocation{op}, rng); err != nil {
				t.Fatal(err)
			}
			if got := [3]int{s.Actors[1].HP, s.Actors[2].HP, s.Actors[3].HP}; got != row.want {
				t.Fatalf("HP %v, want %v", got, row.want)
			}
		})
	}
}

func TestNPC404UnsupportedBodyRejectsWholeAction(t *testing.T) {
	for _, id := range []string{"npc-job-404-position-1", "npc-job-404-position-4", "npc-job-404-shadow-call"} {
		s, f, d := npc404Fixture(t, true)
		a := &s.Actors[1]
		a.HP, a.Gear.AccessoryID = 100, "item-110" // an unsupported defeat reset
		s.Actors[2].Attack = 200
		if id == "npc-job-404-shadow-call" {
			s, f, d = npc404Fixture(t, false)
			f.Damage.RequesterLevel = nil
		}
		before, _ := json.Marshal(s)
		op := battle.CallbackInvocation{Kind: "entry", EntryID: id}
		if err := s.ApplyInvocations(&f, d.Invocations, []battle.CallbackInvocation{op}, noArithmeticDraws{t}); !errors.Is(err, battle.ErrUnsupportedEffect) {
			t.Fatal(id, err)
		}
		if after, _ := json.Marshal(s); string(after) != string(before) || f.Damage.DamageCalls != 0 {
			t.Fatal(id, "rejection changed state or context")
		}
	}
}
