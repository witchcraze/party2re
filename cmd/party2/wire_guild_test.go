package main

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/contest"
	core_scheduling "github.com/witchcraze/party2re/internal/core/scheduling"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/logging"
	"github.com/witchcraze/party2re/internal/lottery"
	"github.com/witchcraze/party2re/internal/ranking"
	"github.com/witchcraze/party2re/internal/scheduling"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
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
	if r.decayCalls.Add(1) == 1 {
		return errors.New("transient sql error")
	}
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
	svc, err := guild.NewService(&wireGuildRepoStub{}, guild.WithClock(func() time.Time { return now }), guild.WithTransactionProvider(txtest.Passthrough{}))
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
	rankingSvc, err := ranking.NewService(rankingRepo, ranking.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}

	scheduleErr := errors.New("valkey unavailable")
	directQueue := &mockSchedRepo{scheduleErr: scheduleErr}
	directSoc := &socServices{
		guild:  svc,
		sched:  scheduling.NewService(directQueue),
		worker: scheduling.NewWorker(directQueue, time.Second, logging.Nop()),
	}
	if err := registerGuildWorker(directSoc); !errors.Is(err, scheduleErr) {
		t.Fatalf("registerGuildWorker error = %v, want %v", err, scheduleErr)
	}

	queue := &threadSafeGuildSchedRepo{
		scheduleErr: func(a core_scheduling.ScheduledAction) error {
			if a.ActionType == guild.ActionTypeGuildInactivityCheck {
				return scheduleErr
			}
			return nil
		},
	}
	sched := scheduling.NewService(queue)
	lotterySvc, err := lottery.NewService(
		wiringLotteryRepo{round: lottery.TakarakujiRound{RoundID: 1, DrawDate: rankingNow.Add(time.Hour)}},
		lottery.WithTransactionProvider(txtest.Passthrough{}),
	)
	if err != nil {
		t.Fatal(err)
	}
	contestSvc, err := contest.NewService(
		&stubCharRepo{},
		&stubContestRepo{activeRound: contest.ContestRound{Round: 1, Status: contest.StatusActive, StartTime: rankingNow, EndTime: rankingNow.Add(time.Hour)}},
		contest.WithServiceScheduler(sched),
		contest.WithTransactionProvider(txtest.Passthrough{}),
	)
	if err != nil {
		t.Fatal(err)
	}
	soc := &socServices{
		ranking: rankingSvc,
		guild:   svc,
		sched:   sched,
		worker:  scheduling.NewWorker(queue, time.Second, logging.Nop()),
	}
	if err := registerWorkers(soc, stubSweepCmbtServices(), stubMiscWorkerServices(lotterySvc, contestSvc)); !errors.Is(err, scheduleErr) {
		t.Fatalf("registerWorkers error = %v, want %v", err, scheduleErr)
	}
}

func TestGuildPeriodicReconciliationWired(t *testing.T) {
	now := time.Date(2026, 12, 2, 6, 0, 0, 0, time.UTC)
	wantNext := timer.NextMidnightJST(now)
	repo := &wireGuildRepoStub{}
	svc, err := guild.NewService(repo, guild.WithClock(func() time.Time { return now }), guild.WithTransactionProvider(txtest.Passthrough{}))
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
	if err := registerGuildWorker(soc); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		soc.worker.Run(ctx)
	}()

	// The first decay fails, so a second call shows that a later tick retries it.
	reserved, requeued := 0, 0
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	deadline := time.After(5 * time.Second)
	for reserved < 1 || requeued < 2 || repo.decayCalls.Load() < 2 {
		select {
		case <-onSched:
			reserved++
		case <-onRequeue:
			requeued++
		case <-tick.C:
		case <-deadline:
			cancel()
			<-done
			t.Fatalf("guild reconcilers not wired or steady-state ticks stalled: reserved=%d requeued=%d decays=%d", reserved, requeued, repo.decayCalls.Load())
		}
	}
	cancel()
	<-done

	if len(queue.actions) != 1 || queue.actions[0].ActorID != guild.InactivityCheckActorID || !queue.actions[0].ExecuteAt.Equal(wantNext) {
		t.Fatalf("reservations = %+v, want one inactivity check at %v", queue.actions, wantNext)
	}
	if got := repo.listInactiveCalls.Load(); got != 0 {
		t.Fatalf("reconciliation ran the inactivity check %d times", got)
	}
}
