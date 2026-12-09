package database

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/witchcraze/party2re/internal/runhost"
)

func TestRunRemovedDispositionMigration(t *testing.T) {
	db := CreateTestDatabase(t, "schema_migrations", "runs", "run_recipients", "run_enrollments")
	repo, err := NewRunRepository[retentionRun](db)
	if err != nil {
		t.Fatal(err)
	}
	f := retentionFixture{t: t, db: db, repo: repo}
	ctx := t.Context()
	f.seed("live", true, nil, nil, 0)
	f.seed("disposed", false, hours(1), nil, 0)
	f.exec(`UPDATE runs SET state_json=? WHERE run_id='live'`, `{
		"id":"live", "encoding":1, "recipients":{
			"claimant":{"disposition": "dejon", "pending":{"gold":9}},
			"rejoin.player":{"disposition":"dejon", "pending":{"gold":7}},
			"watcher":{"disposition":"puppet"}
		}, "unrelated":{"disposition":"dejon"}
	}`)
	claimed := runhost.Earnings{Gold: 9, EXP: 4, Crystals: 2}
	rejoined := runhost.Earnings{Gold: 7}
	f.recipient("live", "claimant", runhost.Recipient{Disposition: "dejon", Pending: claimed})
	f.recipient("live", "rejoin.player", runhost.Recipient{Disposition: "dejon", Pending: rejoined})
	f.recipient("live", "watcher", runhost.Recipient{Disposition: "puppet"})
	f.recipient("disposed", "departed", runhost.Recipient{Disposition: "dejon", Pending: claimed})

	migration, err := os.ReadFile("../../migrations/165_run_removed_disposition.sql")
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := conn.Close(); err != nil {
			t.Error(err)
		}
	})
	for range 2 {
		for _, stmt := range strings.Split(string(migration), ";") {
			if query := strings.TrimSpace(stmt); query != "" {
				if _, err := conn.ExecContext(ctx, query); err != nil {
					t.Fatalf("apply migration: %v", err)
				}
			}
		}
	}

	run, err := repo.FindRun(ctx, "live")
	if err != nil || run == nil {
		t.Fatalf("live run: %+v, %v", run, err)
	}
	if p := run.Recipients["rejoin.player"]; p.Disposition != "removed" || p.Pending != rejoined || run.Recipients["claimant"].Disposition != "removed" || run.Recipients["watcher"].Disposition != "puppet" {
		t.Fatalf("migrated snapshot recipients: %+v", run.Recipients)
	}
	if n := f.count(`SELECT COUNT(*) FROM runs WHERE run_id='live' AND JSON_VALUE(state_json, '$.unrelated.disposition')='dejon'`); n != 1 {
		t.Fatal("migration changed a non-recipient snapshot field")
	}
	for _, actor := range []string{"claimant", "departed"} {
		rows, err := repo.FindRetainedEarnings(ctx, actor)
		if err != nil || len(rows) != 1 || rows[0].Recipient.Pending != claimed || rows[0].Recipient.Disposition != "removed" {
			t.Fatalf("claimable earnings for %s: %+v, %v", actor, rows, err)
		}
		if err := RunInTx(ctx, db, func(ctx context.Context) error {
			return repo.SaveRetainedRecipient(ctx, rows[0].RunID, actor, claimed, runhost.Recipient{Disposition: "removed", Applied: claimed})
		}); err != nil {
			t.Fatal(err)
		}
		if rows, err := repo.FindRetainedEarnings(ctx, actor); err != nil || len(rows) != 0 {
			t.Fatalf("earnings still claimable for %s: %+v, %v", actor, rows, err)
		}
	}
	if err := repo.WithRunForUpdate(ctx, "live", false, func(ctx context.Context) error {
		p, err := repo.JoinRun(ctx, "live", "rejoin.player", 0, runhost.Recipient{})
		if err == nil && (p.Disposition != "" || p.Pending != rejoined) {
			t.Errorf("rejoined recipient: %+v", p)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}
