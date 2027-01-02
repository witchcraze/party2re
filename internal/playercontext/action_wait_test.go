package playercontext

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

// The original lists the place's commands throughout the wait and refuses them
// when sent (lib/system.cgi:603-609,645-648), so the wait hides none and adds none.
func TestActionWaitHidesNoCommandAndHoldsAllButRecovery(t *testing.T) {
	for name, snapshot := range map[string]Snapshot{
		"town":     {LocationID: LocationTown, SceneActions: []string{"scene_enter", "npc_talk"}, Character: character.Character{Stats: character.Stats{HP: 10}}},
		"sleeping": {Sleeping: true, CanWake: true, Character: character.Character{Stats: character.Stats{HP: 0}}},
		"party":    {Activities: []Activity{{Kind: "party", Actions: []string{"party_leave"}}}},
	} {
		waiting := snapshot
		waiting.ActionWait = time.Second
		if got, want := Evaluate(waiting), Evaluate(snapshot); !slices.Equal(got, want) {
			t.Errorf("%s: %v during the wait, %v after it", name, got, want)
		}
	}
	waiting := Snapshot{ActionWait: time.Second}
	for id, want := range map[string]bool{"home_wake": true, "rescue_request": true, "place_say": true, "presence_refresh": true, "scene_enter": false, "place_whisper": false, "party_leave": false} {
		def, _ := findAction(id)
		if got := (ActionWaitGate{}).Allows(def, &waiting); got != want {
			t.Errorf("%s runs during the wait: %v, want %v", id, got, want)
		}
	}
}

func findAction(id string) (ActionDefinition, bool) {
	for _, def := range DefaultCatalog {
		if def.ID == id {
			return def, true
		}
	}
	return ActionDefinition{}, false
}

func TestCatalogWaitDispositions(t *testing.T) {
	for _, def := range DefaultCatalog {
		switch {
		case def.ActivityKind != "":
			// ＠さそう sets act_time = 0 whatever the room's pace (_skill.cgi:772, _casino.cgi:127).
			if def.WaitExempt != WaitActivityPacing && !(def.WaitExempt == WaitWhisper && def.LegacyVerb == "さそう") {
				t.Errorf("%s: continuation pacing belongs to its activity owner", def.ID)
			}
		case def.ID == "scene_select" || def.ID == "scene_page":
			if def.WaitExempt != WaitNavigation {
				t.Errorf("%s: list selection and paging must not start the wait", def.ID)
			}
		case def.ID == "npc_inspect" || def.ID == "player_inspect":
			if def.WaitExempt != WaitPrivate {
				t.Errorf("%s: legacy shiraberu answers with a private $mes", def.ID)
			}
		case def.ID == "place_screenshot":
			if def.WaitExempt != WaitPrivate {
				t.Errorf("%s: sukusho sets $mes without starting the wait (system.cgi:191,651)", def.ID)
			}
		case def.ID == "casino_slot":
			if def.WaitExempt != WaitPrivate {
				t.Errorf("%s: suroto's tenth of the wait truncates to none (casino.cgi:552-554, system.cgi:159)", def.ID)
			}
		case def.ID == "place_say":
			if def.WaitExempt != WaitSpeech {
				t.Errorf("%s: plain speech is not a ＠ action", def.ID)
			}
		case def.ID == "place_whisper":
			if def.WaitExempt != WaitWhisper {
				t.Errorf("%s: sasayaki sets act_time = 0", def.ID)
			}
		case def.ID == "alchemy_recipes":
			if def.WaitExempt != WaitNavigation {
				t.Errorf("%s: the reshipi list view sets act_time = 0", def.ID)
			}
		case def.ID == "presence_enter" || def.ID == "presence_refresh":
			if def.WaitExempt != WaitReload {
				t.Errorf("%s: a page reload carries no ＠ action", def.ID)
			}
		case def.ID == "home_letter_send" || def.ID == "home_letter_read" || def.ID == "home_letter_delete":
			// Go-only home_letter_delete belongs to the same private mailbox.
			if def.WaitExempt != WaitPrivate {
				t.Errorf("%s: tegami answers with a private $mes (home.cgi:386,416)", def.ID)
			}
		case def.ID == "home_notice_ack":
			if def.WaitExempt != WaitReload {
				t.Errorf("%s: legacy clears notices while rendering the own home (home.cgi:49-68)", def.ID)
			}
		case def.ID == "home_theme":
			if def.WaitExempt != WaitPrivate {
				t.Errorf("%s: Go-only, and it changes only the player's own screen, free to try again and again", def.ID)
			}
		case def.ID == "home_token_issue":
			if def.WaitExempt != WaitPrivate {
				t.Errorf("%s: Go-only, and its secret may reach nobody but the caller", def.ID)
			}
		case def.ID == "home_wake" || def.ID == "rescue_request":
			if def.WaitExempt != WaitRecovery {
				t.Errorf("%s: recovery runs outside party.cgi", def.ID)
			}
		default:
			if def.WaitExempt != "" {
				t.Errorf("%s: unexpected exemption %q; record its legacy evidence first", def.ID, def.WaitExempt)
			}
		}
	}
}

func TestActionPaceComesFromTheMatchingActivity(t *testing.T) {
	snapshot := Snapshot{Activities: []Activity{{Kind: "pvp"}, {Kind: "casino", Pace: 12 * time.Second}}}
	for id, want := range map[string]time.Duration{"casino_room_action": 12 * time.Second, "casino_room_leave": 12 * time.Second, "pvp_leave": 0, "casino_exchange": 0} {
		def, _ := findAction(id)
		if got := ActionPace(def, snapshot); got != want {
			t.Errorf("%s: pace %v, want %v", id, got, want)
		}
	}
}

type waitTimers struct {
	remaining map[string]time.Duration
	err       error
	held      bool
	claims    []string
	released  int
}

func (w *waitTimers) GetRemainingLock(_ context.Context, category, _ string) (time.Duration, error) {
	if category == timer.CategoryActionWait && w.err != nil {
		return 0, w.err
	}
	return w.remaining[category], nil
}
func (w *waitTimers) IsLocked(context.Context, string, string) (bool, error) { return false, nil }
func (w *waitTimers) TryLockWithToken(_ context.Context, category, id, token string, d time.Duration) (bool, error) {
	if w.err != nil {
		return false, w.err
	}
	if w.held {
		return false, nil
	}
	w.held = true
	w.claims = append(w.claims, category+":"+id+":"+d.String())
	return token != "", nil
}
func (w *waitTimers) ImposeLockUntil(_ context.Context, category, id string, until time.Time) error {
	w.claims = append(w.claims, "impose:"+category+":"+id+":"+until.UTC().Format(time.RFC3339))
	return w.err
}
func (w *waitTimers) ReleaseLockWithToken(context.Context, string, string, string) (bool, error) {
	w.released++
	w.held = false
	return true, w.err
}

type waitChars struct{}

func (waitChars) FindByID(_ context.Context, id string) (character.Character, error) {
	return character.Character{ID: id, PlayerID: "p", Stats: character.Stats{HP: 10}, Money: 10}, nil
}

func TestQueryReadsAndClaimsActionWait(t *testing.T) {
	ctx := context.Background()
	timers := &waitTimers{remaining: map[string]time.Duration{timer.CategoryActionWait: 3 * time.Second}}

	enabled := newTestService(waitChars{}, timers, WithNavigation(&navigationStore{}, SceneDefinition{ID: LocationTown, Actions: []string{"home_notice_ack", "place_say"}}), WithActionWait(timers, DefaultActionWait))
	r, err := enabled.Query(ctx, "c", "p")
	if err != nil || r.Snapshot.ActionWait != 3*time.Second || !slices.Equal(r.AvailableActions, []string{"scene_enter", "home_notice_ack", "place_say", "player_inspect", "rescue_request", "presence_enter", "presence_refresh"}) {
		t.Fatalf("enabled read: %v %v %v", r.Snapshot.ActionWait, r.AvailableActions, err)
	}
	claim, ok, err := enabled.ClaimActionWait(ctx, "c", 0)
	if err != nil || !ok || len(timers.claims) != 1 || timers.claims[0] != "action_wait:c:4s" {
		t.Fatalf("claim: %v %v %v", ok, err, timers.claims)
	}
	if _, ok, err := enabled.ClaimActionWait(ctx, "c", 0); err != nil || ok {
		t.Fatalf("a second claim while held must fail: %v %v", ok, err)
	}
	if err := claim.Release(ctx); err != nil || timers.released != 1 {
		t.Fatalf("release: %v %d", err, timers.released)
	}
	if claim, ok, err := enabled.ClaimActionWait(ctx, "c", 18*time.Second); err != nil || !ok || timers.claims[1] != "action_wait:c:18s" || claim.Release(ctx) != nil {
		t.Fatalf("a pace replaces the default: %v %v %v", ok, err, timers.claims)
	}
	until := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	imposer := NewActionWaitImposer(timers)
	if err := imposer.ImposeActionWaitUntil(ctx, "k", until); err != nil || timers.claims[2] != "impose:action_wait:k:2026-11-16T12:00:00Z" {
		t.Fatalf("impose: %v %v", err, timers.claims)
	}
	timers.err = errors.New("down")
	if _, err := enabled.Query(ctx, "c", "p"); err == nil {
		t.Fatal("a wait read failure must fail the query, not pass silently")
	}
	if _, _, err := enabled.ClaimActionWait(ctx, "c", 0); err == nil {
		t.Fatal("a claim failure must be reported to the caller")
	}
	if err := imposer.ImposeActionWaitUntil(ctx, "k", until); err == nil {
		t.Fatal("an impose failure must be reported to the caller")
	}
}

// A server without a wait after commands still paces a casino room and keeps a
// kicked member waiting: both are rules of play, not the pause between commands.
func TestNoActionWaitKeepsTheRoomsPaceAndTheKick(t *testing.T) {
	ctx := context.Background()
	timers := timertest.NewMemoryService()
	s := newTestService(waitChars{}, timers, inTown(), WithActionWait(timers, 0))
	admit := func(charID, action string, activities ...Activity) error {
		t.Helper()
		r, err := s.Query(ctx, charID, "p")
		if err != nil {
			t.Fatal(err)
		}
		r.Snapshot.Activities, r.AvailableActions = activities, []string{action}
		_, err = s.AdmitCommand(ctx, CommandAdmissionRequest{Action: action, Current: r})
		return err
	}
	waits := func(err error) bool {
		var refused *AdmissionError
		return errors.As(err, &refused) && refused.Reason == AdmissionActionWait
	}
	for range 2 {
		if err := admit("town", "npc_talk"); err != nil {
			t.Fatalf("a command in town follows at once: %v", err)
		}
	}
	table := Activity{Kind: "casino", Actions: []string{"casino_room_action"}, Pace: 10 * time.Second}
	if err := admit("table", "casino_room_action", table); err != nil {
		t.Fatalf("the first move: %v", err)
	}
	if err := admit("table", "casino_room_action", table); !waits(err) {
		t.Fatalf("a move within the room's pace: %v", err)
	}
	if err := NewActionWaitImposer(timers).ImposeActionWaitUntil(ctx, "kicked", time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := admit("kicked", "npc_talk"); !waits(err) {
		t.Fatalf("a command after a kick: %v", err)
	}
}

func TestActionWaitExpiresWithTimer(t *testing.T) {
	ctx := context.Background()
	timers := timertest.NewMemoryService()
	s := newTestService(waitChars{}, timers, inTown(), WithActionWait(timers, 300*time.Millisecond))
	if _, ok, err := s.ClaimActionWait(ctx, "c", 0); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if r, err := s.Query(ctx, "c", "p"); err != nil || r.Snapshot.ActionWait <= 0 || !slices.Contains(r.AvailableActions, "scene_enter") {
		t.Fatalf("inside the wait: %v %v %v", r.Snapshot.ActionWait, r.AvailableActions, err)
	}
	time.Sleep(400 * time.Millisecond)
	if r, err := s.Query(ctx, "c", "p"); err != nil || r.Snapshot.ActionWait != 0 || !slices.Contains(r.AvailableActions, "scene_enter") {
		t.Fatalf("after the wait: %v %v %v", r.Snapshot.ActionWait, r.AvailableActions, err)
	}
}

// Concurrent commands race only on the atomic claim: exactly one wins.
func TestConcurrentActionWaitClaimsAdmitOne(t *testing.T) {
	run := func(t *testing.T, timers timer.Service) {
		ctx := context.Background()
		charID := id.New()
		t.Cleanup(func() {
			if err := timers.ReleaseLock(context.Background(), timer.CategoryActionWait, charID); err != nil {
				t.Errorf("cleanup ReleaseLock action_wait %s: %v", charID, err)
			}
		})
		s := newTestService(waitChars{}, timers, inTown(), WithActionWait(timers, time.Minute))
		var wins atomic.Int32
		fns := make([]func() error, 20)
		for i := range fns {
			fns[i] = func() error {
				_, ok, err := s.ClaimActionWait(ctx, charID, 0)
				if ok {
					wins.Add(1)
				}
				return err
			}
		}
		for _, err := range testutil.RunRace(fns...) {
			if err != nil {
				t.Fatal(err)
			}
		}
		if wins.Load() != 1 {
			t.Fatalf("%d concurrent claims won, want 1", wins.Load())
		}
	}
	t.Run("memory", func(t *testing.T) { run(t, timertest.NewMemoryService()) })
	t.Run("valkey", func(t *testing.T) {
		client := testutil.OpenValkey(t)
		run(t, timer.NewService(client))
	})
}
