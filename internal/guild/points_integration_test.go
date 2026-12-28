package guild_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/socialtest"
)

func TestDecayDailyGuildPoints_Integration(t *testing.T) {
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
	now := time.Date(2005, 1, 3, 0, 0, 0, 0, timer.JST)
	svc, err := guild.NewService(repo, socialtest.Guild(), guild.WithClock(func() time.Time { return now.UTC() }), guild.WithTransactionProvider(database.NewTransactionProvider(db)))
	if err != nil {
		t.Fatal(err)
	}
	decay := func() {
		t.Helper()
		if err := svc.DecayDailyGuildPoints(ctx); err != nil {
			t.Fatal(err)
		}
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

	// Separate services per call simulate multi-instance SQL contention on guild_point_decay_runs.
	stress := testutil.RunConcurrentStressTest(t, testutil.GetStressConfig(), func(int, int) error {
		peer, err := guild.NewService(repo, socialtest.Guild(), guild.WithClock(func() time.Time { return now.UTC() }), guild.WithTransactionProvider(database.NewTransactionProvider(db)))
		if err != nil {
			return err
		}
		return peer.DecayDailyGuildPoints(ctx)
	})
	if stress.Successes != stress.TotalOps || stress.Deadlocks != 0 {
		t.Fatalf("concurrent daily decay: %+v", stress)
	}
	committed := assertPointsAndListing(80)
	now = now.Add(24*time.Hour - time.Second)
	decay()
	if got := assertPointsAndListing(80); !reflect.DeepEqual(got, committed) {
		t.Fatalf("a committed date republished the listing: got %+v, want %+v", got, committed)
	}

	// The next JST date fails at its last write, then recovers on a later run of the same date.
	now = now.Add(time.Second)
	if _, err := db.ExecContext(ctx, `CREATE TRIGGER fail_guild_snapshot_write BEFORE INSERT ON guild_list_snapshot
		FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'injected snapshot failure'`); err != nil {
		t.Fatal(err)
	}
	if err := svc.DecayDailyGuildPoints(ctx); err == nil {
		t.Fatal("expected snapshot write failure")
	}
	if got := assertPointsAndListing(80); !reflect.DeepEqual(got, committed) {
		t.Fatalf("a failed run changed the listing: got %+v, want %+v", got, committed)
	}
	if _, err := db.ExecContext(ctx, "DROP TRIGGER fail_guild_snapshot_write"); err != nil {
		t.Fatal(err)
	}
	now = now.Add(12 * time.Hour)
	decay()
	decay()
	assertPointsAndListing(64)

	// Dates missed by an outage are not made up.
	now = now.AddDate(0, 0, 3)
	decay()
	decay()
	assertPointsAndListing(51)
}
