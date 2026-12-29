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

func assertAdmissionReason(t *testing.T, err error, want AdmissionReason) *AdmissionError {
	t.Helper()
	var rej *AdmissionError
	if !errors.As(err, &rej) || rej.Reason != want {
		t.Fatalf("got err=%v, want AdmissionError(%s)", err, want)
	}
	return rej
}

func TestAdmitCommandPrecedenceAndGuards(t *testing.T) {
	ctx := context.Background()

	t.Run("unknown action fails before wait or sleep checks", func(t *testing.T) {
		sleepCalls := 0
		timers := timertest.NewMemoryService()
		s := newTestService(waitChars{}, waitActions{}, timers, inTown(),
			WithActionWait(timers, DefaultActionWait),
			WithSleepStatus(func(context.Context, string) (SleepStatus, error) {
				sleepCalls++
				return SleepStatus{Sleeping: true}, nil
			}),
		)
		_, err := s.AdmitCommand(ctx, CommandAdmissionRequest{
			Action:  "unknown_action",
			Current: Result{Snapshot: Snapshot{ActionWait: time.Second, Character: character.Character{ID: "c"}}},
		})
		assertAdmissionReason(t, err, AdmissionActionNotFound)
		if sleepCalls != 0 {
			t.Fatalf("sleep check called %d times for unknown action", sleepCalls)
		}
	})

	t.Run("action wait precedes availability, bound selection and sleep", func(t *testing.T) {
		sleepCalls := 0
		timers := timertest.NewMemoryService()
		s := newTestService(waitChars{}, waitActions{}, timers, inTown(),
			WithActionWait(timers, DefaultActionWait),
			WithSleepStatus(func(context.Context, string) (SleepStatus, error) {
				sleepCalls++
				return SleepStatus{Sleeping: true}, nil
			}),
		)
		_, err := s.AdmitCommand(ctx, CommandAdmissionRequest{
			Action: "bank_deposit",
			Current: Result{
				Snapshot:         Snapshot{ActionWait: time.Second, Character: character.Character{ID: "c"}},
				AvailableActions: nil, // also unavailable
			},
		})
		assertAdmissionReason(t, err, AdmissionActionWait)
		if sleepCalls != 0 {
			t.Fatalf("sleep check ran despite active wait: %d", sleepCalls)
		}
	})

	t.Run("unavailable action precedes bound selection and sleep", func(t *testing.T) {
		sleepCalls := 0
		timers := timertest.NewMemoryService()
		s := newTestService(waitChars{}, waitActions{}, timers, inTown(),
			WithActionWait(timers, DefaultActionWait),
			WithSleepStatus(func(context.Context, string) (SleepStatus, error) {
				sleepCalls++
				return SleepStatus{Sleeping: true}, nil
			}),
		)
		_, err := s.AdmitCommand(ctx, CommandAdmissionRequest{
			Action: "home_sleep",
			Current: Result{
				Snapshot:         Snapshot{Character: character.Character{ID: "hero"}, LocationID: "home"},
				AvailableActions: []string{"scene_back"},
				Navigation:       &NavigationObservation{Selection: Selection{Destination: "home"}},
			},
			Params: map[string]any{"target_home_id": "other"},
		})
		assertAdmissionReason(t, err, AdmissionActionUnavailable)
		if sleepCalls != 0 {
			t.Fatalf("sleep check ran for unavailable action: %d", sleepCalls)
		}
	})

	t.Run("bound selection mismatch precedes sleep and claims no wait", func(t *testing.T) {
		sleepCalls := 0
		timers := timertest.NewMemoryService()
		s := newTestService(waitChars{}, waitActions{}, timers, inTown(),
			WithActionWait(timers, DefaultActionWait),
			WithSleepStatus(func(context.Context, string) (SleepStatus, error) {
				sleepCalls++
				return SleepStatus{Sleeping: true}, nil
			}),
		)
		_, err := s.AdmitCommand(ctx, CommandAdmissionRequest{
			Action: "shop_purchase",
			Current: Result{
				Snapshot:         Snapshot{Character: character.Character{ID: "hero"}, LocationID: "shop_weapon"},
				AvailableActions: []string{"shop_purchase"},
				Navigation:       &NavigationObservation{Selection: Selection{Destination: "shop_weapon", Subject: Subject{Kind: "item", ID: "w1"}}},
			},
			Params: map[string]any{"shop_type": "weapon", "item_definition_id": "w2"},
		})
		assertAdmissionReason(t, err, AdmissionSelectionMismatch)
		if sleepCalls != 0 {
			t.Fatalf("sleep check ran after bound mismatch: %d", sleepCalls)
		}
		if rem, _ := timers.GetRemainingLock(ctx, timer.CategoryActionWait, "hero"); rem != 0 {
			t.Fatalf("bound mismatch claimed wait: %v", rem)
		}
	})

	t.Run("live sleep guard returns structured status or propagates read failure without claiming wait", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			status  SleepStatus
			readErr error
			wantRej bool
		}{
			{"sleeping", SleepStatus{Sleeping: true, RemainingSeconds: 305}, nil, true},
			{"pending wake", SleepStatus{CanWake: true}, nil, true},
			{"read failure", SleepStatus{}, errors.New("sleep store down"), false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				timers := timertest.NewMemoryService()
				s := newTestService(waitChars{}, waitActions{}, timers, inTown(),
					WithActionWait(timers, DefaultActionWait),
					WithSleepStatus(func(context.Context, string) (SleepStatus, error) { return tc.status, tc.readErr }),
				)
				_, err := s.AdmitCommand(ctx, CommandAdmissionRequest{
					Action: "bank_deposit",
					Current: Result{
						Snapshot:         Snapshot{Character: character.Character{ID: "hero"}, LocationID: "bank"},
						AvailableActions: []string{"bank_deposit"},
					},
				})
				if tc.wantRej {
					rej := assertAdmissionReason(t, err, AdmissionSleeping)
					if rej.Sleep != tc.status {
						t.Fatalf("sleep status = %+v, want %+v", rej.Sleep, tc.status)
					}
				} else {
					if err == nil {
						t.Fatal("expected preflight error")
					}
					var rej *AdmissionError
					if errors.As(err, &rej) {
						t.Fatalf("read failure must not be an AdmissionError: %v", err)
					}
				}
				if rem, _ := timers.GetRemainingLock(ctx, timer.CategoryActionWait, "hero"); rem != 0 {
					t.Fatalf("rejected/failed sleep check claimed wait: %v", rem)
				}
			})
		}
	})

	t.Run("early wake and rescue bypass sleep and wait, while awake wake is rejected", func(t *testing.T) {
		timers := timertest.NewMemoryService()
		sleepCalls := 0
		s := newTestService(waitChars{}, waitActions{}, timers, inTown(),
			WithActionWait(timers, DefaultActionWait),
			WithSleepStatus(func(context.Context, string) (SleepStatus, error) {
				sleepCalls++
				return SleepStatus{}, errors.New("must be bypassed")
			}),
		)
		// Early wake: SleepRemaining > 0, not in AvailableActions, active ActionWait.
		adm, err := s.AdmitCommand(ctx, CommandAdmissionRequest{
			Action: "home_wake",
			Current: Result{
				Snapshot: Snapshot{
					Character:      character.Character{ID: "hero"},
					ActionWait:     time.Second,
					Sleeping:       true,
					SleepRemaining: time.Minute,
					LocationID:     "sleep",
				},
				AvailableActions: []string{"rescue_request"},
			},
		})
		if err != nil || adm.Action.ID != "home_wake" || sleepCalls != 0 {
			t.Fatalf("early wake: adm=%+v err=%v sleepCalls=%d", adm, err, sleepCalls)
		}
		if rem, _ := timers.GetRemainingLock(ctx, timer.CategoryActionWait, "hero"); rem != 0 {
			t.Fatalf("early wake claimed wait: %v", rem)
		}

		// Awake wake: SleepRemaining == 0, not in AvailableActions -> rejected.
		_, err = s.AdmitCommand(ctx, CommandAdmissionRequest{
			Action: "home_wake",
			Current: Result{
				Snapshot:         Snapshot{Character: character.Character{ID: "hero"}, LocationID: "town"},
				AvailableActions: []string{"rescue_request"},
			},
		})
		assertAdmissionReason(t, err, AdmissionActionUnavailable)

		// Rescue bypasses wait and sleep guard.
		adm, err = s.AdmitCommand(ctx, CommandAdmissionRequest{
			Action: "rescue_request",
			Current: Result{
				Snapshot: Snapshot{
					Character:      character.Character{ID: "hero"},
					ActionWait:     time.Second,
					Sleeping:       true,
					SleepRemaining: time.Minute,
					LocationID:     "sleep",
				},
				AvailableActions: []string{"rescue_request"},
			},
		})
		if err != nil || adm.Action.ID != "rescue_request" || sleepCalls != 0 {
			t.Fatalf("rescue: adm=%+v err=%v sleepCalls=%d", adm, err, sleepCalls)
		}
	})
}

func TestAdmitCommandClaimReleaseAndOutcomes(t *testing.T) {
	ctx := context.Background()

	t.Run("failed atomic claim maps to AdmissionActionWait and store error propagates", func(t *testing.T) {
		wt := &waitTimers{held: true}
		s := newTestService(waitChars{}, waitActions{}, wt, inTown(), WithActionWait(wt, DefaultActionWait))
		req := CommandAdmissionRequest{
			Action: "bank_deposit",
			Current: Result{
				Snapshot:         Snapshot{Character: character.Character{ID: "hero"}, LocationID: "bank"},
				AvailableActions: []string{"bank_deposit"},
			},
		}
		_, err := s.AdmitCommand(ctx, req)
		assertAdmissionReason(t, err, AdmissionActionWait)

		wt.held, wt.err = false, errors.New("valkey down")
		_, err = s.AdmitCommand(ctx, req)
		if err == nil {
			t.Fatal("expected claim error")
		}
		var rej *AdmissionError
		if errors.As(err, &rej) {
			t.Fatalf("store error must not be an AdmissionError: %v", err)
		}
	})

	t.Run("private replies, rejections, unknown outcomes and navigation outcomes release wait while success keeps it", func(t *testing.T) {
		for _, tc := range []struct {
			name      string
			action    string
			nav       *NavigationObservation
			logged    bool
			outcome   CommandOutcome
			wantClaim bool
			wantKept  bool
		}{
			{
				name:      "normal success keeps wait",
				action:    "bank_deposit",
				outcome:   CommandOutcome{Succeeded: true},
				wantClaim: true, wantKept: true,
			},
			{
				name:      "rejection or unknown error releases wait",
				action:    "bank_deposit",
				outcome:   CommandOutcome{Succeeded: false},
				wantClaim: true, wantKept: false,
			},
			{
				name:      "private reply releases wait",
				action:    "npc_talk",
				outcome:   CommandOutcome{Succeeded: true, PrivateReply: true},
				wantClaim: true, wantKept: false,
			},
			{
				name:      "logged npc_inspect claims and keeps wait on public success",
				action:    "npc_inspect",
				logged:    true,
				outcome:   CommandOutcome{Succeeded: true},
				wantClaim: true, wantKept: true,
			},
			{
				name:      "logged npc_inspect releases wait on private reply",
				action:    "npc_inspect",
				logged:    true,
				outcome:   CommandOutcome{Succeeded: true, PrivateReply: true},
				wantClaim: true, wantKept: false,
			},
			{
				name:      "logged npc_inspect releases wait on error",
				action:    "npc_inspect",
				logged:    true,
				outcome:   CommandOutcome{Succeeded: false},
				wantClaim: true, wantKept: false,
			},
			{
				name:      "private npc_inspect claims no wait",
				action:    "npc_inspect",
				logged:    false,
				outcome:   CommandOutcome{Succeeded: true, PrivateReply: true},
				wantClaim: false, wantKept: false,
			},
			{
				name:      "reloading scene_enter keeps wait",
				action:    "scene_enter",
				nav:       &NavigationObservation{Selection: Selection{Destination: "town"}},
				outcome:   CommandOutcome{Succeeded: true, NavigationTarget: &Selection{Destination: "bank"}},
				wantClaim: true, wantKept: true,
			},
			{
				name:      "non-reloading scene_enter releases wait",
				action:    "scene_enter",
				nav:       &NavigationObservation{Selection: Selection{Destination: "home"}},
				outcome:   CommandOutcome{Succeeded: true, NavigationTarget: &Selection{Destination: "home_monster_book"}},
				wantClaim: true, wantKept: false,
			},
			{
				name:      "same-place scene_enter releases wait",
				action:    "scene_enter",
				nav:       &NavigationObservation{Selection: Selection{Destination: "bank"}},
				outcome:   CommandOutcome{Succeeded: true, NavigationTarget: &Selection{Destination: "bank"}},
				wantClaim: true, wantKept: false,
			},
			{
				name:      "home child scene_back releases wait",
				action:    "scene_back",
				nav:       &NavigationObservation{Selection: Selection{Destination: "home_profile"}},
				outcome:   CommandOutcome{Succeeded: true, NavigationTarget: &Selection{Destination: "home"}},
				wantClaim: true, wantKept: false,
			},
			{
				name:      "facility scene_back keeps wait",
				action:    "scene_back",
				nav:       &NavigationObservation{Selection: Selection{Destination: "bank"}},
				outcome:   CommandOutcome{Succeeded: true, NavigationTarget: &Selection{Destination: "town"}},
				wantClaim: true, wantKept: true,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				timers := timertest.NewMemoryService()
				s := newTestService(waitChars{}, waitActions{}, timers, inTown(), WithActionWait(timers, DefaultActionWait))
				adm, err := s.AdmitCommand(ctx, CommandAdmissionRequest{
					Action:        tc.action,
					LoggedInspect: tc.logged,
					Current: Result{
						Snapshot:         Snapshot{Character: character.Character{ID: "hero"}, LocationID: "town"},
						AvailableActions: []string{tc.action},
						Navigation:       tc.nav,
					},
				})
				if err != nil {
					t.Fatalf("admit: %v", err)
				}
				remBefore, err := timers.GetRemainingLock(ctx, timer.CategoryActionWait, "hero")
				if err != nil {
					t.Fatal(err)
				}
				if tc.wantClaim && remBefore <= 0 {
					t.Fatalf("expected wait claim, got %v", remBefore)
				}
				if !tc.wantClaim && remBefore != 0 {
					t.Fatalf("expected no wait claim, got %v", remBefore)
				}
				if err := adm.Complete(ctx, tc.outcome); err != nil {
					t.Fatalf("complete: %v", err)
				}
				remAfter, err := timers.GetRemainingLock(ctx, timer.CategoryActionWait, "hero")
				if err != nil {
					t.Fatal(err)
				}
				if tc.wantKept && remAfter <= 0 {
					t.Fatalf("expected wait kept, got %v", remAfter)
				}
				if !tc.wantKept && remAfter != 0 {
					t.Fatalf("expected wait released, got %v", remAfter)
				}
			})
		}
	})

	t.Run("activity pacing replaces default wait duration", func(t *testing.T) {
		wt := &waitTimers{}
		s := newTestService(waitChars{}, waitActions{}, wt, inTown(), WithActionWait(wt, DefaultActionWait))
		adm, err := s.AdmitCommand(ctx, CommandAdmissionRequest{
			Action: "casino_room_action",
			Current: Result{
				Snapshot: Snapshot{
					Character:  character.Character{ID: "hero"},
					LocationID: "casino",
					Activities: []Activity{{Kind: "casino", Pace: 12 * time.Second, Actions: []string{"casino_room_action"}}},
				},
				AvailableActions: []string{"casino_room_action"},
			},
		})
		if err != nil {
			t.Fatalf("admit: %v", err)
		}
		if !slices.Equal(wt.claims, []string{"action_wait:hero:12s"}) {
			t.Fatalf("claims = %v, want 12s pace", wt.claims)
		}
		if err := adm.Complete(ctx, CommandOutcome{Succeeded: false}); err != nil || wt.released != 1 {
			t.Fatalf("release = %v, released = %d", err, wt.released)
		}
	})
}

func TestAdmitCommandTokenOwnershipAndConcurrentClaims(t *testing.T) {
	run := func(t *testing.T, timers timer.Service) {
		ctx := context.Background()

		t.Run("token ownership preserves newer wait lock on late release", func(t *testing.T) {
			charID := id.New()
			t.Cleanup(func() {
				if err := timers.ReleaseLock(context.Background(), timer.CategoryActionWait, charID); err != nil {
					t.Errorf("cleanup %s: %v", charID, err)
				}
			})
			s := newTestService(waitChars{}, waitActions{}, timers, inTown(), WithActionWait(timers, time.Minute))
			req := CommandAdmissionRequest{
				Action: "bank_deposit",
				Current: Result{
					Snapshot:         Snapshot{Character: character.Character{ID: charID}, LocationID: "bank"},
					AvailableActions: []string{"bank_deposit"},
				},
			}
			first, err := s.AdmitCommand(ctx, req)
			if err != nil {
				t.Fatalf("first admit: %v", err)
			}
			// Simulate lock replacement (e.g., kick imposing a wait or expiry + another command's claim).
			imposer := NewActionWaitImposer(timers, time.Minute)
			if err := imposer.ImposeActionWaitUntil(ctx, charID, time.Now().Add(2*time.Minute)); err != nil {
				t.Fatalf("impose: %v", err)
			}
			// Late error release of first admission must NOT clear the superseding lock.
			if err := first.Complete(ctx, CommandOutcome{Succeeded: false}); err != nil {
				t.Fatalf("late complete: %v", err)
			}
			if rem, err := timers.GetRemainingLock(ctx, timer.CategoryActionWait, charID); err != nil || rem <= 0 {
				t.Fatalf("late release cleared newer lock: rem=%v err=%v", rem, err)
			}
		})

		t.Run("concurrent admissions admit exactly one command", func(t *testing.T) {
			charID := id.New()
			t.Cleanup(func() {
				if err := timers.ReleaseLock(context.Background(), timer.CategoryActionWait, charID); err != nil {
					t.Errorf("cleanup %s: %v", charID, err)
				}
			})
			s := newTestService(waitChars{}, waitActions{}, timers, inTown(), WithActionWait(timers, time.Minute))
			req := CommandAdmissionRequest{
				Action: "bank_deposit",
				Current: Result{
					Snapshot:         Snapshot{Character: character.Character{ID: charID}, LocationID: "bank"},
					AvailableActions: []string{"bank_deposit"},
				},
			}
			var wins, waitRejects atomic.Int32
			fns := make([]func() error, 20)
			for i := range fns {
				fns[i] = func() error {
					_, err := s.AdmitCommand(ctx, req)
					if err == nil {
						wins.Add(1)
						return nil
					}
					var rej *AdmissionError
					if errors.As(err, &rej) && rej.Reason == AdmissionActionWait {
						waitRejects.Add(1)
						return nil
					}
					return err
				}
			}
			for _, err := range testutil.RunRace(fns...) {
				if err != nil {
					t.Fatal(err)
				}
			}
			if wins.Load() != 1 || waitRejects.Load() != 19 {
				t.Fatalf("wins=%d waitRejects=%d, want 1 and 19", wins.Load(), waitRejects.Load())
			}
		})
	}
	t.Run("memory", func(t *testing.T) { run(t, timertest.NewMemoryService()) })
	t.Run("valkey", func(t *testing.T) {
		client := testutil.OpenValkey(t)
		run(t, timer.NewService(client))
	})
}

func TestBoundParamsCoversAllSelectionScenes(t *testing.T) {
	cases := []struct {
		name      string
		selection Selection
		actorID   string
		action    string
		want      map[string]any
	}{
		{"own home", Selection{Destination: "home"}, "hero", "home_sleep", map[string]any{"target_home_id": "hero"}},
		{"visited home", Selection{Destination: "home", Subject: Subject{Kind: "home", ID: "alice"}}, "hero", "home_sleep", map[string]any{"target_home_id": "alice"}},
		{"guild apply", Selection{Destination: "join_guild", Subject: Subject{Kind: "guild", ID: "g1"}}, "hero", "guild_apply", map[string]any{"guild_id": "g1"}},
		{"party join", Selection{Destination: "quest", Subject: Subject{Kind: "party", ID: "p1"}}, "hero", "party_join", map[string]any{"party_id": "p1"}},
		{"secretshop item", Selection{Destination: "secretshop", Subject: Subject{Kind: "item", ID: "i1"}}, "hero", "secretshop_purchase", map[string]any{"item_id": "i1"}},
		{"casino room", Selection{Destination: "casino", Subject: Subject{Kind: "room", ID: "r1"}}, "hero", "casino_room_join", map[string]any{"room_id": "r1"}},
		{"shop list", Selection{Destination: "shop_weapon"}, "hero", "shop_purchase", map[string]any{"shop_type": "weapon"}},
		{"shop selected item", Selection{Destination: "shop_weapon", Subject: Subject{Kind: "item", ID: "w1"}}, "hero", "shop_purchase", map[string]any{"shop_type": "weapon", "item_definition_id": "w1"}},
		{"town district store", Selection{Destination: "town1", Subject: Subject{Kind: "store", ID: "st1"}}, "hero", "store_buy", map[string]any{"store_id": "st1"}},
		{"town district build", Selection{Destination: "town1"}, "hero", "house_build", map[string]any{"town_id": "town1"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := BoundParams(Result{
				Snapshot:   Snapshot{Character: character.Character{ID: tc.actorID}},
				Navigation: &NavigationObservation{Selection: tc.selection},
			})[tc.action]
			if len(got) != len(tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
			for k, v := range tc.want {
				if got[k] != v {
					t.Fatalf("key %s = %v, want %v", k, got[k], v)
				}
			}
		})
	}
	// Unavailable navigation binds nothing.
	if got := BoundParams(Result{
		Snapshot:   Snapshot{Character: character.Character{ID: "hero"}},
		Navigation: &NavigationObservation{Selection: Selection{Destination: "home"}, Unavailable: true},
	}); len(got) != 0 {
		t.Fatalf("unavailable navigation bound %v", got)
	}
}
