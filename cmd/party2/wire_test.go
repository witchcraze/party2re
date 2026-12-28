package main

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/alchemy"
	"github.com/witchcraze/party2re/internal/battle"
	"github.com/witchcraze/party2re/internal/boss"
	"github.com/witchcraze/party2re/internal/contest"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	core_scheduling "github.com/witchcraze/party2re/internal/core/scheduling"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/eventplaza"
	"github.com/witchcraze/party2re/internal/home"
	"github.com/witchcraze/party2re/internal/logging"
	"github.com/witchcraze/party2re/internal/monster"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/ranking"
	"github.com/witchcraze/party2re/internal/scheduling"
	"github.com/witchcraze/party2re/internal/stagedata"
	"github.com/witchcraze/party2re/internal/tavern"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/contesttest"
	"github.com/witchcraze/party2re/internal/testutil/socialtest"
	"github.com/witchcraze/party2re/internal/testutil/tradetest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

func TestRoomWiringRequiresValkey(t *testing.T) {
	db := database.OpenTestDB(t)
	client := testutil.OpenValkey(t)
	core, err := newCoreServices(db, client)
	if err != nil {
		t.Fatal(err)
	}
	econ, err := newEconServices(db, core)
	if err != nil {
		t.Fatal(err)
	}
	soc, err := newSocServices(db, core, econ, client, logging.Nop())
	if err != nil {
		t.Fatal(err)
	}

	if combat, err := newCmbtServices(db, core, soc, econ, nil, nil); combat != nil || !errors.Is(err, pvp.ErrInvalidDependencies) {
		t.Errorf("combat wiring error = %v, want missing PvP Valkey dependency", err)
	}
	if misc, err := newMiscServices(db, core, soc, econ, nil); misc != nil || !errors.Is(err, eventplaza.ErrNilDependency) {
		t.Errorf("misc wiring error = %v, want missing Event Plaza Valkey client", err)
	}
}

type mockSchedRepo struct {
	actions     []core_scheduling.ScheduledAction
	scheduleErr error
}

func (m *mockSchedRepo) Schedule(_ context.Context, a core_scheduling.ScheduledAction) error {
	if m.scheduleErr != nil {
		return m.scheduleErr
	}
	m.actions = append(m.actions, a)
	return nil
}

func (m *mockSchedRepo) FetchDue(_ context.Context, _ time.Time, _ int) ([]core_scheduling.ScheduledAction, error) {
	return nil, nil
}

func (m *mockSchedRepo) FindPendingByActorID(_ context.Context, actorID string) ([]core_scheduling.ScheduledAction, error) {
	var actions []core_scheduling.ScheduledAction
	for _, action := range m.actions {
		if action.ActorID == actorID && (action.State == core_scheduling.StatePending || action.State == core_scheduling.StateProcessing) {
			actions = append(actions, action)
		}
	}
	return actions, nil
}

func (m *mockSchedRepo) RequeuePending(context.Context, core_scheduling.ScheduledAction) error {
	return nil
}

func (m *mockSchedRepo) AcquireLock(_ context.Context, _ string, _ time.Duration) (bool, error) {
	return true, nil
}

func (m *mockSchedRepo) Save(_ context.Context, a core_scheduling.ScheduledAction) error {
	for i := range m.actions {
		if m.actions[i].ID == a.ID {
			m.actions[i] = a
			return nil
		}
	}
	m.actions = append(m.actions, a)
	return nil
}

type mockTavernService struct {
	resetFullnessCalled bool
	resetFullnessErr    error
	settledCharID       string
	settleOutcome       *tavern.DeliveryOutcome
	settleErr           error
}

func (m *mockTavernService) ResetFullness(ctx context.Context, characterID string) error {
	m.resetFullnessCalled = true
	return m.resetFullnessErr
}

func (m *mockTavernService) SettleDelivery(ctx context.Context, characterID string) (*tavern.DeliveryOutcome, error) {
	m.settledCharID = characterID
	return m.settleOutcome, m.settleErr
}

func TestWirePartyTavernExitAdapter(t *testing.T) {
	settleErr := errors.New("delivery storage unavailable")
	for _, tt := range []struct {
		name    string
		outcome *tavern.DeliveryOutcome
		err     error
		want    *party.DeliveryOutcome
		wantErr error
	}{
		{"delivered", &tavern.DeliveryOutcome{ItemName: "スープ", Paid: true}, nil, &party.DeliveryOutcome{ItemName: "スープ", Paid: true}, nil},
		{"insufficient funds", &tavern.DeliveryOutcome{ItemName: "スープ", Paid: false}, nil, &party.DeliveryOutcome{ItemName: "スープ", Paid: false}, nil},
		{"no reservation", nil, nil, nil, nil},
		{"storage failure", nil, settleErr, nil, settleErr},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tavernMock := &mockTavernService{settleOutcome: tt.outcome, settleErr: tt.err}
			adapter := partyTavernExitAdapter{tavern: tavernMock}
			if err := adapter.ResetFullness(context.Background(), "hero"); err != nil {
				t.Fatalf("ResetFullness err=%v", err)
			}
			got, err := adapter.SettleDelivery(context.Background(), "hero")
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err=%v, want %v", err, tt.wantErr)
			}
			if (got == nil) != (tt.want == nil) || (got != nil && *got != *tt.want) {
				t.Fatalf("outcome=%+v, want %+v", got, tt.want)
			}
			if !tavernMock.resetFullnessCalled || tavernMock.settledCharID != "hero" {
				t.Fatalf("fullness reset or delivery settle missing: %+v", tavernMock)
			}

			hook := buildRoomExitHook(tavernMock.SettleDelivery, func(itemName string, paid bool) *party.DeliveryOutcome {
				return &party.DeliveryOutcome{ItemName: itemName, Paid: paid}
			})
			hookGot, hookErr := hook(context.Background(), "hero")
			if !errors.Is(hookErr, tt.wantErr) {
				t.Fatalf("hook err=%v, want %v", hookErr, tt.wantErr)
			}
			if (hookGot == nil) != (tt.want == nil) || (hookGot != nil && *hookGot != *tt.want) {
				t.Fatalf("hook outcome=%+v, want %+v", hookGot, tt.want)
			}
		})
	}
}

func TestWirePartyLeaveTavernIntegration(t *testing.T) {
	f := newHookWiringFixture(t, testutil.OpenValkey(t))
	char, core, misc, cmbt := f.char, f.core, f.misc, f.cmbt
	ctx := context.Background()
	char.Money = 200
	char.Stats.HP = 50
	char.Stats.MaxHP = 100
	if err := core.charRepo.Update(ctx, char); err != nil {
		t.Fatal(err)
	}
	if _, err := misc.tavern.OrderMeal(ctx, char.ID, "tavern_water"); err != nil {
		t.Fatal(err)
	}
	if _, err := misc.tavern.ReserveDelivery(ctx, char.ID, "tavern_water"); err != nil {
		t.Fatal(err)
	}
	created, err := cmbt.party.CreateParty(ctx, char.ID, party.CreatePartyRequest{
		Name: questName("WireLeave"), StageID: "stage-00", Speed: 18,
	})
	if err != nil {
		t.Fatal(err)
	}
	res, err := cmbt.party.LeaveParty(ctx, created.Party.ID, char.ID)
	if err != nil {
		t.Fatalf("LeaveParty failed: %v", err)
	}
	if res.Delivery == nil || !res.Delivery.Paid || res.Delivery.ItemName != "癒しの湧き水" {
		t.Fatalf("unexpected wired delivery outcome: %+v", res.Delivery)
	}
	st, err := misc.tavern.GetStatus(ctx, char.ID)
	if err != nil || st.IsFull {
		t.Fatalf("expected is_full=false after wired LeaveParty, got %+v err=%v", st, err)
	}
}

func noVisitors(context.Context) (int, error) { return 0, nil }

type victoryCrowdTracker struct {
	eventplaza.PresenceTracker
	recordedContext context.Context
	calls           int
	crowd           []eventplaza.Presence
	err             error
}

func (m *victoryCrowdTracker) AppendCrowd(ctx context.Context, crowd []eventplaza.Presence) error {
	m.recordedContext = ctx
	m.calls++
	m.crowd = crowd
	return m.err
}

func TestWireBossVictoryBanquetHook(t *testing.T) {
	tracker := &victoryCrowdTracker{}
	// Embedded nil interfaces fail on any character or inventory access.
	plaza, err := eventplaza.NewService(
		tracker, noVisitors, &struct{ eventplaza.CharacterRepository }{}, &struct{ economy.InventoryRepository }{}, tradetest.EventPlaza(), eventplaza.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	hook := buildVictoryBanquetHook(plaza)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := hook(ctx); err != nil {
		t.Fatal(err)
	}
	if tracker.calls != 1 || tracker.recordedContext != ctx {
		t.Fatalf("hook lost crowd call or context: %+v", tracker)
	}
	tracker.err = errors.New("plaza unavailable")
	if err := hook(context.Background()); !errors.Is(err, tracker.err) {
		t.Fatalf("hook suppressed error: %v", err)
	}
}

type stubCharRepo struct{}

func (m *stubCharRepo) FindByID(_ context.Context, _ string) (corecharacter.Character, error) {
	return corecharacter.Character{}, corecharacter.ErrNotFound
}

func (m *stubCharRepo) FindByIDForUpdate(_ context.Context, _ string) (corecharacter.Character, error) {
	return corecharacter.Character{}, corecharacter.ErrNotFound
}

func (m *stubCharRepo) Update(_ context.Context, _ corecharacter.Character) error {
	return nil
}

type stubContestRepo struct {
	contest.ContestRepository
	activeRound contest.ContestRound
	activeErr   error
	prepRound   contest.ContestRound
	prepErr     error
	settledErr  error
	saveRoundFn func(round contest.ContestRound) error
}

func (m *stubContestRepo) GetActiveRound(_ context.Context) (contest.ContestRound, error) {
	if m.activeErr != nil {
		return contest.ContestRound{}, m.activeErr
	}
	if m.activeRound.Round == 0 {
		return contest.ContestRound{}, contest.ErrContestNotFound
	}
	return m.activeRound, nil
}

func (m *stubContestRepo) GetActiveRoundForUpdate(_ context.Context) (contest.ContestRound, error) {
	if m.activeErr != nil {
		return contest.ContestRound{}, m.activeErr
	}
	if m.activeRound.Round == 0 {
		return contest.ContestRound{}, contest.ErrContestNotFound
	}
	return m.activeRound, nil
}

func (m *stubContestRepo) GetPreparingRound(_ context.Context) (contest.ContestRound, error) {
	if m.prepErr != nil {
		return contest.ContestRound{}, m.prepErr
	}
	if m.prepRound.Round == 0 {
		return contest.ContestRound{}, contest.ErrContestNotFound
	}
	return m.prepRound, nil
}

func (m *stubContestRepo) GetPreparingRoundForUpdate(_ context.Context) (contest.ContestRound, error) {
	if m.prepErr != nil {
		return contest.ContestRound{}, m.prepErr
	}
	if m.prepRound.Round == 0 {
		return contest.ContestRound{}, contest.ErrContestNotFound
	}
	return m.prepRound, nil
}

func (m *stubContestRepo) GetLatestSettledRound(_ context.Context) (contest.ContestRound, error) {
	if m.settledErr != nil {
		return contest.ContestRound{}, m.settledErr
	}
	return contest.ContestRound{}, contest.ErrContestNotFound
}

func (m *stubContestRepo) GetRoundByNumber(_ context.Context, round int) (contest.ContestRound, error) {
	if m.activeRound.Round == round {
		return m.activeRound, m.activeErr
	}
	if m.prepRound.Round == round {
		return m.prepRound, m.prepErr
	}
	return contest.ContestRound{}, contest.ErrContestNotFound
}

func (m *stubContestRepo) ListEntriesByRound(_ context.Context, _ int) ([]contest.ContestEntry, error) {
	return nil, nil
}

func (m *stubContestRepo) SaveRound(_ context.Context, round contest.ContestRound) error {
	m.prepRound = round
	m.prepErr = nil
	if m.saveRoundFn != nil {
		return m.saveRoundFn(round)
	}
	return nil
}

func (m *stubContestRepo) DeleteRounds(context.Context, string) error { return nil }

func (m *stubContestRepo) TransitionRound(_ context.Context, round contest.ContestRound, expectedStatus string) error {
	switch {
	case m.activeRound.Round == round.Round:
		if m.activeRound.Status != expectedStatus {
			return contest.ErrRoundTransitionConflict
		}
		m.activeRound = round
		m.activeErr = nil
	case m.prepRound.Round == round.Round:
		if m.prepRound.Status != expectedStatus {
			return contest.ErrRoundTransitionConflict
		}
		m.prepRound = round
		m.prepErr = nil
	default:
		return contest.ErrRoundTransitionConflict
	}
	if m.saveRoundFn != nil {
		return m.saveRoundFn(round)
	}
	return nil
}

func TestRegisterWorkerHandlers_ContestSettlement(t *testing.T) {
	repo := &mockSchedRepo{}
	worker := scheduling.NewWorker(repo, time.Second, logging.Nop())
	sched := scheduling.NewService(repo)

	endTime := time.Now().UTC().Truncate(time.Second).Add(-time.Minute)
	savedRound := contest.ContestRound{}
	contestRepo := &stubContestRepo{
		activeRound: contest.ContestRound{
			Round:     1,
			Status:    contest.StatusActive,
			StartTime: endTime.Add(-10 * 24 * time.Hour),
			EndTime:   endTime,
		},
		saveRoundFn: func(r contest.ContestRound) error {
			savedRound = r
			return nil
		},
	}
	contestSvc, err := contest.NewService(&stubCharRepo{}, contestRepo, contesttest.WithStubs(), contest.WithServiceScheduler(sched), contest.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	if err := registerContestWorker(worker, contestSvc); err != nil {
		t.Fatalf("registerContestWorker failed: %v", err)
	}
	if len(repo.actions) != 1 {
		t.Fatalf("expected 1 startup scheduled action, got %d", len(repo.actions))
	}

	// Dispatch the reconciled contest_settlement action via worker.
	ctx := context.Background()
	worker.ProcessAction(ctx, repo.actions[0])

	if savedRound.Round != 1 {
		t.Errorf("expected round 1 to be saved, got %d", savedRound.Round)
	}

	pending, err := repo.FindPendingByActorID(ctx, contest.ContestSettlementActorID)
	if err != nil {
		t.Fatalf("FindPendingByActorID failed: %v", err)
	}
	if len(pending) != 1 {
		t.Fatalf("expected 1 pending scheduled action, got %d", len(pending))
	}
	if pending[0].ActionType != contest.ActionTypeContestSettlement {
		t.Errorf("expected ActionType %s, got %s", contest.ActionTypeContestSettlement, pending[0].ActionType)
	}
}

func TestWireContestSettlement(t *testing.T) {
	repo := &mockSchedRepo{}
	sched := scheduling.NewService(repo)

	endTime := time.Now().Add(10 * 24 * time.Hour)
	contestRepo := &stubContestRepo{
		activeRound: contest.ContestRound{
			Round:     2,
			Status:    contest.StatusActive,
			StartTime: time.Now(),
			EndTime:   endTime,
		},
	}
	contestSvc, err := contest.NewService(&stubCharRepo{}, contestRepo, contesttest.WithStubs(), contest.WithServiceScheduler(sched), contest.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	if err := registerContestWorker(scheduling.NewWorker(repo, time.Second, logging.Nop()), contestSvc); err != nil {
		t.Fatalf("registerContestWorker failed: %v", err)
	}

	if len(repo.actions) != 1 {
		t.Fatalf("expected 1 scheduled action, got %d", len(repo.actions))
	}

	action := repo.actions[0]
	if action.ActionType != contest.ActionTypeContestSettlement {
		t.Errorf("expected ActionType %s, got %s", contest.ActionTypeContestSettlement, action.ActionType)
	}
	expectedPrefix := contest.SettlementActionID(2, endTime)
	if !strings.HasPrefix(action.ID, expectedPrefix) {
		t.Errorf("expected action ID with prefix %q, got %q", expectedPrefix, action.ID)
	}
	if action.ActorID != contest.ContestSettlementActorID {
		t.Errorf("expected ActorID %s, got %s", contest.ContestSettlementActorID, action.ActorID)
	}
	if !action.ExecuteAt.Equal(endTime) {
		t.Errorf("expected ExecuteAt %v, got %v", endTime, action.ExecuteAt)
	}
}

func TestWireContestSettlement_NoActiveRound_SchedulesPreparingRound(t *testing.T) {
	repo := &mockSchedRepo{}
	sched := scheduling.NewService(repo)

	endTime := time.Now().Add(10 * 24 * time.Hour)
	contestRepo := &stubContestRepo{
		activeErr: contest.ErrContestNotFound,
		prepRound: contest.ContestRound{
			Round:     1,
			Status:    contest.StatusPreparing,
			StartTime: time.Now(),
			EndTime:   endTime,
		},
	}
	contestSvc, err := contest.NewService(&stubCharRepo{}, contestRepo, contesttest.WithStubs(), contest.WithServiceScheduler(sched), contest.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	if err := registerContestWorker(scheduling.NewWorker(repo, time.Second, logging.Nop()), contestSvc); err != nil {
		t.Fatalf("registerContestWorker failed: %v", err)
	}

	if len(repo.actions) != 1 {
		t.Fatalf("expected 1 scheduled action, got %d", len(repo.actions))
	}
	action := repo.actions[0]
	if action.ActionType != contest.ActionTypeContestSettlement {
		t.Errorf("expected ActionType %s, got %s", contest.ActionTypeContestSettlement, action.ActionType)
	}
	expectedPrefix := contest.SettlementActionID(1, endTime)
	if !strings.HasPrefix(action.ID, expectedPrefix) {

		t.Errorf("expected action ID with prefix %q, got %q", expectedPrefix, action.ID)
	}
	if action.ActorID != contest.ContestSettlementActorID {
		t.Errorf("expected ActorID %s, got %s", contest.ContestSettlementActorID, action.ActorID)
	}
}

func TestWireContestSettlement_FreshRepository_InitializesAndSchedules(t *testing.T) {
	repo := &mockSchedRepo{}
	sched := scheduling.NewService(repo)

	var saved contest.ContestRound
	contestRepo := &stubContestRepo{
		activeErr:  contest.ErrContestNotFound,
		prepErr:    contest.ErrContestNotFound,
		settledErr: contest.ErrContestNotFound,
		saveRoundFn: func(r contest.ContestRound) error {
			saved = r
			return nil
		},
	}
	contestSvc, err := contest.NewService(&stubCharRepo{}, contestRepo, contesttest.WithStubs(), contest.WithServiceScheduler(sched), contest.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	if err := registerContestWorker(scheduling.NewWorker(repo, time.Second, logging.Nop()), contestSvc); err != nil {
		t.Fatalf("registerContestWorker failed: %v", err)
	}

	if len(repo.actions) != 1 {
		t.Fatalf("expected 1 action scheduled for fresh repository, got %d", len(repo.actions))
	}
	if saved.Round != 1 || saved.Status != contest.StatusPreparing {
		t.Errorf("expected round 1 preparing saved, got %+v", saved)
	}
}

func TestWireContestSettlement_ActiveRoundStorageError_PropagatesError(t *testing.T) {
	repo := &mockSchedRepo{}
	sched := scheduling.NewService(repo)

	dbErr := errors.New("mariaDB connection timeout")
	contestRepo := &stubContestRepo{
		activeErr: dbErr,
	}
	contestSvc, err := contest.NewService(&stubCharRepo{}, contestRepo, contesttest.WithStubs(), contest.WithServiceScheduler(sched), contest.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	err = registerContestWorker(scheduling.NewWorker(repo, time.Second, logging.Nop()), contestSvc)
	if err == nil {
		t.Fatal("expected storage error, got nil")
	}
	if !strings.Contains(err.Error(), dbErr.Error()) {
		t.Fatalf("expected error containing dbErr, got %v", err)
	}
	if len(repo.actions) != 0 {
		t.Errorf("expected no actions scheduled on storage error, got %d", len(repo.actions))
	}
}

func TestWireContestSettlement_PreparingRoundStorageError_PropagatesError(t *testing.T) {
	repo := &mockSchedRepo{}
	sched := scheduling.NewService(repo)

	dbErr := errors.New("read preparing round disk I/O error")
	contestRepo := &stubContestRepo{
		activeErr: contest.ErrContestNotFound,
		prepErr:   dbErr,
	}
	contestSvc, err := contest.NewService(&stubCharRepo{}, contestRepo, contesttest.WithStubs(), contest.WithServiceScheduler(sched), contest.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	err = registerContestWorker(scheduling.NewWorker(repo, time.Second, logging.Nop()), contestSvc)
	if err == nil {
		t.Fatal("expected storage error when preparing round read fails, got nil")
	}
	if !strings.Contains(err.Error(), dbErr.Error()) {
		t.Fatalf("expected error containing dbErr, got %v", err)
	}
	if len(repo.actions) != 0 {
		t.Errorf("expected no actions scheduled on storage error, got %d", len(repo.actions))
	}
}

func TestWireContestSettlement_ScheduleError_PropagatesError(t *testing.T) {
	queueErr := errors.New("valkey queue unavailable")
	repo := &mockSchedRepo{
		scheduleErr: queueErr,
	}
	sched := scheduling.NewService(repo)

	endTime := time.Now().Add(10 * 24 * time.Hour)
	contestRepo := &stubContestRepo{
		activeRound: contest.ContestRound{
			Round:     2,
			Status:    contest.StatusActive,
			StartTime: time.Now(),
			EndTime:   endTime,
		},
	}
	contestSvc, err := contest.NewService(&stubCharRepo{}, contestRepo, contesttest.WithStubs(), contest.WithServiceScheduler(sched), contest.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	err = registerContestWorker(scheduling.NewWorker(repo, time.Second, logging.Nop()), contestSvc)
	if err == nil {
		t.Fatal("expected scheduling error, got nil")
	}
	if !strings.Contains(err.Error(), queueErr.Error()) {
		t.Fatalf("expected error containing queueErr, got %v", err)
	}
}

type threadSafeContestRepo struct {
	contest.ContestRepository
	mu          sync.Mutex
	activeRound contest.ContestRound
	sqlReads    atomic.Int32
}

func (r *threadSafeContestRepo) GetActiveRound(context.Context) (contest.ContestRound, error) {
	r.sqlReads.Add(1)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.activeRound.Round == 0 {
		return contest.ContestRound{}, contest.ErrContestNotFound
	}
	return r.activeRound, nil
}

type threadSafeContestSchedRepo struct {
	mu      sync.Mutex
	actions []core_scheduling.ScheduledAction
	onSched chan string
	onCheck chan struct{}
}

func (m *threadSafeContestSchedRepo) Schedule(_ context.Context, a core_scheduling.ScheduledAction) error {
	m.mu.Lock()
	m.actions = append(m.actions, a)
	m.mu.Unlock()
	if m.onSched != nil {
		select {
		case m.onSched <- a.ActorID:
		default:
		}
	}
	return nil
}

func (m *threadSafeContestSchedRepo) FetchDue(context.Context, time.Time, int) ([]core_scheduling.ScheduledAction, error) {
	return nil, nil
}

func (m *threadSafeContestSchedRepo) FindPendingByActorID(_ context.Context, actorID string) ([]core_scheduling.ScheduledAction, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []core_scheduling.ScheduledAction
	for _, a := range m.actions {
		if a.ActorID == actorID && (a.State == core_scheduling.StatePending || a.State == core_scheduling.StateProcessing) {
			out = append(out, a)
		}
	}
	if m.onCheck != nil && actorID == contest.ContestSettlementActorID {
		select {
		case m.onCheck <- struct{}{}:
		default:
		}
	}
	return out, nil
}

func (m *threadSafeContestSchedRepo) RequeuePending(context.Context, core_scheduling.ScheduledAction) error {
	return nil
}

func (m *threadSafeContestSchedRepo) AcquireLock(context.Context, string, time.Duration) (bool, error) {
	return true, nil
}

func (m *threadSafeContestSchedRepo) Save(context.Context, core_scheduling.ScheduledAction) error {
	return nil
}

func (m *threadSafeContestSchedRepo) loseReservations(actorID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.actions = slices.DeleteFunc(m.actions, func(a core_scheduling.ScheduledAction) bool { return a.ActorID == actorID })
}

func TestContestPeriodicReconciliationWired(t *testing.T) {
	now := time.Now().UTC()
	endTime := now.Add(contest.ContestCycleDays * 24 * time.Hour)
	repo := &threadSafeContestRepo{
		activeRound: contest.ContestRound{
			Round:     3,
			Status:    contest.StatusActive,
			StartTime: now,
			EndTime:   endTime,
		},
	}
	onSched := make(chan string, 8)
	onCheck := make(chan struct{}, 16)
	queue := &threadSafeContestSchedRepo{onSched: onSched, onCheck: onCheck}
	sched := scheduling.NewService(queue)
	contestSvc, err := contest.NewService(&stubCharRepo{}, repo, contesttest.WithStubs(), contest.WithServiceScheduler(sched), contest.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	worker := scheduling.NewWorker(queue, time.Millisecond, logging.Nop())
	if err := registerContestWorker(worker, contestSvc); err != nil {
		t.Fatalf("registerContestWorker failed: %v", err)
	}
	if got := repo.sqlReads.Load(); got != 1 {
		t.Fatalf("startup sqlReads = %d, want 1", got)
	}
	for len(onCheck) > 0 {
		<-onCheck
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		worker.Run(ctx)
	}()

	// Wait for at least 3 steady-state worker reconciliation ticks and confirm zero extra SQL reads.
	steadyDeadline := time.After(5 * time.Second)
	for i := 0; i < 3; i++ {
		select {
		case <-onCheck:
		case <-steadyDeadline:
			cancel()
			<-done
			t.Fatal("timed out waiting for steady-state worker reconciler ticks")
		}
	}
	if got := repo.sqlReads.Load(); got != 1 {
		cancel()
		<-done
		t.Fatalf("steady-state worker ticks hit SQL: sqlReads = %d, want 1", got)
	}

	// Simulate mid-run Valkey reservation loss for contest:settlement.
	for len(onSched) > 0 {
		<-onSched
	}
	queue.loseReservations(contest.ContestSettlementActorID)

	restored := false
	deadline := time.After(5 * time.Second)
	for !restored {
		select {
		case actor := <-onSched:
			if actor == contest.ContestSettlementActorID {
				restored = true
			}
		case <-deadline:
			cancel()
			<-done
			t.Fatal("contest settlement reconciler not wired to worker")
		}
	}
	cancel()
	<-done

	pending, err := queue.FindPendingByActorID(context.Background(), contest.ContestSettlementActorID)
	if err != nil || len(pending) != 1 || pending[0].ActionType != contest.ActionTypeContestSettlement {
		t.Fatalf("restored contest pending = %+v, err = %v", pending, err)
	}
}

type stubRankingRepo struct {
	ranking.Repository
	legends []ranking.LegendEntry
}

func (s *stubRankingRepo) RecordLegend(_ context.Context, entry ranking.LegendEntry) (bool, error) {
	for _, l := range s.legends {
		if l.Category == entry.Category && l.CharacterID == entry.CharacterID {
			return false, nil
		}
	}
	s.legends = append(s.legends, entry)
	return true, nil
}

func (s *stubRankingRepo) GetLegendInductees(_ context.Context, category ranking.LegendCategory) ([]ranking.LegendEntry, error) {
	var result []ranking.LegendEntry
	for _, l := range s.legends {
		if l.Category == category {
			result = append(result, l)
		}
	}
	return result, nil
}

func TestLegendInductorAdapter(t *testing.T) {
	repo := &stubRankingRepo{}
	rankingSvc, err := ranking.NewService(repo, ranking.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatalf("failed to create ranking service: %v", err)
	}

	adapter := legendInductorAdapter{ranking: rankingSvc}

	ctx := context.Background()
	// Record monster completion
	if err := adapter.RecordLegend(ctx, "comp_mon", "char-hero"); err != nil {
		t.Fatalf("RecordLegend failed: %v", err)
	}

	if len(repo.legends) != 1 {
		t.Fatalf("expected 1 legend record, got %d", len(repo.legends))
	}
	if repo.legends[0].Category != "comp_mon" || repo.legends[0].CharacterID != "char-hero" {
		t.Errorf("unexpected legend record: %+v", repo.legends[0])
	}

	// Record weapon completion
	if err := adapter.RecordLegend(ctx, "comp_wea", "char-hero"); err != nil {
		t.Fatalf("RecordLegend comp_wea failed: %v", err)
	}
	if len(repo.legends) != 2 || repo.legends[1].Category != "comp_wea" {
		t.Errorf("expected comp_wea legend record, got %+v", repo.legends)
	}

	// Record armor completion
	if err := adapter.RecordLegend(ctx, "comp_arm", "char-hero"); err != nil {
		t.Fatalf("RecordLegend comp_arm failed: %v", err)
	}
	if len(repo.legends) != 3 || repo.legends[2].Category != "comp_arm" {
		t.Errorf("expected comp_arm legend record, got %+v", repo.legends)
	}
}

type wireMockCharRepo struct {
	char corecharacter.Character
}

func (m *wireMockCharRepo) FindByID(_ context.Context, id string) (corecharacter.Character, error) {
	if id == m.char.ID {
		return m.char, nil
	}
	return corecharacter.Character{}, corecharacter.ErrNotFound
}

func (m *wireMockCharRepo) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	return m.FindByID(ctx, id)
}

func (m *wireMockCharRepo) Update(_ context.Context, char corecharacter.Character) error {
	m.char = char
	return nil
}

func TestWireHomeGuildPoints_BuildHouseIntegration(t *testing.T) {
	db := database.CreateTestDatabase(t, []string{"players", "characters", "character_depots", "character_homes", "house_town_capacity_lock", "guilds", "guild_members"}...)
	ctx := context.Background()
	client := testutil.OpenValkey(t)
	core, err := newCoreServices(db, client)
	if err != nil {
		t.Fatal(err)
	}
	econ, err := newEconServices(db, core)
	if err != nil {
		t.Fatal(err)
	}
	soc, err := newSocServices(db, core, econ, client, logging.Nop())
	if err != nil {
		t.Fatal(err)
	}
	g, leader, err := database.CreateTestGuildWithLeader(ctx, db, "HouseWiring", 50000)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := soc.home.BuildHouse(ctx, leader.ID, "town1", "001"); err != nil {
		t.Fatal(err)
	}
	updated, _, err := soc.guildRepo.GetGuild(ctx, g.ID)
	if err != nil || updated.Points == g.Points {
		t.Fatalf("house guild connection = %+v, %v", updated, err)
	}
}

type wireMockMonsterRepo struct {
	monster.MonsterRepository
	monsters map[string]monster.MonsterInstance
	boxCount int
	countErr error
}

func (m *wireMockMonsterRepo) Save(_ context.Context, inst monster.MonsterInstance) error {
	m.monsters[inst.ID] = inst
	return nil
}
func (m *wireMockMonsterRepo) CountByLocation(_ context.Context, _, _ string) (int, error) {
	return m.boxCount, m.countErr
}

func TestMonsterTamerAdapter(t *testing.T) {
	ctx := context.Background()
	char := corecharacter.Character{
		ID:       "char-tamer-1",
		Name:     "TamerHero",
		JobLevel: 1,
	}
	charRepo := &wireMockCharRepo{char: char}
	monRepo := &wireMockMonsterRepo{monsters: make(map[string]monster.MonsterInstance)}
	svc, err := monster.NewService(charRepo, monRepo, socialtest.Monster(), monster.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	adapter := monsterTamerAdapter{svc: svc}

	// 1. Successful recruitment via battle adapter
	err = adapter.TameMonster(ctx, "char-tamer-1", "slime", "スラりん")
	if err != nil {
		t.Fatalf("expected successful tame, got %v", err)
	}
	if len(monRepo.monsters) != 1 {
		t.Fatalf("expected 1 monster saved, got %d", len(monRepo.monsters))
	}

	monRepo.countErr = monster.ErrBoxFull
	err = adapter.TameMonster(ctx, "char-tamer-1", "dragon", "Dragon")
	if !errors.Is(err, battle.ErrMonsterBoxFull) {
		t.Fatalf("expected battle.ErrMonsterBoxFull, got %v", err)
	}
	monRepo.countErr = nil

	// 3. Other errors (e.g. character not found) are propagated directly
	err = adapter.TameMonster(ctx, "unknown-char", "slime", "スラりん")
	if !errors.Is(err, monster.ErrCharacterNotFound) {
		t.Fatalf("expected ErrCharacterNotFound for missing character, got %v", err)
	}
}

func TestTameMonster_ProductionSpeciesCatalog(t *testing.T) {
	ctx := context.Background()
	char := corecharacter.Character{ID: "char-catalog-1", Name: "TamerHero", JobLevel: 1}
	charRepo := &wireMockCharRepo{char: char}
	monRepo := &wireMockMonsterRepo{monsters: make(map[string]monster.MonsterInstance)}
	svc, err := monster.NewService(charRepo, monRepo, socialtest.Monster(), monster.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}

	baseMonsters, err := stagedata.Monsters()
	if err != nil {
		t.Fatal(err)
	}
	bossEntries, err := boss.SpeciesEntries()
	if err != nil {
		t.Fatal(err)
	}

	var entries []stagedata.SpeciesEntry
	for _, m := range baseMonsters {
		entries = append(entries, stagedata.SpeciesEntry{SpeciesID: m.SpeciesID, Name: m.Name})
	}
	entries = append(entries, dungeon.SpeciesEntries()...)
	entries = append(entries, bossEntries...)

	captured := make(map[string]string, len(entries))
	for _, entry := range entries {
		clean := battle.CleanMonsterName(entry.Name)
		inst, err := svc.TameMonster(ctx, char.ID, entry.SpeciesID, clean)
		if err != nil {
			t.Errorf("TameMonster(%q, %q from %q) failed: %v", entry.SpeciesID, clean, entry.Name, err)
			continue
		}
		captured[entry.SpeciesID] = inst.CustomName
	}

	for speciesID, want := range map[string]string{
		"monster-919_Phantom":    "エクキュイス@ファントム",
		"monster-919_EX_Phantom": "ディスキュイス@ファントム",
	} {
		if got := captured[speciesID]; got != want {
			t.Errorf("captured[%q] = %q, want %q", speciesID, got, want)
		}
	}

	monRepo.boxCount = monster.BaseBoxCapacity
	adapter := monsterTamerAdapter{svc: svc}
	if err := adapter.TameMonster(ctx, char.ID, "monster-919_Phantom", "エクキュイス@ファントム"); !errors.Is(err, battle.ErrMonsterBoxFull) {
		t.Fatalf("full box adapter.TameMonster(@ name) = %v, want battle.ErrMonsterBoxFull", err)
	}
}

type wireMockAlchemyRepo struct {
	alchemy.Repository
	readErr error
}

func (m *wireMockAlchemyRepo) GetDiscoveredRecipes(context.Context, string) ([]alchemy.DiscoveredRecipe, error) {
	return nil, m.readErr
}
func (m *wireMockAlchemyRepo) SaveDiscoveredRecipe(context.Context, string, string, bool) error {
	return nil
}

func TestAlchemyRecipeLearnerAdapter(t *testing.T) {
	ctx := context.Background()
	items, err := coreitem.InitialCatalog()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name        string
		ingredients []alchemy.Ingredient
		want        home.LearnedRecipe
	}{
		{"catalog names", []alchemy.Ingredient{{DefinitionID: "weapon-01", Quantity: 1}, {DefinitionID: "item-006", Quantity: 1}}, home.LearnedRecipe{BaseName: "ヒノキの棒", MaterialName: "霊樹の葉"}},
		{"single ingredient", []alchemy.Ingredient{{DefinitionID: "item-002", Quantity: 2}}, home.LearnedRecipe{BaseName: "上薬草", MaterialName: "上薬草"}},
		{"missing catalog entries", []alchemy.Ingredient{{DefinitionID: "unknown-base", Quantity: 1}, {DefinitionID: "unknown-material", Quantity: 1}}, home.LearnedRecipe{BaseName: "unknown-base", MaterialName: "unknown-material"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recipes, err := alchemy.NewRecipeCatalog([]alchemy.Recipe{{ID: "recipe", Name: "Test", ResultItemDefinitionID: "item-003", ResultQuantity: 1, Ingredients: tc.ingredients}})
			if err != nil {
				t.Fatal(err)
			}
			repo := &wireMockAlchemyRepo{}
			svc, err := alchemy.NewService(&wireMockCharRepo{}, &struct{ alchemy.DepotRepository }{}, repo, recipes, items, tradetest.Alchemy(), alchemy.WithTransactionProvider(txtest.Passthrough{}))
			if err != nil {
				t.Fatal(err)
			}
			adapter := alchemyRecipeLearnerAdapter{alchemy: svc}
			got, err := adapter.LearnRecipe(ctx, "hero", nil)
			if err != nil || got != tc.want {
				t.Fatalf("conversion = %+v, %v; want %+v", got, err, tc.want)
			}
			for _, e := range []error{alchemy.ErrNoRecipesToLearn, errors.New("recipe read failed")} {
				repo.readErr = e
				want := e
				if errors.Is(e, alchemy.ErrNoRecipesToLearn) {
					want = home.ErrNoRecipesToLearn
				}
				if _, err := adapter.LearnRecipe(ctx, "hero", nil); !errors.Is(err, want) {
					t.Fatalf("error conversion = %v, want %v", err, want)
				}
			}
		})
	}
}
