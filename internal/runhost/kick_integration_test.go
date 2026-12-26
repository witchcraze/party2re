package runhost_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/runhost"
)

type waitRecorder struct {
	fail  error
	waits map[string]time.Time
}

func (w *waitRecorder) ImposeActionWaitUntil(_ context.Context, characterID string, until time.Time) error {
	if w.fail != nil {
		return w.fail
	}
	w.waits[characterID] = until
	return nil
}

// The leader's round-0 kick removes a member without settlement under a
// configured wait and logs the kick echo (_skill.cgi:163–164,796–837).
func TestRunRoundZeroKickIntegration(t *testing.T) {
	f := newSysFixture(t, 6)
	ctx := context.Background()
	wait := &waitRecorder{waits: map[string]time.Time{}}
	f.cfg.Common.ActionWait, f.cfg.Common.KickWait = wait, 90*time.Second
	var kicks []placelog.Kick
	f.cfg.Common.PublishKick = func(_ context.Context, k placelog.Kick) { kicks = append(kicks, k) }
	f.restart(t)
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
	kick := func(actor corecharacter.Character, target string) runhost.Command {
		return runhost.Command{PlayerID: actor.PlayerID, ActorID: actor.ID, RunID: runID, ID: id.New(), Version: f.version(t, runID), Action: "kick", TargetID: target}
	}

	for _, tc := range []struct {
		name  string
		round int
		cmd   runhost.Command
		want  error
	}{
		{"nonleader is not offered", 0, kick(b, a.ID), runhost.ErrInvalidAction},
		{"round 1 is not offered", 1, kick(a, b.ID), runhost.ErrInvalidAction},
		{"self", 0, kick(a, a.ID), runhost.ErrKickSelf},
		{"nonmember", 0, kick(a, "stranger"), runhost.ErrForbidden},
		{"no target", 0, kick(a, ""), runhost.ErrForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.stage(t, runID, "$.round", tc.round)
			if _, err := f.svc.Command(ctx, tc.cmd); !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
	f.stage(t, runID, "$.round", 0)
	if r := f.room(t, slot); len(r.Roster) != 2 || len(r.Log) != 0 || len(wait.waits) != 0 || len(kicks) != 0 {
		t.Fatalf("rejections changed the room: roster=%v log=%+v waits=%v kicks=%+v", r.Roster, r.Log, wait.waits, kicks)
	}

	t.Run("wait failure keeps the member", func(t *testing.T) {
		wait.fail = errors.New("valkey down")
		defer func() { wait.fail = nil }()
		if _, err := f.svc.Command(ctx, kick(a, b.ID)); !errors.Is(err, wait.fail) {
			t.Fatalf("err = %v", err)
		}
		if r := f.room(t, slot); !slices.Contains(r.Roster, b.ID) {
			t.Fatalf("roster = %v", r.Roster)
		}
	})

	cmd := kick(a, b.ID)
	got, err := f.svc.Command(ctx, cmd)
	if err != nil {
		t.Fatal(err)
	}
	// The run's own log holds the leader's row, so only the notice is published.
	published := []placelog.Kick{{Lobby: placelog.QuestLobbyPlace, RoomName: "冒険", LeaderID: a.ID, LeaderName: a.Name, TargetID: b.ID}}
	if !slices.Equal(kicks, published) {
		t.Fatalf("published kicks = %+v, want %+v", kicks, published)
	}
	if until := wait.waits[b.ID]; !until.Equal(f.clock.Now().Add(90 * time.Second)) {
		t.Fatalf("wait = %v", until)
	}
	r := f.room(t, slot)
	if !slices.Equal(r.Roster, []string{a.ID}) || r.Actor(b.ID) != nil || r.LeaderID != a.ID || r.Recipients[b.ID].Disposition != runhost.DispositionRemoved {
		t.Fatalf("roster=%v leader=%s recipient=%+v", r.Roster, r.LeaderID, r.Recipients[b.ID])
	}
	if len(r.Log) != 1 || r.Log[0].SpeakerCharacterID != a.ID || r.Log[0].Kicked != b.Name || r.Log[0].Operation == nil ||
		r.Log[0].Operation.First.Name != "きっく" || r.Log[0].Operation.First.Target == nil || r.Log[0].Operation.First.Target.Name != b.Name {
		t.Fatalf("log = %+v", r.Log)
	}
	// The kicked member's ownership is released: it can join another room.
	if _, err := f.svc.Join(ctx, b.PlayerID, b.ID, f.open(t, "test:"+id.New()), id.New()); err != nil {
		t.Fatalf("kicked member join: %v", err)
	}

	clear(wait.waits)
	replayed, err := f.svc.Command(ctx, cmd)
	if err != nil {
		t.Fatal(err)
	}
	if *replayed.Kick != *got.Kick || len(kicks) != 1 || len(wait.waits) != 0 || len(f.log(t, slot)) != 1 {
		t.Fatalf("replay = %+v waits=%v", replayed, wait.waits)
	}
}

func TestRunRoundZeroKickLostAckRecoveryIntegration(t *testing.T) {
	f := newSysFixture(t, 6)
	ctx := context.Background()
	wait := &waitRecorder{waits: map[string]time.Time{}}
	f.cfg.Common.ActionWait = wait
	var kicks []placelog.Kick
	f.cfg.Common.PublishKick = func(_ context.Context, k placelog.Kick) { kicks = append(kicks, k) }
	f.restart(t)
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
	f.stage(t, runID, "$.round", 0)

	cmd := runhost.Command{
		PlayerID: a.PlayerID,
		ActorID:  a.ID,
		RunID:    runID,
		ID:       id.New(),
		Version:  f.version(t, runID),
		Action:   "kick",
		TargetID: b.ID,
	}

	// A lost commit acknowledgement on the committing call still publishes once.
	f.lose.Store(true)
	got, err := f.svc.Command(ctx, cmd)
	if err != nil {
		t.Fatal(err)
	}
	wantKick := runhost.KickNotice{Room: "冒険", Leader: a.Name, TargetID: b.ID}
	if got.Kick == nil || *got.Kick != wantKick || len(kicks) != 1 || kicks[0].TargetID != b.ID {
		t.Fatalf("lost-ack kick = %+v published=%+v, want %+v once", got.Kick, kicks, wantKick)
	}

	// Ordinary idempotent retry suppresses duplicate private notice delivery.
	replayed, err := f.svc.Command(ctx, cmd)
	if err != nil {
		t.Fatal(err)
	}
	if replayed.Kick == nil || *replayed.Kick != wantKick || len(kicks) != 1 {
		t.Fatalf("retry kick = %+v published=%+v, want no second publication", replayed.Kick, kicks)
	}

	// A lost acknowledgement on a retry also suppresses duplicate delivery.
	f.lose.Store(true)
	replayedLostAck, err := f.svc.Command(ctx, cmd)
	if err != nil {
		t.Fatal(err)
	}
	if replayedLostAck.Kick == nil || *replayedLostAck.Kick != wantKick || len(kicks) != 1 {
		t.Fatalf("lost-ack retry kick = %+v published=%+v, want no second publication", replayedLostAck.Kick, kicks)
	}
}
