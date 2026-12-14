package adventure_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

func TestNormalRunDailyAdmissionRollbackAndRetry(t *testing.T) {
	f := newNormalFixture(t, 1)
	c := f.actors[0]
	c.Level = 80
	if err := f.chars.Update(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	f.actors[0] = c
	locks := timertest.NewMemoryService()
	quota := timer.NewOnceQuota(locks)
	f.cfg.OnceQuota = quota
	f.restart(t)
	for _, badName := range []string{"", "   ", "bad space", "全角　空白", "bad@name", "＠冒険", "bad/name"} {
		if _, err := f.svc.Enroll(context.Background(), c.PlayerID, "bad-name", runhost.Admission{ActorID: c.ID, Name: badName, StageID: "stage-26", Mode: "normal", Speed: 3}); !errors.Is(err, adventure.ErrInvalidQuestName) {
			t.Fatalf("bad name %q: got %v, want ErrInvalidQuestName", badName, err)
		}
		if used, err := quota.Used(context.Background(), c.ID); err != nil || used {
			t.Fatalf("invalid quest name %q acquired daily lock: used=%v err=%v", badName, used, err)
		}
	}
	f.store.failWrite.Store(true)
	if _, err := f.svc.Enroll(context.Background(), c.PlayerID, "daily", runhost.Admission{ActorID: c.ID, Name: "solo-quest", StageID: "stage-26", Mode: "normal", Speed: 3}); err == nil {
		t.Fatal("failed admission succeeded")
	}
	if used, err := quota.Used(context.Background(), c.ID); err != nil || used {
		t.Fatal("aborted admission retained daily claim", used, err)
	}
	f.store.failWrite.Store(false)
	entry, err := f.svc.Enroll(context.Background(), c.PlayerID, "daily", runhost.Admission{ActorID: c.ID, Name: "solo-quest", StageID: "stage-26", Mode: "normal", Speed: 3})
	if err != nil {
		t.Fatal(err)
	}
	f.restart(t)
	if _, err := f.svc.Enroll(context.Background(), c.PlayerID, "daily", runhost.Admission{ActorID: c.ID, Name: "solo-quest", StageID: "stage-26", Mode: "normal", Speed: 3}); err != nil {
		t.Fatal("committed daily admission could not be retried", err)
	}
	f.send(t, entry.Command.RunID, 0, "exit", "")
	for _, stage := range []string{"stage-26", " stage-26 "} {
		if _, err := f.svc.Enroll(context.Background(), c.PlayerID, "another", runhost.Admission{ActorID: c.ID, Name: "solo-quest", StageID: stage, Mode: "normal", Speed: 3}); !errors.Is(err, timer.ErrOnceQuotaUsed) {
			t.Fatal(stage, err)
		}
	}
}

func TestNormalRunAdmissionSnapshotIsImmutable(t *testing.T) {
	f := newNormalFixture(t, 1)
	entry := f.enter(t, "normal")
	r, err := f.store.FindRun(context.Background(), entry.Command.RunID)
	if err != nil {
		t.Fatal(err)
	}
	r.Admission.StageID = "stage-01"
	r.Version++
	err = f.store.WithRunForUpdate(context.Background(), r.ID, false, func(ctx context.Context) error { return f.store.SaveRun(ctx, *r, r.Version-1) })
	if !errors.Is(err, runhost.ErrConflict) {
		t.Fatal("admission snapshot changed", err)
	}
	if _, err := f.svc.Enroll(context.Background(), f.actors[0].PlayerID, "start", runhost.Admission{ActorID: f.actors[0].ID, Name: "solo-quest", StageID: adventure.StarterAdventure, Mode: "normal", Speed: 3}); err != nil {
		t.Fatal("original admission receipt lost", err)
	}
}

func TestNormalRunSoloAnnouncementFacts(t *testing.T) {
	f := newNormalFixture(t, 1)
	c := f.actors[0]
	ctx := context.Background()
	stage, err := f.cfg.Stages.FindByID(adventure.StarterAdventure)
	if err != nil {
		t.Fatal(err)
	}

	protected := runhost.Admission{ActorID: c.ID, Name: "solo-pw", StageID: " " + adventure.StarterAdventure + " ", Mode: "normal", Speed: 18, Password: "secret"}
	entry, err := f.svc.Enroll(ctx, c.PlayerID, "solo-pw-key", protected)
	if err != nil {
		t.Fatal(err)
	}
	want := runhost.SoloAnnouncement{Name: "solo-pw", StageName: stage.Name, Speed: 18, HasPassword: true}
	if entry.SoloAnnouncement == nil || *entry.SoloAnnouncement != want {
		t.Fatalf("fresh protected SoloAnnouncement = %+v, want %+v", entry.SoloAnnouncement, want)
	}

	// Duplicate Enroll and ReplaySolo on the committed key return no announcement.
	dup, err := f.svc.Enroll(ctx, c.PlayerID, "solo-pw-key", protected)
	if err != nil || dup.SoloAnnouncement != nil {
		t.Fatalf("duplicate Enroll: announcement=%+v err=%v", dup.SoloAnnouncement, err)
	}
	replayed, err := f.svc.ReplaySolo(ctx, c.PlayerID, "solo-pw-key", protected)
	if err != nil || replayed == nil || replayed.SoloAnnouncement != nil {
		t.Fatalf("ReplaySolo: receipt=%+v err=%v", replayed, err)
	}
	saved, err := f.store.FindRunReceipt(ctx, entry.Command.RunID, "enroll")
	if err != nil || saved == nil || saved.SoloAnnouncement != nil || strings.Contains(saved.Command.Input, "secret") || strings.Contains(saved.Command.Input, "password_hash") {
		t.Fatalf("saved receipt leaked password or kept announcement: %+v err=%v", saved, err)
	}

	f.send(t, entry.Command.RunID, 0, "exit", "")

	// Unprotected solo start sets HasPassword=false.
	open := runhost.Admission{ActorID: c.ID, Name: "solo-open", StageID: adventure.StarterAdventure, Mode: "normal", Speed: 3}
	openEntry, err := f.svc.Enroll(ctx, c.PlayerID, "solo-open-key", open)
	if err != nil {
		t.Fatal(err)
	}
	wantOpen := runhost.SoloAnnouncement{Name: "solo-open", StageName: stage.Name, Speed: 3, HasPassword: false}
	if openEntry.SoloAnnouncement == nil || *openEntry.SoloAnnouncement != wantOpen {
		t.Fatalf("fresh open SoloAnnouncement = %+v, want %+v", openEntry.SoloAnnouncement, wantOpen)
	}
}
