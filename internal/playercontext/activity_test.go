package playercontext

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/scheduling"
	"github.com/witchcraze/party2re/internal/runhost"
)

func TestActivityAuthorityAndContinuationGates(t *testing.T) {
	s, store, readers, _ := navigationFixture(t)
	ctx := readers.ctx
	store.selection = Selection{Destination: "bank"}
	activity := Activity{Kind: "pvp", ID: "room", Role: "leader", Phase: "recruiting", Actions: []string{"pvp_kick"}}
	s.readActivities = func(got context.Context, owner, actor string) ([]Activity, error) {
		if got != ctx || owner != "owner" || actor != "hero" {
			t.Fatal("lost owned identity/context")
		}
		return []Activity{activity}, nil
	}
	r, err := s.Query(ctx, "hero", "owner")
	if err != nil || r.Snapshot.LocationID != "pvp" || r.Navigation != nil || store.reads != 0 {
		t.Fatalf("active authority: %+v %v reads=%d", r, err, store.reads)
	}
	if !slices.Contains(r.AvailableActions, "pvp_kick") || slices.Contains(r.AvailableActions, "bank_deposit") || slices.Contains(r.AvailableActions, "pvp_leave") {
		t.Fatalf("role/phase eligibility: %v", r.AvailableActions)
	}
	// Unfinished work conflicts with the room; only verified recovery is allowed.
	readers.actions = []scheduling.ScheduledAction{{ID: "work", State: scheduling.StateProcessing}}
	activity.Actions = []string{"pvp_kick", "gvg_leave"}
	r, err = s.Query(ctx, "hero", "owner")
	if err != nil || r.Snapshot.LocationID != "activity_conflict" || slices.Contains(r.AvailableActions, "pvp_kick") || slices.Contains(r.AvailableActions, "gvg_leave") {
		t.Fatalf("conflict: %+v %v", r, err)
	}
	activity.Kind, activity.Actions = "gvg", []string{"gvg_start", "gvg_leave"}
	r, err = s.Query(ctx, "hero", "owner")
	if err != nil || !slices.Contains(r.AvailableActions, "gvg_leave") || !slices.Contains(r.AvailableActions, "rescue_request") || len(r.Snapshot.OngoingActions) != 1 {
		t.Fatalf("verified recovery: %+v %v", r, err)
	}
	if _, err := s.Enter(ctx, "owner", "hero", "bank"); !errors.Is(err, ErrNavigationUnavailable) {
		t.Fatalf("navigation escaped activity: %v", err)
	}
}

func TestActivityReadFailuresAndOwnership(t *testing.T) {
	s, _, readers, _ := navigationFixture(t)
	ctx := readers.ctx
	want := errors.New("activity storage unavailable")
	calls := 0
	s.readActivities = func(context.Context, string, string) ([]Activity, error) { calls++; return nil, want }
	if _, err := s.Query(ctx, "hero", "other"); !errors.Is(err, ErrNavigationForbidden) || calls != 0 {
		t.Fatalf("ownership: %v calls=%d", err, calls)
	}
	if _, err := s.Query(ctx, "hero", "owner"); !errors.Is(err, want) || calls != 1 {
		t.Fatalf("required read: %v calls=%d", err, calls)
	}
}

func TestFacilityAndTerminalWorkEligibility(t *testing.T) {
	readers := &queryReaders{character: character.Character{ID: "hero", PlayerID: "owner", Money: 100}, ctx: context.Background()}
	ctx := readers.ctx
	store := &navigationStore{selection: Selection{Destination: "bank"}}
	s := NewService(readers, readers, readers, WithNavigation(store,
		SceneDefinition{ID: "town", Pageable: true},
		SceneDefinition{ID: "bank", Parent: "town", Actions: []string{"bank_deposit"}},
	))
	readers.actions = []scheduling.ScheduledAction{{ID: "completed", State: scheduling.StateCompleted}, {ID: "failed", State: scheduling.StateFailed}}
	r, err := s.Query(ctx, "hero", "owner")
	if err != nil || r.Snapshot.LocationID != "bank" || len(r.Snapshot.OngoingActions) != 0 || !slices.Contains(r.AvailableActions, "bank_deposit") || slices.Contains(r.AvailableActions, "home_sleep") || slices.Contains(r.AvailableActions, "adventure_start") {
		t.Fatalf("facility and terminal work: %+v %v", r, err)
	}
}

func TestLinkedPartyRunIsOneActivity(t *testing.T) {
	snapshot := healthySnapshot()
	snapshot.Activities = []Activity{
		{Kind: "party", ID: "party", Actions: []string{"party_kick", "party_start", "party_leave"}},
		{Kind: "adventure", ID: "run", PartyID: "party", Actions: []string{"run_operation", "run_exit"}},
	}
	if got := activityLocation(snapshot.ActiveActivities()); got != "adventure" {
		t.Fatalf("linked run misclassified: %s", got)
	}
	actions := Evaluate(snapshot)
	if !slices.Contains(actions, "run_operation") || slices.Contains(actions, "party_start") || slices.Contains(actions, "party_kick") || !slices.Contains(actions, "party_leave") {
		t.Fatalf("linked continuation: %v", actions)
	}
	snapshot.Activities = append(snapshot.Activities, Activity{Kind: "challenge", ID: "other-run", PartyID: "party", Actions: []string{"challenge_advance"}})
	if got := activityLocation(snapshot.ActiveActivities()); got != "activity_conflict" {
		t.Fatalf("contradictory linked runs: %s", got)
	}
	if slices.Contains(Evaluate(snapshot), "dungeon_move") {
		t.Fatal("conflict exposed combat continuation")
	}
}

func TestRunObserverMapsActivitiesSharesObservationAndFailsClosed(t *testing.T) {
	s, store, readers, _ := navigationFixture(t)
	ctx := readers.ctx
	store.selection = Selection{Destination: "bank"}
	calls := 0
	var obs *runhost.Observation
	var obsErr error
	WithRunObserver(func(got context.Context, owner, actor string) (*runhost.Observation, error) {
		if got != ctx || owner != "owner" || actor != "hero" {
			t.Fatal("lost owned identity/context")
		}
		calls++
		return obs, obsErr
	})(s)

	obs = &runhost.Observation{
		ActorRun: runhost.ActorRun{RunID: "run-1", Version: 3, Round: 2, PartyID: "party-1", Role: "leader"},
		Choices: []runhost.OperationChoice{
			{Action: "attack", Submittable: true},
			{Action: "slash", Submittable: true},
			{Action: "chest", Submittable: true},
			{Action: "exit", Submittable: true},
			{Action: "invite", Submittable: true},
			{Action: "gated", Submittable: false},
		},
	}
	if _, err := s.Query(ctx, "hero", "other"); !errors.Is(err, ErrNavigationForbidden) || calls != 0 {
		t.Fatalf("ownership: %v calls=%d", err, calls)
	}
	r, err := s.Query(ctx, "hero", "owner")
	if err != nil || calls != 1 || r.Run != obs || r.Snapshot.LocationID != "adventure" || r.Navigation != nil || store.reads != 0 {
		t.Fatalf("shared run observation: %+v err=%v calls=%d", r, err, calls)
	}
	if len(r.Snapshot.Activities) != 1 || r.Snapshot.Activities[0].Revision != 3 || !slices.Equal(r.Snapshot.Activities[0].Actions, []string{"run_operation", "run_chest", "run_exit", "run_invite"}) {
		t.Fatalf("mapped activity: %+v", r.Snapshot.Activities)
	}
	if !slices.Equal(r.AvailableActions, []string{"rescue_request", "presence_enter", "presence_refresh", "run_operation", "run_chest", "run_exit", "run_invite"}) {
		t.Fatalf("available actions: %v", r.AvailableActions)
	}

	// IdleDue and TimerPending map recovery_pending and block wake without readActivities.
	readers.character.PendingWake = true
	obs.IdleDue = true
	obs.Recipient.TimerPending = true
	r, err = s.Query(ctx, "hero", "owner")
	if err != nil || r.Snapshot.CanWake || !r.Snapshot.Sleeping || r.Snapshot.Activities[0].Phase != "recovery_pending" || !slices.Contains(r.AvailableActions, "run_recover") {
		t.Fatalf("recovery state: %+v err=%v", r, err)
	}

	obsErr = errors.New("run storage unavailable")
	if got, err := s.Query(ctx, "hero", "owner"); !errors.Is(err, obsErr) || got.Run != nil || got.Snapshot.LocationID != "" {
		t.Fatalf("observation failure must fail closed: %+v err=%v", got, err)
	}
}

func TestSleepPreemptsSingleLiveActivityAndRestoresOnWake(t *testing.T) {
	cases := []struct {
		name     string
		activity Activity
		contID   string
		leaveID  string
	}{
		{
			name:     "adventure",
			activity: Activity{Kind: "adventure", ID: "run-1", Phase: "active", Actions: []string{"run_operation", "run_exit"}},
			contID:   "run_operation",
			leaveID:  "run_exit",
		},
		{
			name:     "idle adventure",
			activity: Activity{Kind: "adventure", ID: "run-1", Phase: "idle_due", Actions: []string{"run_operation", "run_exit", "run_recover"}},
			contID:   "run_operation",
			leaveID:  "run_exit",
		},
		{
			name:     "gvg",
			activity: Activity{Kind: "gvg", ID: "room-1", Phase: "recruiting", Actions: []string{"gvg_start", "gvg_leave"}},
			contID:   "gvg_start",
			leaveID:  "gvg_leave",
		},
		{
			name:     "casino",
			activity: Activity{Kind: "casino", ID: "casino-1", Phase: "playing", Actions: []string{"casino_room_action", "casino_room_leave"}},
			contID:   "casino_room_action",
			leaveID:  "casino_room_leave",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			snapshot := healthySnapshot()
			snapshot.Activities = []Activity{tc.activity}
			snapshot.Sleeping = true
			snapshot.SleepRemaining = time.Hour

			if got := activityLocation(snapshot.ActiveActivities()); got != "sleep" {
				t.Fatalf("active sleep location = %q, want sleep", got)
			}
			actions := Evaluate(snapshot)
			if tc.activity.Phase == "idle_due" && !slices.Contains(actions, "run_recover") {
				t.Fatalf("missing idle recovery: %v", actions)
			}
			if slices.Contains(actions, tc.contID) || slices.Contains(actions, tc.leaveID) || slices.Contains(actions, "home_wake") {
				t.Fatalf("sleeping actions leaked %v", actions)
			}
			if !slices.Contains(actions, "rescue_request") || !slices.Contains(actions, "presence_refresh") {
				t.Fatalf("missing exempt actions: %v", actions)
			}

			// Expired sleep waiting for Wake still preempts the live room and offers Wake.
			snapshot.SleepRemaining = 0
			snapshot.CanWake = true
			if got := activityLocation(snapshot.ActiveActivities()); got != "sleep" {
				t.Fatalf("pending wake location = %q, want sleep", got)
			}
			actions = Evaluate(snapshot)
			if !slices.Contains(actions, "home_wake") || slices.Contains(actions, tc.contID) || slices.Contains(actions, tc.leaveID) {
				t.Fatalf("pending wake actions = %v", actions)
			}

			// After Wake clears sleep, the surviving room resumes cleanly.
			snapshot.Sleeping = false
			snapshot.CanWake = false
			if got := activityLocation(snapshot.ActiveActivities()); got != tc.activity.Kind {
				t.Fatalf("awake location = %q, want %s", got, tc.activity.Kind)
			}
			actions = Evaluate(snapshot)
			if !slices.Contains(actions, tc.contID) || !slices.Contains(actions, tc.leaveID) {
				t.Fatalf("awake actions missing %s/%s: %v", tc.contID, tc.leaveID, actions)
			}
		})
	}

	// Linked party + run is still one live activity preempted by sleep.
	linked := healthySnapshot()
	linked.Sleeping = true
	linked.SleepRemaining = time.Minute
	linked.Activities = []Activity{
		{Kind: "party", ID: "party-1", Phase: "in_progress", Actions: []string{"party_leave"}},
		{Kind: "adventure", ID: "run-1", PartyID: "party-1", Phase: "active", Actions: []string{"run_operation", "run_exit"}},
	}
	if got := activityLocation(linked.ActiveActivities()); got != "sleep" {
		t.Fatalf("linked sleep location = %q, want sleep", got)
	}
	if actions := Evaluate(linked); slices.Contains(actions, "party_leave") || slices.Contains(actions, "run_exit") || slices.Contains(actions, "run_operation") {
		t.Fatalf("linked sleep leaked actions: %v", actions)
	}

	// Timeout recovery (BlocksWake / recovery_pending) stays an activity_conflict with run_recover.
	recovery := healthySnapshot()
	recovery.Sleeping = true
	recovery.CanWake = false
	recovery.Activities = []Activity{{Kind: "adventure", ID: "run-1", Phase: "recovery_pending", BlocksWake: true, Actions: []string{"run_recover"}}}
	if got := activityLocation(recovery.ActiveActivities()); got != "activity_conflict" {
		t.Fatalf("recovery location = %q, want activity_conflict", got)
	}
	if actions := Evaluate(recovery); !slices.Contains(actions, "run_recover") || slices.Contains(actions, "home_wake") {
		t.Fatalf("recovery actions = %v", actions)
	}
}

type stubActivitySource struct {
	fact *Activity
	err  error
}

func (s stubActivitySource) ReadActivity(context.Context, string, string) (*Activity, error) {
	return s.fact, s.err
}

type stubSpectating struct {
	room *runhost.Spectation
	err  error
}

func (stubSpectating) LeaveRoom(context.Context, string, string, string) (*runhost.DeliveryOutcome, error) {
	return nil, nil
}

func (s stubSpectating) SpectateRoom(context.Context, string, string) (*runhost.Spectation, error) {
	return s.room, s.err
}

func (s stubSpectating) AdmitSpectator(context.Context, string, string) error { return nil }

func TestActivityHubCompositionAndErrorPropagation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	hub := ActivityHub{
		Runs: func(context.Context, string, string) (*runhost.Observation, error) {
			return &runhost.Observation{ActorRun: runhost.ActorRun{RunID: "run-1", Role: RoleLeader}}, nil
		},
		Sources: ActivitySources{
			nil,
			stubActivitySource{fact: nil},
			stubActivitySource{fact: &Activity{Kind: "party", ID: "p1", Role: RoleMember}},
			stubActivitySource{fact: &Activity{Kind: "casino", ID: "c1", Role: RoleSpectator}},
		},
	}

	other, err := hub.ReadOther(ctx, "owner", "hero")
	if err != nil || len(other) != 2 || other[0].Kind != "party" || other[1].Kind != "casino" {
		t.Fatalf("ReadOther = %+v %v", other, err)
	}
	kinds, err := hub.ActivityKinds(ctx, "owner", "hero")
	if err != nil || !slices.Equal(kinds, []string{"adventure", "party", "casino"}) {
		t.Fatalf("ActivityKinds = %v %v", kinds, err)
	}

	runErr := errors.New("run reader down")
	hub.Runs = func(context.Context, string, string) (*runhost.Observation, error) { return nil, runErr }
	if _, err := hub.ActivityKinds(ctx, "owner", "hero"); !errors.Is(err, runErr) {
		t.Fatalf("run error not propagated: %v", err)
	}

	sourceErr := errors.New("source down")
	hub.Runs = nil
	hub.Sources = ActivitySources{
		stubActivitySource{fact: &Activity{Kind: "party", ID: "p1"}},
		stubActivitySource{err: sourceErr},
	}
	if facts, err := hub.ReadOther(ctx, "owner", "hero"); facts != nil || !errors.Is(err, sourceErr) {
		t.Fatalf("source error not propagated: %+v %v", facts, err)
	}
}

func TestPublicActivitySourcesEvaluateEveryRequiredSource(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	want := errors.New("later source failed")
	hub := ActivityHub{
		Public: PublicActivitySources{
			nil,
			PublicActivitySourceFunc(func(context.Context, string) (bool, error) { return true, nil }),
			PublicActivitySourceFunc(func(context.Context, string) (bool, error) { return false, want }),
		},
	}
	if got, err := hub.PublicActivity(ctx, "hero"); got != PublicActivityNone || !errors.Is(err, want) {
		t.Fatalf("public error masked by earlier active source: got=%q err=%v", got, err)
	}

	hub.Public = PublicActivitySources{
		PublicActivitySourceFunc(func(context.Context, string) (bool, error) { return false, nil }),
		PublicActivitySourceFunc(func(context.Context, string) (bool, error) { return true, nil }),
	}
	hub.HiddenPublic = PublicActivitySources{
		PublicActivitySourceFunc(func(context.Context, string) (bool, error) { return false, want }),
	}
	if got, err := hub.PublicActivity(ctx, "hero"); got != PublicActivityNone || !errors.Is(err, want) {
		t.Fatalf("hidden error masked by active public source: got=%q err=%v", got, err)
	}

	hub.HiddenPublic = PublicActivitySources{
		PublicActivitySourceFunc(func(context.Context, string) (bool, error) { return true, nil }),
	}
	if got, err := hub.PublicActivity(ctx, "hero"); err != nil || got != PublicActivityQuest {
		t.Fatalf("quest precedence: got=%q err=%v", got, err)
	}

	hub.Public = nil
	if got, err := hub.PublicActivity(ctx, "hero"); err != nil || got != PublicActivityHidden {
		t.Fatalf("hidden only: got=%q err=%v", got, err)
	}
}

func TestObserveSpectatedRoom(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	room := &runhost.Spectation{Name: "arena"}
	if got, err := ObserveSpectatedRoom(stubSpectating{room: room})(ctx, "hero", "r1"); err != nil || got != room {
		t.Fatalf("present: %+v %v", got, err)
	}
	if got, err := ObserveSpectatedRoom(stubSpectating{})(ctx, "hero", "r1"); err != nil || got != nil {
		t.Fatalf("absent: %+v %v", got, err)
	}
	want := errors.New("spectate down")
	if got, err := ObserveSpectatedRoom(stubSpectating{err: want})(ctx, "hero", "r1"); got != nil || !errors.Is(err, want) {
		t.Fatalf("error: %+v %v", got, err)
	}
}
