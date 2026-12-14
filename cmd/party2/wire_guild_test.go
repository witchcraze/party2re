package main

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	core_scheduling "github.com/witchcraze/party2re/internal/core/scheduling"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/logging"
	"github.com/witchcraze/party2re/internal/ranking"
	"github.com/witchcraze/party2re/internal/scheduling"
)

type wireGuildRepoStub struct {
	guild.Repository
	listInactiveCalls atomic.Int32
	decayCalls        atomic.Int32
}

func (r *wireGuildRepoStub) ListInactiveGuilds(context.Context, time.Time, int) ([]guild.Guild, error) {
	r.listInactiveCalls.Add(1)
	return nil, nil
}

func (r *wireGuildRepoStub) DecayGuildPoints(context.Context, float64, string) error {
	r.decayCalls.Add(1)
	return nil
}

type threadSafeGuildSchedRepo struct {
	mu          sync.Mutex
	actions     []core_scheduling.ScheduledAction
	dueAt       time.Time
	onSched     chan string
	onRequeue   chan string
	scheduleErr func(core_scheduling.ScheduledAction) error
}

func (m *threadSafeGuildSchedRepo) Schedule(_ context.Context, a core_scheduling.ScheduledAction) error {
	m.mu.Lock()
	errFn := m.scheduleErr
	m.mu.Unlock()
	if errFn != nil {
		if err := errFn(a); err != nil {
			return err
		}
	}
	m.mu.Lock()
	replaced := false
	for i := range m.actions {
		if m.actions[i].ID == a.ID {
			m.actions[i] = a
			replaced = true
			break
		}
	}
	if !replaced {
		m.actions = append(m.actions, a)
	}
	m.mu.Unlock()
	if m.onSched != nil {
		select {
		case m.onSched <- a.ActorID:
		default:
		}
	}
	return nil
}

func (m *threadSafeGuildSchedRepo) FetchDue(_ context.Context, upTo time.Time, limit int) ([]core_scheduling.ScheduledAction, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	effectiveUpTo := upTo
	if !m.dueAt.IsZero() {
		effectiveUpTo = m.dueAt
	}
	var due []core_scheduling.ScheduledAction
	for _, a := range m.actions {
		if a.State == core_scheduling.StatePending && !a.ExecuteAt.After(effectiveUpTo) {
			due = append(due, a)
			if len(due) >= limit {
				break
			}
		}
	}
	return due, nil
}

func (m *threadSafeGuildSchedRepo) FindPendingByActorID(_ context.Context, actorID string) ([]core_scheduling.ScheduledAction, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []core_scheduling.ScheduledAction
	for _, a := range m.actions {
		if a.ActorID == actorID && (a.State == core_scheduling.StatePending || a.State == core_scheduling.StateProcessing) {
			out = append(out, a)
		}
	}
	return out, nil
}

func (m *threadSafeGuildSchedRepo) RequeuePending(_ context.Context, a core_scheduling.ScheduledAction) error {
	if m.onRequeue != nil {
		select {
		case m.onRequeue <- a.ActorID:
		default:
		}
	}
	return nil
}

func (m *threadSafeGuildSchedRepo) AcquireLock(context.Context, string, time.Duration) (bool, error) {
	return true, nil
}

func (m *threadSafeGuildSchedRepo) Save(_ context.Context, a core_scheduling.ScheduledAction) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.actions {
		if m.actions[i].ID == a.ID {
			m.actions[i] = a
			return nil
		}
	}
	m.actions = append(m.actions, a)
	return nil
}

func (m *threadSafeGuildSchedRepo) CancelByActorID(_ context.Context, actorID string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var kept []core_scheduling.ScheduledAction
	removed := 0
	for _, a := range m.actions {
		if a.ActorID == actorID {
			removed++
			continue
		}
		kept = append(kept, a)
	}
	m.actions = kept
	return removed, nil
}

func TestWireGuildSchedules_PropagatesStartupErrors(t *testing.T) {
	now := time.Date(2026, 12, 2, 6, 0, 0, 0, time.UTC)
	svc, err := guild.NewService(&wireGuildRepoStub{}, guild.WithClock(func() time.Time { return now }))
	if err != nil {
		t.Fatal(err)
	}
	rankingNow := time.Now().UTC()
	rankingRepo := &wiringWeeklyRankingRepo{
		due: ranking.NextSundayMidnightJST(rankingNow.Add(time.Hour)),
		snapshots: map[ranking.RankingType]ranking.RankingSnapshot{
			ranking.RankingTypePvPVictory:    {RankingType: ranking.RankingTypePvPVictory, SnapshotData: "[]", CalculatedAt: rankingNow},
			ranking.RankingTypeMonsterKills:  {RankingType: ranking.RankingTypeMonsterKills, SnapshotData: "[]", CalculatedAt: rankingNow},
			ranking.RankingTypeMaoCount:      {RankingType: ranking.RankingTypeMaoCount, SnapshotData: "[]", CalculatedAt: rankingNow},
			ranking.RankingTypeHeroCount:     {RankingType: ranking.RankingTypeHeroCount, SnapshotData: "[]", CalculatedAt: rankingNow},
			ranking.RankingTypeHelper:        {RankingType: ranking.RankingTypeHelper, SnapshotData: "[]", CalculatedAt: rankingNow},
			ranking.RankingTypeCasinoWins:    {RankingType: ranking.RankingTypeCasinoWins, SnapshotData: "[]", CalculatedAt: rankingNow},
			ranking.RankingTypeAlchemy:       {RankingType: ranking.RankingTypeAlchemy, SnapshotData: "[]", CalculatedAt: rankingNow},
			ranking.RankingTypeJobPopularity: {RankingType: ranking.RankingTypeJobPopularity, SnapshotData: "[]", CalculatedAt: rankingNow},
		},
	}
	rankingSvc, err := ranking.NewService(rankingRepo)
	if err != nil {
		t.Fatal(err)
	}

	scheduleErr := errors.New("valkey unavailable")
	directQueue := &mockSchedRepo{scheduleErr: scheduleErr}
	directSched := scheduling.NewService(directQueue)
	if err := wireGuildInactivityCheck(directSched, svc); !errors.Is(err, scheduleErr) {
		t.Fatalf("wireGuildInactivityCheck error = %v, want %v", err, scheduleErr)
	}
	if err := wireGuildPointDecay(directSched, svc); !errors.Is(err, scheduleErr) {
		t.Fatalf("wireGuildPointDecay error = %v, want %v", err, scheduleErr)
	}

	for _, failType := range []string{guild.ActionTypeGuildInactivityCheck, guild.ActionTypeGuildPointDecay} {
		t.Run(failType, func(t *testing.T) {
			queue := &threadSafeGuildSchedRepo{
				scheduleErr: func(a core_scheduling.ScheduledAction) error {
					if a.ActionType == failType {
						return scheduleErr
					}
					return nil
				},
			}
			soc := &socServices{
				ranking: rankingSvc,
				guild:   svc,
				sched:   scheduling.NewService(queue),
				worker:  scheduling.NewWorker(queue, time.Second, logging.Nop()),
			}
			if err := registerWorkers(soc, &cmbtServices{}, &miscServices{}); !errors.Is(err, scheduleErr) {
				t.Fatalf("registerWorkers error = %v, want %v", err, scheduleErr)
			}
		})
	}
}

func TestGuildPeriodicReconciliationWired(t *testing.T) {
	now := time.Date(2026, 12, 2, 6, 0, 0, 0, time.UTC)
	wantNext := timer.NextMidnightJST(now)
	repo := &wireGuildRepoStub{}
	svc, err := guild.NewService(repo, guild.WithClock(func() time.Time { return now }))
	if err != nil {
		t.Fatal(err)
	}

	onSched := make(chan string, 16)
	onRequeue := make(chan string, 32)
	queue := &threadSafeGuildSchedRepo{
		dueAt:     now, // Keep worker FetchDue anchored to simulated clock rather than wall-clock time.Now().
		onSched:   onSched,
		onRequeue: onRequeue,
	}
	soc := &socServices{
		guild:  svc,
		sched:  scheduling.NewService(queue),
		worker: scheduling.NewWorker(queue, 5*time.Millisecond, logging.Nop()),
	}
	soc.registerWorkerHandlers(nil, nil, nil)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		soc.worker.Run(ctx)
	}()

	gotActors := map[string]bool{}
	requeued := map[string]int{}
	deadline := time.After(5 * time.Second)
	for len(gotActors) < 2 || requeued[guild.InactivityCheckActorID] < 2 || requeued[guild.PointDecayActorID] < 2 {
		select {
		case actor := <-onSched:
			gotActors[actor] = true
		case actor := <-onRequeue:
			requeued[actor]++
		case <-deadline:
			cancel()
			<-done
			t.Fatalf("guild reconcilers not wired or steady-state ticks stalled: gotActors=%v requeued=%v", gotActors, requeued)
		}
	}
	cancel()
	<-done

	if !gotActors[guild.InactivityCheckActorID] || !gotActors[guild.PointDecayActorID] {
		t.Fatalf("missing expected guild actors: %v", gotActors)
	}
	for _, actor := range []string{guild.InactivityCheckActorID, guild.PointDecayActorID} {
		pending, err := queue.FindPendingByActorID(context.Background(), actor)
		if err != nil || len(pending) != 1 || !pending[0].ExecuteAt.Equal(wantNext) {
			t.Fatalf("pending for %s = %+v, err = %v, want 1 reservation at %v", actor, pending, err, wantNext)
		}
	}
	if repo.listInactiveCalls.Load() != 0 || repo.decayCalls.Load() != 0 {
		t.Fatalf("reconciliation executed SQL operations: inactive=%d decay=%d", repo.listInactiveCalls.Load(), repo.decayCalls.Load())
	}
}

func TestGuildWorker_RecoversPostDecayEnqueueFailureWithoutDuplicateDecay(t *testing.T) {
	now := time.Date(2026, 11, 26, 15, 0, 5, 0, time.UTC) // 2026-11-27 00:00:05 JST
	wantNext := timer.NextMidnightJST(now)
	repo := &wireGuildRepoStub{}
	svc, err := guild.NewService(repo, guild.WithClock(func() time.Time { return now }))
	if err != nil {
		t.Fatal(err)
	}

	var failOnce atomic.Bool
	onSched := make(chan string, 16)
	onRequeue := make(chan string, 32)
	queue := &threadSafeGuildSchedRepo{
		dueAt:     now, // Keep worker FetchDue anchored to simulated clock so restored NextMidnightJST(now) stays future-dated.
		onSched:   onSched,
		onRequeue: onRequeue,
		scheduleErr: func(a core_scheduling.ScheduledAction) error {
			if a.ActionType == guild.ActionTypeGuildPointDecay && failOnce.CompareAndSwap(true, false) {
				return errors.New("transient valkey error")
			}
			return nil
		},
	}

	dueAction := core_scheduling.ScheduledAction{
		ID:          guild.DailyPointDecayActionID(now) + ":initial",
		ActionType:  guild.ActionTypeGuildPointDecay,
		ActorID:     guild.PointDecayActorID,
		ScheduledAt: now.Add(-time.Hour),
		ExecuteAt:   now.Add(-5 * time.Second),
		State:       core_scheduling.StatePending,
	}
	if err := queue.Schedule(context.Background(), dueAction); err != nil {
		t.Fatal(err)
	}
	for len(onSched) > 0 {
		<-onSched
	}
	failOnce.Store(true)

	soc := &socServices{
		guild:  svc,
		sched:  scheduling.NewService(queue),
		worker: scheduling.NewWorker(queue, 5*time.Millisecond, logging.Nop()),
	}
	soc.registerWorkerHandlers(nil, nil, nil)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		soc.worker.Run(ctx)
	}()

	restored := false
	requeued := 0
	deadline := time.After(5 * time.Second)
	for !restored || requeued < 2 {
		select {
		case actor := <-onSched:
			if actor == guild.PointDecayActorID {
				restored = true
			}
		case actor := <-onRequeue:
			if actor == guild.PointDecayActorID && restored {
				requeued++
			}
		case <-deadline:
			cancel()
			<-done
			t.Fatalf("timed out waiting for worker reconciler recovery/steady-state ticks: restored=%v requeued=%d", restored, requeued)
		}
	}
	cancel()
	<-done

	if got := repo.decayCalls.Load(); got != 1 {
		t.Fatalf("decayCalls = %d, want 1", got)
	}
	pending, err := queue.FindPendingByActorID(context.Background(), guild.PointDecayActorID)
	if err != nil || len(pending) != 1 || !pending[0].ExecuteAt.Equal(wantNext) {
		t.Fatalf("pending = %+v, err = %v, want 1 reservation for %v", pending, err, wantNext)
	}
}
