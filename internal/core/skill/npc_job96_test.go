package skill

import (
	"slices"
	"testing"

	battle "github.com/witchcraze/party2re/internal/core/battle"
)

// Actor 0 is the ドールマスター, actor 1 a player enemy, actor 3 an enemy helper.
func npc96Fixture(t *testing.T) (battle.LifetimeState, battle.CallbackContext, BattleDefinitions) {
	t.Helper()
	s, op := runNPCFixture(t)
	s.Actors[0].Jobs = battle.BattleJobs{JobID: "job-55", OldJobID: "job-96"}
	p := &s.Actors[1]
	p.Name, p.Tension = "勇者", 3
	p.Jobs = battle.BattleJobs{JobID: "starter", SP: 10}
	p.Custom = &battle.CustomLoadout{Name: "ひっさつ", Gems: [3]string{"gem_guard_1"}, Cost: 7}
	p.ConsumedItems = []battle.ConsumedItem{{ID: "item-001", InstanceID: "settled", Quantity: 1}}
	helper := p.Clone()
	helper.ID, helper.Name, helper.RosterIdentity, helper.Custom = "helper", "@助っ人", "calling-1", nil
	s.Actors = append(s.Actors, helper)
	op.Damage.EnemyIDs = append(slices.Clone(op.Damage.EnemyIDs), helper.ID)
	f := battle.CallbackContext{TargetContext: op.Damage.TargetContext, Damage: &op.Damage, Defeat: op.Defeat}
	var d BattleDefinitions
	registerNPC96(&d, &f)
	return s, f, d
}

// クールジョーク borrows job8's body, which needs the incidental context.
func registerNPC96(d *BattleDefinitions, f *battle.CallbackContext) {
	d.RegisterNPCCallbacks(PlayerCallbackContexts{
		BaseGuard:  &battle.BaseGuardContext{DamageContext: *f.Damage},
		Incidental: &battle.IncidentalJobContext{DamageContext: *f.Damage},
	}, f)
}

// _skill.cgi skill_96: both positions are SP0/MP0 under their source names.
func TestNPC96TableUsesSourceNames(t *testing.T) {
	s, f, d := npc96Fixture(t)
	s.Actors[0].MP = 0
	choices, err := d.NPCChoices(&s, &f, NPCDefaultSeed(), noArithmeticDraws{t})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, c := range choices {
		ids = append(ids, c.ID)
	}
	if want := []string{"npc-normal-attack", "npc-job-96-position-0", "npc-job-96-position-1"}; !slices.Equal(ids, want) {
		t.Fatalf("choices %v, want %v", ids, want)
	}
	if EntrySourceKey("npc-job-96-position-0", false) != OperationNameKey("あやつる") ||
		EntrySourceKey("npc-job-96-position-1", false) != EntrySourceKey("job-8-entry-8", false) {
		t.Fatal("source keys")
	}
}

func TestNPC96PuppetTurnsPlayerIntoNewNPC(t *testing.T) {
	s, f, d := npc96Fixture(t)
	f.Arguments = []string{"enemy"}
	// The only draw is the letter: 0.5 × 26 is N.
	executeNPC406(t, &s, &f, d, "npc-job-96-position-0", .5)
	p := s.Actors[1]
	// Its settled ledger stays behind, or an NPC response would report it again as new.
	if p.ID == "enemy" || p.PuppetOf != "enemy" || p.Name != "@人形N" || p.TeamID != s.Actors[0].TeamID || !p.NPC || p.ConsumedItems != nil {
		t.Fatalf("puppet %+v", p)
	}
	if p.Custom != nil || p.NPCLoadout == nil || p.NPCLoadout.CustomName != "ひっさつ" || p.NPCLoadout.CustomCost != 7 || p.Jobs.OldJobID != "starter" {
		t.Fatalf("puppet loadout %+v jobs %+v", p.NPCLoadout, p.Jobs)
	}
	if !slices.Contains(f.PartyIDs, p.ID) || slices.Contains(f.EnemyIDs, "enemy") || slices.Contains(f.Damage.EnemyIDs, "enemy") {
		t.Fatalf("frames still list the member as an enemy: %+v", f.TargetContext)
	}
	// The puppet answers through NPC selection on its own player job table.
	frame := battle.CallbackContext{TargetContext: battle.TargetContext{ActorID: p.ID, PartyIDs: []string{s.Actors[0].ID, p.ID, s.Actors[2].ID}, EnemyIDs: []string{"helper"}}, Damage: f.Damage, Defeat: f.Defeat}
	frame.Damage.TargetContext = frame.TargetContext
	var next BattleDefinitions
	registerNPC96(&next, &frame)
	s.Actors[1].CMP = 7
	choices, err := next.NPCChoices(&s, &frame, NPCDefaultSeed(), noArithmeticDraws{t})
	if err != nil {
		t.Fatal(err)
	}
	var job, custom bool
	for _, c := range choices {
		job = job || c.ID == "job-0-entry-2"
		custom = custom || c.Custom
	}
	if !job || !custom {
		t.Fatalf("puppet choices %+v", choices)
	}
}

// A helper already carries an NPC-style name: it changes side in place and
// stops answering to its calling identity.
func TestNPC96PuppetMovesHelperInPlace(t *testing.T) {
	s, f, d := npc96Fixture(t)
	f.Arguments = []string{"helper"}
	executeNPC406(t, &s, &f, d, "npc-job-96-position-0", 0)
	h := s.Actors[3]
	if h.ID != "helper" || h.PuppetOf != "" || h.Name != "@人形A" || h.TeamID != s.Actors[0].TeamID || !h.NPC || h.RosterIdentity != "" {
		t.Fatalf("helper puppet %+v", h)
	}
}

// A fallen pick names nobody, but the letter is still drawn.
func TestNPC96PuppetFallenPickChangesNobody(t *testing.T) {
	s, f, d := npc96Fixture(t)
	s.Actors[1].HP = 0
	f.Arguments = []string{"enemy"}
	executeNPC406(t, &s, &f, d, "npc-job-96-position-0", 0)
	if p := s.Actors[1]; p.ID != "enemy" || p.NPC || p.Name != "勇者" {
		t.Fatalf("fallen target changed: %+v", p)
	}
}

func TestNPC96CoolJokeCalmsEveryEnemy(t *testing.T) {
	s, f, d := npc96Fixture(t)
	s.Actors[0].Tension = 4
	executeNPC406(t, &s, &f, d, "npc-job-96-position-1")
	if s.Actors[1].Tension != 1 || s.Actors[3].Tension != 1 || s.Actors[0].Tension != 4 {
		t.Fatalf("tensions %v %v %v", s.Actors[0].Tension, s.Actors[1].Tension, s.Actors[3].Tension)
	}
}
