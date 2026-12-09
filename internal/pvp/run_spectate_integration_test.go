package pvp_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/runhost"
)

// The first かいし freezes the room's 見学可 and 合言葉 into the run, which
// ＠けんがく checks without changing the run (quest.cgi:801,1109–1156).
func TestRunHandoffCarriesTheVisitorFlagAndPassword(t *testing.T) {
	for _, allow := range []bool{true, false} {
		f := newMatchFixture(t, 1, pvp.ColorRed, pvp.ColorBlue)
		ctx := context.Background()
		d, err := f.rooms.GetRoom(ctx, f.roomID)
		if err != nil {
			t.Fatal(err)
		}
		if d.Room.PasswordHash, err = runhost.HashPassword("pw"); err != nil {
			t.Fatal(err)
		}
		d.Room.AllowSpectators = allow
		if err := f.rooms.SaveRoom(ctx, d.Room, d.Members); err != nil {
			t.Fatal(err)
		}
		entry, err := f.start(t, 0)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { deleteRun(t, f.db, entry.Command.RunID) })
		before := f.run(t, entry.Command.RunID)
		if a := before.Admission; a.AllowSpectators != allow || !runhost.PasswordMatches(a.PasswordHash, "pw") || runhost.PasswordMatches(a.PasswordHash, "") {
			t.Fatalf("allow=%v admission %+v", allow, a)
		}
		wrong, right := f.svc.AdmitSpectator(ctx, f.roomID, "bad"), f.svc.AdmitSpectator(ctx, f.roomID, "pw")
		if allow && (!errors.Is(wrong, runhost.ErrInvalidPassword) || right != nil) ||
			!allow && (!errors.Is(wrong, runhost.ErrSpectatorsNotAllowed) || !errors.Is(right, runhost.ErrSpectatorsNotAllowed)) {
			t.Fatalf("allow=%v: wrong=%v right=%v", allow, wrong, right)
		}
		if after := f.run(t, entry.Command.RunID); after.Version != before.Version {
			t.Fatalf("spectating changed the run: version %d -> %d", before.Version, after.Version)
		}
	}
}

// deleteRun removes a run this test left live, with its rows.
func deleteRun(t *testing.T, db *sql.DB, runID string) {
	for _, table := range []string{"run_receipts", "run_recipients", "run_enrollments", "runs"} {
		if _, err := db.ExecContext(context.Background(), "DELETE FROM "+table+" WHERE run_id = ?", runID); err != nil {
			t.Error(err)
		}
	}
}
