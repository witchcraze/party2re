package runhost

import (
	"slices"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/item"
)

// InputChoice is one value an operation's input takes: a destination, a job to
// recall or a recipient. A floor has no name of its own.
type InputChoice struct{ Value, Name string }

// StoredToolChoice is a depot tool with the values its input is limited to.
type StoredToolChoice struct {
	ID     string
	Inputs []InputChoice
}

// storedToolChoices are the depot tools c admits as its target.
func (o *operations) storedToolChoices(c candidate) []StoredToolChoice {
	if o.ctx.Callback.Assets == nil {
		return nil
	}
	rows := o.state.SelectableStoredTools(o.actor.ID, c.Action, o.ctx.Callback.Assets)
	if rows == nil {
		return nil
	}
	choices := []StoredToolChoice{}
	for _, row := range rows {
		if _, err := o.bind(c, row.DefinitionID, ""); err != nil {
			continue
		}
		choice := StoredToolChoice{ID: row.DefinitionID}
		if row.Category == item.UsageCategoryCombatOnly { // Any other tool moves to the hand unused.
			choice.Inputs = o.inputChoices(c, row.DefinitionID, row.DefinitionID)
		}
		choices = append(choices, choice)
	}
	return choices
}

// inputChoices are the destinations, jobs or recipients c takes as its input
// for tool, which is its held tool or the stored one it targets.
func (o *operations) inputChoices(c candidate, tool, target string) []InputChoice {
	var listed []InputChoice
	rule := entryTargetRules(c, c.Action)
	switch {
	case tool == jobRecallItem:
		for _, def := range recordedJobs(o.actor, o.ctx.Jobs) {
			if def.ID != "starter" && selectsRecallJob(o.actor, []string{def.ID}) {
				listed = append(listed, InputChoice{Value: def.ID, Name: def.Name})
			}
		}
	case toolSelector(tool):
		if o.ctx.ToolInputs != nil {
			listed = o.ctx.ToolInputs(tool)
		}
	case rule.input != 0 && (target != "" || rule.target == targetParticipant):
		frame := o.ctx.Callback.TargetContext
		for _, id := range slices.Concat(frame.PartyIDs, frame.EnemyIDs) {
			if a := findActor(o.state.Actors, id); a != nil {
				listed = append(listed, InputChoice{Value: id, Name: a.Name})
			}
		}
		if target != "" {
			// As with any target, the command settles a recipient; admitting each
			// one repeats the whole closure of a tool with random effects.
			return listed
		}
	}
	return slices.DeleteFunc(listed, func(choice InputChoice) bool {
		admitted := func(target string) bool {
			_, err := o.bind(c, target, choice.Value)
			return err == nil
		}
		// A skill whose target is a participant too needs one to admit the pair.
		return !admitted(target) && (rule.target != targetParticipant ||
			!slices.ContainsFunc(o.state.Actors, func(a corebattle.LifetimeActor) bool { return admitted(a.ID) }))
	})
}
