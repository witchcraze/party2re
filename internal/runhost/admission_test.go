package runhost

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
)

type testRun struct{ State }

func (r *testRun) Host() *State { return &r.State }

type publicRunStore struct {
	Store[testRun]
	run *testRun
	err error
}

func (s publicRunStore) FindActorRun(_ context.Context, actor string) (*testRun, error) {
	if actor != "target" {
		return nil, errors.New("wrong actor")
	}
	return s.run, s.err
}

func (s publicRunStore) FindRun(context.Context, string) (*testRun, error) {
	return nil, errors.New("unexpected FindRun")
}

type stubChars struct {
	Characters
	player string
}

func (c stubChars) FindByID(_ context.Context, id string) (corecharacter.Character, error) {
	return corecharacter.Character{ID: id, PlayerID: c.player}, nil
}

type fixedClock struct{ now time.Time }

func (c fixedClock) Now() time.Time { return c.now }

func TestHasActiveRun(t *testing.T) {
	wantErr := errors.New("read failed")
	for _, tc := range []struct {
		run *testRun
		err error
	}{
		{}, {run: &testRun{State: State{ID: "private-run"}}}, {err: wantErr},
	} {
		s := &Service[testRun, *testRun]{cfg: Config[testRun]{Store: publicRunStore{run: tc.run, err: tc.err}}}
		active, err := s.HasActiveRun(context.Background(), "target")
		if active != (tc.run != nil) || !errors.Is(err, tc.err) {
			t.Fatalf("active=%v err=%v", active, err)
		}
	}
}

func TestObserveRunUsesSingleActorReadAndChecksOwnership(t *testing.T) {
	now := time.Date(2026, 2, 1, 1, 0, 0, 0, time.UTC)
	svc := func(run *testRun, err error) *Service[testRun, *testRun] {
		return &Service[testRun, *testRun]{cfg: Config[testRun]{
			Common: Common{Characters: stubChars{player: "owner"}, Clock: fixedClock{now: now}},
			Kind:   "normal",
			Store:  publicRunStore{run: run, err: err},
		}}
	}

	if obs, err := svc(nil, nil).ObserveRun(context.Background(), "owner", "target"); err != nil || obs != nil {
		t.Fatalf("no run: obs=%+v err=%v", obs, err)
	}
	if _, err := svc(&testRun{State: State{ID: "r1", Kind: "normal", Roster: []string{"other"}, Recipients: map[string]Recipient{"other": {PlayerID: "owner"}}}}, nil).ObserveRun(context.Background(), "owner", "target"); !errors.Is(err, ErrRecovery) {
		t.Fatalf("missing roster member: %v", err)
	}
	if _, err := svc(&testRun{State: State{ID: "r1", Kind: "normal", Roster: []string{"target"}, Recipients: map[string]Recipient{"target": {PlayerID: "stranger"}}}}, nil).ObserveRun(context.Background(), "owner", "target"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("mismatched recipient owner: %v", err)
	}
	foreignKind := &testRun{State: State{ID: "r2", Kind: "sealing", Roster: []string{"target"}, Recipients: map[string]Recipient{"target": {PlayerID: "owner"}}}}
	foreignSvc := svc(foreignKind, nil)
	if obs, err := foreignSvc.ObserveRun(context.Background(), "owner", "target"); err != nil || obs != nil {
		t.Fatalf("foreign kind ObserveRun: obs=%+v err=%v", obs, err)
	}
	if active, err := foreignSvc.GetActorRun(context.Background(), "owner", "target"); err != nil || active == nil || active.RunID != "r2" {
		t.Fatalf("foreign kind GetActorRun: active=%+v err=%v", active, err)
	}
	if busy, err := foreignSvc.HasActiveRun(context.Background(), "target"); err != nil || !busy {
		t.Fatalf("foreign kind HasActiveRun: busy=%v err=%v", busy, err)
	}
	timedOut := &testRun{State: State{
		ID: "r1", Kind: "normal", Version: 4, Round: 2, LeaderID: "target", Roster: []string{"target"},
		Admission:    Admission{Speed: 18},
		LastActivity: now.Add(-1801 * time.Second),
		LastActions:  map[string]time.Time{"target": now.Add(-10 * time.Second)},
		Recipients:   map[string]Recipient{"target": {PlayerID: "owner", TimerPending: true, Pending: Earnings{Gold: 7}}},
		TimedOut:     true,
	}}
	obs, err := svc(timedOut, nil).ObserveRun(context.Background(), "owner", "target")
	if err != nil || obs == nil || obs.Version != 4 || obs.Role != "leader" || !obs.IdleDue || !obs.Recipient.TimerPending || obs.Recipient.Pending.Gold != 7 || obs.Speed != 18 {
		t.Fatalf("timed-out observation: obs=%+v err=%v", obs, err)
	}
}

type receiptStore struct {
	Store[testRun]
	receipt *Receipt
}

func (s *receiptStore) WithRunForUpdate(ctx context.Context, _ string, _ bool, fn func(context.Context) error) error {
	return fn(ctx)
}

func (s *receiptStore) FindStartKey(_ context.Context, startKey string) (string, error) {
	if s.receipt != nil {
		return s.receipt.Command.RunID, nil
	}
	return startKey, nil
}

func (s *receiptStore) FindRunReceipt(context.Context, string, string) (*Receipt, error) {
	return s.receipt, nil
}

type soloRoom struct{ Room[testRun] }

func (soloRoom) Prepare(a *Admission) error {
	a.Name = strings.TrimSpace(a.Name)
	a.StageID = strings.TrimSpace(a.StageID)
	return nil
}

func TestReplaySoloPreSpectatorAndFlaggedReceipts(t *testing.T) {
	ctx := context.Background()
	svc := func(receipt *Receipt) *Service[testRun, *testRun] {
		return &Service[testRun, *testRun]{cfg: Config[testRun]{
			Common: Common{Characters: stubChars{player: "owner"}},
			Kind:   "normal",
			Store:  &receiptStore{receipt: receipt},
			Room:   soloRoom{},
		}}
	}
	s := svc(nil)
	runID := s.ID("solo:target:before-spectating")

	legacyInput, err := json.Marshal(struct {
		Generation   string   `json:"generation"`
		PartyID      string   `json:"party_id"`
		ActorID      string   `json:"actor_id"`
		CharacterIDs []string `json:"character_ids"`
		StageID      string   `json:"stage_id"`
		Season       string   `json:"season"`
		Mode         string   `json:"mode"`
		Speed        int      `json:"speed"`
		Name         string   `json:"name,omitempty"`
		MaxMembers   int      `json:"max_members,omitempty"`
	}{
		Generation: "solo:target:before-spectating", ActorID: "target", CharacterIDs: []string{"target"},
		StageID: "stage-00", Mode: "normal", Speed: 3, Name: "receipt-review", MaxMembers: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	legacyReceipt := &Receipt{
		Command: Command{PlayerID: "owner", ActorID: "target", RunID: runID, ID: "enroll", Action: "enroll", Input: string(legacyInput)},
		Version: 1,
	}
	base := Admission{ActorID: "target", Name: "receipt-review", StageID: "stage-00", Mode: "normal", Speed: 3}

	// Pre-#3212 receipt replays when allow_spectators is omitted or false, and rejects explicit true or changed inputs.
	omitted := base
	omitted.AllowSpectators, omitted.AllowSpectatorsOmitted = true, true
	if got, err := svc(legacyReceipt).ReplaySolo(ctx, "owner", "before-spectating", omitted); err != nil || got != legacyReceipt {
		t.Fatalf("omitted pre-#3212 replay: got=%+v err=%v", got, err)
	}
	explicitFalse := base
	if got, err := svc(legacyReceipt).ReplaySolo(ctx, "owner", "before-spectating", explicitFalse); err != nil || got != legacyReceipt {
		t.Fatalf("explicit false pre-#3212 replay: got=%+v err=%v", got, err)
	}
	explicitTrue := base
	explicitTrue.AllowSpectators = true
	if _, err := svc(legacyReceipt).ReplaySolo(ctx, "owner", "before-spectating", explicitTrue); !errors.Is(err, ErrConflict) {
		t.Fatalf("explicit true against pre-#3212 receipt: %v", err)
	}
	changedName := omitted
	changedName.Name = "other"
	if _, err := svc(legacyReceipt).ReplaySolo(ctx, "owner", "before-spectating", changedName); !errors.Is(err, ErrConflict) {
		t.Fatalf("changed name: %v", err)
	}
	if _, err := svc(legacyReceipt).ReplaySolo(ctx, "stranger", "before-spectating", omitted); !errors.Is(err, ErrForbidden) {
		t.Fatalf("foreign owner: %v", err)
	}

	// #3212 receipt with allow_spectators:true serialized via Admission still replays even if key order differs.
	v3212Input, err := json.Marshal(Admission{
		Generation: "solo:target:before-spectating", ActorID: "target", CharacterIDs: []string{"target"},
		StageID: "stage-00", Mode: "normal", Speed: 3, Name: "receipt-review", MaxMembers: 1, AllowSpectators: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	v3212Receipt := &Receipt{
		Command: Command{PlayerID: "owner", ActorID: "target", RunID: runID, ID: "enroll", Action: "enroll", Input: string(v3212Input)},
		Version: 1,
	}
	if got, err := svc(v3212Receipt).ReplaySolo(ctx, "owner", "before-spectating", omitted); err != nil || got != v3212Receipt {
		t.Fatalf("#3212 true omitted replay: got=%+v err=%v", got, err)
	}
	if _, err := svc(v3212Receipt).ReplaySolo(ctx, "owner", "before-spectating", explicitFalse); !errors.Is(err, ErrConflict) {
		t.Fatalf("#3212 true explicit false: %v", err)
	}

	// New enrollmentCommand serializes explicit false, distinguishing it from omitted.
	cmdFalse, err := s.enrollmentCommand("owner", runID, soloAdmission(explicitFalse, "before-spectating"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(cmdFalse.Input, `"allow_spectators":false`) {
		t.Fatalf("expected explicit allow_spectators:false in %s", cmdFalse.Input)
	}
	newFalseReceipt := &Receipt{Command: cmdFalse, Version: 1}
	if got, err := svc(newFalseReceipt).ReplaySolo(ctx, "owner", "before-spectating", explicitFalse); err != nil || got != newFalseReceipt {
		t.Fatalf("new false exact replay: got=%+v err=%v", got, err)
	}
	for _, mismatch := range []Admission{omitted, explicitTrue} {
		if _, err := svc(newFalseReceipt).ReplaySolo(ctx, "owner", "before-spectating", mismatch); !errors.Is(err, ErrConflict) {
			t.Fatalf("new false mismatch %+v: %v", mismatch, err)
		}
	}
}

func TestResolveReceiptKeepsStrictComparisonForNonEnrollCommands(t *testing.T) {
	ctx := context.Background()
	cause := errors.New("ambiguous commit")
	svc := func(saved *Receipt) *Service[testRun, *testRun] {
		return &Service[testRun, *testRun]{cfg: Config[testRun]{
			Kind:  "normal",
			Store: &receiptStore{receipt: saved},
		}}
	}

	legacyJSON, err := json.Marshal(Admission{Generation: "solo:target:k", ActorID: "target", CharacterIDs: []string{"target"}, StageID: "stage-00", Speed: 3})
	if err != nil {
		t.Fatal(err)
	}
	normalizedJSON, err := json.Marshal(enrollmentInput{
		Admission:       Admission{Generation: "solo:target:k", ActorID: "target", CharacterIDs: []string{"target"}, StageID: "stage-00", Speed: 3},
		AllowSpectators: false,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Non-enroll commands (combat/room actions and join) must require exact Command equality.
	for _, action := range []string{"attack", "join"} {
		saved := &Receipt{
			Command: Command{PlayerID: "owner", ActorID: "target", RunID: "run-1", ID: "c1", Action: action, Input: string(legacyJSON)},
			Version: 2,
		}
		exact, err := svc(saved).resolveReceipt(ctx, saved.Command, Receipt{}, cause)
		if err != nil || exact.Version != 2 {
			t.Fatalf("%s exact resolveReceipt: got=(%+v, %v)", action, exact, err)
		}
		differing := saved.Command
		differing.Input = string(normalizedJSON)
		if _, err := svc(saved).resolveReceipt(ctx, differing, Receipt{}, cause); !errors.Is(err, cause) {
			t.Fatalf("%s differing Input matched via enrollment normalization: err=%v", action, err)
		}
	}

	// Enroll keeps enrollment normalization for #3212 receipts without allow_spectators.
	enrollSaved := &Receipt{
		Command: Command{PlayerID: "owner", ActorID: "target", RunID: "run-1", ID: "enroll", Action: "enroll", Input: string(legacyJSON)},
		Version: 1,
	}
	enrollCmd := enrollSaved.Command
	enrollCmd.Input = string(normalizedJSON)
	if got, err := svc(enrollSaved).resolveReceipt(ctx, enrollCmd, Receipt{}, cause); err != nil || got.Version != 1 {
		t.Fatalf("enroll resolveReceipt: got=(%+v, %v)", got, err)
	}
}

type rollbackReleaseStore struct {
	Store[testRun]
	saved      *Receipt
	readErr    error
	createSeen []bool
}

func (s *rollbackReleaseStore) WithRunForUpdate(ctx context.Context, _ string, create bool, fn func(context.Context) error) error {
	s.createSeen = append(s.createSeen, create)
	return fn(ctx)
}

func (s *rollbackReleaseStore) FindRunReceipt(context.Context, string, string) (*Receipt, error) {
	return s.saved, s.readErr
}

func TestResolveRolledBackRelease(t *testing.T) {
	ctx := context.Background()
	cause := errors.New("commit failed")
	cmd := Command{PlayerID: "owner", ActorID: "target", RunID: "run-1", ID: "enroll", Action: "enroll", Input: `{}`}

	// 1. Committed receipt resolves and retains the token.
	store1 := &rollbackReleaseStore{saved: &Receipt{Command: cmd, Version: 1}}
	s1 := &Service[testRun, *testRun]{cfg: Config[testRun]{Kind: "normal", Store: store1}}
	released := 0
	got, err := s1.resolveRolledBackRelease(ctx, cmd, cause, func(context.Context) error { released++; return nil })
	if err != nil || got.Version != 1 || released != 0 {
		t.Fatalf("committed resolveRolledBackRelease: got=(%+v,%v) released=%d", got, err, released)
	}
	if len(store1.createSeen) != 1 || !store1.createSeen[0] {
		t.Fatalf("expected create=true lock on reconciliation, got %v", store1.createSeen)
	}

	// 2. Unreadable receipt returns ErrRecovery and retains the token.
	readErr := errors.New("db unavailable")
	store2 := &rollbackReleaseStore{readErr: readErr}
	s2 := &Service[testRun, *testRun]{cfg: Config[testRun]{Kind: "normal", Store: store2}}
	if _, err := s2.resolveRolledBackRelease(ctx, cmd, cause, func(context.Context) error { released++; return nil }); !errors.Is(err, ErrRecovery) || !errors.Is(err, readErr) || released != 0 {
		t.Fatalf("unreadable resolveRolledBackRelease: err=%v released=%d", err, released)
	}

	// 3. Confirmed absent receipt releases the token under the run coordination lock.
	store3 := &rollbackReleaseStore{}
	s3 := &Service[testRun, *testRun]{cfg: Config[testRun]{Kind: "normal", Store: store3}}
	if _, err := s3.resolveRolledBackRelease(ctx, cmd, cause, func(context.Context) error { released++; return nil }); !errors.Is(err, cause) || released != 1 {
		t.Fatalf("absent resolveRolledBackRelease: err=%v released=%d", err, released)
	}
}

type waitingLobbyStore struct {
	Store[testRun]
	timedOut bool
	readErr  error
	markErr  error
	marked   []string
}

func (s *waitingLobbyStore) WithRunForUpdate(ctx context.Context, _ string, _ bool, fn func(context.Context) error) error {
	return fn(ctx)
}

func (s *waitingLobbyStore) FindAdmission(context.Context, string) (*Admission, error) {
	return nil, nil
}

func (s *waitingLobbyStore) IsLobbyTimedOut(context.Context, string) (bool, error) {
	return s.timedOut, s.readErr
}

func (s *waitingLobbyStore) MarkLobbyTimedOut(_ context.Context, id string) error {
	s.marked = append(s.marked, id)
	if s.markErr != nil {
		return s.markErr
	}
	s.timedOut = true
	return nil
}

func TestWithWaitingLobbyTimeoutMarker(t *testing.T) {
	ctx := context.Background()

	// 1. Failed completion read propagates without invoking fn.
	readErr := errors.New("db read failed")
	s1 := &Service[testRun, *testRun]{cfg: Config[testRun]{Kind: "normal", Store: &waitingLobbyStore{readErr: readErr}}}
	called := false
	if err := s1.WithWaitingLobby(ctx, "p1", func(context.Context) error { called = true; return nil }); !errors.Is(err, readErr) || called {
		t.Fatalf("read error: err=%v called=%v", err, called)
	}

	// 2. Marking inside WithWaitingLobby records the marker; subsequent calls return ErrLobbyTimedOut (wrapping ErrBusy).
	store2 := &waitingLobbyStore{}
	s2 := &Service[testRun, *testRun]{cfg: Config[testRun]{Kind: "normal", Store: store2}}
	if err := s2.WithWaitingLobby(ctx, "p2", func(ctx context.Context) error {
		return MarkWaitingLobbyTimedOut(ctx)
	}); err != nil {
		t.Fatalf("mark timeout: %v", err)
	}
	wantID := s2.ID("party:p2")
	if len(store2.marked) != 1 || store2.marked[0] != wantID {
		t.Fatalf("marked = %v, want [%s]", store2.marked, wantID)
	}
	called = false
	err := s2.WithWaitingLobby(ctx, "p2", func(context.Context) error { called = true; return nil })
	if !errors.Is(err, ErrLobbyTimedOut) || !errors.Is(err, ErrBusy) || called {
		t.Fatalf("after timeout: err=%v called=%v", err, called)
	}
}

type waitingScenesStore struct {
	Store[testRun]
	events     *[]string
	inTx       bool
	admission  *Admission
	receipt    *Receipt
	savedRunID string
}

func (s *waitingScenesStore) FindAdmission(context.Context, string) (*Admission, error) {
	return s.admission, nil
}

func (s *waitingScenesStore) WithRunForUpdate(ctx context.Context, _ string, _ bool, fn func(context.Context) error) error {
	*s.events = append(*s.events, "tx_begin")
	s.inTx = true
	defer func() {
		s.inTx = false
		*s.events = append(*s.events, "tx_end")
	}()
	return fn(ctx)
}

func (s *waitingScenesStore) FindRunReceipt(context.Context, string, string) (*Receipt, error) {
	return s.receipt, nil
}

func (s *waitingScenesStore) FindActorRun(context.Context, string) (*testRun, error) {
	return nil, nil
}

func (s *waitingScenesStore) EnrollRun(_ context.Context, st *State) error {
	a := st.Admission
	s.admission = &a
	return nil
}

func (s *waitingScenesStore) SaveRun(_ context.Context, r testRun, _ int) error {
	s.savedRunID = r.ID
	return nil
}

func (s *waitingScenesStore) SaveRunReceipt(_ context.Context, r Receipt) error {
	cp := r
	s.receipt = &cp
	return nil
}

type waitingScenesChars struct {
	Characters
	player string
}

func (c waitingScenesChars) FindByID(_ context.Context, id string) (corecharacter.Character, error) {
	return corecharacter.Character{ID: id, PlayerID: c.player, Stats: corecharacter.Stats{HP: 100, MaxHP: 100}}, nil
}

func (c waitingScenesChars) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	return c.FindByID(ctx, id)
}

type waitingScenesLobby struct {
	events    *[]string
	rosterErr error
}

func (l waitingScenesLobby) WithRoster(ctx context.Context, actor, partyID string, start func(context.Context, Admission) error) error {
	*l.events = append(*l.events, "with_roster")
	if l.rosterErr != nil {
		return l.rosterErr
	}
	return start(ctx, Admission{
		Generation:   "party:" + partyID,
		PartyID:      partyID,
		ActorID:      actor,
		CharacterIDs: []string{actor},
		Speed:        3,
		MaxMembers:   4,
		Actors:       []corebattle.LifetimeActor{{Participant: corebattle.Participant{ID: actor, Name: "Hero"}}},
	})
}

func (l waitingScenesLobby) CleanupLobby(context.Context, Admission) error { return nil }
func (l waitingScenesLobby) CheckSoloAdmission(context.Context, string) error {
	return nil
}

type waitingScenesRoom struct {
	Room[testRun]
}

func (waitingScenesRoom) Prepare(*Admission) error                            { return nil }
func (waitingScenesRoom) AdmitMember(context.Context, *testRun, string) error { return nil }
func (waitingScenesRoom) Open(context.Context, *testRun) (func(context.Context) error, error) {
	return nil, nil
}

func TestEnterPartyPreReadsWaitingScenesBeforeSQLTransaction(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

	t.Run("pre-reads outside tx and runs SQL-only closure inside WithRunForUpdate", func(t *testing.T) {
		var events []string
		store := &waitingScenesStore{events: &events}
		var adoptedRunID string
		var adoptedInTx bool
		svc := &Service[testRun, *testRun]{cfg: Config[testRun]{
			Common: Common{Characters: waitingScenesChars{player: "p1"}, Clock: fixedClock{now: now}},
			Kind:   "normal",
			Store:  store,
			Lobby:  waitingScenesLobby{events: &events},
			Room:   waitingScenesRoom{},
			WaitingScenes: func(_ context.Context, partyID string) (func(context.Context, string) error, error) {
				if store.inTx {
					t.Fatal("WaitingScenes pre-read ran inside SQL transaction")
				}
				if partyID != "party-1" {
					t.Fatalf("partyID = %q, want party-1", partyID)
				}
				events = append(events, "preread")
				return func(_ context.Context, runID string) error {
					adoptedInTx = store.inTx
					adoptedRunID = runID
					events = append(events, "adopt")
					return nil
				}, nil
			},
		}}

		receipt, err := svc.EnterParty(ctx, "p1", "hero", "party-1")
		if err != nil {
			t.Fatalf("EnterParty: %v", err)
		}
		if !adoptedInTx || adoptedRunID != receipt.Command.RunID || adoptedRunID != store.savedRunID {
			t.Fatalf("adoptedInTx=%v adoptedRunID=%q receiptRunID=%q savedRunID=%q", adoptedInTx, adoptedRunID, receipt.Command.RunID, store.savedRunID)
		}
		want := []string{"preread", "with_roster", "tx_begin", "adopt", "tx_end"}
		if len(events) != len(want) {
			t.Fatalf("events = %v, want %v", events, want)
		}
		for i := range want {
			if events[i] != want[i] {
				t.Fatalf("events = %v, want %v", events, want)
			}
		}
	})

	t.Run("nil closure from WaitingScenes is a no-op", func(t *testing.T) {
		var events []string
		store := &waitingScenesStore{events: &events}
		svc := &Service[testRun, *testRun]{cfg: Config[testRun]{
			Common: Common{Characters: waitingScenesChars{player: "p1"}, Clock: fixedClock{now: now}},
			Kind:   "normal",
			Store:  store,
			Lobby:  waitingScenesLobby{events: &events},
			Room:   waitingScenesRoom{},
			WaitingScenes: func(context.Context, string) (func(context.Context, string) error, error) {
				events = append(events, "preread")
				return nil, nil
			},
		}}
		if _, err := svc.EnterParty(ctx, "p1", "hero", "party-2"); err != nil {
			t.Fatalf("EnterParty: %v", err)
		}
	})

	t.Run("WaitingScenes error fails closed before WithRoster or SQL transaction", func(t *testing.T) {
		var events []string
		store := &waitingScenesStore{events: &events}
		readErr := errors.New("valkey unavailable")
		svc := &Service[testRun, *testRun]{cfg: Config[testRun]{
			Common: Common{Characters: waitingScenesChars{player: "p1"}, Clock: fixedClock{now: now}},
			Kind:   "normal",
			Store:  store,
			Lobby:  waitingScenesLobby{events: &events},
			Room:   waitingScenesRoom{},
			WaitingScenes: func(context.Context, string) (func(context.Context, string) error, error) {
				events = append(events, "preread")
				return nil, readErr
			},
		}}
		if _, err := svc.EnterParty(ctx, "p1", "hero", "party-3"); !errors.Is(err, readErr) {
			t.Fatalf("EnterParty err = %v, want %v", err, readErr)
		}
		if len(events) != 1 || events[0] != "preread" {
			t.Fatalf("events = %v, want [preread]", events)
		}
	})

	t.Run("committed admission retry skips WaitingScenes pre-read", func(t *testing.T) {
		var events []string
		store := &waitingScenesStore{events: &events}
		preReadCalls := 0
		svc := &Service[testRun, *testRun]{cfg: Config[testRun]{
			Common: Common{Characters: waitingScenesChars{player: "p1"}, Clock: fixedClock{now: now}},
			Kind:   "normal",
			Store:  store,
			Lobby:  waitingScenesLobby{events: &events},
			Room:   waitingScenesRoom{},
			WaitingScenes: func(context.Context, string) (func(context.Context, string) error, error) {
				preReadCalls++
				return nil, nil
			},
		}}
		first, err := svc.EnterParty(ctx, "p1", "hero", "party-4")
		if err != nil {
			t.Fatalf("first EnterParty: %v", err)
		}
		retry, err := svc.EnterParty(ctx, "p1", "hero", "party-4")
		if err != nil {
			t.Fatalf("retry EnterParty: %v", err)
		}
		if retry.Command.RunID != first.Command.RunID {
			t.Fatalf("retry RunID = %q, want %q", retry.Command.RunID, first.Command.RunID)
		}
		if preReadCalls != 1 {
			t.Fatalf("preReadCalls = %d, want 1 (skipped on committed retry)", preReadCalls)
		}
	})

	t.Run("WithRoster failure recovery with committed admission skips adoptScenes", func(t *testing.T) {
		var events []string
		store := &waitingScenesStore{events: &events}
		seedSvc := &Service[testRun, *testRun]{cfg: Config[testRun]{
			Common: Common{Characters: waitingScenesChars{player: "p1"}, Clock: fixedClock{now: now}},
			Kind:   "normal",
			Store:  store,
			Lobby:  waitingScenesLobby{events: &events},
			Room:   waitingScenesRoom{},
		}}
		committed, err := seedSvc.EnterParty(ctx, "p1", "hero", "party-5")
		if err != nil {
			t.Fatalf("seed EnterParty: %v", err)
		}
		// Simulate initial FindAdmission returning nil (race), then WithRoster failing after commit.
		savedAdmission := store.admission
		store.admission = nil
		adoptCalls := 0
		recoverySvc := &Service[testRun, *testRun]{cfg: Config[testRun]{
			Common: Common{Characters: waitingScenesChars{player: "p1"}, Clock: fixedClock{now: now}},
			Kind:   "normal",
			Store:  store,
			Lobby:  waitingScenesLobby{events: &events, rosterErr: errors.New("lobby vanished")},
			Room:   waitingScenesRoom{},
			WaitingScenes: func(context.Context, string) (func(context.Context, string) error, error) {
				store.admission = savedAdmission
				return func(context.Context, string) error {
					adoptCalls++
					return nil
				}, nil
			},
		}}
		recovered, err := recoverySvc.EnterParty(ctx, "p1", "hero", "party-5")
		if err != nil {
			t.Fatalf("recovery EnterParty: %v", err)
		}
		if recovered.Command.RunID != committed.Command.RunID {
			t.Fatalf("recovered RunID = %q, want %q", recovered.Command.RunID, committed.Command.RunID)
		}
		if adoptCalls != 0 {
			t.Fatalf("adoptCalls = %d, want 0 on committed recovery", adoptCalls)
		}
	})
}
