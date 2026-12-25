package playercontext

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/witchcraze/party2re/internal/core/scheduling"
	"github.com/witchcraze/party2re/internal/runhost"
)

// Activity roles exposed in context responses and shared across features.
const (
	RoleLeader    = runhost.RoleLeader
	RoleMember    = runhost.RoleMember
	RoleSpectator = runhost.RoleSpectator
	RoleActor     = "actor"
)

// Shared activity phases owned by PlayerContext.
const (
	PhaseActive          = "active"
	PhaseIdleDue         = "idle_due"
	PhaseRecoveryPending = "recovery_pending"
	PhaseSleeping        = "sleeping"
)

// WaitingRoomTalkActions returns the log actions every member of a round-0
// Party, PvP or GvG room may use (_skill.cgi:163–168, party.cgi:20–27).
func WaitingRoomTalkActions() []string {
	return []string{"place_say", "place_whisper", "place_screenshot"}
}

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
	// Detail carries an optional, already-authorized presentation snapshot
	// read by the owning feature alongside this fact, never serialized directly.
	Detail any `json:"-"`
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

// ActivitySource reads one feature's owned activity without leaking raw state.
// A nil Activity with a nil error means the character has no activity in this feature.
type ActivitySource interface {
	ReadActivity(ctx context.Context, playerID, characterID string) (*Activity, error)
}

// ActivitySources composes feature activity sources in registration order.
type ActivitySources []ActivitySource

// Read returns all active feature facts for the character, failing fast on error.
func (sources ActivitySources) Read(ctx context.Context, playerID, characterID string) ([]Activity, error) {
	facts := []Activity{}
	for _, source := range sources {
		if source == nil {
			continue
		}
		fact, err := source.ReadActivity(ctx, playerID, characterID)
		if err != nil {
			return nil, err
		}
		if fact != nil {
			facts = append(facts, *fact)
		}
	}
	return facts, nil
}

// ActivityHub composes the run observer and feature activity sources for
// PlayerContext queries, public inspection and rescue checks.
type ActivityHub struct {
	Runs         RunObserver
	Sources      ActivitySources
	Public       PublicActivitySources
	HiddenPublic PublicActivitySources
}

// ObserveRun reads the character's active run of any routed kind.
func (h ActivityHub) ObserveRun(ctx context.Context, playerID, characterID string) (*runhost.Observation, error) {
	if h.Runs == nil {
		return nil, nil
	}
	run, err := h.Runs(ctx, playerID, characterID)
	if err != nil {
		return nil, fmt.Errorf("run activity: %w", err)
	}
	return run, nil
}

// ReadOther returns all non-run feature activities.
func (h ActivityHub) ReadOther(ctx context.Context, playerID, characterID string) ([]Activity, error) {
	return h.Sources.Read(ctx, playerID, characterID)
}

// ReadAll returns the active run (when any) followed by all other feature activities.
func (h ActivityHub) ReadAll(ctx context.Context, playerID, characterID string) ([]Activity, error) {
	facts := []Activity{}
	run, err := h.ObserveRun(ctx, playerID, characterID)
	if err != nil {
		return nil, err
	}
	if run != nil {
		facts = append(facts, RunActivity(run))
	}
	other, err := h.ReadOther(ctx, playerID, characterID)
	if err != nil {
		return nil, err
	}
	return append(facts, other...), nil
}

// ActivityKinds adapts the full activity observation to rescue's activity port.
func (h ActivityHub) ActivityKinds(ctx context.Context, playerID, characterID string) ([]string, error) {
	facts, err := h.ReadAll(ctx, playerID, characterID)
	if err != nil {
		return nil, err
	}
	kinds := make([]string, 0, len(facts))
	for _, f := range facts {
		kinds = append(kinds, f.Kind)
	}
	return kinds, nil
}

// PublicActivity evaluates every required public activity source and reports
// quest activity, hidden activity (such as a Casino game room), or none.
func (h ActivityHub) PublicActivity(ctx context.Context, characterID string) (PublicActivityKind, error) {
	quest, err := h.Public.HasPublicActivity(ctx, characterID)
	if err != nil {
		return PublicActivityNone, err
	}
	hidden, err := h.HiddenPublic.HasPublicActivity(ctx, characterID)
	if err != nil {
		return PublicActivityNone, err
	}
	if quest {
		return PublicActivityQuest, nil
	}
	if hidden {
		return PublicActivityHidden, nil
	}
	return PublicActivityNone, nil
}

// ObserveSpectatedRoom adapts a runhost.Spectating source to SceneDefinition.ObserveSubject.
func ObserveSpectatedRoom(rooms runhost.Spectating) func(context.Context, string, string) (any, error) {
	return func(ctx context.Context, actor, roomID string) (any, error) {
		room, err := rooms.SpectateRoom(ctx, actor, roomID)
		if err != nil || room == nil {
			return nil, err
		}
		return room, nil
	}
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
	a := Activity{Kind: "adventure", ID: run.RunID, Revision: run.Version, PartyID: run.PartyID, Role: run.Role, Phase: PhaseActive, Round: run.Round, BlocksWake: run.Recipient.TimerPending, Actions: []string{}}
	if run.IdleDue {
		a.Phase = PhaseIdleDue
	}
	if run.Recipient.TimerPending {
		a.Phase = PhaseRecoveryPending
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
		phase := PhaseSleeping
		if s.CanWake {
			phase = PhaseRecoveryPending
		}
		facts = append(facts, Activity{Kind: "sleep", ID: "sleep", Role: RoleActor, Phase: phase, Actions: []string{}})
	}
	for _, a := range s.OngoingActions {
		if a.State == scheduling.StatePending || a.State == scheduling.StateProcessing {
			facts = append(facts, Activity{Kind: "scheduled", ID: a.ID, Role: RoleActor, Phase: string(a.State), Actions: []string{}})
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
			(location == "activity_conflict" || a.Phase == PhaseRecoveryPending ||
				(a.Phase == PhaseIdleDue && action.ID == "run_recover"))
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
