package guild_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/valkey-io/valkey-go"
	core_scheduling "github.com/witchcraze/party2re/internal/core/scheduling"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/logging"
	"github.com/witchcraze/party2re/internal/scheduling"
	"github.com/witchcraze/party2re/internal/testutil"
)

type isolatedGuildSchedRepo struct {
	*scheduling.ValkeyRepository
	actor            string
	legacyActor      string
	logicalActor     string
	failCompletionID string
}

func (r *isolatedGuildSchedRepo) Schedule(ctx context.Context, action core_scheduling.ScheduledAction) error {
	action.ActorID = r.storageActor(action.ActorID)
	return r.ValkeyRepository.Schedule(ctx, action)
}

func (r *isolatedGuildSchedRepo) Save(ctx context.Context, action core_scheduling.ScheduledAction) error {
	if action.ID == r.failCompletionID && action.State == core_scheduling.StateCompleted {
		return errors.New("injected completion save failure")
	}
	action.ActorID = r.storageActor(action.ActorID)
	return r.ValkeyRepository.Save(ctx, action)
}

func (r *isolatedGuildSchedRepo) FindPendingByActorID(ctx context.Context, actorID string) ([]core_scheduling.ScheduledAction, error) {
	actor := r.storageActor(actorID)
	if actor == "" {
		return nil, nil
	}
	return r.ValkeyRepository.FindPendingByActorID(ctx, actor)
}

func (r *isolatedGuildSchedRepo) storageActor(actorID string) string {
	if actorID == "system" || actorID == r.legacyActor {
		return r.legacyActor
	}
	return r.actor
}

func findDueByID(due []core_scheduling.ScheduledAction, actionID string) (core_scheduling.ScheduledAction, bool) {
	for _, a := range due {
		if a.ID == actionID {
			return a, true
		}
	}
	return core_scheduling.ScheduledAction{}, false
}

func TestPointDecayHandler_RealValkey_OncePerScheduledJSTDate(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	db := database.CreateTestDatabase(t, "players", "characters", "character_depots", "guilds", "guild_members", "guild_decorations", "guild_list_snapshot", "guild_point_decay_runs")
	repo, err := database.NewGuildRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	g, _, err := database.CreateTestGuildWithLeader(ctx, db, "DecayOnce", 100)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.AddPoints(ctx, g.ID, 100); err != nil {
		t.Fatal(err)
	}

	client := testutil.OpenValkey(t)
	prefix := "guild-test-once:" + id.New()
	queue := &isolatedGuildSchedRepo{
		ValkeyRepository: scheduling.NewValkeyRepository(client),
		actor:            prefix,
		legacyActor:      prefix + ":legacy",
		failCompletionID: prefix + ":fail-completion",
	}
	t.Cleanup(func() {
		for _, actor := range []string{queue.actor, queue.legacyActor} {
			if _, err := queue.CancelByActorID(context.Background(), actor); err != nil {
				t.Error(err)
			}
		}
	})

	midnight := time.Date(2005, 1, 3, 0, 0, 0, 0, timer.JST)
	next := timer.NextMidnightJST(midnight)
	now := next.Add(time.Minute)
	svc, err := guild.NewService(repo, guild.WithClock(func() time.Time { return now }))
	if err != nil {
		t.Fatal(err)
	}
	handler := guild.NewPointDecayHandler(svc, guild.WithPointDecayScheduler(scheduling.NewService(queue)))

	deliver := func(suffix, actor string, at time.Time, wantState core_scheduling.State) error {
		action := core_scheduling.ScheduledAction{
			ID: prefix + suffix, ActorID: actor, ActionType: guild.ActionTypeGuildPointDecay,
			State: core_scheduling.StatePending, ExecuteAt: at,
		}
		if err := queue.Schedule(ctx, action); err != nil {
			return err
		}
		worker := scheduling.NewWorker(queue, time.Second, logging.Nop())
		worker.RegisterHandler(guild.ActionTypeGuildPointDecay, handler)
		worker.ProcessAction(ctx, action)
		var stored core_scheduling.ScheduledAction
		if err := client.Do(ctx, client.B().Get().Key("party2:scheduled:action:"+action.ID).Build()).DecodeJSON(&stored); err != nil {
			return err
		}
		if stored.State != wantState || stored.ActorID != queue.storageActor(actor) {
			return fmt.Errorf("delivery %s stored as %s under %s, want %s under %s", suffix, stored.State, stored.ActorID, wantState, queue.storageActor(actor))
		}
		return nil
	}
	assertPointsAndListing := func(want int64) guild.Listing {
		t.Helper()
		got, _, err := repo.GetGuild(ctx, g.ID)
		if err != nil || got.Points != want {
			t.Fatalf("GP = %d, want %d, err = %v", got.Points, want, err)
		}
		listing, err := repo.GetListing(ctx)
		if err != nil || listing.GeneratedAt == nil || len(listing.Guilds) != 1 || listing.Guilds[0].Points != want {
			t.Fatalf("listing = %+v, want %d GP, err = %v", listing, want, err)
		}
		return listing
	}

	stress := testutil.RunConcurrentStressTest(t, testutil.GetStressConfig(), func(worker, op int) error {
		actor := guild.PointDecayActorID
		if worker%2 == 1 {
			actor = "system"
		}
		return deliver(fmt.Sprintf(":%d-%d", worker, op), actor, midnight.UTC(), core_scheduling.StateCompleted)
	})
	if stress.Successes != stress.TotalOps || stress.Deadlocks != 0 {
		t.Fatalf("duplicate delivery stress: %+v", stress)
	}
	assertPointsAndListing(80)

	if err := deliver(":fail-completion", guild.PointDecayActorID, next, core_scheduling.StateProcessing); err != nil {
		t.Fatal(err)
	}
	committed := assertPointsAndListing(64)
	if err := deliver(":retry", "system", next.Add(12*time.Hour).UTC(), core_scheduling.StateCompleted); err != nil {
		t.Fatal(err)
	}
	if err := deliver(":older-date", "system", midnight, core_scheduling.StateCompleted); err != nil {
		t.Fatal(err)
	}
	if got := assertPointsAndListing(64); !reflect.DeepEqual(got, committed) {
		t.Fatalf("duplicate republished the committed listing: got %+v, want %+v", got, committed)
	}
	late := midnight.AddDate(0, 0, -1)
	if _, err := db.ExecContext(ctx, `CREATE TRIGGER fail_guild_snapshot_write BEFORE INSERT ON guild_list_snapshot
		FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'injected snapshot failure'`); err != nil {
		t.Fatal(err)
	}
	if err := deliver(":sql-failure", guild.PointDecayActorID, late, core_scheduling.StateFailed); err != nil {
		t.Fatal(err)
	}
	if got := assertPointsAndListing(64); !reflect.DeepEqual(got, committed) {
		t.Fatalf("failed SQL run changed the listing: got %+v, want %+v", got, committed)
	}
	if _, err := db.ExecContext(ctx, "DROP TRIGGER fail_guild_snapshot_write"); err != nil {
		t.Fatal(err)
	}
	if err := deliver(":sql-retry", "system", late, core_scheduling.StateCompleted); err != nil {
		t.Fatal(err)
	}
	assertPointsAndListing(51)
}

func TestGuildHandlers_RealValkey_OverduePendingRepairAndDelivery_Integration(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	vkClient := testutil.OpenValkey(t)
	baseRepo := scheduling.NewValkeyRepository(vkClient)

	t.Run("point decay", func(t *testing.T) {
		db := database.CreateTestDatabase(t, "players", "characters", "character_depots", "guilds", "guild_members", "guild_decorations", "guild_list_snapshot", "guild_point_decay_runs")
		repo, err := database.NewGuildRepository(db)
		if err != nil {
			t.Fatal(err)
		}
		g, _, err := database.CreateTestGuildWithLeader(ctx, db, "DecayGuild", 100)
		if err != nil {
			t.Fatal(err)
		}

		// Use an early fixed date so FetchDue ranks this fixture ahead of any residual queue entries.
		now := time.Date(2005, 1, 2, 14, 59, 0, 0, time.UTC) // 2005-01-02 23:59:00 JST
		midnight := timer.NextMidnightJST(now)               // 2005-01-03 00:00:00 JST
		tomorrow := timer.NextMidnightJST(midnight)          // 2005-01-04 00:00:00 JST

		actor := "guild-test-decay:" + id.New()
		isolated := &isolatedGuildSchedRepo{
			ValkeyRepository: baseRepo,
			actor:            actor,
			logicalActor:     guild.PointDecayActorID,
		}
		t.Cleanup(func() {
			if _, err := isolated.CancelByActorID(context.Background(), actor); err != nil {
				t.Error(err)
			}
		})

		svc, err := guild.NewService(repo, guild.WithClock(func() time.Time { return now }))
		if err != nil {
			t.Fatal(err)
		}
		if err := svc.AddPoints(ctx, g.ID, 100); err != nil {
			t.Fatal(err)
		}
		schedSvc := scheduling.NewService(isolated)
		handler := guild.NewPointDecayHandler(svc, guild.WithPointDecayScheduler(schedSvc))

		// Before JST midnight: reserve 00:00:00 JST; not due at 23:59:00 JST, due in control check at 00:00:00 JST.
		if err := handler.Reconcile(ctx); err != nil {
			t.Fatalf("initial reconcile: %v", err)
		}
		pending, err := isolated.FindPendingByActorID(ctx, guild.PointDecayActorID)
		if err != nil || len(pending) != 1 {
			t.Fatalf("expected 1 pending reservation, got %+v, err=%v", pending, err)
		}
		overdueAct := pending[0]
		if dueBeforeMidnight, err := baseRepo.FetchDue(ctx, now, 200); err != nil {
			t.Fatalf("FetchDue before midnight: %v", err)
		} else if _, ok := findDueByID(dueBeforeMidnight, overdueAct.ID); ok {
			t.Fatalf("unexpected %q due before JST midnight", overdueAct.ID)
		}
		if dueControl, err := baseRepo.FetchDue(ctx, midnight, 200); err != nil {
			t.Fatalf("FetchDue control: %v", err)
		} else if _, ok := findDueByID(dueControl, overdueAct.ID); !ok {
			t.Fatalf("expected %q in FetchDue when queue entry intact", overdueAct.ID)
		}

		// Advance past JST midnight, drop only the queue member while keeping payload and actor index.
		now = time.Date(2005, 1, 2, 15, 1, 0, 0, time.UTC) // 2005-01-03 00:01:00 JST
		if err := vkClient.Do(ctx, vkClient.B().Zrem().Key("party2:scheduled:pending").Member(overdueAct.ID).Build()).Error(); err != nil {
			t.Fatalf("ZREM pending queue: %v", err)
		}
		if dueAfterDrop, err := baseRepo.FetchDue(ctx, now, 200); err != nil {
			t.Fatalf("FetchDue after drop: %v", err)
		} else if _, ok := findDueByID(dueAfterDrop, overdueAct.ID); ok {
			t.Fatalf("unexpected %q in FetchDue after queue drop", overdueAct.ID)
		}

		// Reconcile twice: restores overdue ID AND schedules tomorrow without duplicating.
		for range 2 {
			if err := handler.Reconcile(ctx); err != nil {
				t.Fatalf("reconcile after drop: %v", err)
			}
		}
		afterFirstRepair, err := isolated.FindPendingByActorID(ctx, guild.PointDecayActorID)
		if err != nil || len(afterFirstRepair) != 2 {
			t.Fatalf("expected overdue + tomorrow reservations, got %+v, err=%v", afterFirstRepair, err)
		}
		dueAfterRepair, err := baseRepo.FetchDue(ctx, now, 200)
		if err != nil {
			t.Fatalf("FetchDue after repair: %v", err)
		}
		if _, ok := findDueByID(dueAfterRepair, overdueAct.ID); !ok {
			t.Fatalf("expected %q restored in FetchDue after repair", overdueAct.ID)
		}

		// Drop the overdue queue entry again while tomorrow is ALREADY reserved; reconcile must still repair it.
		if err := vkClient.Do(ctx, vkClient.B().Zrem().Key("party2:scheduled:pending").Member(overdueAct.ID).Build()).Error(); err != nil {
			t.Fatalf("ZREM pending queue (with tomorrow present): %v", err)
		}
		if err := handler.Reconcile(ctx); err != nil {
			t.Fatalf("reconcile with tomorrow present: %v", err)
		}
		dueWithTomorrow, err := baseRepo.FetchDue(ctx, now, 200)
		if err != nil {
			t.Fatalf("FetchDue with tomorrow present: %v", err)
		}
		restoredDue, ok := findDueByID(dueWithTomorrow, overdueAct.ID)
		if !ok {
			t.Fatalf("expected %q restored even when tomorrow already reserved", overdueAct.ID)
		}

		// Processing overdue action must NOT be requeued or made executable.
		processing := overdueAct
		processing.State = core_scheduling.StateProcessing
		if err := isolated.Save(ctx, processing); err != nil {
			t.Fatalf("save processing: %v", err)
		}
		if err := vkClient.Do(ctx, vkClient.B().Zrem().Key("party2:scheduled:pending").Member(overdueAct.ID).Build()).Error(); err != nil {
			t.Fatalf("ZREM processing: %v", err)
		}
		if err := handler.Reconcile(ctx); err != nil {
			t.Fatalf("reconcile during processing: %v", err)
		}
		if err := vkClient.Do(ctx, vkClient.B().Zscore().Key("party2:scheduled:pending").Member(overdueAct.ID).Build()).Error(); !valkey.IsValkeyNil(err) {
			t.Fatalf("expected Processing action not requeued, ZSCORE err = %v", err)
		}
		if dueDuringProc, err := baseRepo.FetchDue(ctx, now, 200); err != nil {
			t.Fatalf("FetchDue during processing: %v", err)
		} else if _, ok := findDueByID(dueDuringProc, overdueAct.ID); ok {
			t.Fatalf("Processing action %q must not appear in FetchDue", overdueAct.ID)
		}

		// Restore Pending payload + queue via Reconcile and execute once through normal Worker path.
		if err := isolated.Save(ctx, overdueAct); err != nil {
			t.Fatalf("restore pending payload: %v", err)
		}
		if err := handler.Reconcile(ctx); err != nil {
			t.Fatalf("reconcile before worker delivery: %v", err)
		}
		worker := scheduling.NewWorker(isolated, time.Second, logging.Nop())
		worker.RegisterHandler(guild.ActionTypeGuildPointDecay, handler)
		restoredDue.ActorID = isolated.logicalActor
		worker.ProcessAction(ctx, restoredDue)

		updatedGuild, err := svc.Get(ctx, g.ID)
		if err != nil {
			t.Fatalf("svc.Get: %v", err)
		}
		if updatedGuild.Guild.Points != 80 {
			t.Fatalf("expected guild points decayed once to 80, got %d", updatedGuild.Guild.Points)
		}
		listing, err := svc.Listing(ctx)
		if err != nil {
			t.Fatalf("svc.Listing: %v", err)
		}
		if listing.GeneratedAt == nil || len(listing.Guilds) != 1 || listing.Guilds[0].Points != 80 {
			t.Fatalf("expected public guild snapshot updated to 80 points, got %+v", listing)
		}

		// Overdue action is finalized; only tomorrow remains, and further reconcile/FetchDue will not replay decay.
		afterDelivery, err := isolated.FindPendingByActorID(ctx, guild.PointDecayActorID)
		if err != nil {
			t.Fatalf("FindPendingByActorID after delivery: %v", err)
		}
		if len(afterDelivery) != 1 || !afterDelivery[0].ExecuteAt.Equal(tomorrow) || afterDelivery[0].State != core_scheduling.StatePending {
			t.Fatalf("expected only tomorrow reservation at %v, got %+v", tomorrow, afterDelivery)
		}
		if err := handler.Reconcile(ctx); err != nil {
			t.Fatalf("reconcile after delivery: %v", err)
		}
		if dueAfterDelivery, err := baseRepo.FetchDue(ctx, now, 200); err != nil {
			t.Fatalf("FetchDue after delivery: %v", err)
		} else if _, ok := findDueByID(dueAfterDelivery, overdueAct.ID); ok {
			t.Fatalf("completed action %q must not reappear in FetchDue", overdueAct.ID)
		}
	})

	t.Run("inactivity check", func(t *testing.T) {
		db := guildIsolatedDB(t)
		repo, err := database.NewGuildRepository(db)
		if err != nil {
			t.Fatal(err)
		}
		g, _, err := database.CreateTestGuildWithLeader(ctx, db, "InactiveGuild", 500)
		if err != nil {
			t.Fatal(err)
		}

		now := time.Date(2005, 1, 2, 15, 1, 0, 0, time.UTC) // 2005-01-03 00:01:00 JST
		old := now.Add(-guild.InactivityDisbandDuration - time.Hour)
		if _, err := db.ExecContext(ctx, "UPDATE guilds SET last_active_at = ? WHERE id = ?", old, g.ID); err != nil {
			t.Fatal(err)
		}
		midnight := now.Add(-time.Minute) // 2005-01-03 00:00:00 JST
		tomorrow := timer.NextMidnightJST(now)

		actor := "guild-test-inactivity:" + id.New()
		isolated := &isolatedGuildSchedRepo{
			ValkeyRepository: baseRepo,
			actor:            actor,
			logicalActor:     guild.InactivityCheckActorID,
		}
		t.Cleanup(func() {
			if _, err := isolated.CancelByActorID(context.Background(), actor); err != nil {
				t.Error(err)
			}
		})

		svc, err := guild.NewService(repo, guild.WithTransactionProvider(database.NewTransactionProvider(db)), guild.WithClock(func() time.Time { return now }))
		if err != nil {
			t.Fatal(err)
		}
		schedSvc := scheduling.NewService(isolated)
		handler := guild.NewInactivityCheckHandler(svc, guild.WithScheduler(schedSvc))

		// Seed overdue Pending + tomorrow Pending, then drop only overdue from the queue.
		overdueAct := core_scheduling.ScheduledAction{
			ID:          guild.DailyInactivityCheckActionID(midnight) + ":" + id.New(),
			ActionType:  guild.ActionTypeGuildInactivityCheck,
			ActorID:     guild.InactivityCheckActorID,
			ScheduledAt: midnight.Add(-time.Hour),
			ExecuteAt:   midnight,
			State:       core_scheduling.StatePending,
		}
		if err := isolated.Schedule(ctx, overdueAct); err != nil {
			t.Fatal(err)
		}
		if err := handler.Reconcile(ctx); err != nil {
			t.Fatal(err)
		}
		if err := vkClient.Do(ctx, vkClient.B().Zrem().Key("party2:scheduled:pending").Member(overdueAct.ID).Build()).Error(); err != nil {
			t.Fatal(err)
		}

		if err := handler.Reconcile(ctx); err != nil {
			t.Fatalf("reconcile with overdue and tomorrow: %v", err)
		}
		due, err := baseRepo.FetchDue(ctx, now, 200)
		if err != nil {
			t.Fatal(err)
		}
		restoredDue, ok := findDueByID(due, overdueAct.ID)
		if !ok {
			t.Fatalf("expected overdue inactivity action %q restored in FetchDue", overdueAct.ID)
		}

		worker := scheduling.NewWorker(isolated, time.Second, logging.Nop())
		worker.RegisterHandler(guild.ActionTypeGuildInactivityCheck, handler)
		restoredDue.ActorID = isolated.logicalActor
		worker.ProcessAction(ctx, restoredDue)

		if _, err := svc.Get(ctx, g.ID); err != guild.ErrGuildNotFound {
			t.Fatalf("expected inactive guild disbanded, got err=%v", err)
		}
		afterDelivery, err := isolated.FindPendingByActorID(ctx, guild.InactivityCheckActorID)
		if err != nil {
			t.Fatal(err)
		}
		if len(afterDelivery) != 1 || !afterDelivery[0].ExecuteAt.Equal(tomorrow) {
			t.Fatalf("expected only tomorrow reservation at %v, got %+v", tomorrow, afterDelivery)
		}
	})
}
