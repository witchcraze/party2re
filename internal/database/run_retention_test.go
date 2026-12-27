package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/runhost"
)

type retentionRun struct{ runhost.State }

func (r *retentionRun) Host() *runhost.State { return &r.State }

var runRetentionTables = []string{"runs", "run_receipts", "run_recipients", "run_enrollments", "characters",
	"replay_scene_sources", "replay_scenes", "replay_archive_copies", "replay_latest_slots"}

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
	db := CreateTestDatabase(t, runRetentionTables...)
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
	experience := runhost.Earnings{EXP: 4}
	crystals := runhost.Earnings{Crystals: 6}
	f.recipient("old", "exp", runhost.Recipient{Disposition: "timeout", Pending: experience})
	f.recipient("old", "crystals", runhost.Recipient{Disposition: "timeout", Pending: crystals})
	f.recipient("old", "zero", runhost.Recipient{Disposition: "timeout"})
	f.exec(`INSERT INTO run_recipients (run_id,character_id,roster_order,disposition,recipient_json) VALUES ('old','missing',0,'timeout','{}')`)
	f.seed("asleep", false, hours(25), nil, 1)
	f.recipient("asleep", "asleep", runhost.Recipient{Disposition: "timeout", PenaltyUntil: time.Now().UTC().Add(time.Hour)})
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
	if n := f.count(`SELECT COUNT(*) FROM run_recipients WHERE run_id='old'`); n != 3 {
		t.Fatalf("old recipients = %d, want three unpaid rows", n)
	}
	if n := f.count(`SELECT COUNT(*) FROM run_recipients WHERE run_id='old' AND character_id IN ('paid','missing','zero')`); n != 0 {
		t.Fatalf("rows without pending earnings after retirement = %d, want 0", n)
	}
	for actor, want := range map[string]runhost.Earnings{"exp": experience, "crystals": crystals} {
		found, err := repo.FindRetainedEarnings(ctx, actor)
		if err != nil || len(found) != 1 || found[0].RunID != "old" || found[0].Recipient.Pending != want {
			t.Fatalf("retired earnings for %s = %+v, %v, want %v", actor, found, err, want)
		}
	}
	for _, id := range []string{"asleep", "recent", "live", "retained", "pending", "legacy"} {
		if n := f.count(`SELECT COUNT(*) FROM runs WHERE run_id=?`, id); n != 1 {
			t.Fatalf("%s retired", id)
		}
	}
	if n := f.count(`SELECT COUNT(*) FROM run_receipts WHERE run_id IN ('asleep','recent','live','retained','pending')`); n != 5 {
		t.Fatalf("untouched receipts = %d, want 5", n)
	}

	// Once its penalty ends, the run retires with its recipient rows.
	f.exec(`UPDATE run_recipients SET penalty_until=UTC_TIMESTAMP(6) - INTERVAL 1 SECOND WHERE run_id='asleep'`)
	f.retire(100)
	if n := f.count(`SELECT COUNT(*) FROM runs WHERE run_id='asleep'`) + f.count(`SELECT COUNT(*) FROM run_recipients WHERE run_id='asleep'`); n != 0 {
		t.Fatalf("rows after the penalty = %d, want 0", n)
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
	db := CreateTestDatabase(t, runRetentionTables...)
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
	RegisterCharacterCleanup(t, db, c)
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

func TestRetireUnadmittedCoordinationRows(t *testing.T) {
	db := CreateTestDatabase(t, runRetentionTables...)
	repo, err := NewRunRepository[retentionRun](db)
	if err != nil {
		t.Fatal(err)
	}
	f := retentionFixture{t: t, db: db, repo: repo}
	ctx := context.Background()

	// WithRunForUpdate(create=true) stamps disposed_at on creation; OpenRun clears it.
	if err := repo.WithRunForUpdate(ctx, "opened", true, func(ctx context.Context) error {
		var stamped sql.NullTime
		if err := TxFromContext(ctx).QueryRowContext(ctx, `SELECT disposed_at FROM runs WHERE run_id='opened'`).Scan(&stamped); err != nil || !stamped.Valid {
			t.Fatalf("WithRunForUpdate disposed_at = %+v %v", stamped, err)
		}
		return repo.OpenRun(ctx, retentionRun{State: runhost.State{ID: "opened", Version: 1, Encoding: 1, Kind: "normal", LastActivity: time.Now().UTC()}}, "slot-open")
	}); err != nil {
		t.Fatal(err)
	}
	var openedDisposed sql.NullTime
	if err := db.QueryRowContext(ctx, `SELECT disposed_at FROM runs WHERE run_id='opened'`).Scan(&openedDisposed); err != nil || openedDisposed.Valid {
		t.Fatalf("OpenRun left disposed_at = %+v %v", openedDisposed, err)
	}

	// Admitting SaveRun also clears disposed_at.
	if err := repo.WithRunForUpdate(ctx, "admitted", true, func(ctx context.Context) error {
		return repo.SaveRun(ctx, retentionRun{State: runhost.State{ID: "admitted", Version: 1, Encoding: 1, Kind: "normal", Roster: []string{"m1"}, LastActivity: time.Now().UTC()}}, 0)
	}); err != nil {
		t.Fatal(err)
	}
	var admittedDisposed sql.NullTime
	if err := db.QueryRowContext(ctx, `SELECT disposed_at FROM runs WHERE run_id='admitted'`).Scan(&admittedDisposed); err != nil || admittedDisposed.Valid {
		t.Fatalf("SaveRun left disposed_at = %+v %v", admittedDisposed, err)
	}

	// Seed unadmitted coordination rows inside/outside the 24h window and an unbackfilled legacy empty row.
	if err := repo.WithRunForUpdate(ctx, "coord-young", true, func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
	f.exec(`INSERT INTO runs (run_id,disposed_at) VALUES ('coord-old', UTC_TIMESTAMP(6) - INTERVAL 25 HOUR)`)
	f.exec(`INSERT INTO runs (run_id,disposed_at) VALUES ('coord-backfill', NULL)`)

	migration, err := os.ReadFile("../../migrations/164_run_idle_sweep_and_coordination_retirement.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range strings.Split(string(migration), ";") {
		if s := strings.TrimSpace(stmt); strings.HasPrefix(s, "UPDATE runs") {
			f.exec(s)
		}
	}
	var backfilled sql.NullTime
	if err := db.QueryRowContext(ctx, `SELECT disposed_at FROM runs WHERE run_id='coord-backfill'`).Scan(&backfilled); err != nil || !backfilled.Valid {
		t.Fatalf("backfill disposed_at = %+v %v", backfilled, err)
	}
	if n := f.count(`SELECT COUNT(*) FROM runs WHERE disposed_at IS NOT NULL AND run_id IN ('opened','admitted')`); n != 0 {
		t.Fatalf("backfill touched %d live rows", n)
	}

	f.retire(100)
	if n := f.count(`SELECT COUNT(*) FROM runs WHERE run_id='coord-old'`); n != 0 {
		t.Fatal("old unadmitted coordination row survived retirement")
	}
	for _, id := range []string{"coord-young", "coord-backfill", "opened", "admitted"} {
		if n := f.count(`SELECT COUNT(*) FROM runs WHERE run_id=?`, id); n != 1 {
			t.Fatalf("%s unexpectedly retired", id)
		}
	}
}

func TestListIdleCandidates(t *testing.T) {
	db := CreateTestDatabase(t, runRetentionTables...)
	repo, err := NewRunRepository[retentionRun](db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	cutoff := time.Date(2026, 3, 1, 1, 0, 0, 500, time.UTC) // includes 500ns to verify sub-microsecond accuracy

	insertState := func(id string, st runhost.State) {
		t.Helper()
		raw, err := json.Marshal(st)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO runs (run_id,version,admission_json,state_json) VALUES (?,1,'{}',?)`, id, raw); err != nil {
			t.Fatal(err)
		}
	}

	// Many recently active runs stay untouched and unreturned.
	for i := range 60 {
		insertState(fmt.Sprintf("active-%02d", i), runhost.State{
			ID: fmt.Sprintf("active-%02d", i), Kind: "normal", Roster: []string{"m"}, LastActivity: cutoff.Add(time.Minute),
		})
	}
	// Exact cutoff boundary is NOT overdue (LastActivity.Before(cutoff) is false).
	insertState("due-boundary", runhost.State{
		ID: "due-boundary", Kind: "normal", Roster: []string{"m"}, LastActivity: cutoff,
	})
	// 1ns before cutoff IS overdue.
	insertState("due-member-1ns", runhost.State{
		ID: "due-member-1ns", Kind: "normal", Roster: []string{"m"}, LastActivity: cutoff.Add(-time.Nanosecond),
	})
	// Pending timed-out run with members is included even if last_activity is recent.
	insertState("due-timed-out", runhost.State{
		ID: "due-timed-out", Kind: "normal", Roster: []string{"m"}, TimedOut: true, LastActivity: cutoff.Add(10 * time.Minute),
	})
	// Retained empty room overdue (roster omitted/nil in JSON).
	insertState("due-retained", runhost.State{
		ID: "due-retained", Kind: "normal", Retained: true, LastActivity: cutoff.Add(-time.Minute),
	})
	// Non-retained empty room, other kind, disposed row, and empty coordination row are excluded.
	insertState("empty-unretained", runhost.State{
		ID: "empty-unretained", Kind: "normal", Roster: []string{}, LastActivity: cutoff.Add(-time.Minute),
	})
	insertState("other-kind", runhost.State{
		ID: "other-kind", Kind: "boss", Roster: []string{"m"}, LastActivity: cutoff.Add(-time.Minute),
	})
	if _, err := db.ExecContext(ctx, `INSERT INTO runs (run_id,version,admission_json,state_json,disposed_at) VALUES ('disposed',1,'{}',NULL,UTC_TIMESTAMP(6))`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO runs (run_id,disposed_at) VALUES ('empty-coord',UTC_TIMESTAMP(6))`); err != nil {
		t.Fatal(err)
	}

	page1, err := repo.ListIdleCandidates(ctx, "normal", cutoff, "", 2)
	if err != nil {
		t.Fatal(err)
	}
	want1 := []runhost.IdleCandidate{
		{ID: "due-timed-out", Cursor: formatIdleCursor(true, cutoff.Add(10*time.Minute).UTC().Format(idleCutoffLayout), "due-timed-out"), HasMembers: true},
		{ID: "due-retained", Cursor: formatIdleCursor(false, cutoff.Add(-time.Minute).UTC().Format(idleCutoffLayout), "due-retained"), Retained: true},
	}
	if !slices.Equal(page1, want1) {
		t.Fatalf("page1 = %+v, want %+v", page1, want1)
	}

	page2, err := repo.ListIdleCandidates(ctx, "normal", cutoff, page1[len(page1)-1].Cursor, 2)
	if err != nil {
		t.Fatal(err)
	}
	want2 := []runhost.IdleCandidate{
		{ID: "due-member-1ns", Cursor: formatIdleCursor(false, cutoff.Add(-time.Nanosecond).UTC().Format(idleCutoffLayout), "due-member-1ns"), HasMembers: true},
	}
	if !slices.Equal(page2, want2) {
		t.Fatalf("page2 = %+v, want %+v", page2, want2)
	}

	// Confirm both phase-1 and phase-0 queries stream from the covering index without filesort.
	for _, tc := range []struct {
		name  string
		query string
		args  []any
	}{
		{
			name:  "phase1",
			query: `EXPLAIN SELECT run_id, COALESCE(last_activity_utc, ''), has_members, retained FROM runs WHERE run_kind=? AND timed_out=1 AND has_members=1 ORDER BY last_activity_utc, run_id LIMIT ?`,
			args:  []any{"normal", 50},
		},
		{
			name:  "phase0",
			query: `EXPLAIN SELECT run_id, last_activity_utc, has_members, retained FROM runs WHERE run_kind=? AND timed_out=0 AND last_activity_utc<? AND (last_activity_utc, run_id) > (?, ?) AND (has_members=1 OR retained=1) ORDER BY last_activity_utc, run_id LIMIT ?`,
			args:  []any{"normal", cutoff.UTC().Format(idleCutoffLayout), cutoff.Add(-time.Minute).UTC().Format(idleCutoffLayout), "due-retained", 50},
		},
	} {
		rows, err := db.QueryContext(ctx, tc.query, tc.args...)
		if err != nil {
			t.Fatal(err)
		}
		cols, _ := rows.Columns()
		idxCol := slices.Index(cols, "key")
		extraCol := slices.Index(cols, "Extra")
		scan := make([]sql.NullString, len(cols))
		dest := make([]any, len(cols))
		for i := range scan {
			dest[i] = &scan[i]
		}
		if !rows.Next() {
			rows.Close()
			t.Fatalf("%s: no EXPLAIN row", tc.name)
		}
		if err := rows.Scan(dest...); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		rows.Close()
		if scan[idxCol].String != "idx_runs_live_idle" || !strings.Contains(scan[extraCol].String, "Using index") || strings.Contains(scan[extraCol].String, "Using filesort") {
			t.Fatalf("%s: unexpected plan key=%q extra=%q", tc.name, scan[idxCol].String, scan[extraCol].String)
		}
	}
}

func TestSoloStartKeyLookupMigrationAndReuse(t *testing.T) {
	db := CreateTestDatabase(t, runRetentionTables...)
	repo, err := NewRunRepository[retentionRun](db)
	if err != nil {
		t.Fatal(err)
	}
	f := retentionFixture{t: t, db: db, repo: repo}
	ctx := context.Background()

	// Seed pre-migration solo and party rows with NULL start_key.
	f.exec(`INSERT INTO runs (run_id,version,admission_json,state_json,disposed_at) VALUES ('pre-solo',1,'{"generation":"solo:c1:k1"}',NULL,UTC_TIMESTAMP(6))`)
	f.exec(`INSERT INTO runs (run_id,version,admission_json,state_json,disposed_at) VALUES ('pre-party',1,'{"generation":"party:p1"}',NULL,UTC_TIMESTAMP(6))`)

	// Run migration 171 UPDATE backfill; only solo rows are backfilled.
	migration, err := os.ReadFile("../../migrations/171_run_solo_start_key.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range strings.Split(string(migration), ";") {
		if s := strings.TrimSpace(stmt); strings.HasPrefix(s, "UPDATE runs") {
			f.exec(s)
		}
	}
	if n := f.count(`SELECT COUNT(*) FROM runs WHERE run_id='pre-solo' AND start_key='pre-solo'`); n != 1 {
		t.Fatalf("pre-solo start_key not backfilled")
	}
	if n := f.count(`SELECT COUNT(*) FROM runs WHERE run_id='pre-party' AND start_key IS NULL`); n != 1 {
		t.Fatalf("pre-party start_key should stay NULL")
	}

	// Concurrent WithSoloStartForUpdate on the same startKey serializes and shares the winner's run ID.
	const startKey = "pre-party" // A party run ID is not a solo start key.
	if got, err := repo.FindStartKey(ctx, startKey); err != nil || got != "" {
		t.Fatalf("party run matched solo key: %q, %v", got, err)
	}
	gotIDs := make([]string, 2)
	errs := make([]error, 2)
	ready := make(chan struct{})
	done := make(chan int, 2)
	for i := range 2 {
		go func(idx int) {
			<-ready
			errs[idx] = repo.WithSoloStartForUpdate(ctx, startKey, fmt.Sprintf("run-concurrent-%d", idx), func(_ context.Context, runID string) error {
				gotIDs[idx] = runID
				return nil
			})
			done <- idx
		}(i)
	}
	close(ready)
	<-done
	<-done
	if errs[0] != nil || errs[1] != nil || gotIDs[0] == "" || gotIDs[0] != gotIDs[1] {
		t.Fatalf("concurrent WithSoloStartForUpdate: ids=%v errs=%v", gotIDs, errs)
	}
	firstRunID := gotIDs[0]
	if mapped, err := repo.FindStartKey(ctx, startKey); err != nil || mapped != firstRunID {
		t.Fatalf("FindStartKey(%q) = %q, %v; want %q", startKey, mapped, err, firstRunID)
	}

	// Retiring firstRunID frees startKey while preserving unpaid stock, and reuse gets a new run ID.
	unpaid := runhost.Recipient{Disposition: "timeout", Pending: runhost.Earnings{Gold: 7}}
	f.recipient(firstRunID, "keeper", unpaid)
	f.exec(`INSERT INTO run_receipts (run_id,command_id,actor_id,player_id,receipt_json) VALUES (?,'enroll','keeper','p','{}')`, firstRunID)
	f.exec(`UPDATE runs SET disposed_at=UTC_TIMESTAMP(6) - INTERVAL 25 HOUR WHERE run_id=?`, firstRunID)
	f.retire(100)

	if mapped, err := repo.FindStartKey(ctx, startKey); err != nil || mapped != "" {
		t.Fatalf("FindStartKey after retirement = %q, %v; want empty", mapped, err)
	}
	var secondRunID string
	if err := repo.WithSoloStartForUpdate(ctx, startKey, "run-reused-2", func(_ context.Context, runID string) error {
		secondRunID = runID
		return nil
	}); err != nil || secondRunID != "run-reused-2" || secondRunID == firstRunID {
		t.Fatalf("reused WithSoloStartForUpdate = %q, %v", secondRunID, err)
	}
	// Surviving unpaid row from firstRunID stays claimable exactly once without colliding with secondRunID.
	if err := f.claim(firstRunID, "keeper", unpaid.Pending); err != nil {
		t.Fatalf("claim surviving unpaid row: %v", err)
	}
	if err := f.claim(firstRunID, "keeper", unpaid.Pending); !errors.Is(err, runhost.ErrConflict) {
		t.Fatalf("second claim = %v, want ErrConflict", err)
	}
}

func TestWaitingLobbyTimeoutMarkerAndRetention(t *testing.T) {
	db := CreateTestDatabase(t, runRetentionTables...)
	repo, err := NewRunRepository[retentionRun](db)
	if err != nil {
		t.Fatal(err)
	}
	f := retentionFixture{t: t, db: db, repo: repo}
	ctx := context.Background()

	// Seed an unadmitted coordination row already past 24h retention (e.g., a long-lived waiting lobby).
	f.exec(`INSERT INTO runs (run_id,disposed_at) VALUES ('lobby-old', UTC_TIMESTAMP(6) - INTERVAL 25 HOUR)`)
	if timedOut, err := repo.IsLobbyTimedOut(ctx, "lobby-old"); err != nil || timedOut {
		t.Fatalf("initial IsLobbyTimedOut = %v, %v; want false", timedOut, err)
	}

	// Marking timeout commits the marker and refreshes disposed_at so retention outlives the frozen Valkey lobby.
	if err := repo.WithRunForUpdate(ctx, "lobby-old", true, func(ctx context.Context) error {
		return repo.MarkLobbyTimedOut(ctx, "lobby-old")
	}); err != nil {
		t.Fatalf("MarkLobbyTimedOut: %v", err)
	}
	if timedOut, err := repo.IsLobbyTimedOut(ctx, "lobby-old"); err != nil || !timedOut {
		t.Fatalf("IsLobbyTimedOut after mark = %v, %v; want true", timedOut, err)
	}
	f.retire(100)
	if n := f.count(`SELECT COUNT(*) FROM runs WHERE run_id='lobby-old'`); n != 1 {
		t.Fatal("timed-out lobby marker was retired before its refreshed retention window elapsed")
	}

	// A timed-out coordination row cannot be marked twice or admitted into a run.
	if err := repo.WithRunForUpdate(ctx, "lobby-old", true, func(ctx context.Context) error {
		if err := repo.MarkLobbyTimedOut(ctx, "lobby-old"); !errors.Is(err, runhost.ErrConflict) {
			t.Fatalf("second MarkLobbyTimedOut = %v, want ErrConflict", err)
		}
		if err := repo.SaveRun(ctx, retentionRun{State: runhost.State{ID: "lobby-old", Version: 1, Encoding: 1, Kind: "normal", Roster: []string{"m1"}, LastActivity: time.Now().UTC()}}, 0); !errors.Is(err, runhost.ErrConflict) {
			t.Fatalf("SaveRun on timed-out lobby = %v, want ErrConflict", err)
		}
		if err := repo.OpenRun(ctx, retentionRun{State: runhost.State{ID: "lobby-old", Version: 1, Encoding: 1, Kind: "normal", LastActivity: time.Now().UTC()}}, "slot-timed-out"); !errors.Is(err, runhost.ErrConflict) {
			t.Fatalf("OpenRun on timed-out lobby = %v, want ErrConflict", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Once aged past 24h after settlement, RetireDisposedRuns cleans up the row.
	f.exec(`UPDATE runs SET disposed_at=UTC_TIMESTAMP(6) - INTERVAL 25 HOUR WHERE run_id='lobby-old'`)
	f.retire(100)
	if n := f.count(`SELECT COUNT(*) FROM runs WHERE run_id='lobby-old'`); n != 0 {
		t.Fatal("aged timed-out lobby marker survived retirement")
	}
}

// The retention limit is exclusive: a late retry exactly 24 hours after disposal still finds its receipt.
func TestRetireDisposedRunsKeepsRunAtExactRetention(t *testing.T) {
	db := CreateTestDatabase(t, runRetentionTables...)
	repo, err := NewRunRepository[retentionRun](db)
	if err != nil {
		t.Fatal(err)
	}
	f := retentionFixture{t: t, db: db, repo: repo}
	f.seed("exact", false, hours(24), nil, 1)
	f.seed("past", false, hours(24), nil, 1)
	if err := RunInTx(t.Context(), db, func(ctx context.Context) error {
		tx := TxFromContext(ctx)
		// A fixed session clock makes both ages exact.
		if _, err := tx.ExecContext(ctx, `SET timestamp=UNIX_TIMESTAMP()`); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE runs SET disposed_at=UTC_TIMESTAMP(6) - INTERVAL 24 HOUR - INTERVAL IF(run_id='past',1,0) MICROSECOND`); err != nil {
			return err
		}
		err := repo.RetireDisposedRuns(ctx, 24*time.Hour, 100)
		_, reset := tx.ExecContext(ctx, `SET timestamp=DEFAULT`)
		return errors.Join(err, reset)
	}); err != nil {
		t.Fatal(err)
	}
	if n := f.count(`SELECT COUNT(*) FROM run_receipts WHERE run_id='exact'`); n != 1 {
		t.Fatalf("receipts at exactly 24 hours = %d, want 1", n)
	}
	if n := f.count(`SELECT COUNT(*) FROM runs WHERE run_id='past'`); n != 0 {
		t.Fatal("run past 24 hours survived")
	}
}

// A sweep whose deadline ends mid-batch deletes nothing of that batch, and the next one finishes it.
func TestRetireDisposedRunsResumesAfterDeadline(t *testing.T) {
	db := CreateTestDatabase(t, runRetentionTables...)
	repo, err := NewRunRepository[retentionRun](db)
	if err != nil {
		t.Fatal(err)
	}
	f := retentionFixture{t: t, db: db, repo: repo}
	f.seed("slow", false, hours(25), nil, 2)
	f.recipient("slow", "claimer", runhost.Recipient{Disposition: "timeout", Pending: runhost.Earnings{Gold: 5}})
	if err := RunInTx(t.Context(), db, func(ctx context.Context) error {
		var actor string
		if err := TxFromContext(ctx).QueryRowContext(ctx, `SELECT character_id FROM run_recipients WHERE run_id='slow' FOR UPDATE`).Scan(&actor); err != nil {
			return err
		}
		sweep, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()
		if err := repo.RetireDisposedRuns(sweep, 24*time.Hour, 100); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("sweep behind a locked recipient = %v, want DeadlineExceeded", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if n := f.count(`SELECT COUNT(*) FROM run_receipts WHERE run_id='slow'`) + f.count(`SELECT COUNT(*) FROM runs WHERE run_id='slow'`); n != 3 {
		t.Fatalf("run and receipts after the deadline = %d, want 3", n)
	}
	f.retire(100)
	if n := f.count(`SELECT COUNT(*) FROM run_receipts WHERE run_id='slow'`) + f.count(`SELECT COUNT(*) FROM runs WHERE run_id='slow'`); n != 0 {
		t.Fatalf("rows after the next sweep = %d, want 0", n)
	}
	if n := f.count(`SELECT COUNT(*) FROM run_recipients WHERE run_id='slow'`); n != 1 {
		t.Fatal("unpaid earnings lost")
	}
}

// Sweeps of every kind share the tables, so they race each other and the claims of the runs they retire.
func TestRetireDisposedRunsRacesClaims(t *testing.T) {
	db := CreateTestDatabase(t, runRetentionTables...)
	repo, err := NewRunRepository[retentionRun](db)
	if err != nil {
		t.Fatal(err)
	}
	f := retentionFixture{t: t, db: db, repo: repo}
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	cfg := GetStressConfig()
	unpaid := runhost.Earnings{Gold: 5}
	for op := range cfg.OpsPerWorker {
		run := fmt.Sprintf("claim-%d", op)
		f.seed(run, false, hours(25), nil, 3)
		f.recipient(run, "earned", runhost.Recipient{Disposition: "timeout", Pending: unpaid})
	}
	paid := make([]atomic.Int64, cfg.OpsPerWorker)
	if result := RunConcurrentStressTest(t, cfg, func(worker, op int) error {
		if worker%2 == 0 {
			return repo.RetireDisposedRuns(ctx, 24*time.Hour, 2)
		}
		err := f.claim(fmt.Sprintf("claim-%d", op), "earned", unpaid)
		if errors.Is(err, runhost.ErrConflict) {
			return nil // another worker was paid first
		}
		if err == nil {
			paid[op].Add(1)
		}
		return err
	}); result.Failures != 0 {
		t.Fatalf("sweep or claim failures = %d", result.Failures)
	}
	for op := range paid {
		if got := paid[op].Load(); got != 1 {
			t.Errorf("claim-%d paid %d times, want once", op, got)
		}
	}
	f.retire(cfg.OpsPerWorker*3 + 1)
	if n := f.count(`SELECT (SELECT COUNT(*) FROM runs)+(SELECT COUNT(*) FROM run_receipts)+(SELECT COUNT(*) FROM run_recipients)`); n != 0 {
		t.Fatalf("rows left = %d, want 0", n)
	}
}

// Regression test for #4823: on small tables, retiring a batch of disposed runs
// must not fall back to a full clustered-index scan that locks unrelated runs,
// receipts, or recipients held by concurrent transactions.
func TestRetireDisposedRunsDoesNotLockUnrelatedRows(t *testing.T) {
	db := CreateTestDatabase(t, runRetentionTables...)
	repo, err := NewRunRepository[retentionRun](db)
	if err != nil {
		t.Fatal(err)
	}
	f := retentionFixture{t: t, db: db, repo: repo}
	for i := 1; i <= 5; i++ {
		id := fmt.Sprintf("retire-%02d", i)
		f.seed(id, false, hours(25), nil, 1)
		f.recipient(id, "ch-1", runhost.Recipient{Disposition: "victory"})
	}
	f.seed("unrelated-live", true, nil, nil, 1)
	f.recipient("unrelated-live", "ch-1", runhost.Recipient{Disposition: "victory"})

	locked := make(chan struct{})
	release := make(chan struct{})
	holderDone := make(chan error, 1)
	go func() {
		defer close(holderDone)
		holderDone <- RunInTx(t.Context(), db, func(txCtx context.Context) error {
			e := ExecutorFromContext(txCtx, db)
			var id string
			if err := e.QueryRowContext(txCtx, `SELECT run_id FROM runs WHERE run_id=? FOR UPDATE`, "unrelated-live").Scan(&id); err != nil {
				return err
			}
			if _, err := repo.runIDs(txCtx, `SELECT run_id FROM run_receipts WHERE run_id=? FOR UPDATE`, "unrelated-live"); err != nil {
				return err
			}
			if _, err := repo.runIDs(txCtx, `SELECT run_id FROM run_recipients WHERE run_id=? FOR UPDATE`, "unrelated-live"); err != nil {
				return err
			}
			close(locked)
			<-release
			return nil
		})
	}()
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
		if err := <-holderDone; err != nil {
			t.Errorf("holder tx failed: %v", err)
		}
	}()

	select {
	case <-locked:
	case err := <-holderDone:
		t.Fatalf("holder tx exited early: %v", err)
	}

	sweepCtx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	if err := repo.RetireDisposedRuns(sweepCtx, 24*time.Hour, 10); err != nil {
		t.Fatalf("RetireDisposedRuns blocked or failed against unrelated locked row: %v", err)
	}
	close(release)

	if n := f.count(`SELECT COUNT(*) FROM runs WHERE run_id LIKE 'retire-%'`); n != 0 {
		t.Fatalf("retired runs left = %d, want 0", n)
	}
	if n := f.count(`SELECT COUNT(*) FROM runs WHERE run_id = 'unrelated-live'`); n != 1 {
		t.Fatalf("unrelated-live runs = %d, want 1", n)
	}
}
