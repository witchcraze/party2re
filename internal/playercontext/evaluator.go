package playercontext

import (
	"time"

	"github.com/witchcraze/party2re/internal/core/character"
)

// LocationTown is the initial observation scene; facility scenes are added later.
const LocationTown = "town"

// Snapshot holds the read state shared by availability evaluation and its caller.
// Sleeping includes pending wake recovery after the sleep duration has elapsed.
type Snapshot struct {
	Character      character.Character
	Sleeping       bool
	CanWake        bool
	SleepRemaining time.Duration
	LocationID     string
	Activities     []Activity
	// SceneActions are the location-bound commands the observed scene admits;
	// nil during an activity, which decides its own commands.
	SceneActions []string
	// ActionWait is the remaining legacy action wait; zero when none.
	ActionWait time.Duration
}

// Evaluator applies one availability rule, honoring action-specific exemptions.
type Evaluator interface {
	Allows(action ActionDefinition, snapshot *Snapshot) bool
}

func defaultEvaluators() []Evaluator {
	return []Evaluator{DeadGate{}, FatigueGate{}, SleepGate{}, LocationGate{}}
}

// Restriction names what sleep must cure before the character can run action,
// "fatigue" or "dead", and is empty when neither stops it. Fatigue comes first,
// as the original's message does (lib/quest.cgi check_create_quest).
func Restriction(action ActionDefinition, snapshot *Snapshot) string {
	switch {
	case !(FatigueGate{}).Allows(action, snapshot):
		return "fatigue"
	case !(DeadGate{}).Allows(action, snapshot):
		return "dead"
	}
	return ""
}

// Evaluate returns eligible top-level ActionIDs in catalog order, those that the
// action wait holds back included: as in the original, whoever waits sees what can
// be done next (lib/system.cgi:603-609). Execution services still validate
// request-specific amounts, items and other prerequisites.
func Evaluate(snapshot Snapshot) []string {
	return evaluate(DefaultCatalog, &snapshot, defaultEvaluators())
}

func evaluate(catalog []ActionDefinition, snapshot *Snapshot, evaluators []Evaluator) []string {
	ids := make([]string, 0, len(catalog))
	location := activityLocation(snapshot.ActiveActivities())
	for _, action := range catalog {
		if action.ActivityKind != "" {
			if continuationAllowed(action, snapshot, location) {
				ids = append(ids, action.ID)
			}
			continue
		}
		if location != "" && !action.ActivityExempt && !activityAdmits(action, snapshot, location) {
			continue
		}
		allowed := true
		for _, evaluator := range evaluators {
			if !evaluator.Allows(action, snapshot) {
				allowed = false
				break
			}
		}
		if allowed {
			ids = append(ids, action.ID)
		}
	}
	return ids
}
