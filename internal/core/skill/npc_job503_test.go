package skill

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	battle "github.com/witchcraze/party2re/internal/core/battle"
)

// ff97fc5:party2/lib/_skill.cgi:8441–8546. The table switches at 75% of MaxHP;
// the two しゅつげきめいれい positions bind to the last one, double weighted.
func TestNPC503PoolSwitchesAtThreeQuartersHP(t *testing.T) {
	healthy := []string{"npc-job-503-position-0", "npc-job-503-position-1", "npc-job-503-position-2", "npc-job-503-position-3"}
	wounded := []string{"npc-job-503-position-0-wounded", "npc-job-503-position-1", "npc-job-503-position-2-wounded", "npc-job-503-position-3"}
	summon := []string{"npc-job-503-position-4", "npc-job-503-position-6", "npc-job-503-position-6"}
	for _, row := range []struct {
		hp, sp, mp int
		ids        []string
		costs      []int
	}{
		{1000, 9, 200, nil, nil},
		{751, 10, 200, healthy, []int{36, 108, 67, 39}},
		{750, 10, 200, wounded, []int{36, 108, 67, 39}},
		{1000, 10, 107, slices.Delete(slices.Clone(healthy), 1, 2), []int{36, 67, 39}},
		{1000, 100, 200, slices.Concat(healthy, summon), []int{36, 108, 67, 39, 39, 34, 34}},
	} {
		s, f, _ := npc50xFixture(t)
		d := npc503Definitions(&f)
		a := &s.Actors[0]
		a.Jobs.JobID, a.Jobs.SP, a.HP, a.MP = "job-503", row.sp, row.hp, row.mp
		choices, err := d.NPCChoices(&s, &f, NPCDefaultSeed(), noArithmeticDraws{t})
		if err != nil {
			t.Fatal(row, err)
		}
		var ids []string
		var costs []int
		for _, choice := range choices {
			if choice.ID != "npc-normal-attack" {
				ids, costs = append(ids, choice.ID), append(costs, choice.MPCost)
			}
		}
		if !slices.Equal(ids, row.ids) || !slices.Equal(costs, row.costs) {
			t.Fatalf("%+v: %v %v", row, ids, costs)
		}
	}
}

// Powers scale with the caster's side, two members here.
func TestNPC503Strikes(t *testing.T) {
	for _, row := range []struct {
		id    string
		draws []float64
		want  [2]int // damage to the first and second player
		setup func(*battle.LifetimeState)
	}{
		// 80 + 0.5 × 80 × 2 = 160, then 80 on the second player: × 0.9.
		{id: "npc-job-503-position-0", draws: []float64{.5, 0, 0, 0, .5, 0}, want: [2]int{144, 72}},
		// 120 + 0.5 × 100 × 2 = 220 and 220 × 0.85, then 120 and 102: × 0.9.
		{id: "npc-job-503-position-0-wounded", draws: []float64{.5, 0, 0, 0, 0, 0}, want: [2]int{198 + 108, 168 + 91}},
		// 300 and 255: × 0.9.
		{id: "npc-job-503-position-1", draws: []float64{0, 0, 0}, want: [2]int{270, 229}},
		// Three hits of (100 × 1.4 × 1.2 × 0.5 − 60 × 0.3) × 0.9.
		{id: "npc-job-503-position-2", draws: npcDraws([]float64{0}, []float64{0}, npcHit, []float64{0}, npcHit, []float64{0}, npcHit), want: [2]int{3 * 59, 0}},
		// The pick's attack sets the area: 200 × 0.75 + 50 × 2 = 250, then × 0.85.
		{id: "npc-job-503-position-4", draws: npcDraws([]float64{.5}, npcHit, npcHit), want: [2]int{225, 191}, setup: func(s *battle.LifetimeState) {
			s.Actors[3].Attack = 200
		}},
	} {
		t.Run(row.id, func(t *testing.T) {
			s, f, d := npc50xFixture(t)
			if row.setup != nil {
				row.setup(&s)
			}
			executeNPC408(t, &s, &f, d, row.id, row.draws...)
			if got := [2]int{2000 - s.Actors[1].HP, 2000 - s.Actors[3].HP}; got != row.want {
				t.Fatalf("damage %v, want %v", got, row.want)
			}
		})
	}
}

// クルーエルレイ clears each opponent's temporary effect, raises the caster's
// tension and recoils int(min(MaxHP × 0.3, 500) + 1).
func TestNPC503CruelRayRecoilCap(t *testing.T) {
	for _, row := range []struct{ maxHP, hp int }{{1000, 1000 - 301}, {2000, 2000 - 501}} {
		s, f, d := npc50xFixture(t)
		s.Actors[0].HP, s.Actors[0].MaxHP = row.maxHP, row.maxHP
		s.Actors[1].Temporary, s.Actors[3].Temporary = battle.TemporaryReflectMagic, battle.TemporaryDefense
		executeNPC408(t, &s, &f, d, "npc-job-503-position-1", 0, 0, 0)
		if a := s.Actors[0]; a.HP != row.hp || a.Tension != 1.7 || s.Actors[1].Temporary != "" || s.Actors[3].Temporary != "" {
			t.Fatalf("max HP %d: HP %d tension %v temporaries %q %q", row.maxHP, a.HP, a.Tension, s.Actors[1].Temporary, s.Actors[3].Temporary)
		}
	}
}

// パニッシュメントＦＦ resets each member a hit returns before the next hit; a
// missed hit returns none.
func TestNPC503PunishmentResetsEachHitTarget(t *testing.T) {
	hit := npcDraws([]float64{0}, npcHit)
	miss := []float64{0, .99}
	for _, row := range []struct {
		name   string
		draws  []float64
		damage int
	}{
		// 216 × 0.5 − 120 × 0.3 = 72, then 216 × 0.5 − 18 = 90 after the reset: × 0.9.
		{"every hit lands", npcDraws([]float64{0}, hit, hit, hit), 64 + 81 + 81},
		{"a miss keeps the raised defense", npcDraws([]float64{0}, miss, hit, hit), 64 + 81},
	} {
		t.Run(row.name, func(t *testing.T) {
			s, f, d := npc50xFixture(t)
			e := &s.Actors[1]
			e.Defense, e.Status, e.Temporary, e.Tension = 120, battle.StatusPoison, battle.TemporaryReflectMagic, 3
			executeNPC408(t, &s, &f, d, "npc-job-503-position-2-wounded", row.draws...)
			e = &s.Actors[1]
			if 2000-e.HP != row.damage || e.Defense != 60 || e.Status != "" || e.Temporary != "" || e.Tension != 1 {
				t.Fatalf("damage %d defense %d status %q temporary %q tension %v", 2000-e.HP, e.Defense, e.Status, e.Temporary, e.Tension)
			}
		})
	}
}

// ワイドバリア raises defense by MaxDF (capped at 2.5×), heals 700 × 0.9 and
// braces each living member; a fallen member's raise and heal go to the caster.
func TestNPC503WideBarrier(t *testing.T) {
	s, f, d := npc50xFixture(t)
	s.Actors[0].HP = 100
	executeNPC408(t, &s, &f, d, "npc-job-503-position-3", 0, 0, 0, .99)
	self, ally := s.Actors[0], s.Actors[2]
	if self.Defense != 120 || ally.Defense != 120 || self.HP != 730 || ally.HP != 2000 {
		t.Fatalf("defense %d/%d HP %d/%d", self.Defense, ally.Defense, self.HP, ally.HP)
	}
	for _, row := range []struct {
		a    battle.LifetimeActor
		want battle.TemporaryEffect
	}{{self, battle.TemporaryReflectAttack}, {ally, battle.TemporaryReflectDance}} {
		if row.a.Extended != battle.ExtendedInterception || row.a.ExtendedTurns != 2 || row.a.Temporary != row.want {
			t.Fatalf("%s: %q %d %q", row.a.ID, row.a.Extended, row.a.ExtendedTurns, row.a.Temporary)
		}
	}

	s, f, d = npc50xFixture(t)
	s.Actors[0].HP, s.Actors[2].HP = 100, 0
	executeNPC408(t, &s, &f, d, "npc-job-503-position-3", 0, 0, 0)
	self, ally = s.Actors[0], s.Actors[2]
	if self.Defense != 150 || self.HP != 1000 || ally.Defense != 60 || ally.Extended != "" || ally.Temporary != "" {
		t.Fatalf("self %+v fallen %+v", self, ally)
	}
}

// npc503Definitions binds a one-species stage pool for しゅつげきめいれい.
func npc503Definitions(f *battle.CallbackContext) BattleDefinitions {
	species := battle.LifetimeActor{Participant: battle.Participant{ID: "species", Name: "敵", HP: 10, MaxHP: 10, Gear: &battle.BattleGearStats{}}, EncounterIdentity: "species"}
	var d BattleDefinitions
	d.RegisterNPCCallbacks(PlayerCallbackContexts{Roster: &battle.RosterContext{EnemyTeamID: "enemy", EnemyPool: []battle.LifetimeActor{species}}}, f)
	return d
}

// しゅつげきめいれい summons once, again on rand(3) < 1, and at HP ≤ 50% writes
// the one-hit guard on the request's leaked cursor; an empty one addresses no
// member.
func TestNPC503SortieOrder(t *testing.T) {
	for _, row := range []struct {
		name    string
		hp      int
		cursor  battle.TargetCursor
		draws   []float64
		joined  int
		guarded string
	}{
		{"second summon", 1000, battle.TargetCursor{}, []float64{0, 0, 0, .5, 0}, 2, ""},
		{"one summon", 1000, battle.TargetCursor{}, []float64{0, 0, .34}, 1, ""},
		{"healthy caster ignores the cursor", 501, battle.TargetCursor{Source: "item159", ActorID: "enemy"}, []float64{0, 0, .34}, 1, ""},
		{"wounded caster guards the cursor", 500, battle.TargetCursor{Source: "item159", ActorID: "enemy"}, []float64{0, 0, .34}, 1, "enemy"},
		{"wounded caster without a cursor", 500, battle.TargetCursor{}, []float64{0, 0, .34}, 1, ""},
	} {
		t.Run(row.name, func(t *testing.T) {
			s, f, _ := npc50xFixture(t)
			d := npc503Definitions(&f)
			s.Actors[0].HP, f.Damage.Cursor = row.hp, row.cursor
			executeNPC408(t, &s, &f, d, "npc-job-503-position-6", row.draws...)
			if len(s.Actors) != 4+row.joined || len(f.PartyIDs) != 2+row.joined {
				t.Fatalf("actors %d party %v", len(s.Actors), f.PartyIDs)
			}
			for _, a := range s.Actors {
				want := battle.TemporaryEffect("")
				if a.ID == row.guarded {
					want = battle.TemporaryOneHitDefense
				}
				if a.Temporary != want || a.TeamID == "enemy" && a.NPC {
					t.Fatalf("%s: team %s temporary %q", a.ID, a.TeamID, a.Temporary)
				}
			}
		})
	}
}

// Every hit a body can reach is admitted before any draw.
func TestNPC503UnsupportedDefeatOrResetRejectsWholeBody(t *testing.T) {
	for id, hp := range map[string]int{
		"npc-job-503-position-0":         300, // two hits of up to 240 × 1.2
		"npc-job-503-position-0-wounded": 300, // two areas of up to 220 × 1.2
		"npc-job-503-position-1":         400, // up to 450 × 1.2
		"npc-job-503-position-2":         300, // five hits of up to 66 × 1.2
		"npc-job-503-position-4":         200, // up to 175 × 1.2
		// Every reachable hit resets its target, so item110 rejects at any HP.
		"npc-job-503-position-2-wounded": 2000,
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
			s.Actors[1].HP, s.Actors[1].Gear.AccessoryID = 2000, ""
			if err := d.Invocations.Entries[id].Validate(&s, &f); err != nil {
				t.Fatal("survivable body rejected", err)
			}
		})
	}
	// Without a stage pool the summon cannot be admitted.
	s, f, d := npc50xFixture(t)
	if err := d.Invocations.Entries["npc-job-503-position-5"].Validate(&s, &f); !errors.Is(err, battle.ErrUnsupportedEffect) {
		t.Fatal(err)
	}
}
