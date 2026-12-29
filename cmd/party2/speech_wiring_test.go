package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/placelog"
)

func TestSpeechServiceProductionWiringWithoutHTTP(t *testing.T) {
	client := newIsolatedValkeyClient(t)
	f := newHookWiringFixture(t, client)
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()

	peer, err := database.CreateTestCharacter(ctx, f.db, "")
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, f.db, peer)

	outsider, err := database.CreateTestCharacter(ctx, f.db, "")
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, f.db, outsider)

	speech, err := newSpeechService(f.core, f.soc, f.cmbt, f.misc)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Facility public and private delivery, missing recipient, and ownership check without HTTP.
	bank := placelog.Place{Kind: placelog.KindFacility, ID: "bank"}
	if out, err := speech.Say(ctx, placelog.SayRequest{PlayerID: f.char.PlayerID, ActorID: f.char.ID, Place: bank, Text: "hello"}); err != nil || out.Private || out.Text != "hello" {
		t.Fatalf("facility Say = %+v, %v", out, err)
	}
	if out, err := speech.Whisper(ctx, placelog.WhisperRequest{
		PlayerID: f.char.PlayerID, ActorID: f.char.ID, Place: bank, RecipientName: peer.Name, Text: "secret",
		Format: func(name, body string) string { return "whisper>" + name + " " + body },
	}); err != nil || !out.Private || out.Text != "whisper>"+peer.Name+" secret" {
		t.Fatalf("facility Whisper = %+v, %v", out, err)
	}
	var missing placelog.RecipientNotFoundError
	if _, err := speech.Whisper(ctx, placelog.WhisperRequest{
		PlayerID: f.char.PlayerID, ActorID: f.char.ID, Place: bank, RecipientName: "Nobody", Text: "hi", Format: func(name, body string) string { return name + " " + body },
	}); !errors.As(err, &missing) {
		t.Fatalf("missing recipient err = %v", err)
	}
	if _, err := speech.Say(ctx, placelog.SayRequest{PlayerID: peer.PlayerID, ActorID: f.char.ID, Place: bank, Text: "spoof"}); !errors.Is(err, placelog.ErrSpeakerForbidden) {
		t.Fatalf("wrong player err = %v", err)
	}
	for viewer, want := range map[string]int{f.char.ID: 2, peer.ID: 2, outsider.ID: 1} {
		rows, err := f.soc.placeLog.Read(ctx, bank, viewer)
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != want {
			t.Fatalf("viewer %s saw %d rows, want %d", viewer, len(rows), want)
		}
	}

	// 2. Waiting Adventure party lobby: admission, publish-before-renew, invite recording, and concurrent access.
	created, err := f.cmbt.party.CreateParty(ctx, f.char.ID, party.CreatePartyRequest{
		Name: questName("SpeechParty"), StageID: "stage-00", Speed: 18, MaxMembers: 4, AllowSpectators: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	roomPlace := placelog.Place{Kind: placelog.KindQuestRoom, ID: created.Party.ID}

	if _, err := speech.Say(ctx, placelog.SayRequest{PlayerID: outsider.PlayerID, ActorID: outsider.ID, Place: roomPlace, Text: "intrude"}); !errors.Is(err, party.ErrCharacterNotInParty) {
		t.Fatalf("outsider Say = %v, want ErrCharacterNotInParty", err)
	}
	if rows, err := f.soc.placeLog.ReadAll(ctx, roomPlace); err != nil || len(rows) != 0 {
		t.Fatalf("outsider wrote rows: %+v, %v", rows, err)
	}

	if _, err := speech.Say(ctx, placelog.SayRequest{PlayerID: f.char.PlayerID, ActorID: f.char.ID, Place: roomPlace, Text: "ready"}); err != nil {
		t.Fatalf("member Say: %v", err)
	}
	if _, err := speech.Invite(ctx, placelog.InviteRequest{
		PlayerID: f.char.PlayerID, ActorID: f.char.ID, Kind: placelog.InviteParty, RoomID: "stale-room", RecipientName: peer.Name, Format: func(name, body string) string { return name + " " + body },
	}); !errors.Is(err, party.ErrCharacterNotInParty) {
		t.Fatalf("stale room invite err = %v", err)
	}
	if out, err := speech.Invite(ctx, placelog.InviteRequest{
		PlayerID: f.char.PlayerID, ActorID: f.char.ID, Kind: placelog.InviteParty, RoomID: created.Party.ID, RecipientName: peer.Name, Text: "join",
		Format: func(name, body string) string { return "invite>" + name + " " + body },
	}); err != nil || out.Speech == nil || !out.Speech.Private {
		t.Fatalf("party Invite = %+v, %v", out, err)
	}
	if rows, err := f.soc.placeLog.Read(ctx, placelog.QuestLobbyPlace, peer.ID); err != nil || len(rows) != 1 || rows[0].RecipientCharacterID != peer.ID {
		t.Fatalf("quest lobby invite rows = %+v, %v", rows, err)
	}
	if adopt, err := f.cmbt.replay.PrepareAdoptLobbyScenes(ctx, created.Party.ID); err != nil || adopt == nil {
		t.Fatalf("waiting party lobby replay scenes not staged: adopt=%v err=%v", adopt != nil, err)
	}

	// Concurrent speech from two admitted members serializes under the party
	// lobby lock: every call either commits once or is rejected with
	// ErrPartyNotRecruiting without publishing a row.
	if _, err := f.cmbt.party.JoinParty(ctx, created.Party.ID, peer.ID, ""); err != nil {
		t.Fatal(err)
	}
	const perActor = 4
	var wg sync.WaitGroup
	var succeeded atomic.Int64
	errCh := make(chan error, perActor*2)
	for i := range perActor {
		wg.Add(2)
		go func(i int) {
			defer wg.Done()
			_, err := speech.Say(ctx, placelog.SayRequest{
				PlayerID: f.char.PlayerID, ActorID: f.char.ID, Place: roomPlace, Text: fmt.Sprintf("leader-%d", i),
			})
			if err == nil {
				succeeded.Add(1)
				return
			}
			if !errors.Is(err, party.ErrPartyNotRecruiting) {
				errCh <- err
			}
		}(i)
		go func(i int) {
			defer wg.Done()
			_, err := speech.Whisper(ctx, placelog.WhisperRequest{
				PlayerID: peer.PlayerID, ActorID: peer.ID, Place: roomPlace, RecipientName: f.char.Name, Text: fmt.Sprintf("peer-%d", i), Format: func(name, body string) string { return name + " " + body },
			})
			if err == nil {
				succeeded.Add(1)
				return
			}
			if !errors.Is(err, party.ErrPartyNotRecruiting) {
				errCh <- err
			}
		}(i)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent waiting room speech error: %v", err)
	}
	rows, err := f.soc.placeLog.ReadAll(ctx, roomPlace)
	if err != nil {
		t.Fatal(err)
	}
	if got := succeeded.Load(); got == 0 || len(rows) != 1+int(got) {
		t.Fatalf("waiting room rows = %d, succeeded = %d (want >=1 and exact 1:1)", len(rows), got)
	}
}
