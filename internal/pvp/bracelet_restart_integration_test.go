package pvp_test

import (
	"slices"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/pvp"
)

func TestFallenBraceletStartsNextTeamRound(t *testing.T) {
	for _, draw := range []bool{false, true} {
		t.Run(map[bool]string{false: "opponent alive", true: "draw, no targets"}[draw], func(t *testing.T) {
			f := newMatchFixture(t, 3, pvp.ColorRed, pvp.ColorBlue)
			entry, err := f.start(t, 0)
			if err != nil {
				t.Fatal(err)
			}
			runID := entry.Command.RunID
			actor, opponent := f.actors[0], f.actors[1]
			repo, err := database.NewInventoryRepository(f.db)
			if err != nil {
				t.Fatal(err)
			}
			inv, err := repo.FindByCharacterID(t.Context(), actor.ID)
			if err != nil {
				t.Fatal(err)
			}
			bracelet, err := item.NewInstance("item-110", 1)
			if err != nil {
				t.Fatal(err)
			}
			if err := inv.Add(bracelet); err != nil {
				t.Fatal(err)
			}
			if err := repo.Save(t.Context(), inv); err != nil {
				t.Fatal(err)
			}
			f.stage(t, runID, func(r *pvp.Run) {
				r.Actor(actor.ID).HP = 0
				r.Actor(actor.ID).SetHeldTool("item-110")
				r.Actor(opponent.ID).HP = 10
				if draw {
					r.Actor(opponent.ID).HP = 0
				}
			})
			acted := f.run(t, runID).LastActions[actor.ID]
			command := f.send(t, runID, 0, "start", "")
			r := f.run(t, runID)
			wearer := r.Actor(actor.ID)
			if r.Round != 2 || len(r.Roster) != 2 || !slices.Contains(r.Roster, actor.ID) || !slices.Contains(r.Roster, opponent.ID) || !r.LastActions[actor.ID].Equal(acted) || wearer.HP != wearer.MaxHP || r.Actor(opponent.ID).HP != r.Actor(opponent.ID).MaxHP || len(wearer.ConsumedItems) != 1 || wearer.Gear.AccessoryID != "item-110" || wearer.HeldToolID == nil || *wearer.HeldToolID != "" {
				t.Fatal("round, roster, wait or hand mismatch", r)
			}
			var broke, hit bool
			for _, row := range r.Log {
				for _, n := range row.Narration {
					if n.Kind == corebattle.NarrateItemShattered && n.Target != nil && n.Target.Name == actor.Name {
						broke = true
					}
					if n.Kind == corebattle.NarrateDied && n.Target != nil && n.Target.Name == opponent.Name {
						hit = true
					}
				}
			}
			if !broke || hit == draw {
				t.Fatal("wrong targets", r.Log)
			}
			f.restart(t)
			if _, err := f.svc.Command(t.Context(), command); err != nil {
				t.Fatal("replay", err)
			}
			inv, err = repo.FindByCharacterID(t.Context(), actor.ID)
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := inv.Find(bracelet.ID); ok {
				t.Fatal("bracelet was never settled")
			}
		})
	}
}
