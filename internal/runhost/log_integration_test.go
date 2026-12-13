package runhost_test

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil"
)

// stage edits the stored run's state document directly.
func (f *sysFixture) stage(t *testing.T, runID, path string, value any) {
	t.Helper()
	if _, err := f.db.ExecContext(context.Background(), `UPDATE runs SET state_json = JSON_SET(state_json, ?, ?) WHERE run_id = ?`, path, value, runID); err != nil {
		t.Fatal(err)
	}
}

func (f *sysFixture) log(t *testing.T, slot string) []runhost.LogRow {
	t.Helper()
	r := f.room(t, slot)
	if r == nil {
		t.Fatal("room disposed")
	}
	return r.Log
}

func exitRow(t *testing.T, row runhost.LogRow, c corecharacter.Character) {
	t.Helper()
	if row.SpeakerKind != placelog.SpeakerCharacter || row.SpeakerCharacterID != c.ID || row.Name != c.Name || row.Color != c.Color ||
		row.Operation == nil || row.Operation.First.Name != "にげる" || row.Leader != nil {
		t.Fatalf("exit row = %+v, want %s's にげる", row, c.Name)
	}
}

// nigeru writes the actor row, then the leader handover when the leader left
// (_battle.cgi:1340–1343); rejections, retries and a disposing exit write none.
func TestRunLogExitAndLeaderIntegration(t *testing.T) {
	f := newSysFixture(t, 6)
	ctx := context.Background()
	slot := "test:" + id.New()
	runID, err := f.svc.Open(ctx, slot, runhost.Admission{StageID: "king-test", Speed: 12, Name: "冒険"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	a, b := f.character(t), f.character(t)
	for _, c := range []corecharacter.Character{a, b} {
		if _, err := f.svc.Join(ctx, c.PlayerID, c.ID, runID, id.New()); err != nil {
			t.Fatal(err)
		}
	}
	f.stage(t, runID, "$.leader_id", a.ID)

	stale := runhost.Command{PlayerID: a.PlayerID, ActorID: a.ID, RunID: runID, ID: id.New(), Version: f.version(t, runID) - 1, Action: "exit"}
	if _, err := f.svc.Command(ctx, stale); !errors.Is(err, runhost.ErrConflict) {
		t.Fatal(err)
	}
	if got := f.log(t, slot); len(got) != 0 {
		t.Fatalf("rejected exit logged %+v", got)
	}

	exit := runhost.Command{PlayerID: a.PlayerID, ActorID: a.ID, RunID: runID, ID: id.New(), Version: f.version(t, runID), Action: "exit"}
	if _, err := f.svc.Command(ctx, exit); err != nil {
		t.Fatal(err)
	}
	got := f.log(t, slot)
	if len(got) != 2 {
		t.Fatalf("leader exit rows = %+v", got)
	}
	exitRow(t, got[0], a)
	if npc := got[1]; npc.SpeakerKind != placelog.SpeakerNPC || npc.Name != "" || npc.Leader == nil || *npc.Leader != (runhost.LeaderChange{Room: "冒険", Leader: b.Name}) || !npc.OccurredAt.Equal(got[0].OccurredAt) {
		t.Fatalf("leader row = %+v", npc)
	}
	if _, err := f.svc.Command(ctx, exit); err != nil {
		t.Fatal(err)
	}
	if again := f.log(t, slot); len(again) != 2 {
		t.Fatalf("retry logged %+v", again)
	}

	// A retained room survives its last exit, so the row is written (_battle.cgi:1330).
	f.exit(t, b, runID)
	got = f.log(t, slot)
	if len(got) != 4 || got[3].Leader == nil || got[3].Leader.Leader != "" {
		t.Fatalf("retained last exit rows = %+v", got)
	}
	exitRow(t, got[2], b)

	// The disposing last exit sets $mes and writes nothing (_battle.cgi:1330–1335).
	f.retain.Store(false)
	if _, err := f.svc.Join(ctx, a.PlayerID, a.ID, runID, id.New()); err != nil {
		t.Fatal(err)
	}
	f.exit(t, a, runID)
	if saved := f.saved.Load(); saved == nil || len(saved.Roster) != 0 || len(saved.Log) != 4 {
		t.Fatalf("disposing exit logged %+v", saved)
	}
}

// The log keeps the newest $max_log rows (system.cgi:663–666).
func TestRunLogCapIntegration(t *testing.T) {
	f := newSysFixture(t, 6)
	ctx := context.Background()
	slot := "test:" + id.New()
	runID := f.open(t, slot)
	a := f.character(t)
	var times []time.Time
	for range placelog.DefaultLimit + 2 {
		// Each join adds Tired (sysRoom.Join).
		if _, err := f.db.ExecContext(ctx, `UPDATE characters SET tired=0 WHERE id=?`, a.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := f.svc.Join(ctx, a.PlayerID, a.ID, runID, id.New()); err != nil {
			t.Fatal(err)
		}
		f.clock.nanos.Add(int64(time.Second))
		times = append(times, f.clock.Now())
		f.exit(t, a, runID)
	}
	got := f.log(t, slot)
	if len(got) != placelog.DefaultLimit || !got[0].OccurredAt.Equal(times[2]) || !got[len(got)-1].OccurredAt.Equal(times[len(times)-1]) {
		t.Fatalf("capped log has %d rows from %v", len(got), got[0].OccurredAt)
	}
}

func TestRunLogCustomLimitIntegration(t *testing.T) {
	const customLimit = 40
	f := newSysFixture(t, 6)
	f.cfg.LogLimit = customLimit
	f.restart(t)
	ctx := context.Background()
	slot := "test:" + id.New()
	runID := f.open(t, slot)
	a := f.character(t)
	var times []time.Time
	for range customLimit + 2 {
		if _, err := f.db.ExecContext(ctx, `UPDATE characters SET tired=0 WHERE id=?`, a.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := f.svc.Join(ctx, a.PlayerID, a.ID, runID, id.New()); err != nil {
			t.Fatal(err)
		}
		f.clock.nanos.Add(int64(time.Second))
		times = append(times, f.clock.Now())
		f.exit(t, a, runID)
	}
	got := f.log(t, slot)
	if len(got) != customLimit || !got[0].OccurredAt.Equal(times[2]) || !got[len(got)-1].OccurredAt.Equal(times[len(times)-1]) {
		t.Fatalf("custom-capped log has %d rows from %v, want %d from %v", len(got), got[0].OccurredAt, customLimit, times[2])
	}
}

// Concurrent exits land in the log in commit (version) order.
func TestRunLogCommitOrderStressIntegration(t *testing.T) {
	f := newSysFixture(t, 6)
	ctx := context.Background()
	slot := "test:" + id.New()
	runID := f.open(t, slot)
	members := make([]corecharacter.Character, 5)
	for i := range members {
		members[i] = f.character(t)
		if _, err := f.svc.Join(ctx, members[i].PlayerID, members[i].ID, runID, id.New()); err != nil {
			t.Fatal(err)
		}
	}
	var next atomic.Int32
	versions := make([]int, len(members))
	cfg := testutil.GetStressConfig()
	cfg.Workers, cfg.OpsPerWorker = len(members), 1
	stats := testutil.RunConcurrentStressTest(t, cfg, func(int, int) error {
		i := int(next.Add(1)) - 1
		c := members[i]
		cmd := runhost.Command{PlayerID: c.PlayerID, ActorID: c.ID, RunID: runID, ID: id.New(), Action: "exit"}
		for {
			var err error
			if err = f.db.QueryRowContext(ctx, `SELECT version FROM runs WHERE run_id=?`, runID).Scan(&cmd.Version); err != nil {
				return err
			}
			receipt, err := f.svc.Command(ctx, cmd)
			if errors.Is(err, runhost.ErrConflict) {
				continue
			}
			versions[i] = receipt.Version
			return err
		}
	})
	if stats.Failures != 0 || stats.Deadlocks != 0 {
		t.Fatal(stats)
	}
	order := slices.Clone(members)
	slices.SortFunc(order, func(x, y corecharacter.Character) int {
		return versions[slices.Index(members, x)] - versions[slices.Index(members, y)]
	})
	got := f.log(t, slot)
	if len(got) != len(members) {
		t.Fatalf("rows = %+v", got)
	}
	for i, c := range order {
		exitRow(t, got[i], c)
	}
}
