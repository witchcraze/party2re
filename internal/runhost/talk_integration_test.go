package runhost_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/runhost"
)

func talkTexts(rows []runhost.LogRow) []string {
	texts := []string{}
	for _, r := range rows {
		texts = append(texts, r.Text)
	}
	return texts
}

// Members, fallen ones included, and spectators talk in the room's log. Talk
// renews the room and leaves the version members prepare commands against.
func TestRunTalkIntegration(t *testing.T) {
	f := newSysFixture(t, 6)
	ctx := context.Background()
	slot := "test:" + id.New()
	runID := f.open(t, slot)
	member, fallen, spectator, stranger := f.character(t), f.character(t), f.character(t), f.character(t)
	for _, c := range []corecharacter.Character{member, fallen} {
		if _, err := f.svc.Join(ctx, c.PlayerID, c.ID, runID, id.New()); err != nil {
			t.Fatal(err)
		}
	}
	f.stage(t, runID, "$.battle.actors[2].HP", 0)
	if a := f.room(t, slot).Actor(fallen.ID); a == nil || a.HP != 0 {
		t.Fatalf("fallen member = %+v", a)
	}
	f.stage(t, runID, `$.last_actions."`+member.ID+`"`, f.clock.Now().Format(time.RFC3339Nano))
	speak := func(c corecharacter.Character, text, recipient string) error {
		return f.svc.Speak(ctx, runhost.Speech{PlayerID: c.PlayerID, ActorID: c.ID, RoomID: runID, Text: text, RecipientID: recipient})
	}

	version := f.version(t, runID)
	for _, c := range []corecharacter.Character{member, fallen, spectator} {
		f.clock.nanos.Add(int64(time.Second))
		if err := speak(c, "comment", ""); err != nil {
			t.Fatal(err)
		}
		r := f.room(t, slot)
		row := r.Log[len(r.Log)-1]
		if row.SpeakerCharacterID != c.ID || row.Name != c.Name || row.Color != c.Color || row.Text != "comment" || row.Operation != nil || !r.LastActivity.Equal(f.clock.Now()) {
			t.Fatalf("comment = %+v, activity %v", row, r.LastActivity)
		}
	}

	// Only a member's whisper waits for the action interval.
	if err := speak(member, "early", spectator.ID); !errors.Is(err, runhost.ErrCooldown) {
		t.Fatalf("whisper in cooldown: %v", err)
	}
	if err := speak(spectator, "w1", member.ID); err != nil {
		t.Fatal(err)
	}
	f.clock.nanos.Add(int64(12 * time.Second))
	if err := speak(member, "w2", spectator.ID); err != nil {
		t.Fatal(err)
	}
	if err := speak(fallen, "w3", stranger.ID); err != nil {
		t.Fatal(err)
	}
	if got := f.version(t, runID); got != version {
		t.Fatalf("talk moved the version %d to %d", version, got)
	}

	public := []string{"comment", "comment", "comment"}
	for _, tc := range []struct {
		viewer string
		want   []string
	}{{spectator.ID, []string{"w2", "w1"}}, {stranger.ID, []string{"w3"}}, {id.New(), nil}} {
		view, err := f.svc.SpectateRoom(ctx, tc.viewer, runID)
		if err != nil || !slices.Equal(talkTexts(view.Log), slices.Concat(tc.want, public)) {
			t.Fatalf("spectator log: %+v %v", view, err)
		}
		for _, c := range view.Choices {
			if c.Submittable != c.Kind.Talk() {
				t.Fatalf("spectator choice %+v", c)
			}
		}
	}

	forged := runhost.Speech{PlayerID: member.PlayerID, ActorID: spectator.ID, RoomID: runID, Text: "x"}
	if err := f.svc.Speak(ctx, forged); !errors.Is(err, runhost.ErrForbidden) {
		t.Fatalf("forged speaker: %v", err)
	}
	if err := f.svc.Speak(ctx, runhost.Speech{PlayerID: member.PlayerID, ActorID: member.ID, RoomID: "gone", Text: "x"}); !errors.Is(err, runhost.ErrNotFound) {
		t.Fatalf("missing room: %v", err)
	}
	if got := f.log(t, slot); len(got) != 6 {
		t.Fatalf("rejected talk wrote: %v", talkTexts(got))
	}
}

// Talk racing a prepared command loses no row and never conflicts with it.
func TestRunTalkDuringCommandIntegration(t *testing.T) {
	f := newSysFixture(t, 6)
	ctx := context.Background()
	slot := "test:" + id.New()
	runID := f.open(t, slot)
	a, b, spectator := f.character(t), f.character(t), f.character(t)
	for _, c := range []corecharacter.Character{a, b} {
		if _, err := f.svc.Join(ctx, c.PlayerID, c.ID, runID, id.New()); err != nil {
			t.Fatal(err)
		}
	}
	exit := runhost.Command{PlayerID: a.PlayerID, ActorID: a.ID, RunID: runID, ID: id.New(), Version: f.version(t, runID), Action: "exit"}
	const n = 8
	errs := make([]error, n+1)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			errs[i] = f.svc.Speak(ctx, runhost.Speech{PlayerID: spectator.PlayerID, ActorID: spectator.ID, RoomID: runID, Text: fmt.Sprint(i)})
		})
	}
	wg.Go(func() { _, errs[n] = f.svc.Command(ctx, exit) })
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
	said := 0
	for _, row := range f.log(t, slot) {
		if row.SpeakerCharacterID == spectator.ID {
			said++
		}
	}
	if got := f.version(t, runID); said != n || got != exit.Version+1 {
		t.Fatalf("rows %d, version %d from %d", said, got, exit.Version)
	}
}
