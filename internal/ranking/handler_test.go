package ranking_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	core_scheduling "github.com/witchcraze/party2re/internal/core/scheduling"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/ranking"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

func TestDailyRefreshActionIDUsesJSTDate(t *testing.T) {
	utc := time.Date(2026, 11, 26, 15, 0, 0, 0, time.UTC) // 2026-11-27 00:00 JST
	for _, instant := range []time.Time{utc, utc.In(time.FixedZone("other", -5*60*60))} {
		if got := ranking.DailyRefreshActionID(instant); got != "ranking:daily_refresh:2026-11-27" {
			t.Fatalf("ID = %q", got)
		}
	}
}

type countingSnapshotSaveRepo struct {
	*mockRankingRepository
	saveSnapshotCalls int
	getAllCalls       int
}

func (r *countingSnapshotSaveRepo) SaveSnapshot(ctx context.Context, snapshot ranking.RankingSnapshot) error {
	r.saveSnapshotCalls++
	return r.mockRankingRepository.SaveSnapshot(ctx, snapshot)
}

func (r *countingSnapshotSaveRepo) GetAllSnapshots(ctx context.Context) (map[ranking.RankingType]ranking.RankingSnapshot, error) {
	r.getAllCalls++
	return r.mockRankingRepository.GetAllSnapshots(ctx)
}

func TestRefreshHandler_HandleAll(t *testing.T) {
	ctx := context.Background()
	repo := newMockRepo()
	now := time.Date(2026, 11, 26, 6, 0, 0, 0, time.UTC) // 15:00 JST
	svc, err := ranking.NewService(repo, ranking.WithNowFunc(func() time.Time { return now }), ranking.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	sched := &weeklyScheduler{}
	handler := testutil.Must(ranking.NewRefreshHandler(svc, sched))

	action := core_scheduling.ScheduledAction{
		ID:         ranking.DailyRefreshActionID(now) + ":1",
		ActionType: ranking.RankingActionTypeRefresh,
		ActorID:    "ranking:daily",
		Params:     map[string]string{"ranking_type": "ALL"},
	}

	if err := handler.Handle(ctx, action); err != nil {
		t.Fatalf("Handle(ALL): %v", err)
	}

	snapshots, err := svc.GetAllSnapshots(ctx)
	if err != nil {
		t.Fatalf("GetAllSnapshots: %v", err)
	}
	if len(snapshots) != 9 {
		t.Errorf("expected 9 snapshots, got %d", len(snapshots))
	}
	if sched.writes != 1 || len(sched.actions) != 1 {
		t.Fatalf("expected 1 scheduled next daily refresh, got writes=%d len=%d", sched.writes, len(sched.actions))
	}
	if !sched.actions[0].ExecuteAt.Equal(timer.NextMidnightJST(now).UTC()) || sched.actions[0].ActorID != "ranking:daily" || sched.actions[0].Params["ranking_type"] != "all" {
		t.Fatalf("unexpected scheduled action: %+v", sched.actions[0])
	}
}

func TestRefreshHandler_ReconcileThenDueHandleDoesNotDoubleRefresh(t *testing.T) {
	ctx := context.Background()
	repo := &countingSnapshotSaveRepo{mockRankingRepository: newMockRepo()}

	// Yesterday's snapshot was published at 2026-11-25 15:00 JST.
	yesterday := time.Date(2026, 11, 25, 6, 0, 0, 0, time.UTC)
	now := yesterday
	svc, err := ranking.NewService(repo, ranking.WithNowFunc(func() time.Time { return now }), ranking.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	dueToday := timer.NextMidnightJST(yesterday).UTC() // 2026-11-26 00:00 JST
	sched := &weeklyScheduler{
		actions: []core_scheduling.ScheduledAction{
			{
				ID:         ranking.DailyRefreshActionID(dueToday) + ":due",
				ActionType: ranking.RankingActionTypeRefresh,
				ActorID:    "ranking:daily",
				Params:     map[string]string{"ranking_type": "all"},
				ExecuteAt:  dueToday,
				State:      core_scheduling.StatePending,
			},
			{
				ID:         ranking.DailyRefreshActionID(yesterday) + ":stale",
				ActionType: ranking.RankingActionTypeRefresh,
				ActorID:    "ranking:daily",
				Params:     map[string]string{"ranking_type": "all"},
				ExecuteAt:  yesterday,
				State:      core_scheduling.StatePending,
			},
		},
	}
	handler := testutil.Must(ranking.NewRefreshHandler(svc, sched))
	if err := svc.RefreshAllSnapshots(ctx); err != nil {
		t.Fatal(err)
	}
	repo.saveSnapshotCalls = 0

	// Worker tick crosses 00:00 JST: Reconcile runs before FetchDue.
	now = dueToday.Add(5 * time.Second)
	if err := handler.Reconcile(ctx); err != nil {
		t.Fatalf("Reconcile at 00:00 JST: %v", err)
	}
	if repo.saveSnapshotCalls != 9 {
		t.Fatalf("expected 8 snapshot saves during Reconcile, got %d", repo.saveSnapshotCalls)
	}
	calcAt := repo.snapshots[ranking.RankingTypeMonsterKills].CalculatedAt

	// Due action (and a stale downtime action) execute right after Reconcile: neither may refresh again.
	now = now.Add(time.Second)
	for _, act := range sched.actions[:2] {
		if err := handler.Handle(ctx, act); err != nil {
			t.Fatalf("Handle(%s): %v", act.ID, err)
		}
	}
	if repo.saveSnapshotCalls != 9 {
		t.Fatalf("expected no duplicate refresh after Reconcile, got saveSnapshotCalls=%d", repo.saveSnapshotCalls)
	}
	if !repo.snapshots[ranking.RankingTypeMonsterKills].CalculatedAt.Equal(calcAt) {
		t.Fatalf("CalculatedAt changed after Handle: got %v, want %v", repo.snapshots[ranking.RankingTypeMonsterKills].CalculatedAt, calcAt)
	}

	// Cross-instance Handle (fresh handler with unverified boundary) also skips once DB snapshots are fresh for today.
	freshHandler := testutil.Must(ranking.NewRefreshHandler(svc, sched))
	if err := freshHandler.Handle(ctx, sched.actions[0]); err != nil {
		t.Fatalf("freshHandler.Handle: %v", err)
	}
	if repo.saveSnapshotCalls != 9 {
		t.Fatalf("expected cross-instance Handle to see today's persisted snapshots and skip, got saveSnapshotCalls=%d", repo.saveSnapshotCalls)
	}

	// Explicit RefreshAllSnapshots (admin path) and non-daily scheduled actions still refresh unconditionally.
	now = now.Add(time.Minute)
	if err := svc.RefreshAllSnapshots(ctx); err != nil {
		t.Fatalf("explicit RefreshAllSnapshots: %v", err)
	}
	if repo.saveSnapshotCalls != 18 {
		t.Fatalf("expected explicit RefreshAllSnapshots to save 9 snapshots, got %d", repo.saveSnapshotCalls)
	}
	now = now.Add(time.Minute)
	if err := handler.Handle(ctx, core_scheduling.ScheduledAction{
		ID:         "admin-scheduled",
		ActionType: ranking.RankingActionTypeRefresh,
		ActorID:    "admin",
		Params:     map[string]string{"ranking_type": "all"},
	}); err != nil {
		t.Fatalf("explicit non-daily Handle: %v", err)
	}
	if repo.saveSnapshotCalls != 27 {
		t.Fatalf("expected non-daily Handle to save 9 snapshots, got %d", repo.saveSnapshotCalls)
	}
}

func TestRefreshHandler_HandleSingleType(t *testing.T) {
	ctx := context.Background()
	repo := newMockRepo()
	svc, err := ranking.NewService(repo, ranking.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	handler := testutil.Must(ranking.NewRefreshHandler(svc, &weeklyScheduler{}))

	action := core_scheduling.ScheduledAction{
		ID:         "act-2",
		ActionType: ranking.RankingActionTypeRefresh,
		Params:     map[string]string{"ranking_type": "MONSTER_KILLS"},
	}

	if err := handler.Handle(ctx, action); err != nil {
		t.Fatalf("Handle(MONSTER_KILLS): %v", err)
	}

	snap, err := svc.GetSnapshot(ctx, ranking.RankingTypeMonsterKills)
	if err != nil {
		t.Fatalf("GetSnapshot(MONSTER_KILLS): %v", err)
	}
	if snap.RankingType != ranking.RankingTypeMonsterKills {
		t.Errorf("expected snapshot monster_kills, got %s", snap.RankingType)
	}
}

func TestRefreshHandler_HandleInvalidType(t *testing.T) {
	ctx := context.Background()
	repo := newMockRepo()
	svc, _ := ranking.NewService(repo, ranking.WithTransactionProvider(txtest.Passthrough{}))
	handler := testutil.Must(ranking.NewRefreshHandler(svc, &weeklyScheduler{}))

	action := core_scheduling.ScheduledAction{
		ID:         "act-3",
		ActionType: ranking.RankingActionTypeRefresh,
		Params:     map[string]string{"ranking_type": "INVALID_TYPE"},
	}

	if err := handler.Handle(ctx, action); err == nil {
		t.Errorf("expected error for invalid ranking type, got nil")
	}
}

func TestRefreshHandler_ReconcileLifecycle(t *testing.T) {
	ctx := context.Background()
	repo := newMockRepo()
	repo.monsterKillsRankings = []ranking.CharacterRankingEntry{{Rank: 1, CharacterID: "c1", CharacterName: "Initial", Score: 10}}

	now := time.Date(2026, 11, 26, 6, 0, 0, 0, time.UTC) // 15:00 JST
	svc, err := ranking.NewService(repo, ranking.WithNowFunc(func() time.Time { return now }), ranking.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	sched := &weeklyScheduler{}
	handler := testutil.Must(ranking.NewRefreshHandler(svc, sched))

	// 1. Cold start: publishes every daily snapshot and schedules next JST midnight.
	if err := handler.Reconcile(ctx); err != nil {
		t.Fatalf("cold Reconcile: %v", err)
	}
	if len(repo.snapshots) != 9 || sched.writes != 1 {
		t.Fatalf("cold start snapshots=%d writes=%d", len(repo.snapshots), sched.writes)
	}
	firstCalc := repo.snapshots[ranking.RankingTypeMonsterKills].CalculatedAt
	if !firstCalc.Equal(now) {
		t.Fatalf("calculated_at=%v, want %v", firstCalc, now)
	}

	// 2. Same-day repeat/restart: updates to repo do not republish until next JST day, and reservation is kept.
	repo.monsterKillsRankings = []ranking.CharacterRankingEntry{{Rank: 1, CharacterID: "c1", CharacterName: "Updated", Score: 99}}
	now = now.Add(2 * time.Hour) // 17:00 JST same day
	if err := handler.Reconcile(ctx); err != nil {
		t.Fatalf("same-day Reconcile: %v", err)
	}
	if sched.writes != 1 || len(sched.requeued) != 1 || sched.requeued[0].ID != sched.actions[0].ID || !repo.snapshots[ranking.RankingTypeMonsterKills].CalculatedAt.Equal(firstCalc) {
		t.Fatalf("same-day reconcile unnecessarily refreshed/scheduled or skipped RequeuePending: writes=%d requeued=%+v calc=%v", sched.writes, sched.requeued, repo.snapshots[ranking.RankingTypeMonsterKills].CalculatedAt)
	}
	page, err := svc.GetMonsterKillsRanking(ctx, 10, 0)
	if err != nil || len(page.Entries) != 1 || page.Entries[0].Score != 10 {
		t.Fatalf("expected yesterday/earlier same-day published score 10, got %+v, %v", page, err)
	}

	// 3. Lost Valkey reservation on same day: restores schedule without re-querying/re-publishing boards.
	sched.actions = nil
	if err := handler.Reconcile(ctx); err != nil {
		t.Fatalf("lost-reservation Reconcile: %v", err)
	}
	if sched.writes != 2 || !repo.snapshots[ranking.RankingTypeMonsterKills].CalculatedAt.Equal(firstCalc) {
		t.Fatalf("lost reservation did not restore without republishing: writes=%d calc=%v", sched.writes, repo.snapshots[ranking.RankingTypeMonsterKills].CalculatedAt)
	}

	// 4. Restart after missing one or more daily boundaries: republishes immediately and schedules next JST midnight.
	now = timer.NextMidnightJST(now).UTC().Add(3 * time.Hour) // next day 03:00 JST
	sched.actions = nil
	if err := handler.Reconcile(ctx); err != nil {
		t.Fatalf("overdue Reconcile: %v", err)
	}
	if sched.writes != 3 || !repo.snapshots[ranking.RankingTypeMonsterKills].CalculatedAt.Equal(now) {
		t.Fatalf("overdue reconcile did not republish: writes=%d calc=%v", sched.writes, repo.snapshots[ranking.RankingTypeMonsterKills].CalculatedAt)
	}
	page, err = svc.GetMonsterKillsRanking(ctx, 10, 0)
	if err != nil || len(page.Entries) != 1 || page.Entries[0].Score != 99 {
		t.Fatalf("expected republished score 99, got %+v, %v", page, err)
	}
}

func TestRefreshHandler_ReconcilePreservesUncertainProcessingAndPropagatesErrors(t *testing.T) {
	ctx := context.Background()
	repo := newMockRepo()
	now := time.Date(2026, 11, 26, 6, 0, 0, 0, time.UTC)
	svc, err := ranking.NewService(repo, ranking.WithNowFunc(func() time.Time { return now }), ranking.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.RefreshAllSnapshots(ctx); err != nil {
		t.Fatal(err)
	}

	next := timer.NextMidnightJST(now).UTC()
	uncertain := core_scheduling.ScheduledAction{
		ID:         ranking.DailyRefreshActionID(next) + ":proc",
		ActionType: ranking.RankingActionTypeRefresh,
		ActorID:    "ranking:daily",
		ExecuteAt:  next,
		State:      core_scheduling.StateProcessing,
	}
	sched := &weeklyScheduler{actions: []core_scheduling.ScheduledAction{uncertain}}
	handler := testutil.Must(ranking.NewRefreshHandler(svc, sched))

	for range 2 {
		if err := handler.Reconcile(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if sched.writes != 0 || len(sched.actions) != 1 || !reflect.DeepEqual(sched.actions[0], uncertain) {
		t.Fatalf("reconcile modified or duplicated uncertain Processing reservation: writes=%d actions=%+v", sched.writes, sched.actions)
	}
	if len(sched.requeued) != 0 {
		t.Fatalf("expected 0 RequeuePending calls for Processing action, got %+v", sched.requeued)
	}

	// Processing suppresses RequeuePending/enqueue regardless of Pending order at the same boundary.
	pendingSameBoundary := core_scheduling.ScheduledAction{
		ID:         ranking.DailyRefreshActionID(next) + ":pend",
		ActionType: ranking.RankingActionTypeRefresh,
		ActorID:    "ranking:daily",
		ExecuteAt:  next,
		State:      core_scheduling.StatePending,
	}
	for _, actions := range [][]core_scheduling.ScheduledAction{
		{pendingSameBoundary, uncertain},
		{uncertain, pendingSameBoundary},
	} {
		mixedSched := &weeklyScheduler{actions: actions}
		mixedHandler := testutil.Must(ranking.NewRefreshHandler(svc, mixedSched))
		if err := mixedHandler.Reconcile(ctx); err != nil {
			t.Fatal(err)
		}
		if mixedSched.writes != 0 || len(mixedSched.requeued) != 0 || len(mixedSched.actions) != 2 {
			t.Fatalf("reconcile modified or duplicated mixed Processing/Pending actions: writes=%d requeued=%+v actions=%+v", mixedSched.writes, mixedSched.requeued, mixedSched.actions)
		}
	}

	// Steady-state RequeuePending failure propagates without hitting SQL snapshot reads.
	countingRepo := &countingSnapshotSaveRepo{mockRankingRepository: newMockRepo()}
	countingSvc, err := ranking.NewService(countingRepo, ranking.WithNowFunc(func() time.Time { return now }), ranking.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	steadySched := &weeklyScheduler{}
	steadyHandler := testutil.Must(ranking.NewRefreshHandler(countingSvc, steadySched))
	if err := steadyHandler.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	readsBefore := countingRepo.getAllCalls
	steadySched.requeueErr = errors.New("valkey zadd failed")
	if err := steadyHandler.Reconcile(ctx); !errors.Is(err, steadySched.requeueErr) {
		t.Fatalf("expected steady-state requeue error, got %v", err)
	}
	if countingRepo.getAllCalls != readsBefore {
		t.Fatalf("steady-state requeue error hit SQL: getAllCalls=%d, want %d", countingRepo.getAllCalls, readsBefore)
	}

	// Scheduler read failure propagates.
	schedFail := &weeklyScheduler{readErr: errors.New("valkey down")}
	if err := testutil.Must(ranking.NewRefreshHandler(svc, schedFail)).Reconcile(ctx); !errors.Is(err, schedFail.readErr) {
		t.Fatalf("expected scheduler read error, got %v", err)
	}
}
