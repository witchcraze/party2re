package placelog_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/placelog"
)

type memoryLogStore struct {
	mu      sync.Mutex
	byPlace map[placelog.Place][]placelog.Entry
	err     error
	readErr error
	writes  int
	reads   int
}

func newMemoryLogStore() *memoryLogStore {
	return &memoryLogStore{byPlace: map[placelog.Place][]placelog.Entry{}}
}

func (s *memoryLogStore) Append(_ context.Context, p placelog.Place, entries ...placelog.Entry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return s.err
	}
	s.writes++
	for _, e := range entries {
		s.byPlace[p] = append([]placelog.Entry{e}, s.byPlace[p]...)
	}
	return nil
}

func (s *memoryLogStore) Read(_ context.Context, p placelog.Place, viewerID string) ([]placelog.Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reads++
	if s.readErr != nil {
		return nil, s.readErr
	}
	var out []placelog.Entry
	for _, e := range s.byPlace[p] {
		if e.VisibleTo(viewerID) {
			out = append(out, e)
		}
	}
	return out, nil
}

func (s *memoryLogStore) rows(p placelog.Place) []placelog.Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.byPlace[p])
}

type memoryMemberReader struct {
	byPlace map[placelog.Place][]placelog.Member
	err     error
	reads   atomic.Int64
}

func (m *memoryMemberReader) Read(_ context.Context, p placelog.Place, _ time.Time) ([]placelog.Member, error) {
	m.reads.Add(1)
	if m.err != nil {
		return nil, m.err
	}
	return slices.Clone(m.byPlace[p]), nil
}

type memorySpeakers struct {
	byID  map[string]corecharacter.Character
	err   error
	calls atomic.Int64
}

func (s *memorySpeakers) FindByID(_ context.Context, id string) (corecharacter.Character, error) {
	s.calls.Add(1)
	if s.err != nil {
		return corecharacter.Character{}, s.err
	}
	c, ok := s.byID[id]
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return c, nil
}

type memoryNames struct {
	byName map[string]corecharacter.Character
	err    error
	calls  atomic.Int64
}

func (n *memoryNames) FindByName(_ context.Context, name string) (corecharacter.Character, error) {
	n.calls.Add(1)
	if n.err != nil {
		return corecharacter.Character{}, n.err
	}
	c, ok := n.byName[name]
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return c, nil
}

func defaultSpeechFixture(t *testing.T) (*memoryLogStore, *memoryMemberReader, *memorySpeakers, *memoryNames) {
	t.Helper()
	hero := corecharacter.Character{ID: "hero", PlayerID: "p-hero", Name: "Hero", Color: "#00aa88"}
	bob := corecharacter.Character{ID: "bob", PlayerID: "p-bob", Name: "Bob", Color: "#cc5500"}
	carol := corecharacter.Character{ID: "carol", PlayerID: "p-carol", Name: "Carol", Color: "#3344ff"}
	return newMemoryLogStore(),
		&memoryMemberReader{byPlace: map[placelog.Place][]placelog.Member{
			placelog.QuestLobbyPlace:  {{CharacterID: "bob", Name: "Bob", Color: "#cc5500"}},
			placelog.CasinoLobbyPlace: {{CharacterID: "carol", Name: "Carol", Color: "#3344ff"}},
		}},
		&memorySpeakers{byID: map[string]corecharacter.Character{"hero": hero, "bob": bob, "carol": carol}},
		&memoryNames{byName: map[string]corecharacter.Character{"Hero": hero, "Bob": bob, "Carol": carol}}
}

func plainRow(name, body string) string { return name + " " + body }

// newSpeechService fills each unset room hook with one that fails the speech.
func newSpeechService(cfg placelog.SpeechConfig) (*placelog.SpeechService, error) {
	unexpected := errors.New("unexpected room hook")
	renew := func(context.Context, string, string, func(context.Context) error) error { return unexpected }
	if cfg.CasinoRenew == nil {
		cfg.CasinoRenew = renew
	}
	if cfg.WaitingRooms == nil {
		cfg.WaitingRooms = []placelog.WaitingRoom{{Renew: renew, NotFound: errors.New("room not found")}}
	}
	if cfg.RunSpeak == nil {
		cfg.RunSpeak = func(context.Context, placelog.RunSpeech) error { return unexpected }
	}
	if cfg.RecordWaitingRoomScene == nil {
		cfg.RecordWaitingRoomScene = func(context.Context, corecharacter.Character, string, func(context.Context) ([]placelog.Entry, error)) error {
			return unexpected
		}
	}
	if cfg.Invites == nil {
		cfg.Invites = map[placelog.InviteKind]placelog.InviteRoute{placelog.InvitePvP: {Admit: func(context.Context, string, string, string) error { return unexpected }}}
	}
	return placelog.NewSpeechService(cfg)
}

func TestNewSpeechServiceRejectsAMissingDependency(t *testing.T) {
	log, members, speakers, names := defaultSpeechFixture(t)
	renew := func(context.Context, string, string, func(context.Context) error) error { return nil }
	for name, remove := range map[string]func(*placelog.SpeechConfig){
		"":               func(*placelog.SpeechConfig) {},
		"log":            func(c *placelog.SpeechConfig) { c.Log = nil },
		"members":        func(c *placelog.SpeechConfig) { c.Members = nil },
		"speakers":       func(c *placelog.SpeechConfig) { c.Speakers = nil },
		"names":          func(c *placelog.SpeechConfig) { c.Names = nil },
		"casino renewer": func(c *placelog.SpeechConfig) { c.CasinoRenew = nil },
		"waiting rooms":  func(c *placelog.SpeechConfig) { c.WaitingRooms = nil },
		"waiting room renewer": func(c *placelog.SpeechConfig) {
			c.WaitingRooms = []placelog.WaitingRoom{{NotFound: errors.New("miss")}}
		},
		"waiting room miss": func(c *placelog.SpeechConfig) { c.WaitingRooms = []placelog.WaitingRoom{{Renew: renew}} },
		"run speaker":       func(c *placelog.SpeechConfig) { c.RunSpeak = nil },
		"scene recorder":    func(c *placelog.SpeechConfig) { c.RecordWaitingRoomScene = nil },
		"invites":           func(c *placelog.SpeechConfig) { c.Invites = nil },
		"invite admission": func(c *placelog.SpeechConfig) {
			c.Invites = map[placelog.InviteKind]placelog.InviteRoute{placelog.InvitePvP: {}}
		},
	} {
		cfg := placelog.SpeechConfig{
			Log: log, Members: members, Speakers: speakers, Names: names, CasinoRenew: renew,
			WaitingRooms: []placelog.WaitingRoom{{Renew: renew, NotFound: errors.New("miss")}},
			RunSpeak:     func(context.Context, placelog.RunSpeech) error { return nil },
			RecordWaitingRoomScene: func(context.Context, corecharacter.Character, string, func(context.Context) ([]placelog.Entry, error)) error {
				return nil
			},
			Invites: map[placelog.InviteKind]placelog.InviteRoute{placelog.InvitePvP: {Admit: func(context.Context, string, string, string) error { return nil }}},
		}
		remove(&cfg)
		_, err := placelog.NewSpeechService(cfg)
		if want := name != ""; errors.Is(err, placelog.ErrMissingDependency) != want {
			t.Errorf("without %q: %v", name, err)
		}
	}
}

func TestSpeechServicePublicAndPrivateDelivery(t *testing.T) {
	ctx := t.Context()
	log, members, speakers, names := defaultSpeechFixture(t)
	fixed := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	svc, err := newSpeechService(placelog.SpeechConfig{
		Log: log, Members: members, Speakers: speakers, Names: names, Now: func() time.Time { return fixed },
	})
	if err != nil {
		t.Fatal(err)
	}
	bank := placelog.Place{Kind: placelog.KindFacility, ID: "bank"}

	// Public delivery strips CR/LF and combining marks and is visible to everyone.
	sayOut, err := svc.Say(ctx, placelog.SayRequest{PlayerID: "p-hero", ActorID: "hero", Place: bank, Text: "hi\r\nthere"})
	if err != nil || sayOut != (placelog.SpeechResult{Text: "hithere", Private: false}) {
		t.Fatalf("Say = %+v, %v", sayOut, err)
	}

	// Private delivery uses injected presentation formatter and restricts visibility to sender & recipient.
	whispOut, err := svc.Whisper(ctx, placelog.WhisperRequest{
		PlayerID: "p-hero", ActorID: "hero", Place: bank, RecipientName: "Bob", Text: "secret",
		Format: func(name, body string) string { return "whisper>" + name + " " + body },
	})
	if err != nil || whispOut != (placelog.SpeechResult{Text: "whisper>Bob secret", Private: true}) {
		t.Fatalf("Whisper = %+v, %v", whispOut, err)
	}

	// The row is all that speech does, so a lost row is reported, unlike the row of another command.
	log.err = errors.New("append failed")
	if _, err := svc.Say(ctx, placelog.SayRequest{PlayerID: "p-hero", ActorID: "hero", Place: bank, Text: "lost"}); !errors.Is(err, log.err) {
		t.Fatalf("Say with a failing log = %v", err)
	}
	log.err = nil

	// Whitespace-only body passes an empty body to the formatter.
	bareOut, err := svc.Whisper(ctx, placelog.WhisperRequest{
		PlayerID: "p-hero", ActorID: "hero", Place: bank, RecipientName: "Bob", Text: " \n ",
		Format: func(name, body string) string {
			if body == "" {
				return "whisper>" + name
			}
			return "whisper>" + name + " " + body
		},
	})
	if err != nil || bareOut != (placelog.SpeechResult{Text: "whisper>Bob", Private: true}) {
		t.Fatalf("bare Whisper = %+v, %v", bareOut, err)
	}

	for viewer, want := range map[string]int{"hero": 3, "bob": 3, "carol": 1, "": 1} {
		rows, err := log.Read(ctx, bank, viewer)
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != want {
			t.Fatalf("viewer %q sees %d rows, want %d: %+v", viewer, len(rows), want, rows)
		}
	}

	// Non-HTTP validation rejects invalid inputs before writing.
	for _, err := range []error{
		func() error {
			_, err := svc.Say(ctx, placelog.SayRequest{PlayerID: "p-hero", ActorID: "hero", Place: bank, Text: "   "})
			return err
		}(),
		func() error {
			_, err := svc.Say(ctx, placelog.SayRequest{PlayerID: "p-hero", ActorID: "hero", Place: bank, Text: strings.Repeat("a", placelog.MaxSpeechLength+1)})
			return err
		}(),
		func() error {
			_, err := svc.Whisper(ctx, placelog.WhisperRequest{PlayerID: "p-hero", ActorID: "hero", Place: bank, RecipientName: "B o b", Text: "hi", Format: plainRow})
			return err
		}(),
		func() error {
			_, err := svc.Whisper(ctx, placelog.WhisperRequest{PlayerID: "p-hero", ActorID: "hero", Place: bank, RecipientName: "Bob", Text: strings.Repeat(" ", placelog.MaxSpeechLength+1), Format: plainRow})
			return err
		}(),
	} {
		if err == nil {
			t.Fatal("expected validation error")
		}
	}
	if log.writes != 3 {
		t.Fatalf("invalid inputs wrote rows: %d", log.writes)
	}
}

func TestSpeechServiceMissingRecipientAndForbiddenSpeaker(t *testing.T) {
	ctx := t.Context()
	log, members, speakers, names := defaultSpeechFixture(t)
	roomCalls := 0
	svc, err := newSpeechService(placelog.SpeechConfig{
		Log: log, Members: members, Speakers: speakers, Names: names,
		CasinoRenew: func(context.Context, string, string, func(context.Context) error) error {
			roomCalls++
			return nil
		},
		Invites: map[placelog.InviteKind]placelog.InviteRoute{
			placelog.InvitePvP: {
				Lobby: placelog.QuestLobbyPlace,
				Admit: func(context.Context, string, string, string) error { roomCalls++; return nil },
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Missing recipient returns RecipientNotFoundError without touching room admission or writing.
	_, err = svc.Whisper(ctx, placelog.WhisperRequest{
		PlayerID: "p-hero", ActorID: "hero", Place: placelog.Place{Kind: placelog.KindCasinoRoom, ID: "room-1"},
		RecipientName: "Nobody", Text: "hi", Format: plainRow,
	})
	var missing placelog.RecipientNotFoundError
	if !errors.As(err, &missing) || missing.Name != "Nobody" || roomCalls != 0 || log.writes != 0 {
		t.Fatalf("missing recipient = %v, roomCalls=%d, writes=%d", err, roomCalls, log.writes)
	}

	// Recipient lookup error propagates without writing.
	names.err = errors.New("db down")
	if _, err := svc.Whisper(ctx, placelog.WhisperRequest{
		PlayerID: "p-hero", ActorID: "hero", Place: placelog.Place{Kind: placelog.KindFacility, ID: "bank"},
		RecipientName: "Bob", Text: "hi", Format: plainRow,
	}); err == nil || errors.As(err, &missing) || log.writes != 0 {
		t.Fatalf("lookup failure = %v, writes=%d", err, log.writes)
	}
	names.err = nil

	// Ownership mismatch or missing speaker is rejected before recipient lookup or room access.
	namesBefore := names.calls.Load()
	for _, tc := range []struct{ playerID, actorID string }{
		{"wrong-player", "hero"},
		{"", "hero"},
		{"p-hero", ""},
		{"p-hero", "unknown-actor"},
	} {
		if _, err := svc.Say(ctx, placelog.SayRequest{PlayerID: tc.playerID, ActorID: tc.actorID, Place: placelog.Place{Kind: placelog.KindFacility, ID: "bank"}, Text: "hi"}); !errors.Is(err, placelog.ErrSpeakerForbidden) {
			t.Fatalf("Say(%+v) = %v, want ErrSpeakerForbidden", tc, err)
		}
		if _, err := svc.Whisper(ctx, placelog.WhisperRequest{PlayerID: tc.playerID, ActorID: tc.actorID, Place: placelog.Place{Kind: placelog.KindFacility, ID: "bank"}, RecipientName: "Bob", Text: "hi", Format: plainRow}); !errors.Is(err, placelog.ErrSpeakerForbidden) {
			t.Fatalf("Whisper(%+v) = %v, want ErrSpeakerForbidden", tc, err)
		}
		if _, err := svc.Invite(ctx, placelog.InviteRequest{PlayerID: tc.playerID, ActorID: tc.actorID, Kind: placelog.InvitePvP, RoomID: "room-1", RecipientName: "Bob", Format: plainRow}); !errors.Is(err, placelog.ErrSpeakerForbidden) {
			t.Fatalf("Invite(%+v) = %v, want ErrSpeakerForbidden", tc, err)
		}
	}
	if names.calls.Load() != namesBefore || roomCalls != 0 || log.writes != 0 {
		t.Fatalf("forbidden speaker reached downstream: names=%d rooms=%d writes=%d", names.calls.Load()-namesBefore, roomCalls, log.writes)
	}
}

func TestSpeechServiceRoomAdmissionPublishBeforeRenewAndNoDuplicate(t *testing.T) {
	ctx := t.Context()
	errPartyNotFound := errors.New("party not found")
	errPvPNotFound := errors.New("pvp not found")
	errGvGNotFound := errors.New("gvg not found")
	errDenied := errors.New("not in room")
	errAppend := errors.New("valkey append failed")
	errRenewFailed := errors.New("renewal failed")

	t.Run("casino publish before renew, failed append, denied access, failed renewal", func(t *testing.T) {
		log, members, speakers, names := defaultSpeechFixture(t)
		var events []string
		renewErr := error(nil)
		admitErr := error(nil)
		svc, err := newSpeechService(placelog.SpeechConfig{
			Log: log, Members: members, Speakers: speakers, Names: names,
			CasinoRenew: func(ctx context.Context, roomID, characterID string, publish func(context.Context) error) error {
				events = append(events, "admit:"+roomID+":"+characterID)
				if admitErr != nil {
					return admitErr
				}
				if err := publish(ctx); err != nil {
					events = append(events, "publish-failed")
					return err
				}
				events = append(events, "renew")
				return renewErr
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		room := placelog.Place{Kind: placelog.KindCasinoRoom, ID: "c1"}

		// Normal order: admit -> publish -> renew.
		if _, err := svc.Say(ctx, placelog.SayRequest{PlayerID: "p-hero", ActorID: "hero", Place: room, Text: "hello"}); err != nil {
			t.Fatalf("casino Say: %v", err)
		}
		if !slices.Equal(events, []string{"admit:c1:hero", "renew"}) || len(log.rows(room)) != 1 {
			t.Fatalf("events=%v rows=%d", events, len(log.rows(room)))
		}

		// Denied access does not append.
		events, admitErr = nil, errDenied
		if _, err := svc.Say(ctx, placelog.SayRequest{PlayerID: "p-hero", ActorID: "hero", Place: room, Text: "blocked"}); !errors.Is(err, errDenied) {
			t.Fatalf("denied casino Say: %v", err)
		}
		if len(log.rows(room)) != 1 {
			t.Fatalf("denied write appended row: %+v", log.rows(room))
		}

		// Failed append stops before renewal.
		events, admitErr, log.err = nil, nil, errAppend
		if _, err := svc.Say(ctx, placelog.SayRequest{PlayerID: "p-hero", ActorID: "hero", Place: room, Text: "fail"}); !errors.Is(err, errAppend) {
			t.Fatalf("failed append: %v", err)
		}
		if !slices.Equal(events, []string{"admit:c1:hero", "publish-failed"}) || len(log.rows(room)) != 1 {
			t.Fatalf("failed append renewed room: events=%v rows=%d", events, len(log.rows(room)))
		}

		// Failed renewal after publication does not re-publish.
		events, log.err, renewErr = nil, nil, errRenewFailed
		if _, err := svc.Say(ctx, placelog.SayRequest{PlayerID: "p-hero", ActorID: "hero", Place: room, Text: "renew-err"}); !errors.Is(err, errRenewFailed) {
			t.Fatalf("failed renewal: %v", err)
		}
		if len(log.rows(room)) != 2 {
			t.Fatalf("failed renewal duplicated or lost row: %d", len(log.rows(room)))
		}
	})

	t.Run("waiting room fallback stops after publish and on denied access", func(t *testing.T) {
		log, members, speakers, names := defaultSpeechFixture(t)
		var calls []string
		var recorded [][]placelog.Entry
		recordErr := error(nil)
		skipRecord := false
		partyMode := "hit"
		pvpMode := "miss"
		gvgMode := "miss"

		makeRenewer := func(name string, mode *string, missErr error) placelog.WaitingRoom {
			return placelog.WaitingRoom{
				NotFound: missErr,
				Renew: func(ctx context.Context, roomID, charID string, publish func(context.Context) error) error {
					calls = append(calls, name)
					switch *mode {
					case "miss":
						return missErr
					case "denied":
						return errDenied
					case "hit":
						return publish(ctx)
					case "renew-miss-after-publish":
						if err := publish(ctx); err != nil {
							return err
						}
						return missErr
					case "renew-err-after-publish":
						if err := publish(ctx); err != nil {
							return err
						}
						return errRenewFailed
					default:
						return nil
					}
				},
			}
		}

		svc, err := newSpeechService(placelog.SpeechConfig{
			Log: log, Members: members, Speakers: speakers, Names: names,
			WaitingRooms: []placelog.WaitingRoom{
				makeRenewer("party", &partyMode, errPartyNotFound),
				makeRenewer("pvp", &pvpMode, errPvPNotFound),
				makeRenewer("gvg", &gvgMode, errGvGNotFound),
			},
			RecordWaitingRoomScene: func(ctx context.Context, _ corecharacter.Character, _ string, readLog func(context.Context) ([]placelog.Entry, error)) error {
				if skipRecord {
					return nil
				}
				rows, err := readLog(ctx)
				if err != nil {
					return err
				}
				if recordErr != nil {
					return recordErr
				}
				recorded = append(recorded, rows)
				return nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		room := placelog.Place{Kind: placelog.KindQuestRoom, ID: "q1"}

		// 1. Party hit: publishes once, skips pvp/gvg, records public snapshot.
		if _, err := svc.Say(ctx, placelog.SayRequest{PlayerID: "p-hero", ActorID: "hero", Place: room, Text: "public"}); err != nil {
			t.Fatalf("party hit: %v", err)
		}
		if !slices.Equal(calls, []string{"party"}) || len(log.rows(room)) != 1 || len(recorded) != 1 || len(recorded[0]) != 1 {
			t.Fatalf("party hit: calls=%v rows=%d recorded=%d", calls, len(log.rows(room)), len(recorded))
		}

		// 2. Party denied: does NOT fall through to pvp/gvg, writes nothing, skips recording.
		calls, partyMode = nil, "denied"
		if _, err := svc.Say(ctx, placelog.SayRequest{PlayerID: "p-hero", ActorID: "hero", Place: room, Text: "nope"}); !errors.Is(err, errDenied) {
			t.Fatalf("party denied: %v", err)
		}
		if !slices.Equal(calls, []string{"party"}) || len(log.rows(room)) != 1 || len(recorded) != 1 {
			t.Fatalf("party denied fell through: calls=%v rows=%d recorded=%d", calls, len(log.rows(room)), len(recorded))
		}

		// 3. Party miss -> PvP miss -> GvG hit.
		calls, partyMode, pvpMode, gvgMode = nil, "miss", "miss", "hit"
		if _, err := svc.Whisper(ctx, placelog.WhisperRequest{PlayerID: "p-hero", ActorID: "hero", Place: room, RecipientName: "Bob", Text: "psst", Format: plainRow}); err != nil {
			t.Fatalf("gvg hit: %v", err)
		}
		if !slices.Equal(calls, []string{"party", "pvp", "gvg"}) || len(log.rows(room)) != 2 {
			t.Fatalf("gvg hit: calls=%v rows=%d", calls, len(log.rows(room)))
		}
		// Public snapshot passed to recorder excludes the private whisper row.
		if len(recorded) != 2 || len(recorded[1]) != 1 || recorded[1][0].Text != "public" {
			t.Fatalf("whisper leaked to public replay snapshot: %+v", recorded)
		}

		// 4. Failed renewal returning sentinel NotFound AFTER publish must NOT fall through or duplicate publish!
		calls, partyMode, pvpMode, gvgMode = nil, "renew-miss-after-publish", "hit", "hit"
		if _, err := svc.Say(ctx, placelog.SayRequest{PlayerID: "p-hero", ActorID: "hero", Place: room, Text: "once"}); !errors.Is(err, errPartyNotFound) {
			t.Fatalf("renew-miss-after-publish: %v", err)
		}
		if !slices.Equal(calls, []string{"party"}) || len(log.rows(room)) != 3 || len(recorded) != 2 {
			t.Fatalf("duplicate publication occurred: calls=%v rows=%d recorded=%d", calls, len(log.rows(room)), len(recorded))
		}

		// 5. Failed append stops immediately without falling through or recording.
		calls, partyMode, log.err = nil, "hit", errAppend
		if _, err := svc.Say(ctx, placelog.SayRequest{PlayerID: "p-hero", ActorID: "hero", Place: room, Text: "err"}); !errors.Is(err, errAppend) {
			t.Fatalf("failed append: %v", err)
		}
		if !slices.Equal(calls, []string{"party"}) || len(log.rows(room)) != 3 || len(recorded) != 2 {
			t.Fatalf("failed append fell through: calls=%v rows=%d recorded=%d", calls, len(log.rows(room)), len(recorded))
		}

		// 6. Recording failure after committed waiting-room speech still returns success.
		calls, log.err, recordErr = nil, nil, errors.New("replay store down")
		if res, err := svc.Say(ctx, placelog.SayRequest{PlayerID: "p-hero", ActorID: "hero", Place: room, Text: "committed"}); err != nil || res.Text != "committed" {
			t.Fatalf("recording failure broke committed speech: %+v, %v", res, err)
		}
		if len(log.rows(room)) != 4 {
			t.Fatalf("rows after recording failure = %d, want 4", len(log.rows(room)))
		}

		// 7. Skipped recorder (e.g. non-Adventure waiting room) performs no extra place-log Read.
		readsBefore := log.reads
		recordErr, skipRecord = nil, true
		if _, err := svc.Say(ctx, placelog.SayRequest{PlayerID: "p-hero", ActorID: "hero", Place: room, Text: "no-read"}); err != nil {
			t.Fatalf("skipped recorder say: %v", err)
		}
		if log.reads != readsBefore {
			t.Fatalf("skipped recorder triggered %d log reads, want 0", log.reads-readsBefore)
		}
	})

	t.Run("run room delegates to RunSpeak without touching place log", func(t *testing.T) {
		log, members, speakers, names := defaultSpeechFixture(t)
		var got []placelog.RunSpeech
		runErr := error(nil)
		svc, err := newSpeechService(placelog.SpeechConfig{
			Log: log, Members: members, Speakers: speakers, Names: names,
			RunSpeak: func(_ context.Context, speech placelog.RunSpeech) error {
				if runErr != nil {
					return runErr
				}
				got = append(got, speech)
				return nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		room := placelog.Place{Kind: placelog.KindRunRoom, ID: "run-9"}
		res, err := svc.Whisper(ctx, placelog.WhisperRequest{
			PlayerID: "p-hero", ActorID: "hero", Place: room, RecipientName: "Bob", Text: "heal",
			Format: func(name, body string) string { return "w>" + name + " " + body },
		})
		if err != nil || res != (placelog.SpeechResult{Text: "w>Bob heal", Private: true}) {
			t.Fatalf("run whisper = %+v, %v", res, err)
		}
		if len(got) != 1 || got[0] != (placelog.RunSpeech{PlayerID: "p-hero", ActorID: "hero", RoomID: "run-9", Text: "w>Bob heal", RecipientID: "bob"}) || log.writes != 0 {
			t.Fatalf("run speech = %+v, log writes = %d", got, log.writes)
		}
		runErr = errDenied
		if res, err := svc.Say(ctx, placelog.SayRequest{PlayerID: "p-hero", ActorID: "hero", Place: room, Text: "hi"}); !errors.Is(err, errDenied) || res != (placelog.SpeechResult{}) {
			t.Fatalf("denied run say = %+v, %v (want zero result + errDenied)", res, err)
		}
	})
}

func TestSpeechServiceInviteWorkflowsAndRecording(t *testing.T) {
	ctx := t.Context()
	log, members, speakers, names := defaultSpeechFixture(t)
	if err := log.Append(ctx, placelog.QuestLobbyPlace, placelog.Entry{SpeakerKind: placelog.SpeakerCharacter, Name: "Carol", Text: "lobby chat"}); err != nil {
		t.Fatal(err)
	}
	errNotMember := errors.New("not a member")
	admitRoom := "ROOM"
	roomTouches := 0
	var recordedRoom string
	var recordedLog []placelog.Entry
	recordErr := error(nil)

	svc, err := newSpeechService(placelog.SpeechConfig{
		Log: log, Members: members, Speakers: speakers, Names: names,
		CasinoRenew: func(context.Context, string, string, func(context.Context) error) error {
			roomTouches++
			return nil
		},
		WaitingRooms: []placelog.WaitingRoom{{
			Renew: func(context.Context, string, string, func(context.Context) error) error {
				roomTouches++
				return nil
			},
			NotFound: errors.New("room not found"),
		}},
		Invites: map[placelog.InviteKind]placelog.InviteRoute{
			placelog.InviteParty: {
				Lobby: placelog.QuestLobbyPlace,
				Admit: func(_ context.Context, _, _, roomID string) error {
					if roomID != admitRoom {
						return errNotMember
					}
					return nil
				},
				Record: func(ctx context.Context, _ corecharacter.Character, roomID string, readLog func(context.Context) ([]placelog.Entry, error)) error {
					rows, err := readLog(ctx)
					if err != nil {
						return err
					}
					if recordErr != nil {
						return recordErr
					}
					recordedRoom = roomID
					recordedLog = rows
					return nil
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Unknown invite kind.
	if _, err := svc.Invite(ctx, placelog.InviteRequest{PlayerID: "p-hero", ActorID: "hero", Kind: placelog.InviteCasino, RoomID: "ROOM"}); !errors.Is(err, placelog.ErrUnknownInviteKind) {
		t.Fatalf("unknown kind = %v", err)
	}

	// Denied room admission blocks both listing and sending without reading members or writing.
	if _, err := svc.Invite(ctx, placelog.InviteRequest{PlayerID: "p-hero", ActorID: "hero", Kind: placelog.InviteParty, RoomID: "STALE"}); !errors.Is(err, errNotMember) || members.reads.Load() != 0 {
		t.Fatalf("denied list = %v, member reads = %d", err, members.reads.Load())
	}
	if _, err := svc.Invite(ctx, placelog.InviteRequest{PlayerID: "p-hero", ActorID: "hero", Kind: placelog.InviteParty, RoomID: "STALE", RecipientName: "Bob", Format: plainRow}); !errors.Is(err, errNotMember) || len(log.rows(placelog.QuestLobbyPlace)) != 1 {
		t.Fatalf("denied send = %v, lobby rows = %d", err, len(log.rows(placelog.QuestLobbyPlace)))
	}

	// Listing without recipient reads lobby members without writing or recording.
	listOut, err := svc.Invite(ctx, placelog.InviteRequest{PlayerID: "p-hero", ActorID: "hero", Kind: placelog.InviteParty, RoomID: "ROOM"})
	if err != nil || listOut.Speech != nil || len(listOut.Candidates) != 1 || listOut.Candidates[0].Name != "Bob" || recordedRoom != "" {
		t.Fatalf("list candidates = %+v, err=%v, recorded=%q", listOut, err, recordedRoom)
	}

	// Named invite with missing recipient writes nothing and skips recording.
	var missing placelog.RecipientNotFoundError
	if _, err := svc.Invite(ctx, placelog.InviteRequest{PlayerID: "p-hero", ActorID: "hero", Kind: placelog.InviteParty, RoomID: "ROOM", RecipientName: "Nobody", Format: plainRow}); !errors.As(err, &missing) || recordedRoom != "" || len(log.rows(placelog.QuestLobbyPlace)) != 1 {
		t.Fatalf("missing invite recipient = %v, rows=%d", err, len(log.rows(placelog.QuestLobbyPlace)))
	}

	// Named invite appends private row to lobby, does not touch room, and records public-only lobby snapshot.
	invOut, err := svc.Invite(ctx, placelog.InviteRequest{
		PlayerID: "p-hero", ActorID: "hero", Kind: placelog.InviteParty, RoomID: "ROOM",
		RecipientName: "Carol", Text: "join",
		Format: func(name, body string) string { return "invite>" + name + " " + body },
	})
	if err != nil || invOut.Speech == nil || *invOut.Speech != (placelog.SpeechResult{Text: "invite>Carol join", Private: true}) {
		t.Fatalf("named invite = %+v, %v", invOut, err)
	}
	if roomTouches != 0 || recordedRoom != "ROOM" || len(recordedLog) != 1 || recordedLog[0].Text != "lobby chat" {
		t.Fatalf("roomTouches=%d recordedRoom=%q recordedLog=%+v", roomTouches, recordedRoom, recordedLog)
	}
	lobbyRows := log.rows(placelog.QuestLobbyPlace)
	if len(lobbyRows) != 2 || lobbyRows[0].RecipientCharacterID != "carol" || lobbyRows[0].Text != "invite>Carol join" {
		t.Fatalf("lobby rows = %+v", lobbyRows)
	}

	// Failed append returns error and skips recording.
	recordedRoom, log.err = "", errors.New("valkey down")
	if _, err := svc.Invite(ctx, placelog.InviteRequest{PlayerID: "p-hero", ActorID: "hero", Kind: placelog.InviteParty, RoomID: "ROOM", RecipientName: "Bob", Text: "come", Format: plainRow}); err == nil || recordedRoom != "" {
		t.Fatalf("failed invite append: err=%v recorded=%q", err, recordedRoom)
	}

	// Recording failure after committed invite preserves success.
	log.err, recordErr = nil, errors.New("replay down")
	if out, err := svc.Invite(ctx, placelog.InviteRequest{PlayerID: "p-hero", ActorID: "hero", Kind: placelog.InviteParty, RoomID: "ROOM", RecipientName: "Bob", Format: plainRow}); err != nil || out.Speech == nil || !out.Speech.Private {
		t.Fatalf("invite on record failure = %+v, %v", out, err)
	}
	if len(log.rows(placelog.QuestLobbyPlace)) != 3 {
		t.Fatalf("lobby rows after record failure = %d, want 3", len(log.rows(placelog.QuestLobbyPlace)))
	}
}

func TestSpeechServiceConcurrentRoomAccess(t *testing.T) {
	ctx := t.Context()
	log, members, speakers, names := defaultSpeechFixture(t)
	errClosed := errors.New("room disbanded")

	var roomMu sync.Mutex
	disbanded := false
	renewCount := 0
	var publishedCount atomic.Int64

	svc, err := newSpeechService(placelog.SpeechConfig{
		Log: log, Members: members, Speakers: speakers, Names: names,
		CasinoRenew: func(ctx context.Context, _, _ string, publish func(context.Context) error) error {
			roomMu.Lock()
			defer roomMu.Unlock()
			if disbanded {
				return errClosed
			}
			if err := publish(ctx); err != nil {
				return err
			}
			renewCount++
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	room := placelog.Place{Kind: placelog.KindCasinoRoom, ID: "race-room"}
	const workers = 16
	var wg sync.WaitGroup
	start := make(chan struct{})
	errCh := make(chan error, workers)

	for i := range workers {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			var err error
			if i%2 == 0 {
				_, err = svc.Say(ctx, placelog.SayRequest{PlayerID: "p-hero", ActorID: "hero", Place: room, Text: fmt.Sprintf("say-%d", i)})
			} else {
				_, err = svc.Whisper(ctx, placelog.WhisperRequest{PlayerID: "p-bob", ActorID: "bob", Place: room, RecipientName: "Hero", Text: fmt.Sprintf("whisp-%d", i), Format: plainRow})
			}
			if err == nil {
				publishedCount.Add(1)
				return
			}
			if !errors.Is(err, errClosed) {
				errCh <- err
			}
		}(i)
	}

	// Disband mid-flight to verify serialized admission and zero post-disband writes.
	wg.Add(1)
	go func() {
		defer wg.Done()
		<-start
		roomMu.Lock()
		disbanded = true
		roomMu.Unlock()
	}()

	close(start)
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("unexpected concurrent error: %v", err)
	}

	roomMu.Lock()
	gotRenew := renewCount
	roomMu.Unlock()
	gotRows := len(log.rows(room))
	if int64(gotRows) != publishedCount.Load() || gotRenew != gotRows {
		t.Fatalf("rows=%d published=%d renews=%d (must match with no duplicates)", gotRows, publishedCount.Load(), gotRenew)
	}
}
