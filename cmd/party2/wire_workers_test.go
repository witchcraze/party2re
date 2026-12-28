package main

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/boss"
	"github.com/witchcraze/party2re/internal/casino"
	"github.com/witchcraze/party2re/internal/challenge"
	"github.com/witchcraze/party2re/internal/contest"
	core_scheduling "github.com/witchcraze/party2re/internal/core/scheduling"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/logging"
	"github.com/witchcraze/party2re/internal/lottery"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/ranking"
	"github.com/witchcraze/party2re/internal/scheduling"
	"github.com/witchcraze/party2re/internal/testutil/contesttest"
	"github.com/witchcraze/party2re/internal/testutil/lotterytest"
	"github.com/witchcraze/party2re/internal/testutil/socialtest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

func stubSweepCmbtServices() *cmbtServices {
	return &cmbtServices{
		pvp:       &pvp.Service{},
		party:     &party.Service{},
		normal:    &adventure.NormalRunService{},
		challenge: &challenge.RunService{},
		boss:      &boss.RunService{},
		pvpRuns:   &pvp.RunService{},
		gvg:       &gvg.Service{},
		gvgRuns:   &gvg.RunService{},
		dungeon:   &dungeon.RunService{},
	}
}

func stubMiscWorkerServices(lotterySvc *lottery.Service, contestSvc *contest.Service) *miscServices {
	return &miscServices{
		casino:  &casino.Service{},
		lottery: lotterySvc,
		contest: contestSvc,
	}
}

type orderRecordingSchedRepo struct {
	mu          sync.Mutex
	scheduled   []string
	failOnType  string
	scheduleErr error
}

func (r *orderRecordingSchedRepo) Schedule(_ context.Context, a core_scheduling.ScheduledAction) error {
	r.mu.Lock()
	r.scheduled = append(r.scheduled, a.ActionType)
	fail := r.failOnType != "" && a.ActionType == r.failOnType
	err := r.scheduleErr
	r.mu.Unlock()
	if fail {
		return err
	}
	return nil
}

func (r *orderRecordingSchedRepo) FetchDue(context.Context, time.Time, int) ([]core_scheduling.ScheduledAction, error) {
	return nil, nil
}

func (r *orderRecordingSchedRepo) FindPendingByActorID(context.Context, string) ([]core_scheduling.ScheduledAction, error) {
	return nil, nil
}

func (r *orderRecordingSchedRepo) RequeuePending(context.Context, core_scheduling.ScheduledAction) error {
	return nil
}

func (r *orderRecordingSchedRepo) AcquireLock(context.Context, string, time.Duration) (bool, error) {
	return true, nil
}

func (r *orderRecordingSchedRepo) Save(context.Context, core_scheduling.ScheduledAction) error {
	return nil
}

func TestRegisterWorkers_StartupOrderAndErrorStopping(t *testing.T) {
	now := time.Now().UTC()
	wantOrder := []string{
		ranking.RankingActionTypeRotateWeekly,
		ranking.RankingActionTypeRefresh,
		lottery.ActionTypeTakarakujiDraw,
		guild.ActionTypeGuildInactivityCheck,
		contest.ActionTypeContestSettlement,
	}

	buildServices := func(t *testing.T, queue *orderRecordingSchedRepo) (*socServices, *cmbtServices, *miscServices) {
		t.Helper()
		sched := scheduling.NewService(queue)
		rankingRepo := &wiringWeeklyRankingRepo{
			due: ranking.NextSundayMidnightJST(now.Add(time.Hour)),
			snapshots: map[ranking.RankingType]ranking.RankingSnapshot{
				ranking.RankingTypePvPVictory:    {RankingType: ranking.RankingTypePvPVictory, SnapshotData: "[]", CalculatedAt: now},
				ranking.RankingTypeMonsterKills:  {RankingType: ranking.RankingTypeMonsterKills, SnapshotData: "[]", CalculatedAt: now},
				ranking.RankingTypeMaoCount:      {RankingType: ranking.RankingTypeMaoCount, SnapshotData: "[]", CalculatedAt: now},
				ranking.RankingTypeHeroCount:     {RankingType: ranking.RankingTypeHeroCount, SnapshotData: "[]", CalculatedAt: now},
				ranking.RankingTypeHelper:        {RankingType: ranking.RankingTypeHelper, SnapshotData: "[]", CalculatedAt: now},
				ranking.RankingTypeCasinoWins:    {RankingType: ranking.RankingTypeCasinoWins, SnapshotData: "[]", CalculatedAt: now},
				ranking.RankingTypeAlchemy:       {RankingType: ranking.RankingTypeAlchemy, SnapshotData: "[]", CalculatedAt: now},
				ranking.RankingTypeJobPopularity: {RankingType: ranking.RankingTypeJobPopularity, SnapshotData: "[]", CalculatedAt: now},
			},
		}
		rankingSvc, err := ranking.NewService(rankingRepo, ranking.WithTransactionProvider(txtest.Passthrough{}))
		if err != nil {
			t.Fatal(err)
		}
		guildSvc, err := guild.NewService(&wireGuildRepoStub{}, socialtest.Guild(), guild.WithClock(func() time.Time { return now }), guild.WithTransactionProvider(txtest.Passthrough{}))
		if err != nil {
			t.Fatal(err)
		}
		lotterySvc, err := lottery.NewService(
			wiringLotteryRepo{round: lottery.TakarakujiRound{RoundID: 1, DrawDate: now.Add(time.Hour)}}, lotterytest.WithStubs(),
			lottery.WithTransactionProvider(txtest.Passthrough{}),
		)
		if err != nil {
			t.Fatal(err)
		}
		contestSvc, err := contest.NewService(
			&stubCharRepo{},
			&stubContestRepo{activeRound: contest.ContestRound{Round: 1, Status: contest.StatusActive, StartTime: now, EndTime: now.Add(time.Hour)}}, contesttest.WithStubs(),
			contest.WithServiceScheduler(sched),
			contest.WithTransactionProvider(txtest.Passthrough{}),
		)
		if err != nil {
			t.Fatal(err)
		}
		soc := &socServices{
			ranking: rankingSvc,
			guild:   guildSvc,
			sched:   sched,
			worker:  scheduling.NewWorker(queue, time.Second, logging.Nop()),
		}
		return soc, stubSweepCmbtServices(), stubMiscWorkerServices(lotterySvc, contestSvc)
	}

	t.Run("registers all startup schedules in order", func(t *testing.T) {
		queue := &orderRecordingSchedRepo{}
		soc, cmbt, misc := buildServices(t, queue)
		if err := registerWorkers(soc, cmbt, misc); err != nil {
			t.Fatalf("registerWorkers: %v", err)
		}
		if !slices.Equal(queue.scheduled, wantOrder) {
			t.Fatalf("startup schedule order = %v, want %v", queue.scheduled, wantOrder)
		}
	})

	for i, failType := range wantOrder {
		t.Run("stops on "+failType+" startup error", func(t *testing.T) {
			startupErr := errors.New("startup failure: " + failType)
			queue := &orderRecordingSchedRepo{failOnType: failType, scheduleErr: startupErr}
			soc, cmbt, misc := buildServices(t, queue)
			err := registerWorkers(soc, cmbt, misc)
			if !errors.Is(err, startupErr) {
				t.Fatalf("registerWorkers error = %v, want %v", err, startupErr)
			}
			wantPrefix := wantOrder[:i+1]
			if !slices.Equal(queue.scheduled, wantPrefix) {
				t.Fatalf("startup calls before stop = %v, want %v", queue.scheduled, wantPrefix)
			}
		})
	}
}

func TestRegisterWorkers_WiresProductionReconcilersOnIsolatedStores(t *testing.T) {
	t.Parallel()
	if os.Getenv("PARTY2_DB_DSN") == "" || os.Getenv("PARTY2_VALKEY_ADDR") == "" {
		t.Skip("requires MariaDB and Valkey")
	}
	tables, err := scenarioBaseTables()
	if err != nil {
		t.Fatal(err)
	}
	db := database.CreateTestDatabase(t, tables...)
	var mu sync.Mutex
	seenKeys := make(map[string]bool)
	baseClient := newIsolatedValkeyClient(t)
	fault := &valkeyCommandFault{
		Client: baseClient,
		before: func(_ context.Context, args []string) error {
			if len(args) >= 2 {
				mu.Lock()
				seenKeys[args[1]] = true
				mu.Unlock()
			}
			return nil
		},
	}

	core, err := newCoreServices(db, fault)
	if err != nil {
		t.Fatal(err)
	}
	econ, err := newEconServices(db, core)
	if err != nil {
		t.Fatal(err)
	}
	soc, err := newSocServices(db, core, econ, fault, logging.Nop())
	if err != nil {
		t.Fatal(err)
	}
	adventureRecords, err := database.NewAdventureRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := core.initPlayerAndChar(soc.guild, econ.fleamarketRepo, soc.notification, soc.exileRepo, soc.delivery.DeliverReferral, imageUnlocks{adventureRecords}, 100, logging.Nop()); err != nil {
		t.Fatal(err)
	}
	misc, err := newTestMiscServices(db, core, soc, econ, fault)
	if err != nil {
		t.Fatal(err)
	}
	cmbt, err := newCmbtServices(db, core, soc, econ, misc, fault)
	if err != nil {
		t.Fatal(err)
	}
	soc.worker = scheduling.NewWorker(soc.schedRepo, 25*time.Millisecond, logging.Nop())
	if err := registerWorkers(soc, cmbt, misc); err != nil {
		t.Fatalf("registerWorkers: %v", err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for actor, wantType := range map[string]string{
		"ranking:weekly":                 ranking.RankingActionTypeRotateWeekly,
		"ranking:daily":                  ranking.RankingActionTypeRefresh,
		"system":                         lottery.ActionTypeTakarakujiDraw,
		guild.InactivityCheckActorID:     guild.ActionTypeGuildInactivityCheck,
		contest.ContestSettlementActorID: contest.ActionTypeContestSettlement,
	} {
		pending, err := soc.sched.FindPendingByActorID(ctx, actor)
		if err != nil || len(pending) != 1 || pending[0].ActionType != wantType {
			t.Fatalf("pending[%s] = %+v, err=%v, want %s", actor, pending, err, wantType)
		}
	}

	if _, err := db.ExecContext(ctx, `
		INSERT INTO news_articles (id, title, content, published_at)
		VALUES ('expired', 'x', 'x', UTC_TIMESTAMP(6) - INTERVAL 91 DAY)
	`); err != nil {
		t.Fatal(err)
	}
	leaver, err := database.CreateTestCharacter(ctx, db, "Leaver")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO casino_departures (room_id, version, updated_at) VALUES ('expired', 1, NOW(6) - INTERVAL 25 HOUR)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO gvg_exit_claims (room_id, character_id, join_id, created_at) VALUES ('expired', ?, 'join', NOW() - INTERVAL 25 HOUR)`, leaver.ID); err != nil {
		t.Fatal(err)
	}

	workerCtx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		soc.worker.Run(workerCtx)
	}()

	wantKeySubstrings := []string{
		"party2:pvp:rooms:active",
		"party2:casino:rooms:active",
		"party2:party:lobbies",
		"party2:gvg:rooms:active",
	}
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	for {
		var decayRuns, expiredRows int
		if err := db.QueryRowContext(ctx, `
			SELECT (SELECT COUNT(*) FROM guild_point_decay_runs), (SELECT COUNT(*) FROM news_articles WHERE id = 'expired')
				+ (SELECT COUNT(*) FROM casino_departures) + (SELECT COUNT(*) FROM gvg_exit_claims)
		`).Scan(&decayRuns, &expiredRows); err != nil {
			stop()
			<-done
			t.Fatal(err)
		}
		mu.Lock()
		allKeys := true
		for _, want := range wantKeySubstrings {
			found := false
			for key := range seenKeys {
				if strings.HasSuffix(key, want) {
					found = true
					break
				}
			}
			if !found {
				allKeys = false
				break
			}
		}
		mu.Unlock()
		if decayRuns > 0 && expiredRows == 0 && allKeys {
			break
		}
		select {
		case <-ctx.Done():
			stop()
			<-done
			mu.Lock()
			t.Fatalf("worker did not invoke expected production reconcilers: decayRuns=%d expiredRows=%d seenKeys=%v", decayRuns, expiredRows, seenKeys)
		case <-tick.C:
		}
	}
	stop()
	<-done
}
