package gvg_test

import (
	"context"
	"errors"
	"testing"

	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/runhost"
)

// The first かいし freezes the room's 見学可 and 合言葉 into the run, which
// ＠けんがく checks without changing the run (quest.cgi:856,1109–1156).
func TestRunHandoffCarriesTheVisitorFlagAndPassword(t *testing.T) {
	for _, allow := range []bool{true, false} {
		f := newRoomFixture(t, gvg.CreateRoomRequest{TargetWins: 1, AllowSpectators: allow, Password: " pw "}, 0, 1)
		ctx := context.Background()
		entry, err := f.start(0)
		if err != nil {
			t.Fatal(err)
		}
		before := f.run(t, entry.Command.RunID)
		if a := before.Admission; a.AllowSpectators != allow || a.PasswordHash == "" {
			t.Fatalf("allow=%v admission %+v", allow, a)
		}
		// The room's own spaced 合言葉 passes the run host's check.
		wrong, right := f.svc.AdmitSpectator(ctx, f.roomID, "bad"), f.svc.AdmitSpectator(ctx, f.roomID, " pw ")
		if allow && (!errors.Is(wrong, runhost.ErrInvalidPassword) || right != nil) ||
			!allow && (!errors.Is(wrong, runhost.ErrSpectatorsNotAllowed) || !errors.Is(right, runhost.ErrSpectatorsNotAllowed)) {
			t.Fatalf("allow=%v: wrong=%v right=%v", allow, wrong, right)
		}
		if after := f.run(t, entry.Command.RunID); after.Version != before.Version {
			t.Fatalf("spectating changed the run: version %d -> %d", before.Version, after.Version)
		}
	}
}
