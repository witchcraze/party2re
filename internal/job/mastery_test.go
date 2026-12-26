package job_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	corejob "github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/job"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

type memoryJobRepository struct {
	data map[string]corejob.CharacterJob
	err  error
}

func newMemoryJobRepository() *memoryJobRepository {
	return &memoryJobRepository{data: make(map[string]corejob.CharacterJob)}
}

func (r *memoryJobRepository) Save(ctx context.Context, value corejob.CharacterJob) error {
	r.data[value.CharacterID] = value
	return nil
}

func (r *memoryJobRepository) FindByCharacterID(ctx context.Context, characterID string) (corejob.CharacterJob, error) {
	if r.err != nil {
		return corejob.CharacterJob{}, r.err
	}
	v, ok := r.data[characterID]
	if !ok {
		return corejob.CharacterJob{}, corejob.ErrCharacterJobNotFound
	}
	return v, nil
}

type memoryCharRepository struct {
	data map[string]corecharacter.Character
}

func newMemoryCharRepository() *memoryCharRepository {
	return &memoryCharRepository{data: make(map[string]corecharacter.Character)}
}

func (r *memoryCharRepository) FindByID(ctx context.Context, id string) (corecharacter.Character, error) {
	v, ok := r.data[id]
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return v, nil
}

func (r *memoryCharRepository) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	return r.FindByID(ctx, id)
}

func (r *memoryCharRepository) Update(ctx context.Context, value corecharacter.Character) error {
	r.data[value.ID] = value
	return nil
}

type memoryInventoryRepository struct {
	data map[string]coreinventory.Inventory
}

func newMemoryInventoryRepository() *memoryInventoryRepository {
	return &memoryInventoryRepository{data: make(map[string]coreinventory.Inventory)}
}

func (r *memoryInventoryRepository) FindByCharacterID(_ context.Context, id string) (coreinventory.Inventory, error) {
	if v, ok := r.data[id]; ok {
		return v, nil
	}
	inv, err := coreinventory.New(id)
	return inv, err
}

func (r *memoryInventoryRepository) FindByCharacterIDForUpdate(ctx context.Context, id string) (coreinventory.Inventory, error) {
	return r.FindByCharacterID(ctx, id)
}

func (r *memoryInventoryRepository) Save(_ context.Context, value coreinventory.Inventory) error {
	r.data[value.CharacterID] = value
	return nil
}

func TestCalculateMasteryPercentage(t *testing.T) {
	tests := []struct {
		name          string
		masteredCount int
		learningCount int
		totalJobs     int
		expected      int
	}{
		{
			name:          "zero mastered zero learning",
			masteredCount: 0,
			learningCount: 0,
			totalJobs:     87,
			expected:      0,
		},
		{
			name:          "one learning job (0.5 count)",
			masteredCount: 0,
			learningCount: 1,
			totalJobs:     87,
			expected:      0, // int(0.5 / 86 * 100) = int(0.581) = 0
		},
		{
			name:          "two learning jobs (1.0 count)",
			masteredCount: 0,
			learningCount: 2,
			totalJobs:     87,
			expected:      1, // int(1.0 / 86 * 100) = int(1.162) = 1
		},
		{
			name:          "one mastered job",
			masteredCount: 1,
			learningCount: 0,
			totalJobs:     87,
			expected:      1, // int(1.0 / 86 * 100) = int(1.162) = 1
		},
		{
			name:          "43 mastered jobs",
			masteredCount: 43,
			learningCount: 0,
			totalJobs:     87,
			expected:      50, // int(43.0 / 86 * 100) = 50
		},
		{
			name:          "43 mastered and 1 learning",
			masteredCount: 43,
			learningCount: 1,
			totalJobs:     87,
			expected:      50, // int(43.5 / 86 * 100) = int(50.581) = 50
		},
		{
			name:          "72 mastered jobs",
			masteredCount: 72,
			learningCount: 0,
			totalJobs:     87,
			expected:      83, // int(72.0 / 86 * 100) = int(83.72) = 83
		},
		{
			name:          "86 mastered jobs",
			masteredCount: 86,
			learningCount: 0,
			totalJobs:     87,
			expected:      100, // int(86.0 / 86 * 100) = 100
		},
		{
			name:          "all 87 mastered jobs (clamped to 100)",
			masteredCount: 87,
			learningCount: 0,
			totalJobs:     87,
			expected:      100, // int(87.0 / 86 * 100) = int(101.16) = 101 -> clamped to 100
		},
		{
			name:          "86 mastered and 1 learning (clamped to 100)",
			masteredCount: 86,
			learningCount: 1,
			totalJobs:     87,
			expected:      100, // int(86.5 / 86 * 100) = int(100.58) = 100
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := job.CalculateMasteryPercentage(tc.masteredCount, tc.learningCount, tc.totalJobs)
			if got != tc.expected {
				t.Fatalf("expected %d, got %d", tc.expected, got)
			}
		})
	}
}

func TestGetJobMastery(t *testing.T) {
	jobRepo := newMemoryJobRepository()
	charRepo := newMemoryCharRepository()

	svc, err := job.NewService(
		jobRepo,
		job.WithCharacterRepository(charRepo),
	)
	if err != nil {
		t.Fatalf("failed to create job service: %v", err)
	}

	ctx := context.Background()

	// 1. Character not found
	_, err = svc.GetJobMastery(ctx, "nonexistent")
	if err == nil {
		t.Fatal("expected error for nonexistent character, got nil")
	}

	// 2. Initial character (starter job, no experience)
	charRepo.data["char-1"] = corecharacter.Character{
		ID:    "char-1",
		JobID: "starter",
		SP:    0,
	}
	mastery, err := svc.GetJobMastery(ctx, "char-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if mastery.CharacterID != "char-1" {
		t.Errorf("expected character id char-1, got %s", mastery.CharacterID)
	}
	if len(mastery.Jobs) != 87 {
		t.Errorf("expected 87 jobs, got %d", len(mastery.Jobs))
	}
	if mastery.MasteredCount != 0 || mastery.LearningCount != 0 || mastery.UnlearnedCount != 87 {
		t.Errorf("unexpected counts: mastered=%d, learning=%d, unlearned=%d",
			mastery.MasteredCount, mastery.LearningCount, mastery.UnlearnedCount)
	}
	if mastery.MasteryPercentage != 0 {
		t.Errorf("expected 0%% mastery, got %d%%", mastery.MasteryPercentage)
	}
	if mastery.AllJobsMastered {
		t.Error("expected AllJobsMastered=false")
	}

	// 3. Unrecorded current job (SP 20/80) remains unlearned until departed
	charRepo.data["char-2"] = corecharacter.Character{
		ID:    "char-2",
		JobID: "job-01",
		SP:    20,
	}
	mastery, err = svc.GetJobMastery(ctx, "char-2")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if mastery.MasteredCount != 0 || mastery.LearningCount != 0 || mastery.UnlearnedCount != 87 {
		t.Errorf("unexpected counts: mastered=%d, learning=%d, unlearned=%d",
			mastery.MasteredCount, mastery.LearningCount, mastery.UnlearnedCount)
	}
	if mastery.Jobs[0].JobID != "job-01" || mastery.Jobs[0].Status != job.JobStatusUnlearned ||
		mastery.Jobs[0].CurrentSP != 0 || mastery.Jobs[0].MasterSP != 80 {
		t.Errorf("unexpected job-01 progress: %+v", mastery.Jobs[0])
	}

	// 4. Character with mastered job, old learning job, and history learning job
	charRepo.data["char-3"] = corecharacter.Character{
		ID:       "char-3",
		JobID:    "job-01",
		SP:       80, // job-01 threshold is 80 -> mastered!
		OldJobID: "job-02",
		OldSP:    15, // job-02 threshold is 100 -> learning
	}
	jobRepo.data["char-3"] = corejob.CharacterJob{
		CharacterID:   "char-3",
		CurrentJobID:  "job-01",
		MasteredJobs:  []string{"job-01"},
		MasteredJobSP: map[string]int{"job-01": 80},
		History: []corejob.Change{
			{FromJobID: "job-03", ToJobID: "job-02"},
			{FromJobID: "job-02", ToJobID: "job-01"},
		},
	}
	mastery, err = svc.GetJobMastery(ctx, "char-3")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if mastery.MasteredCount != 1 {
		t.Errorf("expected 1 mastered, got %d", mastery.MasteredCount)
	}
	// Learning: job-02 and job-03
	if mastery.LearningCount != 2 {
		t.Errorf("expected 2 learning, got %d", mastery.LearningCount)
	}
	if mastery.UnlearnedCount != 84 {
		t.Errorf("expected 84 unlearned, got %d", mastery.UnlearnedCount)
	}
	// count = 1.0 + 0.5 * 2 = 2.0 -> int(2.0 / 86 * 100) = 2
	if mastery.MasteryPercentage != 2 {
		t.Errorf("expected 2%% mastery, got %d%%", mastery.MasteryPercentage)
	}

	// 5. 72 jobs mastered
	masteredList := make([]string, 0, 72)
	for i := 1; i <= 72; i++ {
		masteredList = append(masteredList, fmt.Sprintf("job-%02d", i))
	}
	charRepo.data["char-4"] = corecharacter.Character{
		ID:    "char-4",
		JobID: "job-73",
		SP:    0,
	}
	jobRepo.data["char-4"] = corejob.CharacterJob{
		CharacterID:     "char-4",
		CurrentJobID:    "job-73",
		MasteredJobs:    masteredList,
		AllJobsMastered: true,
	}
	mastery, err = svc.GetJobMastery(ctx, "char-4")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !mastery.AllJobsMastered {
		t.Error("expected AllJobsMastered=true")
	}
	if mastery.CompletionTitle != "ジョブマスター" {
		t.Errorf("expected title ジョブマスター, got %s", mastery.CompletionTitle)
	}
	if mastery.MasteredCount != 72 {
		t.Errorf("expected 72 mastered, got %d", mastery.MasteredCount)
	}
	if mastery.LearningCount != 0 || mastery.UnlearnedCount != 15 {
		t.Errorf("expected 0 learning / 15 unlearned, got learning=%d unlearned=%d", mastery.LearningCount, mastery.UnlearnedCount)
	}

	// 6. 42 mastered jobs with an unrecorded current job at mastery SP (issue #4617)
	mastered42 := make([]string, 0, 42)
	for i := 2; i <= 43; i++ {
		mastered42 = append(mastered42, fmt.Sprintf("job-%02d", i))
	}
	charRepo.data["char-42"] = corecharacter.Character{
		ID:    "char-42",
		JobID: "job-01",
		SP:    80,
	}
	jobRepo.data["char-42"] = corejob.CharacterJob{
		CharacterID:  "char-42",
		CurrentJobID: "job-01",
		MasteredJobs: mastered42,
	}
	mastery, err = svc.GetJobMastery(ctx, "char-42")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if mastery.MasteredCount != 42 || mastery.LearningCount != 0 || mastery.UnlearnedCount != 45 {
		t.Errorf("unexpected counts: mastered=%d, learning=%d, unlearned=%d",
			mastery.MasteredCount, mastery.LearningCount, mastery.UnlearnedCount)
	}
	if mastery.MasteryPercentage != 48 {
		t.Errorf("expected 48%% mastery, got %d%%", mastery.MasteryPercentage)
	}
	if mastery.Jobs[0].JobID != "job-01" || mastery.Jobs[0].Status != job.JobStatusUnlearned || mastery.Jobs[0].CurrentSP != 0 {
		t.Errorf("expected unrecorded job-01 unlearned / SP 0, got %+v", mastery.Jobs[0])
	}
}

type mockLegendInductor struct {
	calls []legendCall
	err   error
}

type legendCall struct {
	Category    string
	CharacterID string
}

func (m *mockLegendInductor) RecordLegend(_ context.Context, category, characterID string) error {
	m.calls = append(m.calls, legendCall{Category: category, CharacterID: characterID})
	return m.err
}

type mockNewsPublisher struct {
	newsCount int
}

func (m *mockNewsPublisher) PublishNews(context.Context, string, string) error {
	m.newsCount++
	return nil
}

func TestChangeJob_AllJobsMastered_LegendInduction(t *testing.T) {
	ctx := context.Background()
	jobRepo := newMemoryJobRepository()
	charRepo := newMemoryCharRepository()
	invRepo := newMemoryInventoryRepository()
	legend := &mockLegendInductor{}
	news := &mockNewsPublisher{}

	svc, err := job.NewService(
		jobRepo,
		job.WithCharacterRepository(charRepo),
		job.WithInventoryRepository(invRepo),
		job.WithEconomy(txtest.NewEconomy(t, charRepo, invRepo, txtest.Passthrough{})),
		job.WithLegendInductor(legend),
		job.WithNewsPublisher(news.PublishNews),
	)
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	// 71 jobs mastered (job-01 to job-71)
	mastered71 := make([]string, 0, 71)
	for i := 1; i <= 71; i++ {
		mastered71 = append(mastered71, fmt.Sprintf("job-%02d", i))
	}

	charRepo.data["char-legend"] = corecharacter.Character{
		ID:     "char-legend",
		Name:   "JobMasterHero",
		JobID:  "job-72",
		Level:  20,
		SP:     500, // plenty of SP
		Gender: corecharacter.GenderMale,
	}
	jobRepo.data["char-legend"] = corejob.CharacterJob{
		CharacterID:    "char-legend",
		CurrentJobID:   "job-72",
		MasteredJobs:   mastered71,
		RecordedJobIDs: []string{"job-72"},
	}

	legend.err = errors.New("induction unavailable")
	if _, _, err := svc.ChangeJob(ctx, "char-legend", "job-01"); !errors.Is(err, legend.err) {
		t.Fatalf("induction failure must fail the change, got %v", err)
	}
	if jobRepo.data["char-legend"].AllJobsMastered {
		t.Fatal("failed induction left the completion recorded")
	}
	legend.err, legend.calls, news.newsCount = nil, nil, 0

	// Departing the already recorded 72nd job masters it and triggers all-jobs completion.
	_, state, err := svc.ChangeJob(ctx, "char-legend", "job-01")
	if err != nil {
		t.Fatalf("ChangeJob failed: %v", err)
	}
	if !state.IsMastered("job-72") || !state.AllJobsMastered {
		t.Fatalf("expected job-72 mastered and AllJobsMastered=true, got %#v", state)
	}

	// Verify news and legend induction
	if news.newsCount != 1 {
		t.Errorf("expected 1 news publication, got %d", news.newsCount)
	}
	if len(legend.calls) != 1 {
		t.Fatalf("expected 1 legend call, got %d", len(legend.calls))
	}
	if legend.calls[0].Category != "comp_job" || legend.calls[0].CharacterID != "char-legend" {
		t.Errorf("unexpected legend call: %+v", legend.calls[0])
	}

	// Subsequent job change -> already completed, idempotent
	char := charRepo.data["char-legend"]
	char.Level = 20
	char.SP = 500
	charRepo.data["char-legend"] = char
	_, _, err = svc.ChangeJob(ctx, "char-legend", "job-02")
	if err != nil {
		t.Fatalf("second ChangeJob failed: %v", err)
	}
	if news.newsCount != 1 {
		t.Errorf("expected still 1 news publication, got %d", news.newsCount)
	}
	if len(legend.calls) != 1 {
		t.Errorf("expected still 1 legend call, got %d", len(legend.calls))
	}
}

func TestGetJobMastery_PersistedJobRecordsAndZeroSP(t *testing.T) {
	ctx := context.Background()
	jobRepo := newMemoryJobRepository()
	charRepo := newMemoryCharRepository()

	svc, err := job.NewService(
		jobRepo,
		job.WithCharacterRepository(charRepo),
	)
	if err != nil {
		t.Fatalf("failed to create job service: %v", err)
	}

	charID := "char-persisted"
	char := corecharacter.Character{
		ID:       charID,
		JobID:    "job-03",
		SP:       9,
		OldJobID: "job-04",
		OldSP:    11,
	}
	charRepo.data[charID] = char

	jobState, err := corejob.NewCharacterJob(charID, "job-03")
	if err != nil {
		t.Fatal(err)
	}
	// 1. job-01: mastered, then recorded SP set to 0
	jobState.RecordMastery("job-01", 80, 80)
	if err := jobState.RecordJobSP("job-01", 0); err != nil {
		t.Fatal(err)
	}
	// 2. job-02: unmastered, recorded SP set to 17 (History is empty)
	if err := jobState.RecordJobSP("job-02", 17); err != nil {
		t.Fatal(err)
	}
	// 3. job-05: migration-only preserved SP (is_recorded = false, not in RecordedJobIDs)
	jobState.RecordedJobSP["job-05"] = 50
	// 4. job-06: history-only transition, unknown SP
	jobState.History = append(jobState.History, corejob.Change{FromJobID: "job-06", ToJobID: "job-03"})
	// 5. job-07: mastered without saved SP (legacy fallback)
	jobState.MasteredJobs = append(jobState.MasteredJobs, "job-07")

	jobRepo.data[charID] = jobState

	mastery, err := svc.GetJobMastery(ctx, charID)
	if err != nil {
		t.Fatalf("GetJobMastery failed: %v", err)
	}

	findProgress := func(id string) job.JobProgress {
		for _, j := range mastery.Jobs {
			if j.JobID == id {
				return j
			}
		}
		t.Fatalf("job %s not found in mastery progress", id)
		return job.JobProgress{}
	}

	// job-01: mastered with 0 SP must return mastered and CurrentSP == 0
	j01 := findProgress("job-01")
	if j01.Status != job.JobStatusMastered || j01.CurrentSP != 0 {
		t.Errorf("job-01: expected mastered / SP 0, got %s / SP %d", j01.Status, j01.CurrentSP)
	}

	// job-02: explicit record must return learning and CurrentSP == 17
	j02 := findProgress("job-02")
	if j02.Status != job.JobStatusLearning || j02.CurrentSP != 17 {
		t.Errorf("job-02: expected learning / SP 17, got %s / SP %d", j02.Status, j02.CurrentSP)
	}

	// job-03: unrecorded current job (only History.ToJobID) must remain unlearned with SP 0
	j03 := findProgress("job-03")
	if j03.Status != job.JobStatusUnlearned || j03.CurrentSP != 0 {
		t.Errorf("job-03: expected unlearned / SP 0, got %s / SP %d", j03.Status, j03.CurrentSP)
	}

	// job-04: unrecorded old job must remain unlearned with SP 0
	j04 := findProgress("job-04")
	if j04.Status != job.JobStatusUnlearned || j04.CurrentSP != 0 {
		t.Errorf("job-04: expected unlearned / SP 0, got %s / SP %d", j04.Status, j04.CurrentSP)
	}

	// job-05: migration-only preserved SP without record presence must remain unlearned
	j05 := findProgress("job-05")
	if j05.Status != job.JobStatusUnlearned || j05.CurrentSP != 0 {
		t.Errorf("job-05: expected unlearned / SP 0, got %s / SP %d", j05.Status, j05.CurrentSP)
	}

	// job-06: history-only job without saved SP must be learning with SP 0
	j06 := findProgress("job-06")
	if j06.Status != job.JobStatusLearning || j06.CurrentSP != 0 {
		t.Errorf("job-06: expected learning / SP 0, got %s / SP %d", j06.Status, j06.CurrentSP)
	}

	// job-07: mastered without saved SP falls back to masterSP
	j07 := findProgress("job-07")
	if j07.Status != job.JobStatusMastered || j07.CurrentSP != j07.MasterSP {
		t.Errorf("job-07: expected mastered / SP %d, got %s / SP %d", j07.MasterSP, j07.Status, j07.CurrentSP)
	}

	// Check counts: mastered = 2 (job-01, job-07), learning = 2 (job-02, job-06)
	if mastery.MasteredCount != 2 {
		t.Errorf("expected MasteredCount=2, got %d", mastery.MasteredCount)
	}
	if mastery.LearningCount != 2 {
		t.Errorf("expected LearningCount=2, got %d", mastery.LearningCount)
	}
}

func TestGetJobMastery_RecordedSPAndMasteryUsedOverLiveValues(t *testing.T) {
	ctx := context.Background()
	jobRepo := newMemoryJobRepository()
	charRepo := newMemoryCharRepository()

	svc, err := job.NewService(
		jobRepo,
		job.WithCharacterRepository(charRepo),
	)
	if err != nil {
		t.Fatalf("failed to create job service: %v", err)
	}

	// Recorded unmastered job active again at mastery SP still shows recorded learning state and SP.
	charID := "char-priority"
	charRepo.data[charID] = corecharacter.Character{
		ID:       charID,
		JobID:    "job-01",
		SP:       80, // live SP reached mastery threshold, not yet departed
		OldJobID: "job-02",
		OldSP:    7, // live old SP differs from recorded SP
	}

	jobState, err := corejob.NewCharacterJob(charID, "job-01")
	if err != nil {
		t.Fatal(err)
	}
	if err := jobState.RecordJobSP("job-01", 30); err != nil {
		t.Fatal(err)
	}
	if err := jobState.RecordJobSP("job-02", 40); err != nil {
		t.Fatal(err)
	}
	jobRepo.data[charID] = jobState

	mastery, err := svc.GetJobMastery(ctx, charID)
	if err != nil {
		t.Fatalf("GetJobMastery failed: %v", err)
	}

	for _, j := range mastery.Jobs {
		if j.JobID == "job-01" {
			if j.Status != job.JobStatusLearning || j.CurrentSP != 30 {
				t.Errorf("job-01: expected recorded learning / SP 30, got %s / SP %d", j.Status, j.CurrentSP)
			}
		}
		if j.JobID == "job-02" {
			if j.Status != job.JobStatusLearning || j.CurrentSP != 40 {
				t.Errorf("job-02: expected recorded learning / SP 40, got %s / SP %d", j.Status, j.CurrentSP)
			}
		}
	}

	// Recorded mastered job active again with different live SP still shows recorded SP.
	charMasteredID := "char-mastered-active"
	charRepo.data[charMasteredID] = corecharacter.Character{
		ID:    charMasteredID,
		JobID: "job-01",
		SP:    5,
	}
	masteredState, err := corejob.NewCharacterJob(charMasteredID, "job-01")
	if err != nil {
		t.Fatal(err)
	}
	masteredState.RecordMastery("job-01", 95, 80)
	if err := masteredState.RecordJobSP("job-01", 95); err != nil {
		t.Fatal(err)
	}
	jobRepo.data[charMasteredID] = masteredState

	mastery, err = svc.GetJobMastery(ctx, charMasteredID)
	if err != nil {
		t.Fatalf("GetJobMastery failed: %v", err)
	}
	if mastery.Jobs[0].JobID != "job-01" || mastery.Jobs[0].Status != job.JobStatusMastered || mastery.Jobs[0].CurrentSP != 95 {
		t.Errorf("job-01: expected recorded mastered / SP 95, got %+v", mastery.Jobs[0])
	}
}

func TestGetJobMastery_PropagatesStorageAndCancellationErrors(t *testing.T) {
	ctx := context.Background()
	jobRepo := newMemoryJobRepository()
	charRepo := newMemoryCharRepository()

	svc, err := job.NewService(
		jobRepo,
		job.WithCharacterRepository(charRepo),
	)
	if err != nil {
		t.Fatalf("failed to create job service: %v", err)
	}

	charID := "char-unreadable"
	charRepo.data[charID] = corecharacter.Character{
		ID:       charID,
		JobID:    "job-03",
		SP:       9,
		OldJobID: "job-04",
		OldSP:    11,
	}

	for _, wantErr := range []error{context.Canceled, errors.New("storage failure")} {
		jobRepo.err = wantErr
		_, err := svc.GetJobMastery(ctx, charID)
		if !errors.Is(err, wantErr) {
			t.Fatalf("GetJobMastery error = %v, want %v", err, wantErr)
		}
	}
}

func TestJobMasteryThresholds_PriestAndMagePreserveLegacyRequirements(t *testing.T) {
	ctx := context.Background()
	jobRepo := newMemoryJobRepository()
	charRepo := newMemoryCharRepository()
	invRepo := newMemoryInventoryRepository()

	svc, err := job.NewService(
		jobRepo,
		job.WithCharacterRepository(charRepo),
		job.WithInventoryRepository(invRepo),
		job.WithEconomy(txtest.NewEconomy(t, charRepo, invRepo, txtest.Passthrough{})),
	)
	if err != nil {
		t.Fatalf("failed to create job service: %v", err)
	}

	// 1. Priest (job-05) requires SP 100 (jobs.json mastery_sp).
	// Representative skill heal-30 has RequiredSP: 6; mastery must NOT regress to SP 6.
	charRepo.data["priest-test"] = corecharacter.Character{
		ID:     "priest-test",
		Name:   "PriestTest",
		JobID:  "job-05",
		Level:  20,
		SP:     6, // equal to representative skill heal-30 RequiredSP
		Gender: corecharacter.GenderMale,
	}
	mastery, err := svc.GetJobMastery(ctx, "priest-test")
	if err != nil {
		t.Fatalf("GetJobMastery(priest-test) failed: %v", err)
	}
	var priestEntry *job.JobProgress
	for i := range mastery.Jobs {
		if mastery.Jobs[i].JobID == "job-05" {
			priestEntry = &mastery.Jobs[i]
			break
		}
	}
	if priestEntry == nil {
		t.Fatal("job-05 not found in GetJobMastery results")
	}
	if priestEntry.MasterSP != 100 {
		t.Fatalf("job-05 MasterSP = %d, want 100 (must not regress to SP 6)", priestEntry.MasterSP)
	}
	if priestEntry.Status != job.JobStatusUnlearned {
		t.Fatalf("unrecorded job-05 status = %v, want Unlearned before departure", priestEntry.Status)
	}

	// Verify ChangeJob departure mastery threshold for priest
	jobRepo.data["priest-test"] = corejob.CharacterJob{CharacterID: "priest-test", CurrentJobID: "job-05"}
	_, state, err := svc.ChangeJob(ctx, "priest-test", "job-01")
	if err != nil {
		t.Fatalf("ChangeJob(priest-test -> job-01) failed: %v", err)
	}
	if state.IsMastered("job-05") {
		t.Fatal("ChangeJob applied priest mastery at SP 6, want false (threshold is 100)")
	}

	// 2. Mage (job-06) requires SP 90 (jobs.json mastery_sp).
	// Representative skill magic-wave-25 has RequiredSP: 8; mastery must NOT regress to SP 8.
	charRepo.data["mage-test"] = corecharacter.Character{
		ID:     "mage-test",
		Name:   "MageTest",
		JobID:  "job-06",
		Level:  20,
		SP:     8, // equal to representative skill magic-wave-25 RequiredSP
		Gender: corecharacter.GenderMale,
	}
	mastery, err = svc.GetJobMastery(ctx, "mage-test")
	if err != nil {
		t.Fatalf("GetJobMastery(mage-test) failed: %v", err)
	}
	var mageEntry *job.JobProgress
	for i := range mastery.Jobs {
		if mastery.Jobs[i].JobID == "job-06" {
			mageEntry = &mastery.Jobs[i]
			break
		}
	}
	if mageEntry == nil {
		t.Fatal("job-06 not found in GetJobMastery results")
	}
	if mageEntry.MasterSP != 90 {
		t.Fatalf("job-06 MasterSP = %d, want 90 (must not regress to SP 8)", mageEntry.MasterSP)
	}
	if mageEntry.Status != job.JobStatusUnlearned {
		t.Fatalf("unrecorded job-06 status = %v, want Unlearned before departure", mageEntry.Status)
	}

	// Verify ChangeJob departure mastery threshold for mage
	jobRepo.data["mage-test"] = corejob.CharacterJob{CharacterID: "mage-test", CurrentJobID: "job-06"}
	_, state, err = svc.ChangeJob(ctx, "mage-test", "job-01")
	if err != nil {
		t.Fatalf("ChangeJob(mage-test -> job-01) failed: %v", err)
	}
	if state.IsMastered("job-06") {
		t.Fatal("ChangeJob applied mage mastery at SP 8, want false (threshold is 90)")
	}

	// Verify mastery IS applied at exact thresholds (100 and 90)
	charRepo.data["priest-test"] = corecharacter.Character{ID: "priest-test", Name: "PriestTest", JobID: "job-05", Level: 20, SP: 100, Gender: corecharacter.GenderMale}
	jobRepo.data["priest-test"] = corejob.CharacterJob{CharacterID: "priest-test", CurrentJobID: "job-05"}
	_, state, err = svc.ChangeJob(ctx, "priest-test", "job-01")
	if err != nil || !state.IsMastered("job-05") {
		t.Fatalf("ChangeJob at SP 100 for priest mastered=%v, err=%v", state.IsMastered("job-05"), err)
	}

	charRepo.data["mage-test"] = corecharacter.Character{ID: "mage-test", Name: "MageTest", JobID: "job-06", Level: 20, SP: 90, Gender: corecharacter.GenderMale}
	jobRepo.data["mage-test"] = corejob.CharacterJob{CharacterID: "mage-test", CurrentJobID: "job-06"}
	_, state, err = svc.ChangeJob(ctx, "mage-test", "job-01")
	if err != nil || !state.IsMastered("job-06") {
		t.Fatalf("ChangeJob at SP 90 for mage mastered=%v, err=%v", state.IsMastered("job-06"), err)
	}
}

func TestChangeJob_Job73MasteryThresholdAndSPRetention(t *testing.T) {
	ctx := context.Background()

	cases := []struct {
		name         string
		initialSP    int
		wantMastered bool
		wantReturnSP int
	}{
		{name: "49 SP does not master job-73", initialSP: 49, wantMastered: false, wantReturnSP: 0},
		{name: "50 SP masters job-73 and retains SP", initialSP: 50, wantMastered: true, wantReturnSP: 50},
		{name: "120 SP masters job-73 and restores 120 SP", initialSP: 120, wantMastered: true, wantReturnSP: 120},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			jobRepo := newMemoryJobRepository()
			charRepo := newMemoryCharRepository()
			invRepo := newMemoryInventoryRepository()

			var masteryMemories int
			svc, err := job.NewService(
				jobRepo,
				job.WithCharacterRepository(charRepo),
				job.WithInventoryRepository(invRepo),
				job.WithEconomy(txtest.NewEconomy(t, charRepo, invRepo, txtest.Passthrough{})),
				job.WithMemoryRecorder(func(_ context.Context, _ string, kind corecharacter.MemoryKind, _ string) error {
					if kind == corecharacter.MemoryJobMaster {
						masteryMemories++
					}
					return nil
				}),
			)
			if err != nil {
				t.Fatalf("failed to create job service: %v", err)
			}

			mastered := make([]string, 0, 72)
			for i := 1; i <= 72; i++ {
				mastered = append(mastered, fmt.Sprintf("job-%02d", i))
			}

			charID := "char-job73"
			charRepo.data[charID] = corecharacter.Character{
				ID:     charID,
				Name:   "Freelancer",
				JobID:  "job-73",
				Level:  20,
				SP:     tc.initialSP,
				Gender: corecharacter.GenderMale,
			}
			jobRepo.data[charID] = corejob.CharacterJob{
				CharacterID:     charID,
				CurrentJobID:    "job-73",
				MasteredJobs:    mastered,
				AllJobsMastered: true,
			}

			// Leave job-73 -> job-01.
			updated, res, err := svc.ChangeJob(ctx, charID, "job-01")
			if err != nil {
				t.Fatalf("ChangeJob(job-73 -> job-01): %v", err)
			}
			if res.IsMastered("job-73") != tc.wantMastered {
				t.Fatalf("IsMastered(job-73) = %v, want %v", res.IsMastered("job-73"), tc.wantMastered)
			}
			if tc.wantMastered && res.MasteredJobID != "job-73" {
				t.Fatalf("MasteredJobID = %q, want job-73", res.MasteredJobID)
			}
			if !tc.wantMastered && res.MasteredJobID != "" {
				t.Fatalf("MasteredJobID = %q, want empty", res.MasteredJobID)
			}
			wantMemories := 0
			if tc.wantMastered {
				wantMemories = 1
			}
			if masteryMemories != wantMemories {
				t.Fatalf("MemoryJobMaster count = %d, want %d", masteryMemories, wantMemories)
			}
			if got := res.MasteredCompletionJobCount(); got != 72 {
				t.Fatalf("MasteredCompletionJobCount() = %d, want 72", got)
			}

			// Verify job master record reflects job-73 mastery status and threshold.
			mastery, err := svc.GetJobMastery(ctx, charID)
			if err != nil {
				t.Fatalf("GetJobMastery: %v", err)
			}
			var job73 *job.JobProgress
			for i := range mastery.Jobs {
				if mastery.Jobs[i].JobID == "job-73" {
					job73 = &mastery.Jobs[i]
					break
				}
			}
			if job73 == nil {
				t.Fatal("job-73 not found in GetJobMastery")
			}
			if job73.MasterSP != 50 {
				t.Fatalf("job-73 MasterSP = %d, want 50", job73.MasterSP)
			}
			wantStatus := job.JobStatusLearning
			if tc.wantMastered {
				wantStatus = job.JobStatusMastered
			}
			if job73.Status != wantStatus {
				t.Fatalf("job-73 Status = %v, want %v", job73.Status, wantStatus)
			}

			// Change job-01 -> job-02 -> job-73 at level 20 each time.
			updated.Level = 20
			charRepo.data[charID] = updated
			updated, _, err = svc.ChangeJob(ctx, charID, "job-02")
			if err != nil {
				t.Fatalf("ChangeJob(job-01 -> job-02): %v", err)
			}
			updated.Level = 20
			charRepo.data[charID] = updated
			updated, res, err = svc.ChangeJob(ctx, charID, "job-73")
			if err != nil {
				t.Fatalf("ChangeJob(job-02 -> job-73): %v", err)
			}
			if updated.SP != tc.wantReturnSP {
				t.Fatalf("returned job-73 SP = %d, want %d", updated.SP, tc.wantReturnSP)
			}
			if got := res.MasteredCompletionJobCount(); got != 72 {
				t.Fatalf("MasteredCompletionJobCount() after return = %d, want 72", got)
			}
		})
	}
}
