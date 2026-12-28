package home

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	corejob "github.com/witchcraze/party2re/internal/core/job"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/job"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

type mockCharRepo struct {
	chars     map[string]corecharacter.Character
	updateErr error
}

func (m *mockCharRepo) FindByID(ctx context.Context, id string) (corecharacter.Character, error) {
	c, ok := m.chars[id]
	if !ok {
		return corecharacter.Character{}, ErrCharacterNotFound
	}
	return c, nil
}

func (m *mockCharRepo) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	if err := ctx.Err(); err != nil {
		return corecharacter.Character{}, err
	}
	return m.FindByID(ctx, id)
}

func (m *mockCharRepo) Update(ctx context.Context, char corecharacter.Character) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if m.updateErr != nil {
		return m.updateErr
	}
	m.chars[char.ID] = char
	return nil
}

type mockFullnessResetter struct {
	calledFor string
	err       error
}

func (m *mockFullnessResetter) ResetFullness(ctx context.Context, characterID string) error {
	m.calledFor = characterID
	return m.err
}

type mockJobStateRestorer struct {
	restoredCharacterID string
	restoredJobID       string
	restoreErr          error
}

func (m *mockJobStateRestorer) RestoreActiveJob(ctx context.Context, characterID, jobID string) error {
	m.restoredCharacterID = characterID
	m.restoredJobID = jobID
	return m.restoreErr
}

type mockJobRepo struct {
	state corejob.CharacterJob
}

func (m *mockJobRepo) Save(_ context.Context, value corejob.CharacterJob) error {
	m.state = value
	return nil
}

func (m *mockJobRepo) FindByCharacterID(_ context.Context, _ string) (corejob.CharacterJob, error) {
	return m.state, nil
}

type mockBlessingCleaner struct {
	calledFor string
	err       error
}

func (m *mockBlessingCleaner) ClearBlessing(ctx context.Context, characterID string) error {
	m.calledFor = characterID
	return m.err
}

type mockAlchemyCompleter struct {
	calledFor string
	err       error
}

func (m *mockAlchemyCompleter) CompleteOngoingSynthesis(ctx context.Context, characterID string) error {
	m.calledFor = characterID
	return m.err
}

type mockCostumeResetter struct {
	calledFor string
	err       error
}

func (m *mockCostumeResetter) ResetCostume(ctx context.Context, characterID string) error {
	m.calledFor = characterID
	return m.err
}

type mockOnlineCounter struct {
	count int
	err   error
	calls int
}

func (m *mockOnlineCounter) GetOnlineCount(ctx context.Context) (int, error) {
	m.calls++
	return m.count, m.err
}

func TestCalculateSleepDuration(t *testing.T) {
	t.Parallel()
	base := 60 * time.Second

	tests := []struct {
		onlineCount int
		expected    time.Duration
	}{
		{0, 60 * time.Second},
		{10, 60 * time.Second},
		{19, 60 * time.Second},
		{20, 120 * time.Second},
		{29, 120 * time.Second},
		{30, 180 * time.Second},
		{50, 180 * time.Second},
	}

	for _, tt := range tests {
		got := CalculateSleepDuration(base, tt.onlineCount)
		if got != tt.expected {
			t.Errorf("CalculateSleepDuration(base, %d) = %v; want %v", tt.onlineCount, got, tt.expected)
		}
	}
}

func TestSleepAndWake_Lifecycle(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	charRepo := &mockCharRepo{
		chars: map[string]corecharacter.Character{
			"c1": {
				ID:    "c1",
				Name:  "Hero",
				Tired: 80,
				Stats: corecharacter.Stats{
					MaxHP: 100, HP: 10,
					MaxMP: 50, MP: 5,
				},
			},
			"c2": {
				ID:   "c2",
				Name: "Friend",
			},
		},
	}

	timerSvc := timertest.NewMemoryService()
	fullness := &mockFullnessResetter{}
	blessing := &mockBlessingCleaner{}
	online := &mockOnlineCounter{count: 25} // 2x multiplier

	mockHomeRepo := newMockHomeRepo()

	svc, err := newHomeTestService(
		mockHomeRepo,
		charRepo,
		WithTimer(timerSvc),
		WithCharacterUpdater(charRepo),
		WithFullnessResetter(fullness),
		WithBlessingCleaner(blessing),
		WithOnlineCounter(online),
		WithBaseSleepDuration(50*time.Millisecond), // short duration for test
	)
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	// Set up active house for friend (c2)
	future := time.Now().UTC().Add(24 * time.Hour)
	_ = mockHomeRepo.SaveHome(ctx, CharacterHome{
		CharacterID: "c2",
		TownID:      "town-1",
		HouseStyle:  "style-1",
		ExpiresAt:   &future,
	})

	// 1. Sleep in friend's house (c2)
	res, err := svc.Sleep(ctx, "c1", "c2")
	if err != nil {
		t.Fatalf("failed to sleep: %v", err)
	}
	if !res.Sleeping || res.HomeCharacterID != "c2" {
		t.Fatalf("unexpected sleep result: %+v", res)
	}
	if blessing.calledFor != "c1" {
		t.Fatalf("expected blessing cleared on Sleep for c1, got %q", blessing.calledFor)
	}
	if fullness.calledFor != "" {
		t.Fatalf("expected fullness reset deferred until Wake, got %q", fullness.calledFor)
	}

	// 2. Already sleeping error
	_, err = svc.Sleep(ctx, "c1", "c1")
	if !errors.Is(err, ErrAlreadySleeping) {
		t.Fatalf("expected ErrAlreadySleeping, got %v", err)
	}

	// 3. Status while sleeping
	status, err := svc.GetSleepStatus(ctx, "c1")
	if err != nil || !status.Sleeping || status.CanWake {
		t.Fatalf("expected sleeping status, got %+v, err=%v", status, err)
	}

	// 4. Try waking early -> StillSleepingError matching ErrStillSleeping
	_, err = svc.Wake(ctx, "c1")
	if !errors.Is(err, ErrStillSleeping) {
		t.Fatalf("expected ErrStillSleeping, got %v", err)
	}
	var still StillSleepingError
	if !errors.As(err, &still) || still.Remaining <= 0 {
		t.Fatalf("expected StillSleepingError with positive Remaining, got %T (%v)", err, err)
	}
	if err.Error() != ErrStillSleeping.Error() {
		t.Fatalf("StillSleepingError.Error() = %q, want %q", err.Error(), ErrStillSleeping.Error())
	}

	// 5. Wait for sleep timer to expire (50ms * 2 = 100ms)
	time.Sleep(120 * time.Millisecond)

	// 6. Status after timer expired -> CanWake = true
	status, err = svc.GetSleepStatus(ctx, "c1")
	if err != nil || status.Sleeping || !status.CanWake {
		t.Fatalf("expected can wake status, got %+v, err=%v", status, err)
	}

	// 7. Wake up successfully
	wakeRes, err := svc.Wake(ctx, "c1")
	if err != nil {
		t.Fatalf("failed to wake: %v", err)
	}
	if !wakeRes.Recovered {
		t.Fatalf("expected wake success, got %+v", wakeRes)
	}
	if wakeRes.Character.Stats.HP != 100 || wakeRes.Character.Stats.MP != 50 {
		t.Fatalf("expected full HP/MP recovery, got HP=%d, MP=%d", wakeRes.Character.Stats.HP, wakeRes.Character.Stats.MP)
	}
	if wakeRes.Character.Tired != 0 {
		t.Fatalf("expected tired to be 0, got %d", wakeRes.Character.Tired)
	}
	if fullness.calledFor != "c1" {
		t.Fatalf("expected fullness reset for c1, got %q", fullness.calledFor)
	}
	if blessing.calledFor != "c1" {
		t.Fatalf("expected blessing clear for c1, got %q", blessing.calledFor)
	}

	// 8. Subsequent Wake is idempotent
	wakeAgain, err := svc.Wake(ctx, "c1")
	if err != nil || wakeAgain.Recovered {
		t.Fatalf("expected idempotent wake, got %+v, err=%v", wakeAgain, err)
	}
}

func TestSleep_JobMemoryReversal(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	covered := &corecharacter.JobMemory{Kind: corecharacter.JobMemoryKindPersistent, JobID: "monk", SP: 7}
	charRepo := &mockCharRepo{
		chars: map[string]corecharacter.Character{
			"c1": {
				ID:       "c1",
				Name:     "Hero",
				JobID:    "warrior",
				SP:       10,
				OldJobID: "novice",
				OldSP:    5,
				JobMemory: &corecharacter.JobMemory{
					Kind:     corecharacter.JobMemoryKindTemporary,
					JobID:    "mage",
					SP:       20,
					OldJobID: "apprentice",
					OldSP:    15,
					Covered:  covered,
				},
			},
		},
	}

	timerSvc := timertest.NewMemoryService()
	mockHomeRepo := newMockHomeRepo()
	initialJobState, _ := corejob.NewCharacterJob("c1", "warrior")
	jobRepo := &mockJobRepo{state: initialJobState}
	jobSvc, err := job.NewService(jobRepo)
	if err != nil {
		t.Fatalf("failed to create job service: %v", err)
	}

	svc, err := newHomeTestService(
		mockHomeRepo,
		charRepo,
		WithOnlineCounter(&mockOnlineCounter{}), WithTimer(timerSvc),
		WithCharacterUpdater(charRepo),
		WithJobStateRestorer(jobSvc),
		WithBaseSleepDuration(10*time.Millisecond),
	)
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	// Going to sleep restores temporary job memory and synchronizes CharacterJob.CurrentJobID
	_, err = svc.Sleep(ctx, "c1", "c1")
	if err != nil {
		t.Fatalf("failed to sleep: %v", err)
	}

	updated := charRepo.chars["c1"]
	if updated.JobMemory != covered {
		t.Fatalf("expected only the covered persistent JobMemory to remain, got %+v", updated.JobMemory)
	}
	if updated.JobID != "mage" || updated.SP != 20 {
		t.Fatalf("expected Character.JobID to be restored to mage (SP 20), got JobID=%s, SP=%d", updated.JobID, updated.SP)
	}

	savedJobState, err := jobRepo.FindByCharacterID(ctx, "c1")
	if err != nil {
		t.Fatalf("failed to find job state: %v", err)
	}
	if savedJobState.CurrentJobID != "mage" {
		t.Fatalf("expected CharacterJob.CurrentJobID to be restored to mage, got %s", savedJobState.CurrentJobID)
	}
}

func TestSleep_PersistentJobMemoryRetained(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	charRepo := &mockCharRepo{
		chars: map[string]corecharacter.Character{
			"c1": {
				ID:       "c1",
				Name:     "Hero",
				JobID:    "warrior",
				SP:       10,
				OldJobID: "novice",
				OldSP:    5,
				JobMemory: &corecharacter.JobMemory{
					Kind:     corecharacter.JobMemoryKindPersistent,
					JobID:    "mage",
					SP:       20,
					OldJobID: "apprentice",
					OldSP:    15,
				},
			},
		},
	}

	timerSvc := timertest.NewMemoryService()
	mockHomeRepo := newMockHomeRepo()
	initialJobState, _ := corejob.NewCharacterJob("c1", "warrior")
	jobRepo := &mockJobRepo{state: initialJobState}
	jobSvc, err := job.NewService(jobRepo)
	if err != nil {
		t.Fatalf("failed to create job service: %v", err)
	}

	svc, err := newHomeTestService(
		mockHomeRepo,
		charRepo,
		WithOnlineCounter(&mockOnlineCounter{}), WithTimer(timerSvc),
		WithCharacterUpdater(charRepo),
		WithJobStateRestorer(jobSvc),
		WithBaseSleepDuration(10*time.Millisecond),
	)
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	// Persistent job memory (item-168) is retained across sleep
	_, err = svc.Sleep(ctx, "c1", "c1")
	if err != nil {
		t.Fatalf("failed to sleep: %v", err)
	}

	updated := charRepo.chars["c1"]
	if updated.JobMemory == nil {
		t.Fatal("expected persistent JobMemory to be retained, got nil")
	}
	if updated.JobID != "warrior" || updated.SP != 10 {
		t.Fatalf("expected Character.JobID to remain warrior, got JobID=%s, SP=%d", updated.JobID, updated.SP)
	}

	savedJobState, err := jobRepo.FindByCharacterID(ctx, "c1")
	if err != nil {
		t.Fatalf("failed to find job state: %v", err)
	}
	if savedJobState.CurrentJobID != "warrior" {
		t.Fatalf("expected CharacterJob.CurrentJobID to remain warrior, got %s", savedJobState.CurrentJobID)
	}
}

func TestSleep_VisitingPrivateHome(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	charRepo := &mockCharRepo{
		chars: map[string]corecharacter.Character{
			"c1":          {ID: "c1", Name: "Hero"},
			"c2_homeless": {ID: "c2_homeless", Name: "Homeless"},
			"c3_expired":  {ID: "c3_expired", Name: "Expired"},
			"c4_active":   {ID: "c4_active", Name: "ActiveHost"},
		},
	}
	mockHomeRepo := newMockHomeRepo()
	past := time.Now().UTC().Add(-24 * time.Hour)
	_ = mockHomeRepo.SaveHome(ctx, CharacterHome{
		CharacterID: "c3_expired",
		TownID:      "town-1",
		HouseStyle:  "style-1",
		ExpiresAt:   &past,
	})
	future := time.Now().UTC().Add(24 * time.Hour)
	_ = mockHomeRepo.SaveHome(ctx, CharacterHome{
		CharacterID: "c4_active",
		TownID:      "town-1",
		HouseStyle:  "style-1",
		ExpiresAt:   &future,
	})

	timerSvc := timertest.NewMemoryService()
	svc, err := newHomeTestService(
		mockHomeRepo,
		charRepo,
		WithOnlineCounter(&mockOnlineCounter{}), WithTimer(timerSvc),
		WithCharacterUpdater(charRepo),
		WithBaseSleepDuration(10*time.Millisecond),
	)
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	// Legacy parity: lib/home.cgi:1-7 checks user directory existence (created at registration),
	// not a paid town lease. Any existing character's private home is always visitable.
	t.Run("visiting player without town lease record succeeds", func(t *testing.T) {
		res, err := svc.Sleep(ctx, "c1", "c2_homeless")
		if err != nil {
			t.Fatalf("expected success, got %v", err)
		}
		if !res.Sleeping || res.HomeCharacterID != "c2_homeless" {
			t.Fatalf("unexpected result: %+v", res)
		}
		// clear lock for subsequent sub-tests
		_ = timerSvc.ReleaseLock(ctx, timer.CategorySleep, "c1")
		_, _ = svc.Wake(ctx, "c1")
	})

	t.Run("visiting player with expired town lease succeeds", func(t *testing.T) {
		res, err := svc.Sleep(ctx, "c1", "c3_expired")
		if err != nil {
			t.Fatalf("expected success, got %v", err)
		}
		if !res.Sleeping || res.HomeCharacterID != "c3_expired" {
			t.Fatalf("unexpected result: %+v", res)
		}
		_ = timerSvc.ReleaseLock(ctx, timer.CategorySleep, "c1")
		_, _ = svc.Wake(ctx, "c1")
	})

	t.Run("visiting non-existent character returns ErrCharacterNotFound", func(t *testing.T) {
		_, err := svc.Sleep(ctx, "c1", "nonexistent")
		if !errors.Is(err, ErrCharacterNotFound) {
			t.Fatalf("expected ErrCharacterNotFound, got %v", err)
		}
	})

	t.Run("sleeping in own home without town house succeeds", func(t *testing.T) {
		res, err := svc.Sleep(ctx, "c1", "c1")
		if err != nil {
			t.Fatalf("expected success, got %v", err)
		}
		if !res.Sleeping {
			t.Fatalf("expected sleeping to be true")
		}
		// wake up to clear sleep lock
		_ = timerSvc.ReleaseLock(ctx, timer.CategorySleep, "c1")
		_, _ = svc.Wake(ctx, "c1")
	})

	t.Run("visiting active house succeeds", func(t *testing.T) {
		res, err := svc.Sleep(ctx, "c1", "c4_active")
		if err != nil {
			t.Fatalf("expected success, got %v", err)
		}
		if !res.Sleeping || res.HomeCharacterID != "c4_active" {
			t.Fatalf("unexpected result: %+v", res)
		}
	})
}

// revertFailingCharRepo accepts the sleep start and fails the job memory revert that follows it.
type revertFailingCharRepo struct{ *mockCharRepo }

func (r *revertFailingCharRepo) Update(ctx context.Context, char corecharacter.Character) error {
	if char.JobMemory == nil {
		return errors.New("db update timeout")
	}
	return r.mockCharRepo.Update(ctx, char)
}

func TestSleep_JobMemoryRevertUpdateErrorPropagates(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	charRepo := &revertFailingCharRepo{mockCharRepo: &mockCharRepo{
		chars: map[string]corecharacter.Character{
			"c1": {
				ID:   "c1",
				Name: "Hero",
				JobMemory: &corecharacter.JobMemory{
					Kind:  corecharacter.JobMemoryKindTemporary,
					JobID: "job-temp",
					SP:    10,
				},
			},
		},
	}}

	mockHomeRepo := newMockHomeRepo()
	timerSvc := timertest.NewMemoryService()

	svc, err := newHomeTestService(
		mockHomeRepo,
		charRepo,
		WithOnlineCounter(&mockOnlineCounter{}), WithTimer(timerSvc),
		WithCharacterUpdater(charRepo),
		WithBaseSleepDuration(10*time.Millisecond),
	)
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	_, err = svc.Sleep(ctx, "c1", "c1")
	if err == nil {
		t.Fatal("expected error from failed character update, got nil")
	}
	if !strings.Contains(err.Error(), "db update timeout") {
		t.Fatalf("expected db update timeout error, got: %v", err)
	}

	// Verify sleep locks were not left locked
	isSleeping, err := timerSvc.IsLocked(ctx, timer.CategorySleep, "c1")
	if err != nil {
		t.Fatalf("timer check failed: %v", err)
	}
	if isSleeping {
		t.Error("expected sleep lock to be cleared when character update fails")
	}
	if c := charRepo.chars["c1"]; c.PendingWake || c.JobMemory == nil || c.JobMemory.JobID != "job-temp" {
		t.Errorf("expected the sleep start rolled back with the job memory kept, got %+v", c)
	}
}

func TestSleep_JobStateRestorerErrorPropagates(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	charRepo := &mockCharRepo{
		chars: map[string]corecharacter.Character{
			"c1": {
				ID:   "c1",
				Name: "Hero",
				JobMemory: &corecharacter.JobMemory{
					Kind:  corecharacter.JobMemoryKindTemporary,
					JobID: "job-temp",
					SP:    10,
				},
			},
		},
	}

	mockHomeRepo := newMockHomeRepo()
	timerSvc := timertest.NewMemoryService()
	jobRestorer := &mockJobStateRestorer{restoreErr: errors.New("job restorer db error")}

	svc, err := newHomeTestService(
		mockHomeRepo,
		charRepo,
		WithOnlineCounter(&mockOnlineCounter{}), WithTimer(timerSvc),
		WithCharacterUpdater(charRepo),
		WithJobStateRestorer(jobRestorer),
		WithBaseSleepDuration(10*time.Millisecond),
	)
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	_, err = svc.Sleep(ctx, "c1", "c1")
	if err == nil || !strings.Contains(err.Error(), "job restorer db error") {
		t.Fatalf("expected job restorer db error, got: %v", err)
	}

	// Verify sleep locks were released on error
	isSleeping, err := timerSvc.IsLocked(ctx, timer.CategorySleep, "c1")
	if err != nil {
		t.Fatalf("timer check failed: %v", err)
	}
	if isSleeping {
		t.Error("expected sleep lock to be cleared when job restorer fails")
	}

	// Verify character state in repo was NOT updated/persisted when job restorer failed prior to charUpdater.Update
	charAfter := charRepo.chars["c1"]
	if charAfter.JobMemory == nil || charAfter.JobMemory.JobID != "job-temp" {
		t.Errorf("expected character JobMemory to remain unpersisted when JobStateRestorer fails, got: %+v", charAfter.JobMemory)
	}
}

func TestSleep_TransactionalJobMemoryReversal(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	char := corecharacter.Character{
		ID:       "c1",
		Name:     "Hero",
		JobID:    "warrior",
		SP:       10,
		OldJobID: "novice",
		OldSP:    5,
		JobMemory: &corecharacter.JobMemory{
			Kind:     corecharacter.JobMemoryKindTemporary,
			JobID:    "mage",
			SP:       20,
			OldJobID: "apprentice",
			OldSP:    15,
		},
	}
	chars := map[string]corecharacter.Character{"c1": char}
	charReader := &mockCharReader{chars: chars}
	mockHomeRepo := newMockHomeRepo(chars)
	timerSvc := timertest.NewMemoryService()

	initialJobState, _ := corejob.NewCharacterJob("c1", "warrior")
	jobRepo := &mockJobRepo{state: initialJobState}
	jobSvc, err := job.NewService(jobRepo)
	if err != nil {
		t.Fatalf("failed to create job service: %v", err)
	}

	runner := &mockTransactionRunner{chars: chars}

	svc, err := newHomeTestService(
		mockHomeRepo,
		charReader,
		WithOnlineCounter(&mockOnlineCounter{}), WithTimer(timerSvc),
		WithJobStateRestorer(jobSvc),
		WithTransactionRunner(runner),
		WithBaseSleepDuration(10*time.Millisecond),
	)
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	// Going to sleep in transactional mode restores job memory and updates character_jobs.current_job_id
	_, err = svc.Sleep(ctx, "c1", "c1")
	if err != nil {
		t.Fatalf("failed to sleep in transactional mode: %v", err)
	}

	txChar := runner.chars["c1"]
	if txChar.JobMemory != nil {
		t.Fatalf("expected JobMemory to be cleared, got %+v", txChar.JobMemory)
	}
	if txChar.JobID != "mage" || txChar.SP != 20 {
		t.Fatalf("expected characters.job_id to be restored to mage (SP 20), got JobID=%s, SP=%d", txChar.JobID, txChar.SP)
	}

	savedJobState, err := jobRepo.FindByCharacterID(ctx, "c1")
	if err != nil {
		t.Fatalf("failed to find job state: %v", err)
	}
	if savedJobState.CurrentJobID != "mage" {
		t.Fatalf("expected character_jobs.current_job_id to be restored to mage, got %s", savedJobState.CurrentJobID)
	}
}

func TestSleep_TransactionalJobStateRestorerFailureRollback(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	char := corecharacter.Character{
		ID:    "c1",
		Name:  "Hero",
		JobID: "warrior",
		JobMemory: &corecharacter.JobMemory{
			Kind:  corecharacter.JobMemoryKindTemporary,
			JobID: "mage",
			SP:    20,
		},
	}
	chars := map[string]corecharacter.Character{"c1": char}
	charReader := &mockCharReader{chars: chars}
	mockHomeRepo := newMockHomeRepo(chars)
	timerSvc := timertest.NewMemoryService()

	failingJobRestorer := &mockJobStateRestorer{restoreErr: errors.New("simulated job restorer failure")}
	runner := &mockTransactionRunner{chars: chars}

	svc, err := newHomeTestService(
		mockHomeRepo,
		charReader,
		WithOnlineCounter(&mockOnlineCounter{}), WithTimer(timerSvc),
		WithJobStateRestorer(failingJobRestorer),
		WithTransactionRunner(runner),
		WithBaseSleepDuration(10*time.Millisecond),
	)
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	_, err = svc.Sleep(ctx, "c1", "c1")
	if err == nil || !strings.Contains(err.Error(), "simulated job restorer failure") {
		t.Fatalf("expected simulated job restorer failure error, got: %v", err)
	}

	// Verify sleep timer lock was released
	isSleeping, err := timerSvc.IsLocked(ctx, timer.CategorySleep, "c1")
	if err != nil {
		t.Fatalf("timer check failed: %v", err)
	}
	if isSleeping {
		t.Error("expected sleep lock to be cleared when transaction fails")
	}

	// Verify transaction rolled back: characters table still has warrior and intact JobMemory
	txChar := runner.chars["c1"]
	if txChar.JobID != "warrior" {
		t.Errorf("expected JobID to remain warrior on rollback, got %s", txChar.JobID)
	}
	if txChar.JobMemory == nil || txChar.JobMemory.JobID != "mage" {
		t.Errorf("expected JobMemory to remain intact on rollback, got %+v", txChar.JobMemory)
	}
}

func TestWake_ResetsCostume(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	charRepo := &mockCharRepo{
		chars: map[string]corecharacter.Character{
			"c1": {ID: "c1", Name: "Hero", Tired: 50, Stats: corecharacter.Stats{HP: 10, MaxHP: 100}},
		},
	}
	mockHomeRepo := newMockHomeRepo()
	timerSvc := timertest.NewMemoryService()

	svc, err := newHomeTestService(
		mockHomeRepo,
		charRepo,
		WithOnlineCounter(&mockOnlineCounter{}), WithTimer(timerSvc),
		WithCharacterUpdater(charRepo),
		WithBaseSleepDuration(10*time.Millisecond),
	)
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	costumeResetter := &mockCostumeResetter{}
	svc.SetCostumeResetter(costumeResetter)

	_, err = svc.Sleep(ctx, "c1", "c1")
	if err != nil {
		t.Fatalf("Sleep failed: %v", err)
	}

	time.Sleep(15 * time.Millisecond)

	_, err = svc.Wake(ctx, "c1")
	if err != nil {
		t.Fatalf("Wake failed: %v", err)
	}

	if costumeResetter.calledFor != "c1" {
		t.Errorf("expected costume resetter called for c1, got %q", costumeResetter.calledFor)
	}
}

func TestSleep_AppliesNeruEffects_AndPenaltyWakePreservesThem(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	charRepo := &mockCharRepo{
		chars: map[string]corecharacter.Character{
			"c1": {
				ID:          "c1",
				Name:        "Hero",
				Tired:       50,
				PendingWake: true,
				Stats:       corecharacter.Stats{HP: 10, MaxHP: 100, MP: 5, MaxMP: 50},
			},
		},
	}
	timerSvc := timertest.NewMemoryService()
	_ = timerSvc.SetLock(ctx, timer.CategoryDungeonOnce, "c1", 24*time.Hour)
	_ = timerSvc.SetLock(ctx, timer.CategoryAsleep, "c1", 24*time.Hour)

	fullness := &mockFullnessResetter{}
	blessing := &mockBlessingCleaner{}
	alchemy := &mockAlchemyCompleter{}
	costume := &mockCostumeResetter{}

	svc, err := newHomeTestService(
		newMockHomeRepo(),
		charRepo,
		WithOnlineCounter(&mockOnlineCounter{}),
		WithTimer(timerSvc),
		WithCharacterUpdater(charRepo),
		WithFullnessResetter(fullness),
		WithBlessingCleaner(blessing),
		WithAlchemyCompleter(alchemy),
		WithCostumeResetter(costume),
		WithBaseSleepDuration(10*time.Millisecond),
	)
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	// 1. Penalty sleep Wake restores vitality, fullness, and costume only.
	wakeRes, err := svc.Wake(ctx, "c1")
	if err != nil {
		t.Fatalf("penalty Wake failed: %v", err)
	}
	if !wakeRes.Recovered || wakeRes.Character.Stats.HP != 100 || wakeRes.Character.Stats.MP != 50 || wakeRes.Character.Tired != 0 {
		t.Fatalf("unexpected penalty Wake recovery: %+v", wakeRes)
	}
	if fullness.calledFor != "c1" || costume.calledFor != "c1" {
		t.Fatalf("expected fullness and costume reset on penalty Wake, got fullness=%q costume=%q", fullness.calledFor, costume.calledFor)
	}
	if blessing.calledFor != "" || alchemy.calledFor != "" {
		t.Fatalf("penalty Wake must not run neru hooks, got blessing=%q alchemy=%q", blessing.calledFor, alchemy.calledFor)
	}
	if locked, err := timerSvc.IsLocked(ctx, timer.CategoryDungeonOnce, "c1"); err != nil || !locked {
		t.Fatalf("penalty Wake must preserve CategoryDungeonOnce, locked=%v err=%v", locked, err)
	}

	// 2. Voluntary Home Sleep runs alchemy, once-dungeon reset, and chapel cleanup immediately.
	fullness.calledFor, costume.calledFor = "", ""
	if _, err := svc.Sleep(ctx, "c1", "c1"); err != nil {
		t.Fatalf("voluntary Sleep failed: %v", err)
	}
	if alchemy.calledFor != "c1" || blessing.calledFor != "c1" {
		t.Fatalf("expected alchemy and blessing hooks on Sleep, got alchemy=%q blessing=%q", alchemy.calledFor, blessing.calledFor)
	}
	if locked, err := timerSvc.IsLocked(ctx, timer.CategoryDungeonOnce, "c1"); err != nil || locked {
		t.Fatalf("expected CategoryDungeonOnce unlocked on Sleep, locked=%v err=%v", locked, err)
	}
	if fullness.calledFor != "" || costume.calledFor != "" {
		t.Fatalf("expected fullness and costume deferred to Wake, got fullness=%q costume=%q", fullness.calledFor, costume.calledFor)
	}
}

func TestSleep_PropagatesNeruHookErrors_AndRollsBack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	errAlchemy := errors.New("alchemy completion error")
	errDungeonLock := errors.New("valkey dungeon_once unlock error")
	errBlessing := errors.New("chapel blessing error")

	cases := []struct {
		name        string
		alchemyErr  error
		blessingErr error
		timerSetup  func(*mockTimer)
		wantErr     error
	}{
		{
			name:       "AlchemyCompleter failure rolls back Sleep",
			alchemyErr: errAlchemy,
			wantErr:    errAlchemy,
		},
		{
			name:    "CategoryDungeonOnce release failure rolls back Sleep",
			wantErr: errDungeonLock,
			timerSetup: func(mt *mockTimer) {
				mt.releaseLockErrs = map[string]error{timer.CategoryDungeonOnce: errDungeonLock}
			},
		},
		{
			name:        "BlessingCleaner failure rolls back Sleep",
			blessingErr: errBlessing,
			wantErr:     errBlessing,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			charRepo := &mockCharRepo{
				chars: map[string]corecharacter.Character{
					"c1": {ID: "c1", Name: "Hero", Tired: 60, Stats: corecharacter.Stats{HP: 10, MaxHP: 100, MP: 5, MaxMP: 50}},
				},
			}
			mt := &mockTimer{}
			_ = mt.SetLock(ctx, timer.CategoryDungeonOnce, "c1", 24*time.Hour)
			if tc.timerSetup != nil {
				tc.timerSetup(mt)
			}

			alchemy := &mockAlchemyCompleter{err: tc.alchemyErr}
			blessing := &mockBlessingCleaner{err: tc.blessingErr}
			svc, err := newHomeTestService(
				newMockHomeRepo(),
				charRepo,
				WithOnlineCounter(&mockOnlineCounter{}),
				WithTimer(mt),
				WithCharacterUpdater(charRepo),
				WithBlessingCleaner(blessing),
				WithAlchemyCompleter(alchemy),
			)
			if err != nil {
				t.Fatalf("NewService failed: %v", err)
			}

			res, err := svc.Sleep(ctx, "c1", "c1")
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("expected error %v, got res=%+v err=%v", tc.wantErr, res, err)
			}
			if res.Sleeping {
				t.Errorf("expected SleepResult.Sleeping = false on error")
			}
			if charRepo.chars["c1"].PendingWake {
				t.Errorf("expected PendingWake rolled back to false")
			}
			if locked, _ := mt.IsLocked(ctx, timer.CategorySleep, "c1"); locked {
				t.Errorf("expected CategorySleep rolled back")
			}
			if locked, _ := mt.IsLocked(ctx, timer.CategoryAsleep, "c1"); locked {
				t.Errorf("expected CategoryAsleep rolled back")
			}
			if locked, _ := mt.IsLocked(ctx, timer.CategoryWaking, "c1"); locked {
				t.Errorf("expected CategoryWaking claim released")
			}

			// Retry succeeds once the transient error clears.
			alchemy.err = nil
			blessing.err = nil
			mt.releaseLockErrs = nil
			retryRes, err := svc.Sleep(ctx, "c1", "c1")
			if err != nil || !retryRes.Sleeping {
				t.Fatalf("retry Sleep failed: res=%+v err=%v", retryRes, err)
			}
			if !charRepo.chars["c1"].PendingWake {
				t.Errorf("expected PendingWake=true after retry")
			}
			if locked, _ := mt.IsLocked(ctx, timer.CategoryDungeonOnce, "c1"); locked {
				t.Errorf("expected CategoryDungeonOnce released after retry")
			}
			if alchemy.calledFor != "c1" || blessing.calledFor != "c1" {
				t.Errorf("expected neru hooks called after retry, got alchemy=%q blessing=%q", alchemy.calledFor, blessing.calledFor)
			}
		})
	}
}

func TestWake_PropagatesHookErrors_AndDoesNotFinalizeRecovery(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	errFullness := errors.New("tavern fullness error")
	errCostume := errors.New("costume reset error")
	errAsleepUnlock := errors.New("valkey asleep unlock error")
	errIsLocked := errors.New("valkey isLocked check error")

	cases := []struct {
		name        string
		fullnessErr error
		costumeErr  error
		timerSetup  func(*mockTimer)
		wantErr     error
	}{
		{
			name:        "FullnessResetter failure propagates",
			fullnessErr: errFullness,
			wantErr:     errFullness,
		},
		{
			name:       "CostumeResetter failure propagates",
			costumeErr: errCostume,
			wantErr:    errCostume,
		},
		{
			name:    "CategoryAsleep lock release failure propagates",
			wantErr: errAsleepUnlock,
			timerSetup: func(mt *mockTimer) {
				mt.releaseLockErrs = map[string]error{timer.CategoryAsleep: errAsleepUnlock}
			},
		},
		{
			name:    "CategoryAsleep IsLocked check failure propagates",
			wantErr: errIsLocked,
			timerSetup: func(mt *mockTimer) {
				mt.isLockedErr = errIsLocked
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			charRepo := &mockCharRepo{
				chars: map[string]corecharacter.Character{
					"c1": {ID: "c1", Name: "Hero", Tired: 60, Stats: corecharacter.Stats{HP: 10, MaxHP: 100, MP: 5, MaxMP: 50}},
				},
			}
			mt := &mockTimer{}
			_ = mt.SetLock(ctx, timer.CategoryAsleep, "c1", 24*time.Hour)
			if tc.timerSetup != nil {
				tc.timerSetup(mt)
			}

			fullness := &mockFullnessResetter{err: tc.fullnessErr}
			costume := &mockCostumeResetter{err: tc.costumeErr}

			svc, err := newHomeTestService(
				newMockHomeRepo(),
				charRepo,
				WithOnlineCounter(&mockOnlineCounter{}), WithTimer(mt),
				WithCharacterUpdater(charRepo),
				WithFullnessResetter(fullness),
			)
			if err != nil {
				t.Fatalf("NewService failed: %v", err)
			}
			svc.SetCostumeResetter(costume)

			res, err := svc.Wake(ctx, "c1")
			if err == nil {
				t.Fatalf("expected error %v, got nil (res=%+v)", tc.wantErr, res)
			}
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("expected error %v, got %v", tc.wantErr, err)
			}
			if res.Recovered {
				t.Errorf("expected WakeResult.Recovered to be false on error")
			}

			// In all failure cases except IsLocked error (where timer read itself failed),
			// verify CategoryAsleep lock was NOT released
			if tc.timerSetup == nil || tc.name != "CategoryAsleep IsLocked check failure propagates" {
				asleepLocked, _ := mt.IsLocked(ctx, timer.CategoryAsleep, "c1")
				if !asleepLocked {
					t.Errorf("expected CategoryAsleep to remain locked after failure %s", tc.name)
				}
			}

			// Honest observation of partial effect: vitality was recovered before the hook failure
			if tc.timerSetup == nil {
				updatedChar := charRepo.chars["c1"]
				if updatedChar.Stats.HP != 100 || updatedChar.Stats.MP != 50 || updatedChar.Tired != 0 {
					t.Errorf("expected partial vitality recovery to be persisted in repo, got HP=%d, MP=%d, Tired=%d",
						updatedChar.Stats.HP, updatedChar.Stats.MP, updatedChar.Tired)
				}
			} else if tc.name == "CategoryAsleep IsLocked check failure propagates" {
				unchangedChar := charRepo.chars["c1"]
				if unchangedChar.Stats.HP != 10 || unchangedChar.Stats.MP != 5 || unchangedChar.Tired != 60 {
					t.Errorf("expected no recovery writes on IsLocked failure, got HP=%d, MP=%d, Tired=%d",
						unchangedChar.Stats.HP, unchangedChar.Stats.MP, unchangedChar.Tired)
				}
				if res.Character.ID != "" {
					t.Errorf("expected no false awake result on IsLocked failure, got: %+v", res)
				}
			}
		})
	}
}

func TestWake_HealthyContrast_CompletesAllHooksAndClearsRecovery(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	charRepo := &mockCharRepo{
		chars: map[string]corecharacter.Character{
			"c1": {ID: "c1", Name: "Hero", Tired: 60, Stats: corecharacter.Stats{HP: 10, MaxHP: 100, MP: 5, MaxMP: 50}},
		},
	}
	mt := &mockTimer{}
	_ = mt.SetLock(ctx, timer.CategoryAsleep, "c1", 24*time.Hour)
	_ = mt.SetLock(ctx, timer.CategoryDungeonOnce, "c1", 24*time.Hour)

	fullness := &mockFullnessResetter{}
	blessing := &mockBlessingCleaner{}
	alchemy := &mockAlchemyCompleter{}
	costume := &mockCostumeResetter{}

	svc, err := newHomeTestService(
		newMockHomeRepo(),
		charRepo,
		WithOnlineCounter(&mockOnlineCounter{}), WithTimer(mt),
		WithCharacterUpdater(charRepo),
		WithFullnessResetter(fullness),
		WithBlessingCleaner(blessing),
	)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}
	svc.SetAlchemyCompleter(alchemy)
	svc.SetCostumeResetter(costume)

	res, err := svc.Wake(ctx, "c1")
	if err != nil {
		t.Fatalf("Wake failed: %v", err)
	}
	if !res.Recovered {
		t.Fatalf("expected WakeResult.Recovered = true")
	}
	if fullness.calledFor != "c1" {
		t.Errorf("expected fullness reset for c1")
	}
	if costume.calledFor != "c1" {
		t.Errorf("expected costume reset for c1")
	}
	if blessing.calledFor != "" {
		t.Errorf("expected blessing untouched on Wake, got %q", blessing.calledFor)
	}
	if alchemy.calledFor != "" {
		t.Errorf("expected alchemy untouched on Wake, got %q", alchemy.calledFor)
	}

	// Asleep lock must be released; dungeon_once belongs to voluntary Sleep.
	asleepLocked, _ := mt.IsLocked(ctx, timer.CategoryAsleep, "c1")
	if asleepLocked {
		t.Errorf("expected CategoryAsleep lock to be released")
	}
	dungeonLocked, _ := mt.IsLocked(ctx, timer.CategoryDungeonOnce, "c1")
	if !dungeonLocked {
		t.Errorf("expected CategoryDungeonOnce lock to be preserved on Wake")
	}

	// Subsequent wake is idempotent and reports already awake
	wake2, err := svc.Wake(ctx, "c1")
	if err != nil {
		t.Fatalf("second Wake failed: %v", err)
	}
	if wake2.Recovered || wake2.Character.ID != "c1" {
		t.Errorf("expected already awake result on second Wake, got: %+v", wake2)
	}
}

func TestWake_RetryAfterHookFailure(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	charRepo := &mockCharRepo{
		chars: map[string]corecharacter.Character{
			"c1": {ID: "c1", Name: "Hero", Tired: 60, Stats: corecharacter.Stats{HP: 10, MaxHP: 100, MP: 5, MaxMP: 50}},
		},
	}
	mt := &mockTimer{}
	_ = mt.SetLock(ctx, timer.CategoryAsleep, "c1", 24*time.Hour)

	fullness := &mockFullnessResetter{err: errors.New("transient tavern error")}
	svc, err := newHomeTestService(
		newMockHomeRepo(),
		charRepo,
		WithOnlineCounter(&mockOnlineCounter{}), WithTimer(mt),
		WithCharacterUpdater(charRepo),
		WithFullnessResetter(fullness),
	)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	// Attempt 1 fails
	res1, err := svc.Wake(ctx, "c1")
	if err == nil {
		t.Fatalf("expected error on attempt 1, got nil (res=%+v)", res1)
	}
	asleep1, _ := mt.IsLocked(ctx, timer.CategoryAsleep, "c1")
	if !asleep1 {
		t.Fatalf("expected CategoryAsleep still locked after attempt 1")
	}

	// Transient error resolves
	fullness.err = nil

	// Attempt 2 succeeds
	res2, err := svc.Wake(ctx, "c1")
	if err != nil {
		t.Fatalf("expected success on attempt 2, got: %v", err)
	}
	if !res2.Recovered {
		t.Fatalf("expected WakeResult.Recovered = true on attempt 2")
	}
	asleep2, _ := mt.IsLocked(ctx, timer.CategoryAsleep, "c1")
	if asleep2 {
		t.Fatalf("expected CategoryAsleep unlocked after attempt 2")
	}
}

func TestGetSleepStatus_PrerequisiteReadFailuresAndContrasts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	charRepo := &mockCharRepo{
		chars: map[string]corecharacter.Character{
			"c1": {ID: "c1", Name: "Hero"},
		},
	}

	t.Run("duration read failure propagates", func(t *testing.T) {
		mt := &mockTimer{getRemainingLockErr: errors.New("valkey sleep lock failure")}
		svc, err := newHomeTestService(newMockHomeRepo(), charRepo, WithOnlineCounter(&mockOnlineCounter{}), WithTimer(mt))
		if err != nil {
			t.Fatal(err)
		}
		status, err := svc.GetSleepStatus(ctx, "c1")
		if err == nil {
			t.Fatalf("expected error, got status: %+v", status)
		}
	})

	t.Run("pending-recovery read failure propagates when duration lock expired", func(t *testing.T) {
		mt := &mockTimer{isLockedErr: errors.New("valkey asleep lock failure")}
		svc, err := newHomeTestService(newMockHomeRepo(), charRepo, WithOnlineCounter(&mockOnlineCounter{}), WithTimer(mt))
		if err != nil {
			t.Fatal(err)
		}
		status, err := svc.GetSleepStatus(ctx, "c1")
		if err == nil {
			t.Fatalf("expected error, got status: %+v", status)
		}
	})

	t.Run("active sleep contrast when duration lock remaining", func(t *testing.T) {
		mt := &mockTimer{}
		_ = mt.SetLock(ctx, timer.CategorySleep, "c1", 10*time.Minute)
		_ = mt.SetLock(ctx, timer.CategoryAsleep, "c1", 24*time.Hour)
		svc, err := newHomeTestService(newMockHomeRepo(), charRepo, WithOnlineCounter(&mockOnlineCounter{}), WithTimer(mt))
		if err != nil {
			t.Fatal(err)
		}
		status, err := svc.GetSleepStatus(ctx, "c1")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !status.Sleeping || status.CanWake {
			t.Errorf("expected sleeping=true, can_wake=false, got: %+v", status)
		}
	})

	t.Run("pending wake contrast when duration lock expired but asleep locked", func(t *testing.T) {
		mt := &mockTimer{}
		_ = mt.SetLock(ctx, timer.CategoryAsleep, "c1", 24*time.Hour)
		svc, err := newHomeTestService(newMockHomeRepo(), charRepo, WithOnlineCounter(&mockOnlineCounter{}), WithTimer(mt))
		if err != nil {
			t.Fatal(err)
		}
		status, err := svc.GetSleepStatus(ctx, "c1")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if status.Sleeping || !status.CanWake {
			t.Errorf("expected sleeping=false, can_wake=true, got: %+v", status)
		}
	})

	t.Run("awake contrast when neither lock active", func(t *testing.T) {
		mt := &mockTimer{}
		svc, err := newHomeTestService(newMockHomeRepo(), charRepo, WithOnlineCounter(&mockOnlineCounter{}), WithTimer(mt))
		if err != nil {
			t.Fatal(err)
		}
		status, err := svc.GetSleepStatus(ctx, "c1")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if status.Sleeping || status.CanWake {
			t.Errorf("expected sleeping=false, can_wake=false, got: %+v", status)
		}
	})

	t.Run("SQL pending_wake read failure propagates when duration lock expired and asleep unlocked", func(t *testing.T) {
		dbReadErr := errors.New("sql pending_wake read failure")
		reader := &failingCharReader{err: dbReadErr}
		mt := &mockTimer{}
		svc, err := newHomeTestService(newMockHomeRepo(), reader, WithOnlineCounter(&mockOnlineCounter{}), WithTimer(mt))
		if err != nil {
			t.Fatal(err)
		}
		status, err := svc.GetSleepStatus(ctx, "c1")
		if !errors.Is(err, dbReadErr) {
			t.Fatalf("expected %v, got status=%+v err=%v", dbReadErr, status, err)
		}
		if status != (SleepStatus{}) {
			t.Errorf("expected empty SleepStatus on read error, got: %+v", status)
		}
	})

	t.Run("SQL pending_wake canceled context propagates when duration lock expired", func(t *testing.T) {
		canceledCtx, cancel := context.WithCancel(ctx)
		cancel()
		reader := &failingCharReader{respectCtx: true, chars: map[string]corecharacter.Character{
			"c1": {ID: "c1", Name: "Hero", PendingWake: true},
		}}
		mt := &mockTimer{}
		svc, err := newHomeTestService(newMockHomeRepo(), reader, WithOnlineCounter(&mockOnlineCounter{}), WithTimer(mt))
		if err != nil {
			t.Fatal(err)
		}
		status, err := svc.GetSleepStatus(canceledCtx, "c1")
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got status=%+v err=%v", status, err)
		}
	})

	t.Run("true non-existent character returns ErrCharacterNotFound", func(t *testing.T) {
		reader := &mockCharReader{chars: map[string]corecharacter.Character{}}
		mt := &mockTimer{}
		svc, err := newHomeTestService(newMockHomeRepo(), reader, WithOnlineCounter(&mockOnlineCounter{}), WithTimer(mt))
		if err != nil {
			t.Fatal(err)
		}
		status, err := svc.GetSleepStatus(ctx, "nonexistent")
		if !errors.Is(err, ErrCharacterNotFound) {
			t.Fatalf("expected ErrCharacterNotFound, got status=%+v err=%v", status, err)
		}
	})
}

type failingCharReader struct {
	chars      map[string]corecharacter.Character
	err        error
	failOnCall int
	calls      int
	respectCtx bool
	onCall     func(call int)
}

func (f *failingCharReader) FindByID(ctx context.Context, id string) (corecharacter.Character, error) {
	f.calls++
	if f.onCall != nil {
		f.onCall(f.calls)
	}
	if f.respectCtx {
		if err := ctx.Err(); err != nil {
			return corecharacter.Character{}, err
		}
	}
	if f.failOnCall > 0 && f.calls == f.failOnCall {
		return corecharacter.Character{}, f.err
	}
	if f.failOnCall == 0 && f.err != nil {
		return corecharacter.Character{}, f.err
	}
	c, ok := f.chars[id]
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return c, nil
}

type callTrackingTimer struct {
	*mockTimer
	isLockedCalls   map[string]int
	failIsLockedAt  map[string]int
	failIsLockedErr map[string]error
	respectCtx      bool
}

func (c *callTrackingTimer) IsLocked(ctx context.Context, category, targetID string) (bool, error) {
	if c.respectCtx {
		if err := ctx.Err(); err != nil {
			return false, err
		}
	}
	if c.isLockedCalls == nil {
		c.isLockedCalls = make(map[string]int)
	}
	c.isLockedCalls[category]++
	if c.failIsLockedAt != nil && c.failIsLockedAt[category] > 0 && c.isLockedCalls[category] == c.failIsLockedAt[category] {
		return false, c.failIsLockedErr[category]
	}
	return c.mockTimer.IsLocked(ctx, category, targetID)
}

func TestWake_PostClaimRecheckReadFailures(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("post-claim SQL FindByID failure halts Wake without running hooks, clearing pending_wake, or leaking claim", func(t *testing.T) {
		dbErr := errors.New("post-claim sql find_by_id error")
		charRepo := &mockCharRepo{
			chars: map[string]corecharacter.Character{
				"c1": {
					ID:          "c1",
					Name:        "Hero",
					Tired:       60,
					PendingWake: true,
					Stats:       corecharacter.Stats{HP: 10, MaxHP: 100, MP: 5, MaxMP: 50},
				},
			},
		}
		reader := &failingCharReader{
			chars:      charRepo.chars,
			err:        dbErr,
			failOnCall: 2, // 1st call before claim succeeds; 2nd call after claim fails
		}
		mt := &mockTimer{}
		_ = mt.SetLock(ctx, timer.CategoryAsleep, "c1", 24*time.Hour)
		_ = mt.SetLock(ctx, timer.CategoryDungeonOnce, "c1", 24*time.Hour)

		fullness := &mockFullnessResetter{}
		blessing := &mockBlessingCleaner{}
		alchemy := &mockAlchemyCompleter{}
		costume := &mockCostumeResetter{}

		svc, err := newHomeTestService(
			newMockHomeRepo(),
			reader,
			WithOnlineCounter(&mockOnlineCounter{}), WithTimer(mt),
			WithCharacterUpdater(charRepo),
			WithFullnessResetter(fullness),
			WithBlessingCleaner(blessing),
		)
		if err != nil {
			t.Fatalf("NewService: %v", err)
		}
		svc.SetAlchemyCompleter(alchemy)
		svc.SetCostumeResetter(costume)

		res, err := svc.Wake(ctx, "c1")
		if !errors.Is(err, dbErr) {
			t.Fatalf("expected error %v, got res=%+v err=%v", dbErr, res, err)
		}
		if res.Recovered {
			t.Errorf("expected WakeResult.Recovered = false")
		}
		if fullness.calledFor != "" || blessing.calledFor != "" || alchemy.calledFor != "" || costume.calledFor != "" {
			t.Errorf("expected 0 recovery hooks executed, got fullness=%q blessing=%q alchemy=%q costume=%q",
				fullness.calledFor, blessing.calledFor, alchemy.calledFor, costume.calledFor)
		}
		got := charRepo.chars["c1"]
		if !got.PendingWake || got.Stats.HP != 10 || got.Stats.MP != 5 || got.Tired != 60 {
			t.Errorf("expected character state and PendingWake unchanged, got %+v", got)
		}
		if asleep, _ := mt.IsLocked(ctx, timer.CategoryAsleep, "c1"); !asleep {
			t.Errorf("expected CategoryAsleep lock retained")
		}
		if dungeon, _ := mt.IsLocked(ctx, timer.CategoryDungeonOnce, "c1"); !dungeon {
			t.Errorf("expected CategoryDungeonOnce lock retained")
		}
		if waking, _ := mt.IsLocked(ctx, timer.CategoryWaking, "c1"); waking {
			t.Errorf("expected CategoryWaking claim released on cleanup")
		}
	})

	t.Run("post-claim Valkey CategoryAsleep IsLocked failure halts Wake without running hooks or leaking claim", func(t *testing.T) {
		asleepErr := errors.New("post-claim valkey asleep check error")
		charRepo := &mockCharRepo{
			chars: map[string]corecharacter.Character{
				"c1": {
					ID:          "c1",
					Name:        "Hero",
					Tired:       60,
					PendingWake: false, // PendingWake false in SQL so Wake relies on CategoryAsleep
					Stats:       corecharacter.Stats{HP: 10, MaxHP: 100, MP: 5, MaxMP: 50},
				},
			},
		}
		mt := &mockTimer{}
		_ = mt.SetLock(ctx, timer.CategoryAsleep, "c1", 24*time.Hour)
		_ = mt.SetLock(ctx, timer.CategoryDungeonOnce, "c1", 24*time.Hour)

		ct := &callTrackingTimer{
			mockTimer:       mt,
			failIsLockedAt:  map[string]int{timer.CategoryAsleep: 2}, // 1st pre-claim check succeeds; 2nd post-claim check fails
			failIsLockedErr: map[string]error{timer.CategoryAsleep: asleepErr},
		}

		fullness := &mockFullnessResetter{}
		blessing := &mockBlessingCleaner{}
		alchemy := &mockAlchemyCompleter{}
		costume := &mockCostumeResetter{}

		svc, err := newHomeTestService(
			newMockHomeRepo(),
			charRepo,
			WithOnlineCounter(&mockOnlineCounter{}), WithTimer(ct),
			WithCharacterUpdater(charRepo),
			WithFullnessResetter(fullness),
			WithBlessingCleaner(blessing),
		)
		if err != nil {
			t.Fatalf("NewService: %v", err)
		}
		svc.SetAlchemyCompleter(alchemy)
		svc.SetCostumeResetter(costume)

		res, err := svc.Wake(ctx, "c1")
		if !errors.Is(err, asleepErr) {
			t.Fatalf("expected error %v, got res=%+v err=%v", asleepErr, res, err)
		}
		if res.Recovered || res.Character.ID != "" {
			t.Errorf("expected no false awake success, got %+v", res)
		}
		if fullness.calledFor != "" || blessing.calledFor != "" || alchemy.calledFor != "" || costume.calledFor != "" {
			t.Errorf("expected 0 recovery hooks executed, got fullness=%q blessing=%q alchemy=%q costume=%q",
				fullness.calledFor, blessing.calledFor, alchemy.calledFor, costume.calledFor)
		}
		got := charRepo.chars["c1"]
		if got.Stats.HP != 10 || got.Stats.MP != 5 || got.Tired != 60 {
			t.Errorf("expected character vitality unchanged, got %+v", got)
		}
		if asleep, _ := mt.IsLocked(ctx, timer.CategoryAsleep, "c1"); !asleep {
			t.Errorf("expected CategoryAsleep lock retained")
		}
		if waking, _ := mt.IsLocked(ctx, timer.CategoryWaking, "c1"); waking {
			t.Errorf("expected CategoryWaking claim released on cleanup")
		}
	})

	t.Run("post-claim canceled context propagates and releases claim without running hooks", func(t *testing.T) {
		wakeCtx, cancel := context.WithCancel(ctx)
		charRepo := &mockCharRepo{
			chars: map[string]corecharacter.Character{
				"c1": {
					ID:          "c1",
					Name:        "Hero",
					Tired:       60,
					PendingWake: true,
					Stats:       corecharacter.Stats{HP: 10, MaxHP: 100, MP: 5, MaxMP: 50},
				},
			},
		}
		reader := &failingCharReader{
			chars:      charRepo.chars,
			respectCtx: true,
			onCall: func(call int) {
				if call == 2 {
					cancel()
				}
			},
		}
		mt := &mockTimer{}
		_ = mt.SetLock(ctx, timer.CategoryAsleep, "c1", 24*time.Hour)

		fullness := &mockFullnessResetter{}
		svc, err := newHomeTestService(
			newMockHomeRepo(),
			reader,
			WithOnlineCounter(&mockOnlineCounter{}), WithTimer(mt),
			WithCharacterUpdater(charRepo),
			WithFullnessResetter(fullness),
		)
		if err != nil {
			t.Fatalf("NewService: %v", err)
		}

		res, err := svc.Wake(wakeCtx, "c1")
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got res=%+v err=%v", res, err)
		}
		if fullness.calledFor != "" {
			t.Errorf("expected fullness hook not called")
		}
		if !charRepo.chars["c1"].PendingWake || charRepo.chars["c1"].Stats.HP != 10 {
			t.Errorf("expected character state unchanged, got %+v", charRepo.chars["c1"])
		}
		if waking, _ := mt.IsLocked(ctx, timer.CategoryWaking, "c1"); waking {
			t.Errorf("expected CategoryWaking claim released via detached cleanup context")
		}
	})
}

func TestMaxBaseSleepDuration(t *testing.T) {
	if MaxBaseSleepDuration <= 0 {
		t.Fatalf("MaxBaseSleepDuration = %v, want > 0", MaxBaseSleepDuration)
	}
	if got := CalculateSleepDuration(MaxBaseSleepDuration, 30); got <= 0 {
		t.Fatalf("CalculateSleepDuration(MaxBaseSleepDuration, 30) overflowed: %v", got)
	}
	if got := MaxBaseSleepDuration / time.Second; got != 3074457345 {
		t.Fatalf("MaxBaseSleepDuration/time.Second = %d, want 3074457345", got)
	}
}

type unavailableTx struct{ err error }

func (tx unavailableTx) RunInTx(context.Context, func(context.Context) error) error {
	return tx.err
}

func TestSleepUpdaterRequiresTransaction(t *testing.T) {
	chars := &mockCharRepo{chars: map[string]corecharacter.Character{"c": {ID: "c"}}}
	failed := errors.New("transaction unavailable")
	svc, err := NewService(newMockHomeRepo(), chars, WithCharacterUpdater(chars), WithTransactionProvider(unavailableTx{failed}))
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.mutateCharacter(t.Context(), "c", corecharacter.Character{}, func(_ context.Context, c *corecharacter.Character) error {
		c.PendingWake = true
		return nil
	})
	if !errors.Is(err, failed) || chars.chars["c"].PendingWake {
		t.Fatalf("transaction failure: err=%v pending=%v", err, chars.chars["c"].PendingWake)
	}
}

type mockClaimCostumeResetter struct {
	calledFor     string
	claimCategory string
	claimToken    string
	claimCalls    int
	plainCalls    int
	resetResult   bool
	err           error
}

func (m *mockClaimCostumeResetter) ResetCostume(_ context.Context, characterID string) error {
	m.plainCalls++
	m.calledFor = characterID
	return m.err
}

func (m *mockClaimCostumeResetter) ResetCostumeWithClaim(_ context.Context, characterID, claimCategory, claimToken string) (bool, error) {
	m.claimCalls++
	m.calledFor = characterID
	m.claimCategory = claimCategory
	m.claimToken = claimToken
	if m.err != nil {
		return false, m.err
	}
	return m.resetResult, nil
}

func TestSleep_TemporaryJobMemoryResetsCostume(t *testing.T) {
	t.Parallel()

	newTempJobChar := func() corecharacter.Character {
		return corecharacter.Character{
			ID:       "c1",
			Name:     "Hero",
			JobID:    "warrior",
			SP:       10,
			OldJobID: "novice",
			OldSP:    5,
			JobMemory: &corecharacter.JobMemory{
				Kind:     corecharacter.JobMemoryKindTemporary,
				JobID:    "mage",
				SP:       20,
				OldJobID: "apprentice",
				OldSP:    15,
			},
		}
	}

	t.Run("claim resetter clears costume immediately during sleep", func(t *testing.T) {
		t.Parallel()
		ctx := context.Background()
		charRepo := &mockCharRepo{chars: map[string]corecharacter.Character{"c1": newTempJobChar()}}
		timerSvc := timertest.NewMemoryService()
		costume := &mockClaimCostumeResetter{resetResult: true}

		svc, err := newHomeTestService(
			newMockHomeRepo(),
			charRepo,
			WithOnlineCounter(&mockOnlineCounter{}),
			WithTimer(timerSvc),
			WithCharacterUpdater(charRepo),
			WithCostumeResetter(costume),
			WithBaseSleepDuration(10*time.Millisecond),
		)
		if err != nil {
			t.Fatalf("failed to create service: %v", err)
		}

		if _, err := svc.Sleep(ctx, "c1", "c1"); err != nil {
			t.Fatalf("Sleep failed: %v", err)
		}
		if costume.claimCalls != 1 || costume.plainCalls != 0 {
			t.Fatalf("expected 1 claim reset call and 0 plain calls, got claim=%d plain=%d", costume.claimCalls, costume.plainCalls)
		}
		if costume.calledFor != "c1" || costume.claimCategory != timer.CategoryWaking || costume.claimToken == "" {
			t.Fatalf("unexpected claim reset args: char=%q category=%q token=%q", costume.calledFor, costume.claimCategory, costume.claimToken)
		}
		if charRepo.chars["c1"].JobMemory != nil {
			t.Fatalf("expected temporary JobMemory reverted, got %+v", charRepo.chars["c1"].JobMemory)
		}
	})

	t.Run("legacy costume resetter clears costume immediately during sleep", func(t *testing.T) {
		t.Parallel()
		ctx := context.Background()
		charRepo := &mockCharRepo{chars: map[string]corecharacter.Character{"c1": newTempJobChar()}}
		timerSvc := timertest.NewMemoryService()
		costume := &mockCostumeResetter{}

		svc, err := newHomeTestService(
			newMockHomeRepo(),
			charRepo,
			WithOnlineCounter(&mockOnlineCounter{}),
			WithTimer(timerSvc),
			WithCharacterUpdater(charRepo),
			WithCostumeResetter(costume),
			WithBaseSleepDuration(10*time.Millisecond),
		)
		if err != nil {
			t.Fatalf("failed to create service: %v", err)
		}

		if _, err := svc.Sleep(ctx, "c1", "c1"); err != nil {
			t.Fatalf("Sleep failed: %v", err)
		}
		if costume.calledFor != "c1" {
			t.Fatalf("expected legacy ResetCostume called for c1, got %q", costume.calledFor)
		}
	})

	t.Run("persistent job memory does not reset costume during sleep", func(t *testing.T) {
		t.Parallel()
		ctx := context.Background()
		c := newTempJobChar()
		c.JobMemory.Kind = corecharacter.JobMemoryKindPersistent
		charRepo := &mockCharRepo{chars: map[string]corecharacter.Character{"c1": c}}
		timerSvc := timertest.NewMemoryService()
		costume := &mockClaimCostumeResetter{resetResult: true}

		svc, err := newHomeTestService(
			newMockHomeRepo(),
			charRepo,
			WithOnlineCounter(&mockOnlineCounter{}),
			WithTimer(timerSvc),
			WithCharacterUpdater(charRepo),
			WithCostumeResetter(costume),
			WithBaseSleepDuration(10*time.Millisecond),
		)
		if err != nil {
			t.Fatalf("failed to create service: %v", err)
		}

		if _, err := svc.Sleep(ctx, "c1", "c1"); err != nil {
			t.Fatalf("Sleep failed: %v", err)
		}
		if costume.claimCalls != 0 || costume.plainCalls != 0 {
			t.Fatalf("expected no costume reset during sleep for persistent job memory, got claim=%d plain=%d", costume.claimCalls, costume.plainCalls)
		}
	})

	t.Run("sleep without job memory defers costume reset to wake", func(t *testing.T) {
		t.Parallel()
		ctx := context.Background()
		charRepo := &mockCharRepo{chars: map[string]corecharacter.Character{"c1": {ID: "c1", Name: "Hero"}}}
		timerSvc := timertest.NewMemoryService()
		costume := &mockClaimCostumeResetter{resetResult: true}

		svc, err := newHomeTestService(
			newMockHomeRepo(),
			charRepo,
			WithOnlineCounter(&mockOnlineCounter{}),
			WithTimer(timerSvc),
			WithCharacterUpdater(charRepo),
			WithCostumeResetter(costume),
			WithBaseSleepDuration(10*time.Millisecond),
		)
		if err != nil {
			t.Fatalf("failed to create service: %v", err)
		}

		if _, err := svc.Sleep(ctx, "c1", "c1"); err != nil {
			t.Fatalf("Sleep failed: %v", err)
		}
		if costume.claimCalls != 0 || costume.plainCalls != 0 {
			t.Fatalf("expected no costume reset during sleep without temp job memory, got claim=%d plain=%d", costume.claimCalls, costume.plainCalls)
		}
	})

	t.Run("costume resetter error rolls back sleep", func(t *testing.T) {
		t.Parallel()
		ctx := context.Background()
		charRepo := &mockCharRepo{chars: map[string]corecharacter.Character{"c1": newTempJobChar()}}
		timerSvc := timertest.NewMemoryService()
		resetErr := errors.New("valkey costume reset failed")
		costume := &mockClaimCostumeResetter{err: resetErr}

		svc, err := newHomeTestService(
			newMockHomeRepo(),
			charRepo,
			WithOnlineCounter(&mockOnlineCounter{}),
			WithTimer(timerSvc),
			WithCharacterUpdater(charRepo),
			WithCostumeResetter(costume),
			WithBaseSleepDuration(10*time.Millisecond),
		)
		if err != nil {
			t.Fatalf("failed to create service: %v", err)
		}

		_, err = svc.Sleep(ctx, "c1", "c1")
		if !errors.Is(err, resetErr) {
			t.Fatalf("expected costume reset error %v, got %v", resetErr, err)
		}
		if locked, _ := timerSvc.IsLocked(ctx, timer.CategorySleep, "c1"); locked {
			t.Error("expected CategorySleep lock rolled back on costume reset error")
		}
		if locked, _ := timerSvc.IsLocked(ctx, timer.CategoryAsleep, "c1"); locked {
			t.Error("expected CategoryAsleep lock rolled back on costume reset error")
		}
		if charRepo.chars["c1"].PendingWake {
			t.Error("expected PendingWake rolled back to false on costume reset error")
		}
		if charRepo.chars["c1"].JobMemory != nil {
			t.Errorf("expected temporary JobMemory revert to remain committed before costume reset error, got %+v", charRepo.chars["c1"].JobMemory)
		}
	})

	t.Run("claim loss during costume reset returns ErrWakeInProgress and rolls back sleep", func(t *testing.T) {
		t.Parallel()
		ctx := context.Background()
		charRepo := &mockCharRepo{chars: map[string]corecharacter.Character{"c1": newTempJobChar()}}
		timerSvc := timertest.NewMemoryService()
		costume := &mockClaimCostumeResetter{resetResult: false}

		svc, err := newHomeTestService(
			newMockHomeRepo(),
			charRepo,
			WithOnlineCounter(&mockOnlineCounter{}),
			WithTimer(timerSvc),
			WithCharacterUpdater(charRepo),
			WithCostumeResetter(costume),
			WithBaseSleepDuration(10*time.Millisecond),
		)
		if err != nil {
			t.Fatalf("failed to create service: %v", err)
		}

		_, err = svc.Sleep(ctx, "c1", "c1")
		if !errors.Is(err, ErrWakeInProgress) {
			t.Fatalf("expected ErrWakeInProgress on lost claim, got %v", err)
		}
		if locked, _ := timerSvc.IsLocked(ctx, timer.CategorySleep, "c1"); locked {
			t.Error("expected CategorySleep lock rolled back on lost claim")
		}
		if locked, _ := timerSvc.IsLocked(ctx, timer.CategoryAsleep, "c1"); locked {
			t.Error("expected CategoryAsleep lock rolled back on lost claim")
		}
		if charRepo.chars["c1"].PendingWake {
			t.Error("expected PendingWake rolled back to false on lost claim")
		}
		if charRepo.chars["c1"].JobMemory != nil {
			t.Errorf("expected temporary JobMemory revert to remain committed before claim loss, got %+v", charRepo.chars["c1"].JobMemory)
		}
	})

	t.Run("job memory revert failure skips costume reset", func(t *testing.T) {
		t.Parallel()
		ctx := context.Background()
		charRepo := &mockCharRepo{chars: map[string]corecharacter.Character{"c1": newTempJobChar()}}
		timerSvc := timertest.NewMemoryService()
		jobRestorer := &mockJobStateRestorer{restoreErr: errors.New("restore failed")}
		costume := &mockClaimCostumeResetter{resetResult: true}

		svc, err := newHomeTestService(
			newMockHomeRepo(),
			charRepo,
			WithOnlineCounter(&mockOnlineCounter{}),
			WithTimer(timerSvc),
			WithCharacterUpdater(charRepo),
			WithJobStateRestorer(jobRestorer),
			WithCostumeResetter(costume),
			WithBaseSleepDuration(10*time.Millisecond),
		)
		if err != nil {
			t.Fatalf("failed to create service: %v", err)
		}

		if _, err := svc.Sleep(ctx, "c1", "c1"); err == nil {
			t.Fatal("expected job restorer error, got nil")
		}
		if costume.claimCalls != 0 || costume.plainCalls != 0 {
			t.Fatalf("expected costume reset skipped when job memory revert fails, got claim=%d plain=%d", costume.claimCalls, costume.plainCalls)
		}
	})
}

func TestService_SleepExcludesSoftBannedTargetHome(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	bannedAt := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	charRepo := &mockCharRepo{chars: map[string]corecharacter.Character{
		"visitor": {ID: "visitor", PlayerID: "p-visitor", Name: "Visitor"},
		"active":  {ID: "active", PlayerID: "p-active", Name: "Active"},
		"banned":  {ID: "banned", PlayerID: "p-banned", Name: "Banned"},
		"orphan":  {ID: "orphan", PlayerID: "p-orphan", Name: "Orphan"},
	}}
	players := &stubHomePlayerReader{players: map[string]coreplayer.Player{
		"p-visitor": {ID: "p-visitor"},
		"p-active":  {ID: "p-active"},
		"p-banned":  {ID: "p-banned", BannedAt: &bannedAt},
	}}
	timerSvc := timertest.NewMemoryService()
	svc, err := newHomeTestService(
		newMockHomeRepo(),
		charRepo,
		WithPlayerReader(players),
		WithOnlineCounter(&mockOnlineCounter{}),
		WithTimer(timerSvc),
		WithCharacterUpdater(charRepo),
		WithBaseSleepDuration(10*time.Millisecond),
	)
	if err != nil {
		t.Fatal(err)
	}

	for _, id := range []string{"banned", "orphan"} {
		if _, err := svc.Sleep(ctx, "visitor", id); !errors.Is(err, ErrCharacterNotFound) {
			t.Fatalf("%s Sleep err = %v, want ErrCharacterNotFound", id, err)
		}
		if locked, err := timerSvc.IsLocked(ctx, timer.CategorySleep, "visitor"); err != nil || locked {
			t.Fatalf("after %s reject: IsLocked = (%t, %v), want (false, nil)", id, locked, err)
		}
	}

	storageErr := errors.New("player db unavailable")
	players.err = storageErr
	if _, err := svc.Sleep(ctx, "visitor", "active"); !errors.Is(err, storageErr) {
		t.Fatalf("storage failure Sleep err = %v, want %v", err, storageErr)
	}

	players.err = nil
	res, err := svc.Sleep(ctx, "visitor", "active")
	if err != nil {
		t.Fatalf("active Sleep err = %v, want nil", err)
	}
	if !res.Sleeping || res.HomeCharacterID != "active" {
		t.Fatalf("active Sleep result = %+v, want Sleeping=true HomeCharacterID=active", res)
	}
}
