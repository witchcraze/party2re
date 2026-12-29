package playercontext

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/witchcraze/party2re/internal/town"
)

// AdmissionReason classifies a known command admission rejection.
type AdmissionReason string

const (
	AdmissionActionNotFound    AdmissionReason = "action_not_found"
	AdmissionActionWait        AdmissionReason = "action_wait"
	AdmissionActionUnavailable AdmissionReason = "action_unavailable"
	AdmissionSelectionMismatch AdmissionReason = "selection_mismatch"
	AdmissionSleeping          AdmissionReason = "sleeping"
)

// SleepStatus is the live sleep state read when a command cannot bypass sleep.
type SleepStatus struct {
	Sleeping         bool
	CanWake          bool
	RemainingSeconds int
}

// SleepStatusReader reads the actor's live sleep state during admission.
type SleepStatusReader func(ctx context.Context, characterID string) (SleepStatus, error)

// WithSleepStatus configures the live sleep guard checked during command admission.
func WithSleepStatus(reader SleepStatusReader) func(*Service) {
	return func(s *Service) { s.sleepStatus = reader }
}

// AdmissionError is a known precondition rejection returned by AdmitCommand.
type AdmissionError struct {
	Reason AdmissionReason
	Sleep  SleepStatus
}

func (e *AdmissionError) Error() string {
	return "command admission rejected: " + string(e.Reason)
}

// CommandAdmissionRequest carries the observed context and structured facts
// needed to admit a command and claim its action wait.
type CommandAdmissionRequest struct {
	Action        string
	Current       Result
	Params        map[string]any
	LoggedInspect bool
}

// CommandAdmission holds the admitted action definition and any atomic
// action-wait claim acquired for this in-flight command.
type CommandAdmission struct {
	Action  ActionDefinition
	Current Result
	s       *Service
	claim   ActionWaitClaim
}

// CommandOutcome reports a command's execution outcome so Complete can apply
// outcome-based release of its action-wait claim.
type CommandOutcome struct {
	Succeeded        bool
	PrivateReply     bool
	NavigationTarget *Selection
}

// AdmitCommand enforces command admission gates in legacy precedence order and
// atomically claims any action wait before execution begins.
// Precedence: unknown action -> ActionWaitGate -> early wake / AvailableActions ->
// selection-bound params -> live sleep guard -> atomic ClaimActionWait.
func (s *Service) AdmitCommand(ctx context.Context, req CommandAdmissionRequest) (CommandAdmission, error) {
	def, known := GetAction(req.Action)
	if !known {
		return CommandAdmission{}, &AdmissionError{Reason: AdmissionActionNotFound}
	}
	snap := req.Current.Snapshot
	// Legacy rejects every registered action while $m{wt} runs (lib/system.cgi:641-644).
	if snap.ActionWait > 0 && !(ActionWaitGate{}).Allows(def, &snap) {
		return CommandAdmission{}, &AdmissionError{Reason: AdmissionActionWait}
	}
	// A premature Wake reaches the service for its recognized rejection.
	// GET still offers Wake only when recovery is ready; an awake actor
	// remains subject to entry eligibility.
	earlyWake := def.RequiresWake && snap.SleepRemaining > 0
	if !earlyWake && !slices.Contains(req.Current.AvailableActions, req.Action) {
		return CommandAdmission{}, &AdmissionError{Reason: AdmissionActionUnavailable}
	}
	if !matchesBoundParams(req.Params, BoundParams(req.Current)[req.Action]) {
		return CommandAdmission{}, &AdmissionError{Reason: AdmissionSelectionMismatch}
	}
	if !snap.AllowsSleepRecovery(def, snap.LocationID) {
		status, err := s.sleepStatus(ctx, snap.Character.ID)
		if err != nil {
			return CommandAdmission{}, fmt.Errorf("check sleep status: %w", err)
		}
		if status.Sleeping || status.CanWake {
			return CommandAdmission{}, &AdmissionError{Reason: AdmissionSleeping, Sleep: status}
		}
	}
	admission := CommandAdmission{Action: def, Current: req.Current, s: s}
	loggedInspect := def.ID == "npc_inspect" && req.LoggedInspect
	pace := ActionPace(def, snap)
	if StartsActionWait(def) || loggedInspect || pace > 0 {
		claim, claimed, err := s.ClaimActionWait(ctx, snap.Character.ID, pace)
		if err != nil {
			return CommandAdmission{}, err
		}
		if !claimed {
			return CommandAdmission{}, &AdmissionError{Reason: AdmissionActionWait}
		}
		admission.claim = claim
	}
	return admission, nil
}

// Complete applies the admitted command's outcome to the member list, the saved
// selection and the wait claim. A successful command that leaves the place removes
// the actor's entry and returns the selection to the list. Rejected, unknown,
// private-reply and non-reloading navigation outcomes release only this
// admission's token.
func (a CommandAdmission) Complete(ctx context.Context, outcome CommandOutcome) error {
	if outcome.Succeeded && a.Action.LeavesPlace {
		a.s.departPlace(ctx, a.Current.Snapshot.Character.ID)
		a.s.deselect(ctx, a.Current.Snapshot.Character.ID, a.Current.Navigation)
	}
	if !a.shouldRelease(outcome) {
		return nil
	}
	return a.claim.Release(ctx)
}

func (a CommandAdmission) shouldRelease(outcome CommandOutcome) bool {
	if !outcome.Succeeded || outcome.PrivateReply {
		return true
	}
	if outcome.NavigationTarget != nil {
		return navigationSkipsActionWait(a.Action.ID, a.Current.Navigation, *outcome.NavigationTarget)
	}
	return false
}

// BoundParams returns the command inputs fixed by the observed navigation selection.
func BoundParams(result Result) map[string]map[string]any {
	if n := result.Navigation; n != nil && !n.Unavailable {
		if bound := SelectionBoundParams(n.Selection, result.Snapshot.Character.ID); bound != nil {
			return bound
		}
	}
	return map[string]map[string]any{}
}

// SelectionBoundParams returns the command inputs fixed by selection for actorID.
func SelectionBoundParams(n Selection, actorID string) map[string]map[string]any {
	switch {
	case n.Destination == "home":
		owner := actorID
		if n.Subject != (Subject{}) {
			owner = n.Subject.ID
		}
		return map[string]map[string]any{"home_sleep": {"target_home_id": owner}}
	case n.Destination == "join_guild":
		if n.Subject == (Subject{}) {
			return nil
		}
		return map[string]map[string]any{"guild_apply": {"guild_id": n.Subject.ID}}
	case n.Destination == "quest":
		return map[string]map[string]any{"party_join": {"party_id": n.Subject.ID}}
	case n.Destination == "secretshop":
		if n.Subject == (Subject{}) {
			return nil
		}
		return map[string]map[string]any{"secretshop_purchase": {"item_id": n.Subject.ID}}
	case n.Destination == "casino":
		room := map[string]any{"room_id": n.Subject.ID}
		return map[string]map[string]any{"casino_room_join": room, "casino_room_spectate": room}
	case strings.HasPrefix(n.Destination, "shop_"):
		kind := strings.TrimPrefix(n.Destination, "shop_")
		bound := make(map[string]map[string]any, 3)
		for _, id := range []string{"shop_purchase", "shop_batch_purchase", "shop_sell"} {
			bound[id] = map[string]any{"shop_type": kind}
		}
		if n.Subject != (Subject{}) {
			bound["shop_purchase"]["item_definition_id"] = n.Subject.ID
		}
		return bound
	default:
		if _, ok := town.GetTown(n.Destination); ok {
			return map[string]map[string]any{
				"house_build": {"town_id": n.Destination},
				"store_build": {"town_id": n.Destination},
				"store_buy":   {"store_id": n.Subject.ID},
				"store_trade": {"store_id": n.Subject.ID},
			}
		}
		return nil
	}
}

func matchesBoundParams(params, bound map[string]any) bool {
	if len(bound) == 0 || len(params) == 0 {
		return true
	}
	for name, want := range bound {
		if got, submitted := params[name]; submitted && got != want {
			return false
		}
	}
	return true
}

// navigationSkipsActionWait reports whether a successful scene_enter or scene_back
// corresponds to a legacy transition without auto_reload/reload, so its wait claim is released.
func navigationSkipsActionWait(action string, current *NavigationObservation, target Selection) bool {
	if current == nil {
		return false
	}
	from := current.Selection
	switch action {
	case "scene_enter":
		switch target.Destination {
		// Legacy monster_book, mailbox prompts, inline notices and Replay open without auto_reload
		// (lib/home.cgi:49-68,138-141,379-417; lib/_battle.cgi:1269-1277).
		case "home_monster_book", "home_inbox", "home_outbox", "home_notices", "replay":
			return true
		// Home and guild entry unconditionally call auto_reload (lib/system.cgi:230-235,418-432).
		case "home", "guild":
			return false
		}
		// Re-entering the place already occupied sets $mes only (lib/system.cgi:273-275,301-303);
		// a store has its own legacy $m{lib} ('store'), distinct from the town, and
		// re-entering a visited Home child switches to the owner's view.
		return !current.Unavailable && from.Destination == target.Destination &&
			from.Subject.Kind != "store" && from.Subject.Kind != "home"
	case "scene_back":
		// Returning from a Home child view uses a plain form without a command
		// (collection.cgi:16,23-26; job_master.cgi:4,11-13; profile.cgi:51-55;
		// adventure_record.cgi:8,15-18; custom_skill.cgi:38-42; custom_image.cgi:24-29).
		// Replay opens in a separate window (_battle.cgi:1269-1277).
		if (target.Destination == "home" && from.Destination != "home") || from.Destination == "replay" {
			return true
		}
		// Deselecting a UI subject (item, guild, party, room) is not a legacy move;
		// leaving another player's home or a store calls auto_reload.
		return from.Destination == target.Destination && from.Subject != (Subject{}) && target.Subject == (Subject{}) &&
			from.Subject.Kind != "home" && from.Subject.Kind != "store"
	default:
		return false
	}
}
