package runhost

import (
	"maps"
	"slices"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/core/random"
)

const jobRecallItem = "item-168"

// JobRecallSelectionError carries the private reply for an unmatched held-tool input.
type JobRecallSelectionError struct {
	ActorName    string
	HasHistory   bool
	RecordedJobs []string
}

func (*JobRecallSelectionError) Error() string { return "no job selected for held job recall" }

func recordedJobs(a *corebattle.LifetimeActor, catalog job.DefinitionProvider) []job.Definition {
	var jobs []job.Definition
	if catalog != nil {
		for _, id := range slices.Sorted(maps.Keys(a.JobHistory)) {
			if def, err := catalog.FindByID(id); err == nil {
				jobs = append(jobs, def)
			}
		}
	}
	return jobs
}

func (o *operations) jobRecallID(input string) string {
	if _, recorded := o.actor.JobHistory[input]; !recorded && input != "" {
		for _, def := range recordedJobs(o.actor, o.ctx.Jobs) {
			if def.Name == input {
				return def.ID
			}
		}
	}
	return input
}

func selectsRecallJob(a *corebattle.LifetimeActor, args []string) bool {
	if len(args) == 0 || args[0] == "" || args[0] == a.Jobs.JobID || args[0] == a.Jobs.OldJobID {
		return false
	}
	_, recorded := a.JobHistory[args[0]]
	return recorded
}

func bindJobRecall(action *parsedAction, actorID string, catalog job.DefinitionProvider) {
	execute, args := action.Execute, action.Arguments
	action.Execute = func(s *corebattle.LifetimeState, rng random.Generator) (corebattle.PlayerActionFacts, error) {
		a := findActor(s.Actors, actorID)
		if selectsRecallJob(a, args) {
			return execute(s, rng)
		}
		// The source checks the selection only when the actor can use the tool.
		reply := &JobRecallSelectionError{ActorName: a.Name, HasHistory: len(a.JobHistory) != 0}
		for _, def := range recordedJobs(a, catalog) {
			if def.ID != "starter" {
				reply.RecordedJobs = append(reply.RecordedJobs, def.Name)
			}
		}
		return corebattle.PlayerActionFacts{}, reply
	}
}
