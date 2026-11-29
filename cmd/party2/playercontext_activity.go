package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/witchcraze/party2re/internal/casino"
	"github.com/witchcraze/party2re/internal/challenge"
	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/runhost"
)

// Consumer ports use public services; private repositories stay feature-owned.
type partyActivityReader interface {
	GetActiveParty(context.Context, string) (party.Party, party.Member, error)
}
type pvpActivityReader interface {
	GetCharacterRoom(context.Context, string) (pvp.RoomDetail, error)
	GetCharacterClaim(context.Context, string) (string, error)
}
type gvgActivityReader interface {
	GetCharacterRoom(context.Context, string) (gvg.RoomDetail, error)
	PendingDepartureRoom(context.Context, string) (string, error)
}
type dungeonActivityReader interface {
	GetActiveExpedition(context.Context, string) (*dungeon.ActiveExpedition, error)
}
type challengeActivityReader interface {
	GetActiveSession(context.Context, string) (*challenge.ChallengeSession, error)
}
type casinoActivityReader interface {
	GetCharacterRoomView(context.Context, string, string) (*casino.RoomView, error)
	HasCharacterRoom(context.Context, string) (bool, error)
	GetAccount(context.Context, string) (casino.Account, error)
}

type contextActivityReaders struct {
	normal interface {
		HasActiveRun(context.Context, string) (bool, error)
	}
	// runs observes the actor's run of any routed kind as the run activity.
	runs interface {
		ObserveRun(context.Context, string, string) (*runhost.Observation, error)
	}
	party     partyActivityReader
	pvp       pvpActivityReader
	gvg       gvgActivityReader
	dungeon   dungeonActivityReader
	challenge challengeActivityReader
	casino    casinoActivityReader
}

func newContextActivityReaders(cmbt *cmbtServices, misc *miscServices) contextActivityReaders {
	return contextActivityReaders{party: cmbt.party, pvp: cmbt.pvp, gvg: cmbt.gvg, dungeon: cmbt.dungeon, challenge: cmbt.challenge, casino: misc.casino, normal: cmbt.normal, runs: cmbt.runHosts()}
}

// ActivityKinds adapts the context observation to rescue's activity port.
func (r contextActivityReaders) ActivityKinds(ctx context.Context, owner, actor string) ([]string, error) {
	facts, err := r.read(ctx, owner, actor)
	if err != nil {
		return nil, err
	}
	kinds := make([]string, 0, len(facts))
	for _, f := range facts {
		kinds = append(kinds, f.Kind)
	}
	return kinds, nil
}

type pvpPendingPenaltyReader interface {
	GetPendingSleepPenalty(context.Context, string) (time.Time, bool, error)
}

func (r contextActivityReaders) read(ctx context.Context, owner, actor string) ([]playercontext.Activity, error) {
	facts := []playercontext.Activity{}
	if r.runs != nil {
		run, err := r.runs.ObserveRun(ctx, owner, actor)
		if err != nil {
			return nil, fmt.Errorf("run activity: %w", err)
		}
		if run != nil {
			facts = append(facts, runActivity(run))
		}
	}
	p, member, err := r.party.GetActiveParty(ctx, actor)
	if err != nil && !errors.Is(err, party.ErrNotFound) {
		return nil, fmt.Errorf("party activity: %w", err)
	}
	if err == nil {
		if member.CharacterID != actor || member.PartyID != p.ID {
			return nil, errors.New("party activity membership mismatch")
		}
		a := playercontext.Activity{Kind: "party", ID: p.ID, Phase: p.Status, Role: "member", Actions: []string{"party_leave"}}
		if member.IsLeader && p.LeaderCharacterID == actor {
			a.Role = "leader"
		}
		if p.Status == party.StatusRecruiting && a.Role == "leader" {
			a.Actions = append(a.Actions, "party_start", "party_kick")
		}
		facts = append(facts, a)
	}
	pv, err := r.pvp.GetCharacterRoom(ctx, actor)
	if err != nil && !errors.Is(err, pvp.ErrRoomNotFound) {
		return nil, fmt.Errorf("pvp activity: %w", err)
	}
	if err == nil && pv.Room.Status != pvp.StatusDisbanded {
		found := false
		for _, m := range pv.Members {
			if m.CharacterID == actor {
				found = true
			}
		}
		if !found {
			return nil, errors.New("pvp activity membership mismatch")
		}
		a := playercontext.Activity{Kind: "pvp", ID: pv.Room.ID, Phase: pv.Room.Status, Round: pv.Room.Round, Role: "member", Actions: []string{"pvp_leave"}}
		if pv.Room.LeaderCharacterID == actor {
			a.Role = "leader"
		}
		if pv.Room.Status == pvp.StatusRecruiting {
			// かいし is offered to every member; only the leader's first one starts (vs_player.cgi:40–41,89–92).
			a.Actions = append(a.Actions, "pvp_team", "player_inspect", "pvp_invite", "pvp_start")
			if a.Role == "leader" {
				a.Actions = append(a.Actions, "pvp_kick")
			}
		}
		facts = append(facts, a)
	} else {
		// A SQL claim without a live room still requires PvP-owned recovery.
		roomID, err := r.pvp.GetCharacterClaim(ctx, actor)
		if err != nil {
			return nil, fmt.Errorf("pvp claim activity: %w", err)
		}
		if roomID != "" {
			blocksWake := false
			if pr, ok := r.pvp.(pvpPendingPenaltyReader); ok {
				_, pending, penErr := pr.GetPendingSleepPenalty(ctx, actor)
				if penErr != nil {
					return nil, fmt.Errorf("pvp penalty activity: %w", penErr)
				}
				blocksWake = pending
			}
			facts = append(facts, playercontext.Activity{Kind: "pvp", ID: roomID, Phase: "recovery_pending", Role: "member", BlocksWake: blocksWake, Actions: []string{"pvp_leave"}})
		}
	}
	gv, err := r.gvg.GetCharacterRoom(ctx, actor)
	if err != nil && !errors.Is(err, gvg.ErrRoomNotFound) {
		return nil, fmt.Errorf("gvg activity: %w", err)
	}
	if err == nil && gv.Room.Status != gvg.StatusDisbanded {
		found := false
		for _, m := range gv.Members {
			if m.CharacterID == actor {
				found = true
			}
		}
		if !found {
			return nil, errors.New("gvg activity membership mismatch")
		}
		a := playercontext.Activity{Kind: "gvg", ID: gv.Room.ID, Phase: gv.Room.Status, Round: gv.Room.Round, Role: "member", Actions: []string{"gvg_leave"}}
		if gv.Room.LeaderCharacterID == actor {
			a.Role = "leader"
		}
		if a.Role == "leader" && gv.Room.Status == gvg.StatusRecruiting && gv.Room.Round == 0 {
			a.Actions = append(a.Actions, "gvg_start")
		}
		if a.Role == "leader" && gv.Room.Status == gvg.StatusInProgress {
			a.Actions = append(a.Actions, "gvg_advance")
		}
		facts = append(facts, a)
	} else {
		// A committed departure whose mapping cleanup failed is finished by gvg_leave.
		roomID, err := r.gvg.PendingDepartureRoom(ctx, actor)
		if err != nil {
			return nil, fmt.Errorf("gvg pending departure: %w", err)
		}
		if roomID != "" {
			facts = append(facts, playercontext.Activity{Kind: "gvg", ID: roomID, Phase: "recovery_pending", Role: "member", Actions: []string{"gvg_leave"}})
		}
	}
	exp, err := r.dungeon.GetActiveExpedition(ctx, actor)
	if err != nil {
		return nil, fmt.Errorf("dungeon activity: %w", err)
	}
	if exp != nil {
		if !exp.ContainsCharacter(actor) {
			return nil, errors.New("dungeon activity ownership mismatch")
		}
		a := playercontext.Activity{Kind: "dungeon", ID: exp.ID, Revision: exp.Revision, PartyID: exp.PartyID, Phase: string(exp.Status), Role: "actor", Actions: []string{}}
		if exp.CharacterID != actor {
			a.Role = "member"
		}
		controls := exp.Controls(actor)
		if controls.CanMove {
			a.Actions = append(a.Actions, "dungeon_move")
		}
		if controls.CanMine {
			a.Actions = append(a.Actions, "dungeon_mine")
		}
		if controls.CanFight {
			a.Actions = append(a.Actions, "dungeon_fight")
		}
		if controls.CanEscape {
			a.Actions = append(a.Actions, "dungeon_escape")
		}
		// Terminal buffers still require their owner to finish settlement.
		facts = append(facts, a)
	}
	session, err := r.challenge.GetActiveSession(ctx, actor)
	if err != nil {
		return nil, fmt.Errorf("challenge activity: %w", err)
	}
	if session != nil {
		if !session.ContainsCharacter(actor) {
			return nil, errors.New("challenge activity ownership mismatch")
		}
		a := playercontext.Activity{Kind: "challenge", ID: session.ID, Revision: session.Revision, PartyID: session.PartyID, Phase: string(session.Status), Role: "actor", Round: session.CurrentRound, Actions: []string{}}
		if session.CharacterID != actor {
			a.Role = "member"
		}
		if session.RecoveryPending {
			a.Phase = "recovery_pending"
		}
		if !session.RecoveryPending && session.Revision > 0 && session.Status == challenge.StatusActive {
			if session.CharacterID == actor || session.CurrentRound > 1 {
				a.Actions = append(a.Actions, "challenge_advance")
			}
			a.Actions = append(a.Actions, "challenge_retire")
		}
		facts = append(facts, a)
	}
	view, err := r.casino.GetCharacterRoomView(ctx, owner, actor)
	if err != nil {
		return nil, fmt.Errorf("casino activity: %w", err)
	}
	if view != nil {
		account, err := r.casino.GetAccount(ctx, actor)
		if err != nil {
			return nil, fmt.Errorf("casino activity: %w", err)
		}
		controls, err := view.Controls(actor, account.Coins)
		if err != nil {
			return nil, err
		}
		// Room commands wait the room speed ($act_time = $speed, _casino.cgi:57,114).
		// Plain speech goes to the room log; rooms register no ＠ささやき (_casino.cgi:10-33).
		a := playercontext.Activity{Kind: "casino", ID: view.Room.ID, Phase: string(view.Room.Status), Round: view.Room.Round, Role: controls.Role, Actions: []string{"casino_room_leave", "place_say"}, Pace: time.Duration(view.Room.Speed) * time.Second}
		if controls.CanStart {
			a.Actions = append(a.Actions, "casino_room_start", "casino_room_kick")
		}
		// Members, not spectators, may invite before the game (_casino.cgi:11-27).
		if view.Room.Round == 0 && controls.Role != "spectator" {
			a.Actions = append(a.Actions, "casino_room_invite")
		}
		if len(controls.Actions) > 0 {
			a.Actions = append(a.Actions, "casino_room_action")
		}
		facts = append(facts, a)
	}
	return facts, nil
}

// runActivity offers the run commands the owned observation can submit.
func runActivity(run *runhost.Observation) playercontext.Activity {
	a := playercontext.Activity{Kind: "adventure", ID: run.RunID, Revision: run.Version, PartyID: run.PartyID, Role: run.Role, Phase: "active", Round: run.Round, BlocksWake: run.Recipient.TimerPending, Actions: []string{}}
	if run.IdleDue {
		a.Phase = "idle_due"
	}
	if run.Recipient.TimerPending {
		a.Phase = "recovery_pending"
	}
	for _, c := range run.Choices {
		id := "run_operation"
		switch c.Action {
		case "chest":
			id = "run_chest"
		case "exit":
			id = "run_exit"
		}
		if c.Submittable && !slices.Contains(a.Actions, id) {
			a.Actions = append(a.Actions, id)
		}
	}
	if run.IdleDue || run.Recipient.TimerPending {
		a.Actions = append(a.Actions, "run_recover")
	}
	return a
}
