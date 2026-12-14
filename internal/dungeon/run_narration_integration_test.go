package dungeon_test

import (
	"context"
	"reflect"
	"slices"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/runhost"
)

func kinds(facts []runhost.LoggedNarration) []corebattle.NarrationKind {
	var out []corebattle.NarrationKind
	for _, f := range facts {
		out = append(out, f.Kind)
	}
	return out
}

// lastMove returns the newest actor row and the NPC row after it.
func lastMove(t *testing.T, r *dungeon.Run) (actor, npc runhost.LogRow) {
	t.Helper()
	if len(r.Log) < 2 {
		t.Fatalf("log %+v", r.Log)
	}
	actor, npc = r.Log[len(r.Log)-2], r.Log[len(r.Log)-1]
	if actor.SpeakerKind != placelog.SpeakerCharacter || actor.Operation == nil || npc.SpeakerKind != placelog.SpeakerNPC || npc.Name != "" {
		t.Fatalf("rows %+v / %+v", actor, npc)
	}
	return actor, npc
}

// A saved move keeps the step and event facts on the NPC row and $com facts on
// the actor row; an exact retry and a rejected move write no row.
func TestRunMoveNarrationSurvivesReload(t *testing.T) {
	f := newRunFixture(t, 1)
	hero := f.actors[0]
	runID := f.enterMap(t, mapDef(t, dungeon.NativeMap17ID))
	f.stage(t, runID, func(r *dungeon.Run) {
		r.PosX, r.PosY = 7, 14
		r.ConsumedEvents = append(r.ConsumedEvents, "B")
	})
	seal := f.send(t, runID, 0, "north", "") // b
	f.restart(t)
	_, npc := lastMove(t, f.run(t, runID))
	step := runhost.LoggedNarration{Kind: dungeon.NarrateStep, Actor: &runhost.LoggedName{Name: "delve"}, Name: "north"}
	wall := runhost.LoggedNarration{Kind: dungeon.NarrateWallAppeared, Actor: &runhost.LoggedName{Name: hero.Name}, Name: "delve"}
	if !reflect.DeepEqual(npc.Narration, []runhost.LoggedNarration{step, wall}) {
		t.Fatalf("npc row %+v", npc.Narration)
	}
	log := f.run(t, runID).Log
	if _, err := f.svc.Command(context.Background(), seal); err != nil || !reflect.DeepEqual(f.run(t, runID).Log, log) {
		t.Fatalf("exact retry changed the log: %v", err)
	}

	// The sealed B steps, bumps the mover on the actor row and sends it back.
	f.send(t, runID, 0, "south", "")
	actor, npc := lastMove(t, f.run(t, runID))
	if actor.WallBump == "" || !slices.Equal(kinds(npc.Narration), []corebattle.NarrationKind{dungeon.NarrateStep}) {
		t.Fatalf("sealed B rows %+v / %+v", actor, npc)
	}

	// The rest speaks and heals on the actor row.
	rest, enter := placeBefore(t, mapDef(t, dungeon.NativeMap17ID), 2, 'n')
	f.stage(t, runID, func(r *dungeon.Run) { r.MapVariant, r.PosX, r.PosY = 2, rest[0], rest[1] })
	f.send(t, runID, 0, string(enter), "")
	f.restart(t)
	actor, npc = lastMove(t, f.run(t, runID))
	healed := corebattle.NarrateHealed
	if !slices.Equal(kinds(actor.Narration), []corebattle.NarrationKind{dungeon.NarrateRested, healed, healed}) || actor.Narration[1].Target.Name != hero.Name ||
		!slices.Equal(kinds(npc.Narration), []corebattle.NarrationKind{dungeon.NarrateStep}) {
		t.Fatalf("rest rows %+v / %+v", actor, npc)
	}
}

// placeBefore is the cell next to the first sym of variant, and the way in.
func placeBefore(t *testing.T, d dungeon.Dungeon, variant int, sym byte) ([2]int, dungeon.Direction) {
	t.Helper()
	fl := d.Variants[variant-1]
	for _, p := range cellOf(fl, sym) {
		if from, dir := approach(fl, p); dir != "" {
			return from, dir
		}
	}
	t.Fatalf("no way onto %q", sym)
	return [2]int{}, ""
}

// A move's item188 pass names each revived member on the actor row
// (_battle.cgi reset_status_all), and a spawn lists its enemies on the NPC row.
func TestRunMoveNarratesResetRevival(t *testing.T) {
	f := newRunFixture(t, 2)
	runID := f.enterParty(t)
	f.send(t, runID, 0, "advance", "")
	f.stage(t, runID, func(r *dungeon.Run) {
		r.Actor(f.actors[0].ID).ItemDefinitionIDs = []string{"item-188"}
		r.Actor(f.actors[1].ID).HP = 0
	})
	f.send(t, runID, 0, "north", "")
	f.restart(t)
	actor, npc := lastMove(t, f.run(t, runID))
	if len(actor.Narration) != 1 || actor.Narration[0].Kind != corebattle.NarrateResetRevival || actor.Narration[0].Target.Name != f.actors[1].Name {
		t.Fatalf("revival %+v", actor.Narration)
	}
	if got := kinds(npc.Narration); !slices.Equal(got, []corebattle.NarrationKind{dungeon.NarrateStep, corebattle.NarrateEnemyAppeared}) || !npc.Narration[1].Target.NPC {
		t.Fatalf("spawn %+v", npc.Narration)
	}
}
