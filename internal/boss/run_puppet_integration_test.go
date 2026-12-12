package boss_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/boss"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/runhost"
)

// job96's あやつる takes a member out of the room: its puppet fights for the
// boss, and the player only watches until it flees as a spectator, with no
// write-back to the character (_skill.cgi skill_96; _battle.cgi:654–665,1201–1206).
func TestSealingDollMasterPuppetsMember(t *testing.T) {
	ctx := context.Background()
	// Every draw is 0.4: position 2 of the room's [こうげき, デジョン] and both
	// job96 tables is あやつる, its target the first member and its letter K.
	f := newSealFixture(t, fixedRNG{v: .4}, boss.BossMonster{Name: "人形使い", HP: 900000, Defense: 900000, Attack: 1, Agility: 1, Job: 96, OldJob: 96})
	runID := f.open(t)
	a, b := f.hero(t), f.hero(t)
	a.JobLevel = 2
	if err := f.chars.Update(ctx, a); err != nil {
		t.Fatal(err)
	}
	f.join(t, a, runID)
	f.join(t, b, runID)
	before := f.character(t, a.ID)
	if _, err := f.command(a, runID, "defend", ""); err != nil {
		t.Fatal(err)
	}
	r := f.room(t)
	puppet := r.Battle.Actors[slices.IndexFunc(r.Battle.Actors, func(x corebattle.LifetimeActor) bool { return x.Name == "@人形K" })]
	if !puppet.NPC || puppet.PuppetOf != "" || puppet.TeamID != r.Actor(r.Leader).TeamID || r.Actor(a.ID) != nil {
		t.Fatalf("puppet %+v", puppet)
	}
	if slices.Contains(r.Roster, a.ID) || r.Enemies[0] != puppet.ID || r.Recipients[a.ID].Disposition != "puppet" {
		t.Fatalf("roster %v enemies %v recipient %+v", r.Roster, r.Enemies, r.Recipients[a.ID])
	}

	// The watcher sees the room with a spectator's choices; talk and にげる are submittable.
	obs, err := f.svc.ObserveRun(ctx, a.PlayerID, a.ID)
	if err != nil || obs == nil || obs.Role != "spectator" {
		t.Fatalf("observation %+v, error %v", obs, err)
	}
	for _, c := range obs.Choices {
		if c.Submittable != (c.Action == "exit" || c.Kind.Talk()) {
			t.Fatalf("watcher choice %+v", c)
		}
	}
	if _, err := f.command(a, runID, "attack", puppet.ID); !errors.Is(err, runhost.ErrInvalidAction) {
		t.Fatalf("watcher attack: %v", err)
	}

	// The next response is the puppet's own: it heads the opposing order.
	if _, err := f.command(b, runID, "defend", ""); err != nil {
		t.Fatal(err)
	}
	if r := f.room(t); !r.LastActions[puppet.ID].Equal(f.clock.Now()) {
		t.Fatalf("puppet did not answer: %v", r.LastActions)
	}

	f.editRun(t, runID, func(r *boss.Run) {
		p := r.Actor(puppet.ID)
		p.HP, p.Status = 1, corebattle.StatusKinju
	})
	if _, err := f.command(b, runID, "attack", puppet.ID); err != nil {
		t.Fatal(err)
	}
	if got := f.room(t).Recipients[b.ID].Applied; got.EXP != 101 || got.Gold != 49 {
		t.Fatalf("puppet defeat paid %+v; want 101 EXP / 49 gold", got)
	}

	receipt, err := f.command(a, runID, "exit", "")
	if err != nil || receipt.Disposition != runhost.DispositionRemoved {
		t.Fatalf("watcher exit %+v, error %v", receipt, err)
	}
	if run, err := f.svc.GetActorRun(ctx, a.PlayerID, a.ID); err != nil || run != nil {
		t.Fatalf("watcher still enrolled: %+v, error %v", run, err)
	}
	after := f.character(t, a.ID)
	if after.Tired != before.Tired || after.Stats.HP != before.Stats.HP || after.Stats.MP != before.Stats.MP {
		t.Fatalf("spectator flee wrote back: tired %d→%d hp %d→%d mp %d→%d", before.Tired, after.Tired, before.Stats.HP, after.Stats.HP, before.Stats.MP, after.Stats.MP)
	}
}

// A room that outlives its last member keeps its watcher until the room goes:
// the idle sweep that disposes the room ends the watch, leaving the stock
// retained in the ledger.
func TestSealingIdleDisposalReleasesPuppetWatcher(t *testing.T) {
	ctx := context.Background()
	f := newSealFixture(t, fixedRNG{v: .4}, boss.BossMonster{Name: "人形使い", HP: 900000, Defense: 900000, Attack: 1, Agility: 1, Job: 96, OldJob: 96})
	runID := f.open(t)
	a := f.hero(t)
	f.join(t, a, runID)
	if _, err := f.command(a, runID, "defend", ""); err != nil {
		t.Fatal(err)
	}
	if run, err := f.svc.GetActorRun(ctx, a.PlayerID, a.ID); err != nil || run == nil || run.Role != "spectator" {
		t.Fatalf("watcher run %+v, error %v", run, err)
	}
	f.clock.Add(31 * time.Minute)
	f.owned[runID] = true
	if err := f.svc.SweepIdle(ctx); err != nil {
		t.Fatal(err)
	}
	if run, err := f.svc.GetActorRun(ctx, a.PlayerID, a.ID); err != nil || run != nil {
		t.Fatalf("watcher outlived its room: %+v, error %v", run, err)
	}
	var disposition string
	if err := f.db.QueryRowContext(ctx, `SELECT disposition FROM run_recipients WHERE run_id=? AND character_id=?`, runID, a.ID).Scan(&disposition); err != nil || disposition != runhost.DispositionRemoved {
		t.Fatalf("ledger disposition %q, error %v", disposition, err)
	}
}

// A member puppeted by the response to its own tool command pays for the tool
// once, and neither its settled ledger nor the puppet's later battle-local
// item use reaches its inventory (_battle.cgi:66–69).
func TestSealingPuppetSettlesItemsOnlyAsMember(t *testing.T) {
	ctx := context.Background()
	f := newSealFixture(t, fixedRNG{v: .4}, boss.BossMonster{Name: "人形使い", HP: 900000, Defense: 900000, Attack: 1, Agility: 1, Job: 96, OldJob: 96})
	runID := f.open(t)
	a, b := f.hero(t), f.hero(t)
	grant := func(item string) {
		if _, err := f.runner.ExecuteTransaction(ctx, economy.TransactionRequest{CharacterID: a.ID, Grant: economy.ResourceGrant{ItemDefinitionID: item, ItemQuantity: 1}}, nil); err != nil {
			t.Fatal(err)
		}
	}
	grant("item-001")
	f.join(t, a, runID)
	f.join(t, b, runID)
	f.editRun(t, runID, func(r *boss.Run) {
		r.Actor(a.ID).ConsumedItems = []corebattle.ConsumedItem{{ID: "item-002", InstanceID: "settled-earlier", Quantity: 1}}
	})
	if _, err := f.command(a, runID, "tool", ""); err != nil {
		t.Fatal(err)
	}
	r := f.room(t)
	puppet := r.Actor(r.Enemies[0])
	if puppet.Name != "@人形K" || puppet.ConsumedItems != nil {
		t.Fatalf("puppet %+v", puppet)
	}
	held := func() []string {
		inv, err := f.invs.FindByCharacterID(ctx, a.ID)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, i := range inv.Items {
			ids = append(ids, i.DefinitionID)
		}
		return ids
	}
	if got := held(); len(got) != 0 {
		t.Fatalf("after the tool: inventory %v", got)
	}

	// The puppet falls wearing an amulet: its revival spends the line's copy,
	// never the watching character's.
	grant("item-193")
	f.editRun(t, runID, func(r *boss.Run) {
		p := r.Actor(puppet.ID)
		p.HP, p.Gear.AccessoryID, p.ItemDefinitionIDs = 1, "item-193", []string{"item-193"}
	})
	if _, err := f.command(b, runID, "attack", puppet.ID); err != nil {
		t.Fatal(err)
	}
	if p := f.room(t).Actor(puppet.ID); p.HP <= 0 || len(p.ConsumedItems) != 1 {
		t.Fatalf("puppet did not revive on its amulet: %+v", p)
	}
	if got := held(); !slices.Equal(got, []string{"item-193"}) {
		t.Fatalf("puppet item use reached the inventory: %v", got)
	}
}
