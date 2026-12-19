package playercontext

import (
	"context"
	"slices"
	"time"

	"github.com/witchcraze/party2re/internal/core/scheduling"
	"github.com/witchcraze/party2re/internal/runhost"
)

// Activity is a whitelist of owned membership/run facts, never raw feature state.
// Actions are service-verified continuation candidates, not execution approval.
type Activity struct {
	Kind       string   `json:"kind"`
	ID         string   `json:"id"`
	Role       string   `json:"role"`
	Phase      string   `json:"phase"`
	Round      int      `json:"round"`
	Revision   int      `json:"revision,omitempty"`
	Actions    []string `json:"actions"`
	PartyID    string   `json:"party_id,omitempty"`
	BlocksWake bool     `json:"-"`
	// Pace is the wait each successful continuation starts (ActionPace).
	Pace time.Duration `json:"-"`
	// MatchRoom is the waiting Party, PvP or GvG room the fact was read from.
	MatchRoom *MatchRoom `json:"-"`
}

// MatchRoom is what every member of a waiting Party, PvP or GvG room sees. An
// actor's TeamID is "allies" for Party or the team/guild color (empty until a
// PvP member chooses one).
type MatchRoom struct {
	Name       string
	Mode       string
	TargetWins int
	Actors     []runhost.ObservedActor
	Room       any
}

// ActivityReader adapts public feature services at the composition root.
// The query verifies ownership before invoking this required, read-only port.
type ActivityReader func(ctx context.Context, playerID, actorID string) ([]Activity, error)

// RunObserver reads the owned actor's active run observation once per query.
type RunObserver func(ctx context.Context, playerID, actorID string) (*runhost.Observation, error)

func WithActivities(read ActivityReader) func(*Service) {
	return func(s *Service) { s.readActivities = read }
}

// WithRunObserver shares one run observation between activity derivation and
// presentation callers.
func WithRunObserver(observe RunObserver) func(*Service) {
	return func(s *Service) { s.observeRun = observe }
}

// RunActivity maps an owned run observation to whitelisted activity facts.
func RunActivity(run *runhost.Observation) Activity {
	a := Activity{Kind: "adventure", ID: run.RunID, Revision: run.Version, PartyID: run.PartyID, Role: run.Role, Phase: "active", Round: run.Round, BlocksWake: run.Recipient.TimerPending, Actions: []string{}}
	if run.IdleDue {
		a.Phase = "idle_due"
	}
	if run.Recipient.TimerPending {
		a.Phase = "recovery_pending"
	}
	for _, c := range run.Choices {
		id := "run_operation"
		switch c.Action {
		case "chest":
			id = "run_chest"
		case "exit":
			id = "run_exit"
		case "invite":
			id = "run_invite"
		case "comment":
			id = "place_say"
		case "whisper":
			id = "place_whisper"
		case "screenshot":
			id = "place_screenshot"
		}
		if c.Submittable && !slices.Contains(a.Actions, id) {
			a.Actions = append(a.Actions, id)
		}
	}
	if run.IdleDue || run.Recipient.TimerPending {
		a.Actions = append(a.Actions, "run_recover")
	}
	return a
}

// ActiveActivities retains every unfinished fact, including elapsed work.
func (s Snapshot) ActiveActivities() []Activity {
	facts := append([]Activity{}, s.Activities...)
	for i := range facts {
		facts[i].Actions = append([]string{}, facts[i].Actions...)
	}
	if s.Sleeping {
		phase := "sleeping"
		if s.CanWake {
			phase = "recovery_pending"
		}
		facts = append(facts, Activity{Kind: "sleep", ID: "sleep", Role: "actor", Phase: phase, Actions: []string{}})
	}
	for _, a := range s.OngoingActions {
		if a.State == scheduling.StatePending || a.State == scheduling.StateProcessing {
			facts = append(facts, Activity{Kind: "scheduled", ID: a.ID, Role: "actor", Phase: string(a.State), Actions: []string{}})
		}
	}
	return facts
}

func activityLocation(facts []Activity) string {
	hasSleep := false
	blocksWake := false
	nonSleep := ""
	conflict := false
	for _, fact := range facts {
		if fact.Kind == "sleep" {
			hasSleep = true
			continue
		}
		if fact.BlocksWake {
			blocksWake = true
		}
		// An explicitly linked party roster and its run are one activity.
		if fact.Kind == "party" && slices.ContainsFunc(facts, func(run Activity) bool {
			return run.Kind == "adventure" && run.PartyID == fact.ID
		}) {
			continue
		}
		if nonSleep != "" {
			conflict = true
		} else {
			nonSleep = fact.Kind
		}
	}
	if conflict {
		return "activity_conflict"
	}
	if hasSleep {
		if blocksWake {
			return "activity_conflict"
		}
		return "sleep"
	}
	return nonSleep
}

// AllowsSleepRecovery also applies when sleep begins after the snapshot was read.
func (s *Snapshot) AllowsSleepRecovery(action ActionDefinition, location string) bool {
	if action.ActivityExempt {
		return true
	}
	if !action.Recovery {
		return false
	}
	return slices.ContainsFunc(s.Activities, func(a Activity) bool {
		return a.Kind == action.ActivityKind && slices.Contains(a.Actions, action.ID) &&
			(location == "activity_conflict" || a.Phase == "recovery_pending" ||
				(a.Phase == "idle_due" && action.ID == "run_recover"))
	})
}

func continuationAllowed(action ActionDefinition, s *Snapshot, location string) bool {
	if s.Sleeping {
		return s.AllowsSleepRecovery(action, location)
	}
	if !action.Recovery && location != action.ActivityKind {
		return false
	}
	return slices.ContainsFunc(s.Activities, func(a Activity) bool {
		return a.Kind == action.ActivityKind && slices.Contains(a.Actions, action.ID)
	})
}

// activityAdmits reports whether the current activity lists a top-level
// action, such as player_inspect or place_say, among its candidates.
func activityAdmits(action ActionDefinition, s *Snapshot, location string) bool {
	if s.Sleeping {
		return false
	}
	return slices.ContainsFunc(s.Activities, func(a Activity) bool {
		return a.Kind == location && slices.Contains(a.Actions, action.ID)
	})
}
