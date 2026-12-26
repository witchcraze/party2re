package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/go-sql-driver/mysql"
	"github.com/witchcraze/party2re/internal/runhost"
)

// RunRepository is the run host store for room library snapshot R. Every
// room kind shares the tables, so enrollment stays unique across kinds.
type RunRepository[R any, P runhost.Snapshot[R]] struct{ db *sql.DB }
type runLock struct{}

func NewRunRepository[R any, P runhost.Snapshot[R]](db *sql.DB) (*RunRepository[R, P], error) {
	if db == nil {
		return nil, errors.New("database is nil")
	}
	return &RunRepository[R, P]{db: db}, nil
}

// WithRunForUpdate starts before character locks. Only enrollment may create a
// coordination row; a disposed run keeps its header and receipts until RetireDisposedRuns.
// Transaction: RunInTx. Lock Order: runs(0) -> callback assets(2+).
func (r *RunRepository[R, P]) WithRunForUpdate(ctx context.Context, id string, create bool, fn func(context.Context) error) error {
	if ctx.Value(runLock{}) == id {
		return fn(ctx)
	}
	if TxFromContext(ctx) != nil {
		return fmt.Errorf("run coordination must precede ambient asset locks")
	}
	return RunInTx(ctx, r.db, func(ctx context.Context) error {
		e := ExecutorFromContext(ctx, r.db)
		if create {
			if _, err := e.ExecContext(ctx, `INSERT INTO runs (run_id,disposed_at) VALUES (?,UTC_TIMESTAMP(6)) ON DUPLICATE KEY UPDATE run_id=run_id`, id); err != nil {
				return err
			}
		}
		var version int
		err := e.QueryRowContext(ctx, `SELECT version FROM runs WHERE run_id=? FOR UPDATE`, id).Scan(&version)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		return fn(context.WithValue(ctx, runLock{}, id))
	})
}

func (r *RunRepository[R, P]) FindRun(ctx context.Context, id string) (*R, error) {
	var data []byte
	err := ExecutorFromContext(ctx, r.db).QueryRowContext(ctx, `SELECT state_json FROM runs WHERE run_id=?`, id).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && len(data) == 0) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var run R
	if err := json.Unmarshal(data, &run); err != nil {
		return nil, err
	}
	if h := P(&run).Host(); h.ID != id || h.Encoding != 1 {
		return nil, runhost.ErrRecovery
	}
	return &run, nil
}

func (r *RunRepository[R, P]) FindAdmission(ctx context.Context, id string) (*runhost.Admission, error) {
	var data []byte
	err := ExecutorFromContext(ctx, r.db).QueryRowContext(ctx, `SELECT admission_json FROM runs WHERE run_id=?`, id).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && len(data) == 0) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var admission runhost.Admission
	if err := json.Unmarshal(data, &admission); err != nil {
		return nil, err
	}
	return &admission, nil
}

func (r *RunRepository[R, P]) SaveRun(ctx context.Context, value R, expected int) error {
	if P(&value).Host().Version != expected+1 {
		return runhost.ErrConflict
	}
	return r.updateRun(ctx, value, expected)
}

func (r *RunRepository[R, P]) SaveRunLog(ctx context.Context, value R) error {
	return r.updateRun(ctx, value, P(&value).Host().Version)
}

func (r *RunRepository[R, P]) updateRun(ctx context.Context, value R, expected int) error {
	run := P(&value).Host()
	if ctx.Value(runLock{}) != run.ID || run.Encoding != 1 {
		return runhost.ErrConflict
	}
	if !run.LastActivity.IsZero() {
		run.LastActivity = run.LastActivity.UTC()
	}
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	var state any = data
	disposed := len(run.Roster) == 0 && !run.Retained
	if disposed {
		state = nil
	}
	admission, err := json.Marshal(run.Admission)
	if err != nil {
		return err
	}
	// Disposal releases a system run's slot for the room's next opening and starts retention.
	res, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx, `UPDATE runs SET version=?,admission_json=?,state_json=?,slot=IF(?,NULL,slot),disposed_at=IF(?,UTC_TIMESTAMP(6),NULL) WHERE run_id=? AND version=? AND lobby_timed_out_at IS NULL AND (admission_json IS NULL OR BINARY admission_json=BINARY ?)`, run.Version, admission, state, disposed, disposed, run.ID, expected, admission)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return runhost.ErrConflict
	}
	return nil
}

// OpenRun fills the row WithRunForUpdate created; a slot held by another live
// run is a duplicate key, reported as ErrConflict.
func (r *RunRepository[R, P]) OpenRun(ctx context.Context, value R, slot string) error {
	run := P(&value).Host()
	if ctx.Value(runLock{}) != run.ID || run.Version != 1 || run.Encoding != 1 {
		return runhost.ErrConflict
	}
	if !run.LastActivity.IsZero() {
		run.LastActivity = run.LastActivity.UTC()
	}
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	admission, err := json.Marshal(run.Admission)
	if err != nil {
		return err
	}
	res, err := ExecutorFromContext(ctx, r.db).ExecContext(ctx, `UPDATE runs SET version=1,admission_json=?,state_json=?,slot=?,disposed_at=NULL WHERE run_id=? AND version=0 AND admission_json IS NULL AND lobby_timed_out_at IS NULL`, admission, data, slot, run.ID)
	var duplicate *mysql.MySQLError
	if errors.As(err, &duplicate) && duplicate.Number == 1062 {
		return runhost.ErrConflict
	}
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return runhost.ErrConflict
	}
	return nil
}

func (r *RunRepository[R, P]) FindSlot(ctx context.Context, slot string) (string, error) {
	var id string
	err := ExecutorFromContext(ctx, r.db).QueryRowContext(ctx, `SELECT run_id FROM runs WHERE slot=?`, slot).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}

// JoinRun pairs the enrollment and recipient writes for one joiner.
func (r *RunRepository[R, P]) JoinRun(ctx context.Context, id, actor string, order int, recipient runhost.Recipient) (runhost.Recipient, error) {
	if ctx.Value(runLock{}) != id {
		return runhost.Recipient{}, runhost.ErrConflict
	}
	e := ExecutorFromContext(ctx, r.db)
	if _, err := e.ExecContext(ctx, `INSERT INTO run_enrollments (character_id,run_id) VALUES (?,?)`, actor, id); err != nil {
		var duplicate *mysql.MySQLError
		if errors.As(err, &duplicate) && duplicate.Number == 1062 {
			return runhost.Recipient{}, runhost.ErrBusy
		}
		return runhost.Recipient{}, err
	}
	// The ledger row, not the run snapshot, holds what a retained claim left unpaid.
	var data []byte
	err := e.QueryRowContext(ctx, `SELECT recipient_json FROM run_recipients WHERE run_id=? AND character_id=? FOR UPDATE`, id, actor).Scan(&data)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return runhost.Recipient{}, err
	default:
		var left runhost.Recipient
		if err := json.Unmarshal(data, &left); err != nil {
			return runhost.Recipient{}, err
		}
		if left.Disposition != "exit" && left.Disposition != runhost.DispositionRemoved || left.Conditional != (runhost.Earnings{}) {
			return runhost.Recipient{}, runhost.ErrConflict
		}
		if recipient.Pending, err = runhost.AddEarnings(recipient.Pending, left.Pending); err != nil {
			return runhost.Recipient{}, err
		}
	}
	if data, err = json.Marshal(recipient); err != nil {
		return runhost.Recipient{}, err
	}
	_, err = e.ExecContext(ctx, `INSERT INTO run_recipients (run_id,character_id,roster_order,recipient_json) VALUES (?,?,?,?)
		ON DUPLICATE KEY UPDATE roster_order=VALUES(roster_order),disposition='',penalty_until=NULL,recipient_json=VALUES(recipient_json)`, id, actor, order, data)
	return recipient, err
}

// EnrollRun inserts the roster's enrollments and recipient rows. If a caller
// re-enrolls under an identical run_id whose retired recipient row survived,
// its unpaid earnings are carried over and replaced, as JoinRun carries a left row.
func (r *RunRepository[R, P]) EnrollRun(ctx context.Context, run *runhost.State) error {
	if ctx.Value(runLock{}) != run.ID {
		return runhost.ErrConflict
	}
	// These are paired enrollment/recipient inserts, not a same-table row-lock pass.
	ids := slices.Clone(run.Roster)
	slices.Sort(ids)
	e := ExecutorFromContext(ctx, r.db)
	for _, id := range ids {
		if _, err := e.ExecContext(ctx, `INSERT INTO run_enrollments (character_id,run_id) VALUES (?,?)`, id, run.ID); err != nil {
			var duplicate *mysql.MySQLError
			if errors.As(err, &duplicate) && duplicate.Number == 1062 {
				return runhost.ErrBusy
			}
			return err
		}
		recipient := run.Recipients[id]
		var left []byte
		err := e.QueryRowContext(ctx, `SELECT recipient_json FROM run_recipients WHERE run_id=? AND character_id=? FOR UPDATE`, run.ID, id).Scan(&left)
		switch {
		case errors.Is(err, sql.ErrNoRows):
		case err != nil:
			return err
		default:
			var old runhost.Recipient
			if err := json.Unmarshal(left, &old); err != nil {
				return err
			}
			if recipient.Pending, err = runhost.AddEarnings(recipient.Pending, old.Pending); err != nil {
				return err
			}
			run.Recipients[id] = recipient
		}
		data, err := json.Marshal(recipient)
		if err != nil {
			return err
		}
		if _, err := e.ExecContext(ctx, `INSERT INTO run_recipients (run_id,character_id,roster_order,recipient_json) VALUES (?,?,?,?)
			ON DUPLICATE KEY UPDATE roster_order=VALUES(roster_order),disposition='',penalty_until=NULL,recipient_json=VALUES(recipient_json)`, run.ID, id, slices.Index(run.Roster, id), data); err != nil {
			return err
		}
	}
	return nil
}

func (r *RunRepository[R, P]) SaveRunRecipient(ctx context.Context, id, actor string, recipient runhost.Recipient) error {
	if ctx.Value(runLock{}) != id {
		return runhost.ErrConflict
	}
	data, err := json.Marshal(recipient)
	if err != nil {
		return err
	}
	var until any
	if !recipient.PenaltyUntil.IsZero() {
		until = recipient.PenaltyUntil
	}
	e := ExecutorFromContext(ctx, r.db)
	res, err := e.ExecContext(ctx, `UPDATE run_recipients SET disposition=?,penalty_until=?,recipient_json=? WHERE run_id=? AND character_id=?`, recipient.Disposition, until, data, id, actor)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		var exists int
		if err := e.QueryRowContext(ctx, `SELECT 1 FROM run_recipients WHERE run_id=? AND character_id=?`, id, actor).Scan(&exists); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return runhost.ErrRecovery
			}
			return err
		}
	}
	if recipient.Disposition == "exit" || recipient.Disposition == runhost.DispositionRemoved || (recipient.Disposition == "timeout" && !recipient.TimerPending) {
		if _, err := e.ExecContext(ctx, `DELETE FROM run_enrollments WHERE run_id=? AND character_id=?`, id, actor); err != nil {
			return err
		}
	}
	return nil
}

func (r *RunRepository[R, P]) FindRunRecipient(ctx context.Context, id, actor string) (runhost.Recipient, error) {
	var recipient runhost.Recipient
	var data []byte
	err := ExecutorFromContext(ctx, r.db).QueryRowContext(ctx, `SELECT recipient_json FROM run_recipients WHERE run_id=? AND character_id=?`, id, actor).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return recipient, runhost.ErrRecovery
	}
	if err != nil {
		return recipient, err
	}
	return recipient, json.Unmarshal(data, &recipient)
}

func (r *RunRepository[R, P]) FindRunReceipt(ctx context.Context, id, key string) (*runhost.Receipt, error) {
	var data []byte
	err := ExecutorFromContext(ctx, r.db).QueryRowContext(ctx, `SELECT receipt_json FROM run_receipts WHERE run_id=? AND command_id=?`, id, key).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var receipt runhost.Receipt
	if err := json.Unmarshal(data, &receipt); err != nil {
		return nil, err
	}
	return &receipt, nil
}

func (r *RunRepository[R, P]) SaveRunReceipt(ctx context.Context, receipt runhost.Receipt) error {
	cmd := receipt.Command
	if ctx.Value(runLock{}) != cmd.RunID {
		return runhost.ErrConflict
	}
	data, err := json.Marshal(receipt)
	if err != nil {
		return err
	}
	_, err = ExecutorFromContext(ctx, r.db).ExecContext(ctx, `INSERT INTO run_receipts (run_id,command_id,actor_id,player_id,receipt_json) VALUES (?,?,?,?,?)`, cmd.RunID, cmd.ID, cmd.ActorID, cmd.PlayerID, data)
	return err
}

func (r *RunRepository[R, P]) FindActorRun(ctx context.Context, actor string) (*R, error) {
	var id string
	var data []byte
	err := ExecutorFromContext(ctx, r.db).QueryRowContext(ctx, `SELECT e.run_id,r.state_json FROM run_enrollments e LEFT JOIN runs r ON r.run_id=e.run_id WHERE e.character_id=?`, actor).Scan(&id, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, runhost.ErrRecovery
	}
	var run R
	if err := json.Unmarshal(data, &run); err != nil {
		return nil, err
	}
	h := P(&run).Host()
	if h.ID != id || h.Encoding != 1 {
		return nil, runhost.ErrRecovery
	}
	if !h.Enrolled(actor) {
		return nil, runhost.ErrRecovery
	}
	return &run, nil
}

// ListRuns returns the live (undisposed) runs of kind.
func (r *RunRepository[R, P]) ListRuns(ctx context.Context, kind string) ([]runhost.State, error) {
	rows, err := ExecutorFromContext(ctx, r.db).QueryContext(ctx, `SELECT state_json FROM runs
WHERE run_kind=? AND state_json IS NOT NULL
AND (EXISTS (SELECT 1 FROM run_enrollments e WHERE e.run_id=runs.run_id) OR slot IS NOT NULL)`, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var runs []runhost.State
	for rows.Next() {
		var data []byte
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		var run runhost.State
		if err := json.Unmarshal(data, &run); err != nil {
			return nil, err
		}
		runs = append(runs, run)
	}
	return runs, rows.Err()
}

// FindRetainedEarnings returns the actor's released timeout or removal rows
// with unpaid unconditional earnings, oldest first; FindPenalty's latest-row read
// cannot see older balances. It is a plain read that precedes settlement; the
// rows are locked and re-verified by SaveRetainedRecipient after the settler.
func (r *RunRepository[R, P]) FindRetainedEarnings(ctx context.Context, actor string) ([]runhost.RetainedEarnings, error) {
	rows, err := ExecutorFromContext(ctx, r.db).QueryContext(ctx, `SELECT p.run_id,p.recipient_json FROM run_recipients p
WHERE p.character_id=? AND p.disposition IN ('timeout',?)
AND `+claimableEarnings+`
AND NOT EXISTS (SELECT 1 FROM run_enrollments e WHERE e.character_id=p.character_id AND e.run_id=p.run_id)
ORDER BY p.penalty_until, p.run_id`, actor, runhost.DispositionRemoved)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var found []runhost.RetainedEarnings
	for rows.Next() {
		var entry runhost.RetainedEarnings
		var data []byte
		if err := rows.Scan(&entry.RunID, &data); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(data, &entry.Recipient); err != nil {
			return nil, err
		}
		found = append(found, entry)
	}
	return found, rows.Err()
}

// SaveRetainedRecipient rewrites only a released timeout or removal row, preserving
// its disposition and committed penalty deadline. It locks the row and requires
// the unpaid balance that was credited, so a changed ledger fails the command
// instead of paying twice or losing stock. A row whose run was retired is deleted
// instead, since no sweep reaches it any more.
// Transaction: ambient command transaction. Lock Order: characters(2) -> settler(3/4/5) -> recipients(8).
func (r *RunRepository[R, P]) SaveRetainedRecipient(ctx context.Context, runID, actor string, credited runhost.Earnings, recipient runhost.Recipient) error {
	if TxFromContext(ctx) == nil {
		return errors.New("retained earnings require the command transaction")
	}
	e := ExecutorFromContext(ctx, r.db)
	var current []byte
	err := e.QueryRowContext(ctx, `SELECT p.recipient_json FROM run_recipients p
WHERE p.run_id=? AND p.character_id=? AND p.disposition IN ('timeout',?)
AND NOT EXISTS (SELECT 1 FROM run_enrollments e WHERE e.character_id=p.character_id AND e.run_id=p.run_id)
FOR UPDATE`, runID, actor, runhost.DispositionRemoved).Scan(&current)
	if errors.Is(err, sql.ErrNoRows) {
		return runhost.ErrConflict
	}
	if err != nil {
		return err
	}
	var stored runhost.Recipient
	if err := json.Unmarshal(current, &stored); err != nil {
		return err
	}
	if stored.Pending != credited {
		return runhost.ErrConflict
	}
	// Retirement holds its batch's recipient rows until commit, so after this row lock
	// the read sees any retirement that raced the claim.
	var live bool
	if err := e.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM runs WHERE run_id=?)`, runID).Scan(&live); err != nil {
		return err
	}
	if !live {
		_, err = e.ExecContext(ctx, `DELETE FROM run_recipients WHERE run_id=? AND character_id=?`, runID, actor)
		return err
	}
	data, err := json.Marshal(recipient)
	if err != nil {
		return err
	}
	_, err = e.ExecContext(ctx, `UPDATE run_recipients SET recipient_json=? WHERE run_id=? AND character_id=? AND disposition IN ('timeout',?)`, data, runID, actor, runhost.DispositionRemoved)
	return err
}

func (r *RunRepository[R, P]) FindPenalty(ctx context.Context, actor string) (*runhost.ActorRun, error) {
	var result runhost.ActorRun
	var data []byte
	err := ExecutorFromContext(ctx, r.db).QueryRowContext(ctx, `SELECT run_id,recipient_json FROM run_recipients WHERE character_id=? AND disposition='timeout' ORDER BY penalty_until DESC LIMIT 1`, actor).Scan(&result.RunID, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &result.Recipient); err != nil {
		return nil, err
	}
	return &result, nil
}
