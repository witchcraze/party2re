package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/runhost"
)

type retentionRun struct{ runhost.State }

func (r *retentionRun) Host() *runhost.State { return &r.State }

type retentionFixture struct {
	t    *testing.T
	db   *sql.DB
	repo *RunRepository[retentionRun, *retentionRun]
}

// seed writes a run row; state marks it live, a nil age leaves disposed_at NULL.
func (f retentionFixture) seed(id string, live bool, age *time.Duration, slot any, receipts int) {
	f.t.Helper()
	var state, disposed any
	if live {
		state = `{"id":"` + id + `","encoding":1}`
	}
	if age != nil {
		disposed = time.Now().UTC().Add(-*age)
	}
	f.exec(`INSERT INTO runs (run_id,version,admission_json,state_json,slot,disposed_at) VALUES (?,1,'{}',?,?,?)`, id, state, slot, disposed)
	for i := range receipts {
		f.exec(`INSERT INTO run_receipts (run_id,command_id,actor_id,player_id,receipt_json) VALUES (?,?,'a','p','{}')`, id, string(rune('a'+i)))
	}
}

func (f retentionFixture) recipient(run, actor string, p runhost.Recipient) {
	f.t.Helper()
	data, err := json.Marshal(p)
	if err != nil {
		f.t.Fatal(err)
	}
	var until any
	if !p.PenaltyUntil.IsZero() {
		until = p.PenaltyUntil
	}
	f.exec(`INSERT INTO run_recipients (run_id,character_id,roster_order,disposition,penalty_until,recipient_json) VALUES (?,?,0,?,?,?)`, run, actor, p.Disposition, until, data)
}

func (f retentionFixture) exec(query string, args ...any) {
	f.t.Helper()
	if _, err := f.db.Exec(query, args...); err != nil {
		f.t.Fatal(err)
	}
}

func (f retentionFixture) count(query string, args ...any) int {
	f.t.Helper()
	var n int
	if err := f.db.QueryRow(query, args...).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

func (f retentionFixture) retire(limit int) {
	f.t.Helper()
	if err := f.repo.RetireDisposedRuns(context.Background(), 24*time.Hour, limit); err != nil {
		f.t.Fatal(err)
	}
}

func (f retentionFixture) claim(run, actor string, credited runhost.Earnings) error {
	return RunInTx(context.Background(), f.db, func(ctx context.Context) error {
		return f.repo.SaveRetainedRecipient(ctx, run, actor, credited, runhost.Recipient{Disposition: "timeout", Applied: credited})
	})
}

func hours(h int) *time.Duration { d := time.Duration(h) * time.Hour; return &d }

// Retirement deletes rows across the shared tables, so it runs on a dedicated DB.
func TestRetireDisposedRuns(t *testing.T) {
	db := CreateTestDatabase(t, "runs", "run_receipts", "run_recipients", "run_enrollments")
	repo, err := NewRunRepository[retentionRun](db)
	if err != nil {
		t.Fatal(err)
	}
	f := retentionFixture{t: t, db: db, repo: repo}
	ctx := context.Background()
	unpaid := runhost.Recipient{Disposition: "timeout", Pending: runhost.Earnings{Gold: 5}}

	f.seed("old", false, hours(25), nil, 2)
	f.recipient("old", "paid", runhost.Recipient{Disposition: "exit", Applied: runhost.Earnings{Gold: 3}})
	f.recipient("old", "earned", unpaid)
	f.recipient("old", "asleep", runhost.Recipient{Disposition: "timeout", PenaltyUntil: time.Now().UTC().Add(time.Hour)})
	f.seed("recent", false, hours(23), nil, 1)
	f.recipient("recent", "earned", unpaid)
	f.seed("live", true, nil, nil, 1)
	f.exec(`INSERT INTO run_enrollments (character_id,run_id) VALUES ('member','live')`)
	f.seed("retained", true, nil, "slot", 1)
	f.seed("pending", false, hours(25), nil, 1)
	f.exec(`INSERT INTO run_enrollments (character_id,run_id) VALUES ('sleeper','pending')`)
	f.seed("solo", false, hours(25), nil, 1)
	f.recipient("solo", "keeper", runhost.Recipient{Disposition: "timeout", Pending: runhost.Earnings{Gold: 7}})
	f.seed("legacy", false, nil, nil, 0)
	f.recipient("legacy", "paid", runhost.Recipient{Disposition: "exit"})

	// The migration backfills only disposed rows, which then age out like new ones.
	migration, err := os.ReadFile("../../migrations/161_run_retirement.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range strings.Split(string(migration), ";") {
		if s := strings.TrimSpace(stmt); strings.HasPrefix(s, "UPDATE runs") {
			f.exec(s)
		}
	}
	if n := f.count(`SELECT COUNT(*) FROM runs WHERE disposed_at IS NOT NULL AND run_id IN ('legacy','live','retained')`); n != 1 {
		t.Fatalf("backfilled rows = %d, want only legacy", n)
	}

	if r, err := repo.FindRunReceipt(ctx, "old", "a"); err != nil || r == nil {
		t.Fatalf("receipt before retirement = %v %v", r, err)
	}
	f.retire(100)

	if r, err := repo.FindRunReceipt(ctx, "old", "a"); err != nil || r != nil {
		t.Fatalf("retired receipt = %v %v", r, err)
	}
	if a, err := repo.FindAdmission(ctx, "old"); err != nil || a != nil {
		t.Fatalf("retired admission = %v %v", a, err)
	}
	if n := f.count(`SELECT COUNT(*) FROM run_recipients WHERE run_id='old'`); n != 2 {
		t.Fatalf("old recipients = %d, want unpaid and penalized rows", n)
	}
	if n := f.count(`SELECT COUNT(*) FROM run_recipients WHERE run_id='old' AND character_id='paid'`); n != 0 {
		t.Fatal("paid recipient survived retirement")
	}
	for _, id := range []string{"recent", "live", "retained", "pending", "legacy"} {
		if n := f.count(`SELECT COUNT(*) FROM runs WHERE run_id=?`, id); n != 1 {
			t.Fatalf("%s retired", id)
		}
	}
	if n := f.count(`SELECT COUNT(*) FROM run_receipts WHERE run_id IN ('recent','live','retained','pending')`); n != 4 {
		t.Fatalf("untouched receipts = %d, want 4", n)
	}

	// Unpaid stock outlives its run and is paid once, which deletes the row.
	found, err := repo.FindRetainedEarnings(ctx, "earned")
	if err != nil || len(found) != 2 || found[0].Recipient.Pending.Gold+found[1].Recipient.Pending.Gold != 10 {
		t.Fatalf("retained earnings = %+v %v", found, err)
	}
	if err := f.claim("old", "earned", unpaid.Pending); err != nil {
		t.Fatal(err)
	}
	if err := f.claim("old", "earned", unpaid.Pending); !errors.Is(err, runhost.ErrConflict) {
		t.Fatalf("second claim = %v, want ErrConflict", err)
	}
	if n := f.count(`SELECT COUNT(*) FROM run_recipients WHERE run_id='old' AND character_id='earned'`); n != 0 {
		t.Fatal("claimed row of a retired run survived")
	}
	// A claim before retirement rewrites the row; retirement then removes it.
	if err := f.claim("recent", "earned", unpaid.Pending); err != nil {
		t.Fatal(err)
	}
	if n := f.count(`SELECT COUNT(*) FROM run_recipients WHERE run_id='recent' AND character_id='earned'`); n != 1 {
		t.Fatal("claim on a live ledger deleted its row")
	}

	// A solo start reusing the retired run's key carries the surviving unpaid row over.
	start := &runhost.State{ID: "solo", Roster: []string{"keeper"}, Recipients: map[string]runhost.Recipient{"keeper": {PlayerID: "p", Pending: runhost.Earnings{Gold: 2}}}}
	if err := repo.WithRunForUpdate(ctx, "solo", true, func(ctx context.Context) error { return repo.EnrollRun(ctx, start) }); err != nil {
		t.Fatal(err)
	}
	if got := start.Recipients["keeper"].Pending.Gold; got != 9 {
		t.Fatalf("carried pending gold = %d, want 9", got)
	}
	if n := f.count(`SELECT COUNT(*) FROM run_recipients WHERE run_id='solo' AND character_id='keeper' AND disposition='' AND JSON_EXTRACT(recipient_json,'$.pending.gold')=9`); n != 1 {
		t.Fatal("ledger row was not replaced with the carried recipient")
	}
	if found, err := repo.FindRetainedEarnings(ctx, "keeper"); err != nil || len(found) != 0 {
		t.Fatalf("carried row still claimable: %+v %v", found, err)
	}

	// Each call deletes at most limit receipts and finishes the batch on a later tick.
	f.exec(`UPDATE runs SET disposed_at=UTC_TIMESTAMP(6) - INTERVAL 25 HOUR WHERE run_id IN ('recent','legacy')`)
	f.seed("bulk", false, hours(26), nil, 3)
	f.retire(2)
	if n := f.count(`SELECT COUNT(*) FROM run_receipts WHERE run_id IN ('bulk','recent')`); n != 2 {
		t.Fatalf("receipts after a bounded call = %d, want 2", n)
	}
	if n := f.count(`SELECT COUNT(*) FROM runs WHERE run_id IN ('bulk','legacy')`); n != 2 {
		t.Fatalf("runs retired before their receipts: %d left", n)
	}
	f.retire(2)
	f.retire(2)
	if n := f.count(`SELECT COUNT(*) FROM runs WHERE run_id IN ('bulk','legacy','recent')`) + f.count(`SELECT COUNT(*) FROM run_recipients WHERE run_id IN ('legacy','recent')`); n != 0 {
		t.Fatalf("rows left after draining = %d", n)
	}
}

// A sweep that read a candidate before another sweep retired it and a start reused
// its ID must not retire the new live run once it gets the lock.
func TestRetireDisposedRunsRechecksReusedRunID(t *testing.T) {
	db := CreateTestDatabase(t, "runs", "run_receipts", "run_recipients", "run_enrollments")
	repo, err := NewRunRepository[retentionRun](db)
	if err != nil {
		t.Fatal(err)
	}
	f := retentionFixture{t: t, db: db, repo: repo}
	f.seed("reused", false, hours(25), nil, 1)
	outer, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	started, done := make(chan int64, 1), make(chan error, 1)

	// The blocker stands in for the other sweep's retirement and the reusing start.
	err = RunInTx(outer, db, func(ctx context.Context) error {
		tx := TxFromContext(ctx)
		var blocking int64
		var locked string
		if err := tx.QueryRowContext(ctx, `SELECT run_id FROM runs WHERE run_id='reused' FOR UPDATE`).Scan(&locked); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, `SELECT CONNECTION_ID()`).Scan(&blocking); err != nil {
			return err
		}
		go func() {
			done <- RunInTx(outer, db, func(ctx context.Context) error {
				var waiting int64
				err := TxFromContext(ctx).QueryRowContext(ctx, `SELECT CONNECTION_ID()`).Scan(&waiting)
				started <- waiting
				if err != nil {
					return err
				}
				return repo.RetireDisposedRuns(ctx, 24*time.Hour, 100)
			})
		}()
		waiting := <-started
		for n := 0; n == 0; {
			if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.INNODB_LOCK_WAITS w
JOIN information_schema.INNODB_TRX r ON r.trx_id=w.requesting_trx_id JOIN information_schema.INNODB_TRX b ON b.trx_id=w.blocking_trx_id
WHERE r.trx_mysql_thread_id=? AND b.trx_mysql_thread_id=?`, waiting, blocking).Scan(&n); err != nil {
				return err
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(200 * time.Millisecond): // InnoDB refreshes its I_S lock snapshot only between reads >100ms apart
			}
		}
		for _, q := range []string{
			`DELETE FROM run_receipts WHERE run_id='reused'`,
			`DELETE FROM runs WHERE run_id='reused'`,
			`INSERT INTO runs (run_id,version,admission_json,state_json) VALUES ('reused',1,'{}','{}')`,
			`INSERT INTO run_receipts (run_id,command_id,actor_id,player_id,receipt_json) VALUES ('reused','enroll','a','p','{}')`,
			`INSERT INTO run_enrollments (character_id,run_id) VALUES ('starter','reused')`,
		} {
			if _, err := tx.ExecContext(ctx, q); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if n := f.count(`SELECT COUNT(*) FROM runs WHERE run_id='reused' AND state_json IS NOT NULL`) + f.count(`SELECT COUNT(*) FROM run_receipts WHERE run_id='reused'`); n != 2 {
		t.Fatalf("live run rows left = %d, want run and receipt", n)
	}
}

func TestCharacterDeletionRemovesRunRecipients(t *testing.T) {
	db := OpenTestDB(t)
	ctx := context.Background()
	c, err := CreateTestCharacterWithFunds(ctx, db, id.New()[:8], 0)
	if err != nil {
		t.Fatal(err)
	}
	run := id.New()
	if _, err := db.ExecContext(ctx, `INSERT INTO run_recipients (run_id,character_id,roster_order,recipient_json) VALUES (?,?,0,'{}')`, run, c.ID); err != nil {
		t.Fatal(err)
	}
	repo, err := NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Delete(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM run_recipients WHERE run_id=?`, run).Scan(&n); err != nil || n != 0 {
		t.Fatalf("recipient rows after deletion = %d %v", n, err)
	}
}
