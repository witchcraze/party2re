package adventure_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/valkey-io/valkey-go"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"

	"github.com/witchcraze/party2re/internal/adventure"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/replay"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/partytest"
)

// replayScenes fails staging after its write, or publication before it.
type replayScenes struct {
	*replay.ArchiveService
	failScene, failPublish atomic.Bool
}

func (r *replayScenes) StageScene(ctx context.Context, f runhost.SceneFacts) (bool, error) {
	ok, err := r.ArchiveService.StageScene(ctx, f)
	if err == nil && r.failScene.Load() {
		err = errors.New("scene staging failed")
	}
	return ok, err
}

func (r *replayScenes) Publish(ctx context.Context, recipient string) error {
	if r.failPublish.Load() {
		return errors.New("publication failed")
	}
	return r.ArchiveService.Publish(ctx, recipient)
}

type replayFixture struct {
	*normalFixture
	scenes *replayScenes
}

func newReplayFixture(t *testing.T, count int) *replayFixture {
	t.Helper()
	return newLobbyReplayFixture(t, count, replay.NewMemoryLobbySceneStore())
}

func newLobbyReplayFixture(t *testing.T, count int, lobby replay.LobbySceneStore) *replayFixture {
	t.Helper()
	f := combatFixture(t, count)
	repo, err := database.NewReplayRepository(f.db)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := replay.NewArchiveService(repo, f.chars, lobby)
	if err != nil {
		t.Fatal(err)
	}
	out := &replayFixture{normalFixture: f, scenes: &replayScenes{ArchiveService: archive}}
	f.cfg.Scenes = out.scenes
	f.restart(t)
	return out
}

func (f *replayFixture) staged(t *testing.T, runID string) int {
	t.Helper()
	var n int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM replay_scenes WHERE run_id = ?`, runID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (f *replayFixture) latest(t *testing.T, c corecharacter.Character) replay.LatestArchive {
	t.Helper()
	got, err := f.scenes.GetLatest(t.Context(), c.PlayerID, c.ID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func (f *replayFixture) speak(t *testing.T, runID string, c corecharacter.Character, text, recipient string) {
	t.Helper()
	f.clock.add(3 * time.Second)
	if err := f.svc.Speak(t.Context(), runhost.Speech{PlayerID: c.PlayerID, ActorID: c.ID, RoomID: runID, Text: text, RecipientID: recipient}); err != nil {
		t.Fatal(err)
	}
}

func (f *replayFixture) command(t *testing.T, cmd runhost.Command) runhost.Receipt {
	t.Helper()
	got, err := f.svc.Command(t.Context(), cmd)
	if err != nil {
		t.Fatal(cmd.Action, err)
	}
	return got
}

func (f *replayFixture) exitCommand(t *testing.T, runID string, actor int) runhost.Command {
	t.Helper()
	f.clock.add(3 * time.Second)
	c := f.actors[actor]
	return runhost.Command{PlayerID: c.PlayerID, ActorID: c.ID, RunID: runID, ID: id.New(), Version: readStockRoom(t, f.normalFixture, runID).Version, Action: "exit"}
}

func sceneNames(s replay.Scene) string {
	var names []string
	for _, m := range s.Members {
		names = append(names, m.Name)
	}
	return strings.Join(names, ",")
}

func TestNormalRunReplaySoloCapture(t *testing.T) {
	f := newReplayFixture(t, 1)
	c := f.actors[0]
	runID := f.enter(t, "normal").Command.RunID
	if n := f.staged(t, runID); n != 0 {
		t.Fatalf("enrollment staged %d scenes", n)
	}

	// Scene 1: the floor is the one before the advance, the members those after it.
	f.send(t, runID, 0, "advance", "")
	room := readStockRoom(t, f.normalFixture, runID)
	f.clock.add(3 * time.Second)
	rejected := runhost.Command{PlayerID: c.PlayerID, ActorID: c.ID, RunID: runID, ID: "rejected", Version: room.Version, Action: "advance"}
	if _, err := f.svc.Command(t.Context(), rejected); !errors.Is(err, adventure.ErrInvalidFloorAction) {
		t.Fatal(err)
	}
	if _, err := f.svc.ObserveRun(t.Context(), c.PlayerID, c.ID); err != nil {
		t.Fatal(err)
	}

	// Scene 2, staged once however often its command is sent.
	strike := f.earnCommand(t, runID, 0)
	receipt := f.command(t, strike)
	f.restart(t)
	if again := f.command(t, strike); !reflect.DeepEqual(again, receipt) || receipt.ReplayCopy != "" {
		t.Fatalf("retry = %+v, want %+v", again, receipt)
	}
	if n := f.staged(t, runID); n != 2 {
		t.Fatalf("staged %d scenes, want 2", n)
	}

	// Scenes 3–5: the advance to the boss floor, then talk beside an unopened box.
	f.stage(t, runID, func(r *adventure.NormalRun) { r.DiscardEncounter(); r.Round = 9 })
	f.send(t, runID, 0, "advance", "")
	f.stage(t, runID, func(r *adventure.NormalRun) {
		r.Boxes = []runhost.TreasureBox{{ID: "shut", Name: "たからばこA"}, {ID: "open", Name: "たからばこB", OpenedBy: c.ID}}
	})
	f.speak(t, runID, c, "a<b\nc", "")
	f.speak(t, runID, c, "secret", c.ID)

	receipt = f.command(t, f.exitCommand(t, runID, 0))
	got := f.latest(t, c)
	if receipt.ReplayCopy == "" || receipt.ReplayPending || got.CopyID != receipt.ReplayCopy || got.Pending || len(got.Scenes) != 5 || f.staged(t, runID) != 5 {
		t.Fatalf("archive = %+v, receipt %+v, staged %d", got, receipt, f.staged(t, runID))
	}
	for i, floor := range []int{0, 1, 9, 10, 10} {
		if s := got.Scenes[i]; s.Floor != floor || s.Title != room.Stage.Name || !strings.HasPrefix(s.Background, room.Stage.ID) || s.Color != c.Color || s.Members[0].Name != c.Name {
			t.Fatalf("scene %d = %+v", i+1, s)
		}
	}
	if len(got.Scenes[0].Members) != len(room.Battle.Actors) || len(got.Scenes[2].Members) < 2 {
		t.Fatalf("encounters = %s / %s", sceneNames(got.Scenes[0]), sceneNames(got.Scenes[2]))
	}
	for _, s := range got.Scenes[3:] {
		if names := sceneNames(s); !strings.HasSuffix(names, ",たからばこA") {
			t.Fatalf("members beside a box = %s", names)
		}
		if s.Comments[0].Text != "a<b\nc" {
			t.Fatalf("comments = %+v", s.Comments)
		}
	}

	// An exit before any scene keeps the previous copy.
	entry, err := f.svc.Enroll(t.Context(), c.PlayerID, id.New(), runhost.Admission{ActorID: c.ID, Name: "solo-again", StageID: adventure.StarterAdventure, Mode: "normal", Speed: 3})
	if err != nil {
		t.Fatal(err)
	}
	if empty := f.command(t, f.exitCommand(t, entry.Command.RunID, 0)); empty.ReplayCopy != "" {
		t.Fatalf("empty exit copied %q", empty.ReplayCopy)
	}
	if after := f.latest(t, c); !reflect.DeepEqual(after, got) {
		t.Fatalf("empty exit replaced the copy: %+v", after)
	}
}

// A round-0 ＠さそう>name records a scene whose comment window is the quest
// lobby's three newest public rows (_skill.cgi:769–777, system.cgi:194–208);
// a started run records none.
func TestNormalRunReplayInvitationShowsTheQuestLobby(t *testing.T) {
	f := newReplayFixture(t, 1)
	c := f.actors[0]
	runID := f.enter(t, "normal").Command.RunID
	f.speak(t, runID, c, "room", "")
	lobby := []placelog.Entry{{Name: c.Name, Text: "＠さそう>Bob", SpeakerCharacterID: c.ID, RecipientCharacterID: "bob"}, {Name: "a", Text: "4"}, {Name: "b", Text: "3"}, {Name: "c", Text: "2"}, {Name: "d", Text: "1"}}
	inv := runhost.Invite{PlayerID: c.PlayerID, ActorID: c.ID, RunID: runID, Lobby: lobby}
	if err := f.svc.RecordInvite(t.Context(), inv); err != nil {
		t.Fatal(err)
	}
	f.send(t, runID, 0, "advance", "")
	if err := f.svc.RecordInvite(t.Context(), inv); err != nil || f.staged(t, runID) != 3 {
		t.Fatalf("started run: %v, staged %d", err, f.staged(t, runID))
	}

	f.command(t, f.exitCommand(t, runID, 0))
	got := f.latest(t, c).Scenes
	if len(got) != 3 {
		t.Fatalf("scenes = %d", len(got))
	}
	var comments []string
	for _, row := range got[1].Comments {
		comments = append(comments, row.Name+":"+row.Text)
	}
	if strings.Join(comments, ",") != "a:4,b:3,c:2" || sceneNames(got[1]) != c.Name || got[1].Title != got[0].Title || got[0].Comments[0].Text != "room" {
		t.Fatalf("invitation scene = %+v", got[1])
	}
}

func TestNormalRunReplayPartyViewsAndExitPrefixes(t *testing.T) {
	f := newReplayFixture(t, 2)
	a, b := f.actors[0], f.actors[1]
	_, lobby := f.waitingParty(t, "normal", func(r *party.CreatePartyRequest) { r.AllowSpectators = true })
	spectator, err := database.CreateTestCharacterWithFunds(t.Context(), f.db, id.New()[:8], 100)
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, f.db, spectator)
	entry, err := f.svc.EnterParty(t.Context(), a.PlayerID, a.ID, lobby)
	if err != nil {
		t.Fatal(err)
	}
	runID := entry.Command.RunID
	f.stage(t, runID, fall(b.ID))
	f.command(t, f.idleCommand(t, runID, 0)) // 1: the leader's view keeps its fallen ally
	f.speak(t, runID, spectator, "watching", "")
	f.speak(t, runID, b, "down", "") // 3: the fallen member still speaks

	first := f.command(t, f.exitCommand(t, runID, 0)) // 4: A's exit, only in B's copy
	copyA := f.latest(t, a)
	if copyA.CopyID != first.ReplayCopy || len(copyA.Scenes) != 3 {
		t.Fatalf("A's copy = %+v", copyA)
	}
	if got := f.latest(t, b); got.CopyID != "" || got.Pending {
		t.Fatalf("A's exit wrote B's slot: %+v", got)
	}
	f.speak(t, runID, b, "alone", "")
	last := f.command(t, f.exitCommand(t, runID, 1))
	copyB := f.latest(t, b)
	if copyB.CopyID != last.ReplayCopy || len(copyB.Scenes) != 5 || !reflect.DeepEqual(copyB.Scenes[:3], copyA.Scenes) || f.staged(t, runID) != 5 {
		t.Fatalf("B's copy = %+v", copyB)
	}
	if again := f.latest(t, a); !reflect.DeepEqual(again, copyA) {
		t.Fatalf("A's copy changed: %+v", again)
	}
	if got := f.latest(t, spectator); got.CopyID != "" {
		t.Fatalf("spectator owns a copy: %+v", got)
	}
	for i, want := range []struct{ a, b bool }{{true, true}, {true, false}, {true, true}, {false, false}, {false, true}} {
		names := sceneNames(copyB.Scenes[i]) + ","
		if i == 3 {
			want.b = true // the exiter's side still sees its fallen ally
		}
		if strings.Contains(names, a.Name+",") != want.a || strings.Contains(names, b.Name+",") != want.b {
			t.Fatalf("scene %d members = %s, want %+v", i+1, names, want)
		}
		if s := copyB.Scenes[i]; s.Color != a.Color {
			t.Fatalf("scene %d color = %q, want the leader's %q", i+1, s.Color, a.Color)
		}
	}
}

// Timeout is not an exit: the idle cleanup records and copies nothing.
func TestNormalRunReplayIgnoresTimeout(t *testing.T) {
	f := newReplayFixture(t, 2)
	runID := f.timeoutParty(t, "normal")
	if n := f.staged(t, runID); n != 1 {
		t.Fatalf("staged %d scenes, want the one operation", n)
	}
	for _, c := range f.actors {
		if got := f.latest(t, c); got.CopyID != "" || got.Pending {
			t.Fatalf("timeout copied %+v", got)
		}
	}
}

func TestNormalRunReplayFailuresKeepGameplayConsistent(t *testing.T) {
	f := newReplayFixture(t, 1)
	c := f.actors[0]
	first := f.enter(t, "normal").Command.RunID

	// Staging failure: nothing of the command commits.
	strike := f.earnCommand(t, first, 0)
	before := readStockRoom(t, f.normalFixture, first)
	f.scenes.failScene.Store(true)
	if _, err := f.svc.Command(t.Context(), strike); err == nil {
		t.Fatal("staging failure accepted")
	}
	if err := f.svc.Speak(t.Context(), runhost.Speech{PlayerID: c.PlayerID, ActorID: c.ID, RoomID: first, Text: "lost"}); err == nil {
		t.Fatal("staging failure accepted a comment")
	}
	f.scenes.failScene.Store(false)
	after, err := f.chars.FindByID(t.Context(), c.ID)
	if room := readStockRoom(t, f.normalFixture, first); err != nil || after.Money != c.Money || f.staged(t, first) != 0 || !reflect.DeepEqual(room, before) {
		t.Fatalf("staging failure leaked: %+v %v, staged %d", after, err, f.staged(t, first))
	}

	// Lost commit acknowledgement: the confirmed exit publishes.
	f.command(t, strike)
	exit := f.exitCommand(t, first, 0)
	f.store.loseCommit.Store(true)
	receipt := f.command(t, exit)
	old := f.latest(t, c)
	if receipt.ReplayPending || old.CopyID != receipt.ReplayCopy || len(old.Scenes) != 1 {
		t.Fatalf("receipt %+v, archive %+v", receipt, old)
	}

	// Publication failure: the exit stands, the old copy stays readable, and
	// resending the command after a restart resumes only the copy.
	entry, err := f.svc.Enroll(t.Context(), c.PlayerID, id.New(), runhost.Admission{ActorID: c.ID, Name: "solo-again", StageID: adventure.StarterAdventure, Mode: "normal", Speed: 3})
	if err != nil {
		t.Fatal(err)
	}
	second := entry.Command.RunID
	f.earn(t, second, 0)
	f.speak(t, second, c, "bye", "")
	exit = f.exitCommand(t, second, 0)
	f.scenes.failPublish.Store(true)
	receipt = f.command(t, exit)
	if got := f.latest(t, c); receipt.ReplayCopy == "" || !receipt.ReplayPending || got.CopyID != old.CopyID || !got.Pending {
		t.Fatalf("receipt %+v, archive %+v", receipt, got)
	}
	paid, err := f.chars.FindByID(t.Context(), c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if again := f.command(t, exit); !again.ReplayPending {
		t.Fatal("still-failing publication reported saved")
	}
	f.scenes.failPublish.Store(false)
	f.restart(t)
	wrong := exit
	wrong.Version++
	if got, err := f.svc.GetRunReceipt(t.Context(), wrong); !errors.Is(err, runhost.ErrConflict) || got != nil {
		t.Fatalf("conflicting receipt = %+v %v", got, err)
	}
	if got := f.latest(t, c); got.CopyID != old.CopyID || !got.Pending {
		t.Fatalf("conflicting receipt published replay = %+v", got)
	}
	stored, err := f.svc.GetRunReceipt(t.Context(), exit)
	if err != nil || stored == nil || stored.ReplayPending || stored.ReplayCopy != receipt.ReplayCopy {
		t.Fatalf("retried receipt = %+v %v", stored, err)
	}
	if got := f.latest(t, c); got.CopyID != receipt.ReplayCopy || got.Pending || len(got.Scenes) != 2 {
		t.Fatalf("recovered archive = %+v", got)
	}
	if now, err := f.chars.FindByID(t.Context(), c.ID); err != nil || !reflect.DeepEqual(now, paid) {
		t.Fatalf("recovery changed the character: %+v %v", now, err)
	}
}

func TestNormalRunReplayEmptyExitResumesPendingPublication(t *testing.T) {
	f := newReplayFixture(t, 1)
	c := f.actors[0]
	copyStatus := func(copyID string) string {
		t.Helper()
		var status string
		if err := f.db.QueryRow(`SELECT status FROM replay_archive_copies WHERE id = ?`, copyID).Scan(&status); err != nil {
			t.Fatal(err)
		}
		return status
	}
	copyCount := func(runID string) int {
		t.Helper()
		var n int
		if err := f.db.QueryRow(`SELECT COUNT(*) FROM replay_archive_copies WHERE run_id = ?`, runID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	enroll := func(name string) string {
		t.Helper()
		entry, err := f.svc.Enroll(t.Context(), c.PlayerID, id.New(), runhost.Admission{
			ActorID: c.ID, Name: name, StageID: adventure.StarterAdventure, Mode: "normal", Speed: 3,
		})
		if err != nil {
			t.Fatal(err)
		}
		return entry.Command.RunID
	}

	first := f.enter(t, "normal").Command.RunID
	f.earn(t, first, 0)
	firstExit := f.command(t, f.exitCommand(t, first, 0))
	old := f.latest(t, c)
	if firstExit.ReplayPending || old.CopyID != firstExit.ReplayCopy || len(old.Scenes) != 1 {
		t.Fatalf("initial receipt %+v, archive %+v", firstExit, old)
	}

	// Stage a newer copy whose publication fails.
	second := enroll("second-pending")
	f.earn(t, second, 0)
	f.speak(t, second, c, "bye", "")
	f.scenes.failPublish.Store(true)
	failed := f.command(t, f.exitCommand(t, second, 0))
	if got := f.latest(t, c); failed.ReplayCopy == "" || !failed.ReplayPending || got.CopyID != old.CopyID || !got.Pending {
		t.Fatalf("failed exit receipt %+v, archive %+v", failed, got)
	}
	if got := copyStatus(failed.ReplayCopy); got != "pending" {
		t.Fatalf("copy status = %q, want pending", got)
	}

	// While publication still fails, an empty exit commits cleanly without
	// attributing a pending copy to itself or overwriting the readable archive.
	third := enroll("third-empty-fail")
	emptyFail := f.command(t, f.exitCommand(t, third, 0))
	if emptyFail.Disposition != "exit" || emptyFail.ReplayCopy != "" || emptyFail.ReplayPending {
		t.Fatalf("empty exit during failure = %+v", emptyFail)
	}
	if got := f.latest(t, c); got.CopyID != old.CopyID || !got.Pending || copyCount(third) != 0 || copyStatus(failed.ReplayCopy) != "pending" {
		t.Fatalf("after failed empty exit: archive %+v, copies %d, status %q", got, copyCount(third), copyStatus(failed.ReplayCopy))
	}

	// Restoring publication leaves GET read-only until the next confirmed exit.
	f.scenes.failPublish.Store(false)
	if got := f.latest(t, c); got.CopyID != old.CopyID || !got.Pending || copyStatus(failed.ReplayCopy) != "pending" {
		t.Fatalf("GET published pending copy: archive %+v, status %q", got, copyStatus(failed.ReplayCopy))
	}

	// An empty exit resumes the prior pending copy without staging a new one.
	fourth := enroll("fourth-empty-recover")
	emptyRecover := f.command(t, f.exitCommand(t, fourth, 0))
	if emptyRecover.Disposition != "exit" || emptyRecover.ReplayCopy != "" || emptyRecover.ReplayPending {
		t.Fatalf("recovering empty exit = %+v", emptyRecover)
	}
	if got := f.latest(t, c); got.CopyID != failed.ReplayCopy || got.Pending || len(got.Scenes) != 2 || copyCount(fourth) != 0 || copyStatus(failed.ReplayCopy) != "published" {
		t.Fatalf("after recovering empty exit: archive %+v, copies %d, status %q", got, copyCount(fourth), copyStatus(failed.ReplayCopy))
	}

	// A subsequent empty exit with no pending copies preserves the published archive.
	fifth := enroll("fifth-empty-keep")
	emptyKeep := f.command(t, f.exitCommand(t, fifth, 0))
	if emptyKeep.Disposition != "exit" || emptyKeep.ReplayCopy != "" || emptyKeep.ReplayPending {
		t.Fatalf("subsequent empty exit = %+v", emptyKeep)
	}
	if got := f.latest(t, c); got.CopyID != failed.ReplayCopy || got.Pending || len(got.Scenes) != 2 || copyCount(fifth) != 0 {
		t.Fatalf("subsequent empty exit changed archive: %+v, copies %d", got, copyCount(fifth))
	}
}

func TestNormalRunReplayConcurrentOperationsAndExits(t *testing.T) {
	f := newReplayFixture(t, 2)
	_, lobby := f.waitingParty(t, "normal")
	entry, err := f.svc.EnterParty(t.Context(), f.actors[0].PlayerID, f.actors[0].ID, lobby)
	if err != nil {
		t.Fatal(err)
	}
	runID := entry.Command.RunID
	idle := f.idleCommand(t, runID, 0)
	var accepted atomic.Int64
	testutil.RunConcurrentStressTest(t, testutil.GetStressConfig(), func(w, op int) error {
		var err error
		c := f.actors[w%2]
		if op%2 == 0 {
			err = f.svc.Speak(context.Background(), runhost.Speech{PlayerID: c.PlayerID, ActorID: c.ID, RoomID: runID, Text: fmt.Sprintf("%d-%d", w, op)})
		} else {
			f.clock.add(3 * time.Second)
			cmd := idle
			cmd.PlayerID, cmd.ActorID, cmd.ID = c.PlayerID, c.ID, id.New()
			var r *adventure.NormalRun
			if r, err = f.store.FindRun(context.Background(), runID); err == nil {
				cmd.Version = r.Version
				_, err = f.svc.Command(context.Background(), cmd)
			}
		}
		if err == nil {
			accepted.Add(1)
		}
		if errors.Is(err, runhost.ErrConflict) || errors.Is(err, runhost.ErrCooldown) {
			return nil
		}
		return err
	})
	if n := f.staged(t, runID); int64(n) != accepted.Load() {
		t.Fatalf("staged %d scenes for %d accepted operations", n, accepted.Load())
	}

	// Racing exits, each sent twice: one copies before the other's exit scene.
	exit := func(actor int) func() error {
		c := f.actors[actor]
		return func() error {
			for {
				r, err := f.store.FindRun(context.Background(), runID)
				if err != nil {
					return err
				}
				if r == nil {
					return errors.New("run disposed before the exit")
				}
				f.clock.add(3 * time.Second)
				cmd := runhost.Command{PlayerID: c.PlayerID, ActorID: c.ID, RunID: runID, ID: id.New(), Version: r.Version, Action: "exit"}
				errs := testutil.RunRace(
					func() error { _, err := f.svc.Command(context.Background(), cmd); return err },
					func() error { _, err := f.svc.Command(context.Background(), cmd); return err })
				if err := errors.Join(errs...); !errors.Is(err, runhost.ErrConflict) {
					return err
				}
			}
		}
	}
	if err0, err1 := testutil.RunRace2(exit(0), exit(1)); err0 != nil || err1 != nil {
		t.Fatal(err0, err1)
	}
	short, long := f.latest(t, f.actors[0]), f.latest(t, f.actors[1])
	if len(short.Scenes) > len(long.Scenes) {
		short, long = long, short
	}
	n := int(accepted.Load())
	if len(short.Scenes) != n || len(long.Scenes) != n+1 || short.Pending || long.Pending || !reflect.DeepEqual(long.Scenes[:n], short.Scenes) {
		t.Fatalf("copies hold %d and %d scenes after %d operations", len(short.Scenes), len(long.Scenes), n)
	}
	var copies int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM replay_archive_copies WHERE run_id = ?`, runID).Scan(&copies); err != nil || copies != 2 {
		t.Fatalf("copies = %d %v", copies, err)
	}
}

func TestNormalRunReplayWaitingPartyLobbyLifecycle(t *testing.T) {
	addr := os.Getenv("PARTY2_VALKEY_ADDR")
	if addr == "" {
		t.Skip("PARTY2_VALKEY_ADDR is required")
	}
	client, err := valkey.NewClient(valkey.ClientOption{InitAddress: []string{addr}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)

	lobbyStore := replay.NewValkeyLobbySceneStore(client, timer.RoomIdle{})
	f := newLobbyReplayFixture(t, 2, lobbyStore)

	adm, lobbyID := f.waitingParty(t, "normal")
	t.Cleanup(func() { _ = lobbyStore.Delete(context.Background(), lobbyID) })
	adm.service.SetLobbyDisposeHook(f.scenes.DeleteLobbyScenes)
	adm.service.SetLobbyReplayCopier(f.scenes)
	f.cfg.WaitingScenes = f.scenes.PrepareAdoptLobbyScenes
	f.restart(t)

	actor0 := corebattle.LifetimeActor{ID: f.actors[0].ID, Name: f.actors[0].Name, TeamID: "allies", HP: 100, MaxHP: 100, Tension: 1}
	actor1 := corebattle.LifetimeActor{ID: f.actors[1].ID, Name: f.actors[1].Name, TeamID: "allies", HP: 100, MaxHP: 100, Tension: 1}

	// Stage two pre-run scenes in the waiting Adventure party lobby.
	for i, text := range []string{"ロビー発言1", "ロビー発言2"} {
		err := f.scenes.StageLobbyScene(t.Context(), lobbyID, runhost.SceneFacts{
			CommandID: fmt.Sprintf("lobby-cmd-%d", i+1),
			ActorID:   f.actors[0].ID,
			SceneView: runhost.SceneView{Title: "はじまりの森", Floor: 0, Background: adventure.StarterAdventure, Color: f.actors[0].Color},
			Team:      "allies",
			Actors:    []corebattle.LifetimeActor{actor0, actor1},
			Log:       []runhost.LogRow{{Entry: placelog.Entry{Name: f.actors[0].Name, Text: text}}},
		})
		if err != nil {
			t.Fatalf("StageLobbyScene %d: %v", i+1, err)
		}
	}

	// Retention sweep while the lobby is active must preserve its pre-run scenes.
	if err := f.store.RetireDisposedRuns(t.Context(), 0, 50); err != nil {
		t.Fatalf("RetireDisposedRuns: %v", err)
	}
	staged, err := lobbyStore.Read(t.Context(), lobbyID)
	if err != nil || len(staged) != 2 {
		t.Fatalf("pre-run scenes after retention sweep = (%d, %v), want 2", len(staged), err)
	}

	// Start the run: the start transaction adopts pre-run scenes into SQL.
	entry, err := f.svc.EnterParty(t.Context(), f.actors[0].PlayerID, f.actors[0].ID, lobbyID)
	if err != nil {
		t.Fatalf("EnterParty: %v", err)
	}
	runID := entry.Command.RunID
	if err := f.scenes.DeleteLobbyScenes(t.Context(), lobbyID); err != nil {
		t.Fatalf("DeleteLobbyScenes: %v", err)
	}
	if n := f.staged(t, runID); n != 2 {
		t.Fatalf("adopted SQL scenes = %d, want 2", n)
	}
	if left, err := lobbyStore.Read(t.Context(), lobbyID); err != nil || len(left) != 0 {
		t.Fatalf("Valkey staging after handoff cleanup = (%d, %v), want 0", len(left), err)
	}

	// Perform one in-run operation and exit: copied personal Replay starts with the two lobby scenes.
	f.send(t, runID, 0, "advance", "")
	f.command(t, f.exitCommand(t, runID, 0))
	got := f.latest(t, f.actors[0])
	if got.Total != 3 || len(got.Scenes) != 3 {
		t.Fatalf("copied replay = total %d len %d, want 3", got.Total, len(got.Scenes))
	}
	if got.Scenes[0].Floor != 0 || len(got.Scenes[0].Comments) != 1 || got.Scenes[0].Comments[0].Text != "ロビー発言1" {
		t.Fatalf("scene 0 = %+v", got.Scenes[0])
	}
	if got.Scenes[1].Floor != 0 || len(got.Scenes[1].Comments) != 1 || got.Scenes[1].Comments[0].Text != "ロビー発言2" {
		t.Fatalf("scene 1 = %+v", got.Scenes[1])
	}

	// Disposing a waiting lobby without starting cleans up unadopted staging.
	disposed, err := adm.service.CreateParty(t.Context(), f.actors[0].ID, party.CreatePartyRequest{
		Name: "disposed-lobby", StageID: adventure.StarterAdventure, Speed: 3, MaxMembers: 4,
	})
	if err != nil {
		t.Fatalf("CreateParty disposed: %v", err)
	}
	t.Cleanup(func() { _ = lobbyStore.Delete(context.Background(), disposed.Party.ID) })
	if err := f.scenes.StageLobbyScene(t.Context(), disposed.Party.ID, runhost.SceneFacts{
		CommandID: "disposed-cmd", ActorID: f.actors[0].ID,
		SceneView: runhost.SceneView{Title: "はじまりの森", Floor: 0, Background: adventure.StarterAdventure},
		Team:      "allies", Actors: []corebattle.LifetimeActor{actor0},
	}); err != nil {
		t.Fatalf("StageLobbyScene disposed: %v", err)
	}
	if _, err := adm.service.LeaveParty(t.Context(), disposed.Party.ID, f.actors[0].ID); err != nil {
		t.Fatalf("LeaveParty disposed: %v", err)
	}
	if left, err := lobbyStore.Read(t.Context(), disposed.Party.ID); err != nil || len(left) != 0 {
		t.Fatalf("disposed lobby staging = (%d, %v), want 0", len(left), err)
	}
	disposedCopy := f.latest(t, f.actors[0])
	if disposedCopy.Total != 1 || len(disposedCopy.Scenes) != 1 || disposedCopy.Scenes[0].Floor != 0 {
		t.Fatalf("last-member leave copy = %+v, want 1 floor-0 scene", disposedCopy)
	}
}

func TestNormalRunReplayWaitingPartyLeaveCopiesScenes(t *testing.T) {
	addr := os.Getenv("PARTY2_VALKEY_ADDR")
	if addr == "" {
		t.Skip("PARTY2_VALKEY_ADDR is required")
	}
	client, err := valkey.NewClient(valkey.ClientOption{InitAddress: []string{addr}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)

	lobbyStore := replay.NewValkeyLobbySceneStore(client, timer.RoomIdle{})
	f := newLobbyReplayFixture(t, 2, lobbyStore)

	adm, lobbyID := f.waitingParty(t, "normal")
	t.Cleanup(func() { _ = lobbyStore.Delete(context.Background(), lobbyID) })
	// Build a party.Service wired with TransactionProvider matching cmd/party2 production setup.
	partySvc, err := party.NewService(adm.repo, f.chars, normalPartyStages{f.cfg.Stages, f.history}, adventure.CalculateExitFatigue,
		partytest.WithStubs(f.chars),
		party.WithTransactionProvider(database.NewTransactionProvider(f.db)))
	if err != nil {
		t.Fatal(err)
	}
	partySvc.SetLobbyBoundaries(map[string]party.LobbyBoundary{
		"": f.svc, party.KindDungeon: f.svc, party.KindChallenge: f.svc,
	})
	partySvc.SetLobbyDisposeHook(f.scenes.DeleteLobbyScenes)
	partySvc.SetLobbyReplayCopier(f.scenes)

	actor0 := corebattle.LifetimeActor{ID: f.actors[0].ID, Name: f.actors[0].Name, TeamID: "allies", HP: 100, MaxHP: 100, Tension: 1}
	actor1 := corebattle.LifetimeActor{ID: f.actors[1].ID, Name: f.actors[1].Name, TeamID: "allies", HP: 100, MaxHP: 100, Tension: 1}

	stageText := func(pid string, actor corecharacter.Character, cid, text string) {
		t.Helper()
		err := f.scenes.StageLobbyScene(t.Context(), pid, runhost.SceneFacts{
			CommandID: cid,
			ActorID:   actor.ID,
			SceneView: runhost.SceneView{Title: "はじまりの森", Floor: 0, Background: adventure.StarterAdventure, Color: actor.Color},
			Team:      "allies",
			Actors:    []corebattle.LifetimeActor{actor0, actor1},
			Log:       []runhost.LogRow{{Entry: placelog.Entry{Name: actor.Name, Text: text}}},
		})
		if err != nil {
			t.Fatalf("StageLobbyScene(%s): %v", cid, err)
		}
	}

	// 1. Partial leave copies staged scenes to the leaver while keeping Valkey staging for remaining members.
	stageText(lobbyID, f.actors[0], "leave-c1", "ロビー発言A")
	stageText(lobbyID, f.actors[1], "leave-c2", "ロビー発言B")
	if _, err := partySvc.LeaveParty(t.Context(), lobbyID, f.actors[1].ID); err != nil {
		t.Fatalf("LeaveParty(member): %v", err)
	}
	memberCopy := f.latest(t, f.actors[1])
	if memberCopy.Total != 2 || len(memberCopy.Scenes) != 2 ||
		memberCopy.Scenes[0].Comments[0].Text != "ロビー発言A" ||
		memberCopy.Scenes[1].Comments[0].Text != "ロビー発言B" {
		t.Fatalf("partial leave copy = %+v", memberCopy)
	}
	if staged, err := lobbyStore.Read(t.Context(), lobbyID); err != nil || len(staged) != 2 {
		t.Fatalf("staged scenes after partial leave = (%d, %v), want 2", len(staged), err)
	}

	// 2. Last-member leave copies all staged scenes to the leader and deletes Valkey staging.
	stageText(lobbyID, f.actors[0], "leave-c3", "ロビー発言C")
	if _, err := partySvc.LeaveParty(t.Context(), lobbyID, f.actors[0].ID); err != nil {
		t.Fatalf("LeaveParty(leader): %v", err)
	}
	leaderCopy := f.latest(t, f.actors[0])
	if leaderCopy.Total != 3 || len(leaderCopy.Scenes) != 3 || leaderCopy.Scenes[2].Comments[0].Text != "ロビー発言C" {
		t.Fatalf("last-member leave copy = %+v", leaderCopy)
	}
	if staged, err := lobbyStore.Read(t.Context(), lobbyID); err != nil || len(staged) != 0 {
		t.Fatalf("staged scenes after last leave = (%d, %v), want 0", len(staged), err)
	}

	// 3. Leaving with zero staged scenes preserves the existing personal Replay archive.
	emptyLobby, err := partySvc.CreateParty(t.Context(), f.actors[0].ID, party.CreatePartyRequest{
		Name: "empty-leave", StageID: adventure.StarterAdventure, Speed: 3, MaxMembers: 4,
	})
	if err != nil {
		t.Fatalf("CreateParty(empty): %v", err)
	}
	t.Cleanup(func() { _ = lobbyStore.Delete(context.Background(), emptyLobby.Party.ID) })
	if _, err := partySvc.LeaveParty(t.Context(), emptyLobby.Party.ID, f.actors[0].ID); err != nil {
		t.Fatalf("LeaveParty(empty): %v", err)
	}
	preserved := f.latest(t, f.actors[0])
	if preserved.CopyID != leaderCopy.CopyID || preserved.Total != 3 {
		t.Fatalf("empty leave altered archive: got %+v, want CopyID=%q Total=3", preserved, leaderCopy.CopyID)
	}

	// 4. Non-Adventure lobbies (Dungeon, Challenge) do not copy or create Replay archives.
	for _, kind := range []string{party.KindDungeon, party.KindChallenge} {
		pid := "nonadv-" + kind + "-" + id.New()
		p := party.Party{
			ID: pid, LeaderCharacterID: f.actors[0].ID, Name: kind, Kind: kind,
			StageID: adventure.StarterAdventure, Speed: 3, MaxMembers: 4, Status: party.StatusRecruiting,
		}
		m := party.Member{PartyID: pid, CharacterID: f.actors[0].ID, CharacterName: f.actors[0].Name, IsLeader: true,
			BattleActor: corebattle.LifetimeActor{HP: 100, MaxHP: 100}}
		if err := adm.repo.SaveParty(t.Context(), p, m); err != nil {
			t.Fatalf("SaveParty(%s): %v", kind, err)
		}
		t.Cleanup(func() {
			_ = adm.repo.CleanupParty(context.Background(), party.LobbyState{Party: p, Members: []party.Member{m}})
			_ = lobbyStore.Delete(context.Background(), pid)
		})
		stageText(pid, f.actors[0], "nonadv-"+kind, "無視されるべき発言")
		if _, err := partySvc.LeaveParty(t.Context(), pid, f.actors[0].ID); err != nil {
			t.Fatalf("LeaveParty(%s): %v", kind, err)
		}
		afterNonAdv := f.latest(t, f.actors[0])
		if afterNonAdv.CopyID != leaderCopy.CopyID {
			t.Fatalf("%s leave replaced archive: got %q, want %q", kind, afterNonAdv.CopyID, leaderCopy.CopyID)
		}
	}

	// 5. Publish failure keeps the leave committed with Pending=true, and a later Adventure leave resumes publication.
	pubFailLobby, err := partySvc.CreateParty(t.Context(), f.actors[0].ID, party.CreatePartyRequest{
		Name: "pub-fail", StageID: adventure.StarterAdventure, Speed: 3, MaxMembers: 4,
	})
	if err != nil {
		t.Fatalf("CreateParty(pub-fail): %v", err)
	}
	t.Cleanup(func() { _ = lobbyStore.Delete(context.Background(), pubFailLobby.Party.ID) })
	stageText(pubFailLobby.Party.ID, f.actors[0], "pub-fail-1", "保留中の発言")

	f.scenes.failPublish.Store(true)
	if _, err := partySvc.LeaveParty(t.Context(), pubFailLobby.Party.ID, f.actors[0].ID); err != nil {
		t.Fatalf("LeaveParty(publish fail): %v", err)
	}
	pendingCopy := f.latest(t, f.actors[0])
	if pendingCopy.CopyID != leaderCopy.CopyID || !pendingCopy.Pending {
		t.Fatalf("after publish failure = %+v, want CopyID=%q Pending=true", pendingCopy, leaderCopy.CopyID)
	}

	f.scenes.failPublish.Store(false)
	resumeLobby, err := partySvc.CreateParty(t.Context(), f.actors[0].ID, party.CreatePartyRequest{
		Name: "pub-resume", StageID: adventure.StarterAdventure, Speed: 3, MaxMembers: 4,
	})
	if err != nil {
		t.Fatalf("CreateParty(pub-resume): %v", err)
	}
	t.Cleanup(func() { _ = lobbyStore.Delete(context.Background(), resumeLobby.Party.ID) })
	if _, err := partySvc.LeaveParty(t.Context(), resumeLobby.Party.ID, f.actors[0].ID); err != nil {
		t.Fatalf("LeaveParty(pub-resume): %v", err)
	}
	resumed := f.latest(t, f.actors[0])
	if resumed.Pending || resumed.CopyID == leaderCopy.CopyID || resumed.Total != 1 || resumed.Scenes[0].Comments[0].Text != "保留中の発言" {
		t.Fatalf("resumed copy = %+v", resumed)
	}

	// 6. Retention sweep preserves the waiting-leave archive while it sits in the character's latest slot.
	if err := f.store.RetireDisposedRuns(t.Context(), 0, 50); err != nil {
		t.Fatalf("RetireDisposedRuns: %v", err)
	}
	afterRetire := f.latest(t, f.actors[0])
	if afterRetire.CopyID != resumed.CopyID || afterRetire.Total != 1 {
		t.Fatalf("after retention sweep = %+v, want CopyID=%q Total=1", afterRetire, resumed.CopyID)
	}
}
