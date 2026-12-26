package ranking_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/ranking"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

func TestService_WeeklyJobChange(t *testing.T) {
	repo := newMockRepo()
	fixedTime := time.Date(2026, 9, 20, 10, 0, 0, 0, time.UTC) // Sunday
	repo.weeklyRotationDue = fixedTime.Add(-7 * 24 * time.Hour)
	svc, err := ranking.NewService(repo, ranking.WithNowFunc(func() time.Time { return fixedTime }), ranking.WithTransactionProvider(repo))
	if err != nil {
		t.Fatalf("failed to create ranking service: %v", err)
	}

	ctx := context.Background()

	// 1. Record job changes
	if err := svc.RecordJobChange(ctx, "char-1", "job-01"); err != nil {
		t.Fatalf("RecordJobChange failed: %v", err)
	}
	if err := svc.RecordJobChange(ctx, "char-1", "job-01"); err != nil {
		t.Fatalf("RecordJobChange failed: %v", err)
	}
	if err := svc.RecordJobChange(ctx, "char-2", "job-01"); err != nil {
		t.Fatalf("RecordJobChange failed: %v", err)
	}

	if repo.activeWeeklyJobChanges["char-1"] != 2 {
		t.Fatalf("expected 2 active job changes for char-1, got %d", repo.activeWeeklyJobChanges["char-1"])
	}
	if repo.activeWeeklyJobChanges["char-2"] != 1 {
		t.Fatalf("expected 1 active job change for char-2, got %d", repo.activeWeeklyJobChanges["char-2"])
	}

	// Mock ranking entries
	repo.weeklyJobChangeRankings = []ranking.CharacterRankingEntry{
		{Rank: 1, CharacterID: "char-1", CharacterName: "JobMaster", Score: 2},
		{Rank: 2, CharacterID: "char-2", CharacterName: "Apprentice", Score: 1},
	}
	repo.weeklyJobChangeTotal = 2

	// 2. Before the first weekly rotation, public reads never expose active counters.
	unpublishedPage, err := svc.GetWeeklyJobChangeRanking(ctx, 10, 0)
	if err != nil {
		t.Fatalf("GetWeeklyJobChangeRanking before rotation failed: %v", err)
	}
	if unpublishedPage.Total != 0 || len(unpublishedPage.Entries) != 0 || unpublishedPage.Entries == nil || unpublishedPage.IsSnapshot {
		t.Fatalf("expected empty unpublished weekly ranking before rotation, got %+v", unpublishedPage)
	}

	// 3. Weekly rotation: freezes active into snapshot and resets active counts
	if _, err := svc.RotateWeeklyJobChangeRanking(ctx); err != nil {
		t.Fatalf("RotateWeeklyJobChangeRanking failed: %v", err)
	}

	if len(repo.activeWeeklyJobChanges) != 0 {
		t.Fatalf("expected active weekly job changes to be reset, got %d", len(repo.activeWeeklyJobChanges))
	}

	snap, err := svc.GetSnapshot(ctx, ranking.RankingTypeWeeklyJobChange)
	if err != nil {
		t.Fatalf("GetSnapshot failed: %v", err)
	}
	if snap.TotalCount != 2 {
		t.Fatalf("expected snapshot total count 2, got %d", snap.TotalCount)
	}

	// 4. Query published weekly rankings (returns finalized previous week only)
	repo.weeklyJobChangeRankings = []ranking.CharacterRankingEntry{
		{Rank: 1, CharacterID: "char-3", CharacterName: "NewWeekActive", Score: 99},
	}
	repo.weeklyJobChangeTotal = 1
	cachedPage, err := svc.GetWeeklyJobChangeRanking(ctx, 10, 0)
	if err != nil {
		t.Fatalf("GetWeeklyJobChangeRanking cached failed: %v", err)
	}
	if !cachedPage.IsSnapshot {
		t.Fatal("expected IsSnapshot to be true")
	}
	if len(cachedPage.Entries) != 2 || cachedPage.Entries[0].CharacterID != "char-1" {
		t.Fatalf("expected finalized previous week entries, got %+v", cachedPage.Entries)
	}
}

func TestNextSundayMidnightJST(t *testing.T) {
	jst := time.FixedZone("Asia/Tokyo", 9*60*60)

	// Wednesday at 15:00 JST -> next Sunday 00:00 JST
	wed := time.Date(2026, 9, 23, 15, 0, 0, 0, jst)
	nextSun := ranking.NextSundayMidnightJST(wed)
	expectedSun := time.Date(2026, 9, 27, 0, 0, 0, 0, jst).UTC()
	if !nextSun.Equal(expectedSun) {
		t.Fatalf("expected %v, got %v", expectedSun, nextSun)
	}

	// Sunday at 00:00 JST -> strictly after, so should be 7 days later
	sunMidnight := time.Date(2026, 9, 27, 0, 0, 0, 0, jst)
	nextSun2 := ranking.NextSundayMidnightJST(sunMidnight)
	expectedSun2 := time.Date(2026, 10, 4, 0, 0, 0, 0, jst).UTC()
	if !nextSun2.Equal(expectedSun2) {
		t.Fatalf("expected %v, got %v", expectedSun2, nextSun2)
	}

	// Saturday 23:59:59 JST -> 1 second later (tomorrow Sunday 00:00 JST)
	satNight := time.Date(2026, 9, 26, 23, 59, 59, 0, jst)
	nextSun3 := ranking.NextSundayMidnightJST(satNight)
	expectedSun3 := time.Date(2026, 9, 27, 0, 0, 0, 0, jst).UTC()
	if !nextSun3.Equal(expectedSun3) {
		t.Fatalf("expected %v, got %v", expectedSun3, nextSun3)
	}
}

func TestService_WeeklyJobChange_ReRotationDoesNotOverwriteFinalizedSnapshot(t *testing.T) {
	repo := newMockRepo()
	fixedTime := time.Date(2026, 9, 20, 10, 0, 0, 0, time.UTC)
	repo.weeklyRotationDue = fixedTime.Add(-7 * 24 * time.Hour)
	svc, err := ranking.NewService(repo, ranking.WithNowFunc(func() time.Time { return fixedTime }), ranking.WithTransactionProvider(repo))
	if err != nil {
		t.Fatalf("failed to create ranking service: %v", err)
	}

	ctx := context.Background()

	// 1. Initial rotation with 2 active entries
	if err := svc.RecordJobChange(ctx, "char-1", "job-01"); err != nil {
		t.Fatalf("RecordJobChange failed: %v", err)
	}
	repo.weeklyJobChangeRankings = []ranking.CharacterRankingEntry{
		{Rank: 1, CharacterID: "char-1", CharacterName: "JobMaster", Score: 1},
	}
	repo.weeklyJobChangeTotal = 1

	if _, err := svc.RotateWeeklyJobChangeRanking(ctx); err != nil {
		t.Fatalf("RotateWeeklyJobChangeRanking failed: %v", err)
	}

	snapBefore, err := svc.GetSnapshot(ctx, ranking.RankingTypeWeeklyJobChange)
	if err != nil {
		t.Fatalf("GetSnapshot failed: %v", err)
	}
	if snapBefore.TotalCount != 1 {
		t.Fatalf("expected snapshot total count 1, got %d", snapBefore.TotalCount)
	}

	// 2. Simulate re-running rotation when active weekly changes are now empty (0 entries)
	repo.weeklyJobChangeRankings = nil
	repo.weeklyJobChangeTotal = 0

	// Advance time by 10 seconds (immediate retry/re-execution)
	svc, _ = ranking.NewService(repo, ranking.WithNowFunc(func() time.Time { return fixedTime.Add(10 * time.Second) }), ranking.WithTransactionProvider(txtest.Passthrough{}))
	if _, err := svc.RotateWeeklyJobChangeRanking(ctx); err != nil {
		t.Fatalf("re-running RotateWeeklyJobChangeRanking failed: %v", err)
	}

	// Acceptance criteria: rotation再実行で確定済み前週snapshotを空内容へ上書きしない
	snapAfter, err := svc.GetSnapshot(ctx, ranking.RankingTypeWeeklyJobChange)
	if err != nil {
		t.Fatalf("GetSnapshot failed: %v", err)
	}
	if snapAfter.TotalCount != 1 {
		t.Fatalf("expected finalized snapshot to be preserved with total count 1, got %d", snapAfter.TotalCount)
	}
	if snapAfter.CalculatedAt != snapBefore.CalculatedAt {
		t.Fatalf("expected finalized snapshot CalculatedAt %v, got %v", snapBefore.CalculatedAt, snapAfter.CalculatedAt)
	}
}

func TestService_WeeklyJobChange_RollbackOnResetFailure(t *testing.T) {
	repo := newMockRepo()
	fixedTime := time.Date(2026, 9, 20, 10, 0, 0, 0, time.UTC)
	repo.weeklyRotationDue = fixedTime.Add(-7 * 24 * time.Hour)
	svc, err := ranking.NewService(repo, ranking.WithNowFunc(func() time.Time { return fixedTime }), ranking.WithTransactionProvider(repo))
	if err != nil {
		t.Fatalf("failed to create ranking service: %v", err)
	}

	ctx := context.Background()

	if err := svc.RecordJobChange(ctx, "char-1", "job-01"); err != nil {
		t.Fatalf("RecordJobChange failed: %v", err)
	}
	repo.weeklyJobChangeRankings = []ranking.CharacterRankingEntry{
		{Rank: 1, CharacterID: "char-1", CharacterName: "JobMaster", Score: 1},
	}
	repo.weeklyJobChangeTotal = 1

	// Inject reset failure
	repo.resetWeeklyJobChangesErr = errors.New("simulated DB reset failure")

	_, err = svc.RotateWeeklyJobChangeRanking(ctx)
	if err == nil {
		t.Fatal("expected RotateWeeklyJobChangeRanking to fail on reset error, got nil")
	}

	// Acceptance criteria: snapshot保存・reset失敗で一貫したrollbackになる
	// 1. Active weekly job changes should NOT be reset (rolled back)
	if repo.activeWeeklyJobChanges["char-1"] != 1 {
		t.Fatalf("expected active weekly job changes to be rolled back to 1, got %d", repo.activeWeeklyJobChanges["char-1"])
	}

	// 2. Snapshot should NOT be committed in repo
	if _, ok := repo.snapshots[ranking.RankingTypeWeeklyJobChange]; ok {
		t.Fatal("expected snapshot to not be persisted after reset failure")
	}

	// 3. Cache should NOT be published
	cachedPage, err := svc.GetWeeklyJobChangeRanking(ctx, 10, 0)
	if err == nil && cachedPage.IsSnapshot && cachedPage.Total > 0 {
		t.Fatal("expected cache to not be populated after failed rotation")
	}
}

func TestService_WeeklyJobChange_RollbackOnSaveSnapshotFailure(t *testing.T) {
	repo := newMockRepo()
	fixedTime := time.Date(2026, 9, 20, 10, 0, 0, 0, time.UTC)
	repo.weeklyRotationDue = fixedTime.Add(-7 * 24 * time.Hour)
	svc, err := ranking.NewService(repo, ranking.WithNowFunc(func() time.Time { return fixedTime }), ranking.WithTransactionProvider(repo))
	if err != nil {
		t.Fatalf("failed to create ranking service: %v", err)
	}

	ctx := context.Background()

	if err := svc.RecordJobChange(ctx, "char-1", "job-01"); err != nil {
		t.Fatalf("RecordJobChange failed: %v", err)
	}
	repo.weeklyJobChangeRankings = []ranking.CharacterRankingEntry{
		{Rank: 1, CharacterID: "char-1", CharacterName: "JobMaster", Score: 1},
	}
	repo.weeklyJobChangeTotal = 1

	// Inject save snapshot failure
	repo.saveSnapshotErr = errors.New("simulated save snapshot failure")

	_, err = svc.RotateWeeklyJobChangeRanking(ctx)
	if err == nil {
		t.Fatal("expected RotateWeeklyJobChangeRanking to fail on save snapshot error, got nil")
	}

	// Acceptance criteria: snapshot保存・reset失敗で一貫したrollbackになる
	if repo.activeWeeklyJobChanges["char-1"] != 1 {
		t.Fatalf("expected active weekly job changes to be preserved, got %d", repo.activeWeeklyJobChanges["char-1"])
	}
}

func TestService_WeeklyJobChange_QuietWeekPublishesEmptyBoard(t *testing.T) {
	repo := newMockRepo()
	fixedTime := time.Date(2026, 9, 27, 0, 1, 0, 0, time.UTC)
	oldCalc := fixedTime.Add(-7 * 24 * time.Hour)
	repo.snapshots[ranking.RankingTypeWeeklyJobChange] = ranking.RankingSnapshot{
		RankingType:  ranking.RankingTypeWeeklyJobChange,
		SnapshotData: `[{"rank":1,"character_id":"char-old","character_name":"OldLeader","score":5}]`,
		TotalCount:   1,
		CalculatedAt: oldCalc,
		UpdatedAt:    oldCalc,
	}
	repo.weeklyRotationDue = fixedTime.Add(-time.Minute)

	svc, err := ranking.NewService(repo, ranking.WithNowFunc(func() time.Time { return fixedTime }), ranking.WithTransactionProvider(repo))
	if err != nil {
		t.Fatalf("failed to create ranking service: %v", err)
	}

	ctx := context.Background()
	nextDue, err := svc.RotateWeeklyJobChangeRanking(ctx)
	if err != nil {
		t.Fatalf("RotateWeeklyJobChangeRanking failed: %v", err)
	}
	if !nextDue.Equal(ranking.NextSundayMidnightJST(fixedTime)) {
		t.Fatalf("expected nextDue %v, got %v", ranking.NextSundayMidnightJST(fixedTime), nextDue)
	}

	snap, err := svc.GetSnapshot(ctx, ranking.RankingTypeWeeklyJobChange)
	if err != nil {
		t.Fatalf("GetSnapshot failed: %v", err)
	}
	if snap.TotalCount != 0 || snap.SnapshotData != "[]" || !snap.CalculatedAt.Equal(fixedTime) {
		t.Fatalf("expected empty snapshot with new CalculatedAt=%v, got total=%d data=%q calc=%v", fixedTime, snap.TotalCount, snap.SnapshotData, snap.CalculatedAt)
	}

	page, err := svc.GetWeeklyJobChangeRanking(ctx, 10, 0)
	if err != nil {
		t.Fatalf("GetWeeklyJobChangeRanking failed: %v", err)
	}
	if !page.IsSnapshot || page.Total != 0 || len(page.Entries) != 0 || page.Entries == nil || !page.CalculatedAt.Equal(fixedTime) {
		t.Fatalf("expected empty published page with CalculatedAt=%v, got %+v", fixedTime, page)
	}
}

func TestService_WeeklyJobChange_LimitsPublishedBoardToTenEntries(t *testing.T) {
	repo := newMockRepo()
	fixedTime := time.Date(2026, 9, 27, 0, 1, 0, 0, time.UTC)
	repo.weeklyRotationDue = fixedTime.Add(-time.Minute)

	for i := 1; i <= 15; i++ {
		repo.weeklyJobChangeRankings = append(repo.weeklyJobChangeRankings, ranking.CharacterRankingEntry{
			Rank:          i,
			CharacterID:   fmt.Sprintf("char-%02d", i),
			CharacterName: fmt.Sprintf("Hero%02d", i),
			Score:         int64(20 - i),
		})
	}
	repo.weeklyJobChangeTotal = len(repo.weeklyJobChangeRankings)

	svc, err := ranking.NewService(repo, ranking.WithNowFunc(func() time.Time { return fixedTime }), ranking.WithTransactionProvider(repo))
	if err != nil {
		t.Fatalf("failed to create ranking service: %v", err)
	}

	ctx := context.Background()
	if _, err := svc.RotateWeeklyJobChangeRanking(ctx); err != nil {
		t.Fatalf("RotateWeeklyJobChangeRanking failed: %v", err)
	}

	snap, err := svc.GetSnapshot(ctx, ranking.RankingTypeWeeklyJobChange)
	if err != nil {
		t.Fatalf("GetSnapshot failed: %v", err)
	}
	if snap.TotalCount != 10 {
		t.Fatalf("expected snapshot total count 10, got %d", snap.TotalCount)
	}

	page, err := svc.GetWeeklyJobChangeRanking(ctx, 20, 0)
	if err != nil {
		t.Fatalf("GetWeeklyJobChangeRanking failed: %v", err)
	}
	if page.Total != 10 || len(page.Entries) != 10 {
		t.Fatalf("expected 10 entries and total=10, got len=%d total=%d", len(page.Entries), page.Total)
	}
	if page.Entries[0].CharacterID != "char-01" || page.Entries[9].CharacterID != "char-10" {
		t.Fatalf("unexpected board boundaries: first=%s last=%s", page.Entries[0].CharacterID, page.Entries[9].CharacterID)
	}
}

func TestService_WeeklyJobChange_EmptyCounters_ErrSnapshotNotFound(t *testing.T) {
	repo := newMockRepo()
	fixedTime := time.Date(2026, 9, 20, 10, 0, 0, 0, time.UTC)
	repo.weeklyRotationDue = fixedTime.Add(-7 * 24 * time.Hour)
	svc, err := ranking.NewService(repo, ranking.WithNowFunc(func() time.Time { return fixedTime }), ranking.WithTransactionProvider(repo))
	if err != nil {
		t.Fatalf("failed to create ranking service: %v", err)
	}

	ctx := context.Background()

	// Active counters are empty from the start (no job changes)
	repo.weeklyJobChangeRankings = nil
	repo.weeklyJobChangeTotal = 0

	// Repo has no snapshot yet -> GetSnapshot returns ErrSnapshotNotFound
	if _, err := svc.RotateWeeklyJobChangeRanking(ctx); err != nil {
		t.Fatalf("expected RotateWeeklyJobChangeRanking to succeed when no snapshot exists, got %v", err)
	}

	snap, err := svc.GetSnapshot(ctx, ranking.RankingTypeWeeklyJobChange)
	if err != nil {
		t.Fatalf("GetSnapshot failed: %v", err)
	}
	if snap.TotalCount != 0 || snap.SnapshotData != "[]" {
		t.Fatalf("expected empty snapshot (total=0, data='[]'), got total=%d, data=%s", snap.TotalCount, snap.SnapshotData)
	}
}

func TestService_WeeklyJobChange_EmptyCounters_ExistingEmptySnapshot(t *testing.T) {
	repo := newMockRepo()
	fixedTime := time.Date(2026, 9, 20, 10, 0, 0, 0, time.UTC)
	repo.weeklyRotationDue = fixedTime.Add(-7 * 24 * time.Hour)
	svc, err := ranking.NewService(repo, ranking.WithNowFunc(func() time.Time { return fixedTime }), ranking.WithTransactionProvider(repo))
	if err != nil {
		t.Fatalf("failed to create ranking service: %v", err)
	}

	ctx := context.Background()

	// Pre-populate an existing empty snapshot
	repo.snapshots[ranking.RankingTypeWeeklyJobChange] = ranking.RankingSnapshot{
		RankingType:  ranking.RankingTypeWeeklyJobChange,
		SnapshotData: "[]",
		TotalCount:   0,
		CalculatedAt: fixedTime.Add(-7 * 24 * time.Hour),
		UpdatedAt:    fixedTime.Add(-7 * 24 * time.Hour),
	}

	// Active counters are empty
	repo.weeklyJobChangeRankings = nil
	repo.weeklyJobChangeTotal = 0

	// Rotation with existing empty snapshot and empty counters should succeed
	if _, err := svc.RotateWeeklyJobChangeRanking(ctx); err != nil {
		t.Fatalf("expected RotateWeeklyJobChangeRanking to succeed with existing empty snapshot, got %v", err)
	}

	snap, err := svc.GetSnapshot(ctx, ranking.RankingTypeWeeklyJobChange)
	if err != nil {
		t.Fatalf("GetSnapshot failed: %v", err)
	}
	if snap.TotalCount != 0 {
		t.Fatalf("expected snapshot total count 0, got %d", snap.TotalCount)
	}
}
