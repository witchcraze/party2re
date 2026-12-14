package guild_test

import (
	"context"
	"testing"
	"time"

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
	actor        string
	logicalActor string
}

func (r *isolatedGuildSchedRepo) Schedule(ctx context.Context, action core_scheduling.ScheduledAction) error {
	action.ActorID = r.storageActor(action.ActorID)
	return r.ValkeyRepository.Schedule(ctx, action)
}

func (r *isolatedGuildSchedRepo) Save(ctx context.Context, action core_scheduling.ScheduledAction) error {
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
	if actorID == "system" {
		return ""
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

func TestGuildHandlers_RealValkey_OverduePendingRepairAndDelivery_Integration(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	vkClient := testutil.OpenValkey(t)
	baseRepo := scheduling.NewValkeyRepository(vkClient)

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
