package database_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/testutil"
)

type activityFixture struct {
	t     *testing.T
	db    *sql.DB
	svc   *character.ActivityService
	clock atomic.Int64
}

func newActivityFixture(t *testing.T, db *sql.DB) *activityFixture {
	t.Helper()
	repo, err := database.NewActivityRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	f := &activityFixture{t: t, db: db}
	f.svc, err = character.NewActivityService(repo, database.NewTransactionProvider(db), func() time.Time { return time.Unix(f.clock.Load(), 0) })
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *activityFixture) character(name string) corecharacter.Character {
	f.t.Helper()
	c, err := database.CreateTestCharacter(f.t.Context(), f.db, name)
	if err != nil {
		f.t.Fatal(err)
	}
	return c
}

func (f *activityFixture) want(step, id string, want int64) {
	f.t.Helper()
	at, err := f.svc.LastSave(f.t.Context(), id)
	if err != nil {
		f.t.Fatal(err)
	}
	var got int64
	if !at.IsZero() {
		got = at.Unix()
	}
	if got != want {
		f.t.Fatalf("%s: last save = %d, want %d", step, got, want)
	}
}

func (f *activityFixture) money(id string) (money int) {
	f.t.Helper()
	if err := f.db.QueryRowContext(f.t.Context(), `SELECT money FROM characters WHERE id = ?`, id).Scan(&money); err != nil {
		f.t.Fatal(err)
	}
	return money
}

func TestGameplaySaveCommitsWithChanges(t *testing.T) {
	db := database.OpenTestDB(t)
	f := newActivityFixture(t, db)
	hero, peer := f.character("activity_hero"), f.character("activity_peer")
	database.RegisterCharacterCleanup(t, db, hero, peer)
	pay := func(ctx context.Context, money int) error {
		_, err := database.ExecutorFromContext(ctx, db).ExecContext(ctx, `UPDATE characters SET money = ? WHERE id IN (?, ?)`, money, hero.ID, peer.ID)
		return err
	}
	ctx := t.Context()

	f.clock.Store(1000)
	if err := database.RunInTx(ctx, db, func(ctx context.Context) error { return pay(ctx, 1) }); err != nil {
		t.Fatal(err)
	}
	f.want("write without a command", hero.ID, 0)

	refused := errors.New("refused")
	err := database.RunInTx(f.svc.Begin(ctx, hero.ID), db, func(ctx context.Context) error {
		if err := pay(ctx, 2); err != nil {
			return err
		}
		return refused
	})
	if !errors.Is(err, refused) || f.money(hero.ID) != 1 {
		t.Fatalf("rollback: %v, money %d", err, f.money(hero.ID))
	}
	f.want("rolled-back command", hero.ID, 0)

	// The save instant is read at commit, and nested transactions do not record early.
	err = database.RunInTx(f.svc.Begin(ctx, hero.ID), db, func(ctx context.Context) error {
		f.clock.Store(2000)
		return database.RunInTx(ctx, db, func(ctx context.Context) error { return pay(ctx, 3) })
	})
	if err != nil || f.money(hero.ID) != 3 {
		t.Fatalf("commit: %v", err)
	}
	f.want("committed command", hero.ID, 2000)
	f.want("passive recipient", peer.ID, 0)

	f.clock.Store(3000)
	command := f.svc.Begin(ctx, hero.ID)
	if err := pay(command, 4); err != nil || f.money(hero.ID) != 4 {
		t.Fatalf("standalone write: %v", err)
	}
	f.want("standalone write", hero.ID, 3000)
	f.clock.Store(3500)
	if err := f.svc.Save(command, hero.ID); err != nil {
		t.Fatal(err)
	}
	f.want("one save per command", hero.ID, 3000)

	f.clock.Store(1500)
	if err := f.svc.Save(ctx, hero.ID); err != nil {
		t.Fatal(err)
	}
	f.want("a late clock never moves it back", hero.ID, 3000)
	f.clock.Store(4000)
	for range 2 {
		if err := f.svc.Save(ctx, hero.ID); err != nil {
			t.Fatal(err)
		}
	}
	f.want("unchanged refresh", hero.ID, 4000)
}

// Recording must not wait for the characters row: it runs after locks that rank later.
func TestGameplaySaveTakesNoCharacterLock(t *testing.T) {
	db := database.OpenTestDB(t)
	f := newActivityFixture(t, db)
	hero := f.character("activity_lock")
	database.RegisterCharacterCleanup(t, db, hero)
	f.clock.Store(1000)
	if err := f.svc.Save(t.Context(), hero.ID); err != nil {
		t.Fatal(err)
	}
	err := database.RunInTx(t.Context(), db, func(tx context.Context) error {
		if _, err := database.ExecutorFromContext(tx, db).ExecContext(tx, `UPDATE characters SET money = money + 1 WHERE id = ?`, hero.ID); err != nil {
			return err
		}
		// The second pass repeats the instant, which changes no row.
		for range 2 {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			f.clock.Store(2000)
			if err := f.svc.Save(ctx, hero.ID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	f.want("save beside a character lock", hero.ID, 2000)
	// The sample was due both times, so its publication took no such lock either.
	var sampled int64
	if err := db.QueryRowContext(t.Context(), `SELECT recorded_at FROM character_presence_snapshots WHERE character_id = ? AND kind = 'sample'`, hero.ID).Scan(&sampled); err != nil || sampled != 2000 {
		t.Fatalf("sample beside a character lock: %d, %v", sampled, err)
	}
}

func TestGameplaySaveConcurrentCommands(t *testing.T) {
	db := database.OpenTestDB(t)
	f := newActivityFixture(t, db)
	hero := f.character("activity_race")
	database.RegisterCharacterCleanup(t, db, hero)
	var seconds, latest atomic.Int64
	repo, err := database.NewActivityRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	// Each command reads its own instant, so commits arrive out of clock order.
	res := testutil.RunConcurrentStressTest(t, testutil.GetStressConfig(), func(_, _ int) error {
		at := 1000 + seconds.Add(1)
		svc, err := character.NewActivityService(repo, database.NewTransactionProvider(db), func() time.Time { return time.Unix(at, 0) })
		if err != nil {
			return err
		}
		ctx := svc.Begin(t.Context(), hero.ID)
		if _, err := database.ExecutorFromContext(ctx, db).ExecContext(ctx, `UPDATE characters SET money = money + 1 WHERE id = ?`, hero.ID); err != nil {
			return err
		}
		for {
			seen := latest.Load()
			if at <= seen || latest.CompareAndSwap(seen, at) {
				return nil
			}
		}
	})
	if res.Failures != 0 {
		t.Fatalf("%d commands failed", res.Failures)
	}
	f.want("concurrent commands", hero.ID, latest.Load())
	if got := f.money(hero.ID) - hero.Money; int64(got) != res.Successes {
		t.Fatalf("money advanced %d for %d commands", got, res.Successes)
	}
}

func TestGameplaySaveFailureRollsBackChanges(t *testing.T) {
	// Without its table the save fails after the command's own write succeeded.
	db := database.CreateTestDatabase(t, "players", "characters", "character_depots")
	f := newActivityFixture(t, db)
	hero := f.character("activity_fail")
	ctx := f.svc.Begin(t.Context(), hero.ID)
	if _, err := database.ExecutorFromContext(ctx, db).ExecContext(ctx, `UPDATE characters SET money = 7 WHERE id = ?`, hero.ID); err == nil {
		t.Fatal("unrecorded save reported success")
	}
	if f.money(hero.ID) == 7 || character.PendingActivity(ctx) == nil {
		t.Fatal("unrecorded save kept the gameplay change")
	}
}

func TestGameplaySaveOfDeletedCharacter(t *testing.T) {
	db := database.OpenTestDB(t)
	f := newActivityFixture(t, db)
	hero := f.character("activity_deleted")
	database.RegisterCharacterCleanup(t, db, hero)
	f.clock.Store(1000)
	if err := f.svc.Save(t.Context(), hero.ID); err != nil {
		t.Fatal(err)
	}
	repo, err := database.NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Delete(t.Context(), hero.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Save(t.Context(), hero.ID); err != nil {
		t.Fatal(err)
	}
	var rows int
	if err := db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM character_activity WHERE character_id = ?`, hero.ID).Scan(&rows); err != nil || rows != 0 {
		t.Fatalf("activity rows after deletion: %d, %v", rows, err)
	}
}

func TestCharacterActivityMigrationBaseline(t *testing.T) {
	db := database.CreateTestDatabase(t, "players", "characters", "character_depots", "guilds", "guild_members", "character_profiles", "schema_migrations")
	f := newActivityFixture(t, db)
	hero := f.character("activity_old")
	apply := func(version string) {
		t.Helper()
		script, err := os.ReadFile(filepath.Join("..", "..", "migrations", version+".sql"))
		if err != nil {
			t.Fatal(err)
		}
		for statement := range strings.SplitSeq(string(script), ";") {
			if query := strings.TrimSpace(statement); query != "" {
				if _, err := db.ExecContext(t.Context(), query); err != nil {
					t.Fatalf("%s: %v", query, err)
				}
			}
		}
	}
	apply("169_character_activity")
	apply("170_presence_save_clock")
	var age int64
	var baseline bool
	if err := db.QueryRowContext(t.Context(), `SELECT UNIX_TIMESTAMP() - last_gameplay_at, is_baseline FROM character_activity WHERE character_id = ?`, hero.ID).Scan(&age, &baseline); err != nil {
		t.Fatal(err)
	}
	if !baseline || age < 0 || age > 600 {
		t.Fatalf("baseline=%t, age=%ds; want the rollout instant", baseline, age)
	}
	f.want("baseline is not an actual save", hero.ID, 0)

	saved := time.Now().Unix() + 60
	f.clock.Store(saved)
	if err := f.svc.Save(t.Context(), hero.ID); err != nil {
		t.Fatal(err)
	}
	apply("169_character_activity")
	f.want("first save replaces the baseline for good", hero.ID, saved)
}
