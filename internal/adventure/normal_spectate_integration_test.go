package adventure_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/runhost"
)

// ＠けんがく (quest.cgi:1109–1156): a non-member watches a room allowing
// visitors after the password check, from the waiting lobby into its run,
// and neither admission nor observation changes the run.
func TestNormalRunSpectatingFromLobbyIntoRun(t *testing.T) {
	ctx := context.Background()
	f := newNormalFixture(t, 2)
	a, lobby := f.waitingParty(t, "normal", func(r *party.CreatePartyRequest) { r.AllowSpectators, r.Password, r.MaxMembers = true, " pw ", 2 })
	viewer, err := database.CreateTestCharacterWithFunds(ctx, f.db, id.New()[:8], 100)
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, f.db, viewer)
	waiting := runhost.WaitingRooms(a.service.WaitingRoom)
	if err := waiting.AdmitSpectator(ctx, lobby, "bad"); !errors.Is(err, runhost.ErrInvalidPassword) {
		t.Fatalf("lobby wrong password: %v", err)
	}
	if err := waiting.AdmitSpectator(ctx, lobby, "pw"); err != nil {
		t.Fatalf("lobby spectate: %v", err)
	}
	if err := f.svc.AdmitSpectator(ctx, lobby, "pw"); !errors.Is(err, runhost.ErrNotFound) {
		t.Fatalf("run before start: %v", err)
	}

	leader := f.actors[0]
	entry, err := f.svc.EnterParty(ctx, leader.PlayerID, leader.ID, lobby)
	if err != nil {
		t.Fatal(err)
	}
	runID := entry.Command.RunID
	adm, err := f.store.FindAdmission(ctx, runID)
	if err != nil || adm == nil || !adm.AllowSpectators || adm.PasswordHash == "" || adm.PasswordHash == "pw" || !runhost.PasswordMatches(adm.PasswordHash, "pw") {
		t.Fatalf("frozen admission: %+v %v", adm, err)
	}
	// The started run answers for the lobby's room ID.
	for _, tc := range []struct {
		password string
		want     error
	}{{"bad", runhost.ErrInvalidPassword}, {"", runhost.ErrInvalidPassword}, {"pw", nil}} {
		if err := f.svc.AdmitSpectator(ctx, lobby, tc.password); !errors.Is(err, tc.want) {
			t.Fatalf("password %q: %v", tc.password, err)
		}
	}
	f.send(t, runID, 0, "advance", "")
	before, err := f.store.FindRun(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	view, err := f.svc.SpectateRoom(ctx, viewer.ID, lobby)
	if err != nil || view == nil || view.RunID != runID || view.Name != "normal-run" || len(view.Actors) != len(before.Battle.Actors) {
		t.Fatalf("spectation: %+v %v", view, err)
	}
	var actions []string
	for _, c := range view.Choices {
		actions = append(actions, c.Action)
	}
	if !reflect.DeepEqual(actions, []string{"whisper", "exit", "screenshot", "comment"}) {
		t.Fatalf("spectator choices %v", actions)
	}
	if member, err := f.svc.SpectateRoom(ctx, leader.ID, lobby); err != nil || member != nil {
		t.Fatalf("member spectated its own run: %+v %v", member, err)
	}
	// A spectator holds no enrollment, so no run command reaches the run.
	if _, err := f.svc.Command(ctx, runhost.Command{PlayerID: viewer.PlayerID, ActorID: viewer.ID, RunID: runID, ID: "peek", Version: before.Version, Action: "attack"}); err == nil {
		t.Fatal("spectator command accepted")
	}
	after, err := f.store.FindRun(ctx, runID)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("spectating changed the run:\n%+v\n%+v %v", before, after, err)
	}
}

// A room created without 見学可 rejects spectators.
func TestNormalRunSpectatingRejectsClosedRooms(t *testing.T) {
	ctx := context.Background()
	f := newNormalFixture(t, 2)
	_, lobby := f.waitingParty(t, "normal")
	if _, err := f.svc.EnterParty(ctx, f.actors[0].PlayerID, f.actors[0].ID, lobby); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.AdmitSpectator(ctx, lobby, ""); !errors.Is(err, runhost.ErrSpectatorsNotAllowed) {
		t.Fatalf("closed run: %v", err)
	}
	if view, err := f.svc.SpectateRoom(ctx, "viewer", lobby); err != nil || view != nil {
		t.Fatalf("closed spectation: %+v %v", view, err)
	}
	viewer, err := database.CreateTestCharacterWithFunds(ctx, f.db, id.New()[:8], 100)
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, f.db, viewer)
	if err := f.svc.Speak(ctx, runhost.Speech{PlayerID: viewer.PlayerID, ActorID: viewer.ID, RoomID: lobby, Text: "x"}); !errors.Is(err, runhost.ErrNotParticipant) {
		t.Fatalf("outsider spoke in a closed room: %v", err)
	}
}

// A solo room is spectated by its run ID with the start's password, which the
// replay of the same start does not need.
func TestNormalRunSoloRoomPassword(t *testing.T) {
	ctx := context.Background()
	f := newNormalFixture(t, 1)
	c := f.actors[0]
	start := runhost.Admission{ActorID: c.ID, Name: "solo-quest", StageID: adventure.StarterAdventure, Mode: "normal", Speed: 3, AllowSpectators: true, Password: "pw"}
	entry, err := f.svc.Enroll(ctx, c.PlayerID, "solo-pw", start)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.AdmitSpectator(ctx, entry.Command.RunID, "bad"); !errors.Is(err, runhost.ErrInvalidPassword) {
		t.Fatalf("wrong password: %v", err)
	}
	if err := f.svc.AdmitSpectator(ctx, entry.Command.RunID, "pw"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(entry.Command.Input, "password_hash") || strings.Contains(entry.Command.Input, `"pw"`) {
		t.Fatal("verifier stored in the command identity")
	}
	adm, err := f.store.FindAdmission(ctx, entry.Command.RunID)
	if err != nil || adm == nil || adm.PasswordHash == "" || strings.Contains(entry.Command.Input, adm.PasswordHash) {
		t.Fatalf("verifier leaked into command identity: adm=%+v err=%v", adm, err)
	}
	again, err := f.svc.ReplaySolo(ctx, c.PlayerID, "solo-pw", start)
	wantReceipt := entry
	wantReceipt.SoloAnnouncement = nil
	if err != nil || again == nil || again.SoloAnnouncement != nil || !reflect.DeepEqual(*again, wantReceipt) {
		t.Fatalf("replay: %+v %v", again, err)
	}
}

// After combat travel, the public quest list and spectator view both report the
// current stage while Admission keeps the enrolled stage for replay.
func TestNormalRunPublicViewsFollowTravelStage(t *testing.T) {
	ctx := context.Background()
	f := newNormalFixture(t, 1)
	addTravelTool(t, f, 0, "item-066")
	c := f.actors[0]
	viewer, err := database.CreateTestCharacterWithFunds(ctx, f.db, id.New()[:8], 100)
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, f.db, viewer)
	start := runhost.Admission{ActorID: c.ID, Name: "travel-quest", StageID: adventure.StarterAdventure, Mode: "normal", Speed: 3, AllowSpectators: true}
	entry, err := f.svc.Enroll(ctx, c.PlayerID, "travel-public", start)
	if err != nil {
		t.Fatal(err)
	}
	runID := entry.Command.RunID
	f.send(t, runID, 0, "advance", "")

	findRoom := func(rooms []runhost.QuestRoom) (runhost.QuestRoom, bool) {
		for _, room := range rooms {
			if room.RoomID == runID {
				return room, true
			}
		}
		return runhost.QuestRoom{}, false
	}

	// Before travel, both public views report the enrolled stage.
	rooms, err := f.svc.ListQuestRooms(ctx)
	room, found := findRoom(rooms)
	if err != nil || !found || room.StageID != adventure.StarterAdventure {
		t.Fatalf("pre-travel quest list: found=%v room=%+v err=%v", found, room, err)
	}
	view, err := f.svc.SpectateRoom(ctx, viewer.ID, runID)
	if err != nil || view == nil || view.StageID != adventure.StarterAdventure {
		t.Fatalf("pre-travel spectate: %+v err=%v", view, err)
	}

	// Travel via item-066 (ラーの鏡 -> stage-15 鏡の世界).
	if _, err := f.svc.Command(ctx, travelCommand(t, f, runID, 0, `{}`)); err != nil {
		t.Fatalf("travel command: %v", err)
	}
	rooms, err = f.svc.ListQuestRooms(ctx)
	room, found = findRoom(rooms)
	if err != nil || !found || room.StageID != "stage-15" || room.Round != 1 {
		t.Fatalf("post-travel quest list: found=%v room=%+v err=%v", found, room, err)
	}
	view, err = f.svc.SpectateRoom(ctx, viewer.ID, runID)
	obs, ok := view.Room.(adventure.StageObservation)
	if err != nil || view == nil || view.StageID != "stage-15" || view.Round != 1 || !ok || obs.StageName != "鏡の世界" {
		t.Fatalf("post-travel spectate: %+v err=%v", view, err)
	}
	adm, err := f.store.FindAdmission(ctx, runID)
	if err != nil || adm == nil || adm.StageID != adventure.StarterAdventure {
		t.Fatalf("stored admission changed after travel: %+v err=%v", adm, err)
	}
	again, err := f.svc.ReplaySolo(ctx, c.PlayerID, "travel-public", start)
	if err != nil || again == nil || again.Command.RunID != runID {
		t.Fatalf("enrollment replay after travel: %+v err=%v", again, err)
	}
}
