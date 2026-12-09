package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/witchcraze/party2re/internal/api/http"
	"github.com/witchcraze/party2re/internal/casino"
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
	party  partyActivityReader
	pvp    pvpActivityReader
	gvg    gvgActivityReader
	casino casinoActivityReader
}

func newContextActivityReaders(cmbt *cmbtServices, misc *miscServices) contextActivityReaders {
	return contextActivityReaders{party: cmbt.party, pvp: cmbt.pvp, gvg: cmbt.gvg, casino: misc.casino, normal: cmbt.normal, runs: cmbt.runHosts()}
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

func (r contextActivityReaders) observeRun(ctx context.Context, owner, actor string) (*runhost.Observation, error) {
	if r.runs == nil {
		return nil, nil
	}
	run, err := r.runs.ObserveRun(ctx, owner, actor)
	if err != nil {
		return nil, fmt.Errorf("run activity: %w", err)
	}
	return run, nil
}

func (r contextActivityReaders) read(ctx context.Context, owner, actor string) ([]playercontext.Activity, error) {
	facts := []playercontext.Activity{}
	run, err := r.observeRun(ctx, owner, actor)
	if err != nil {
		return nil, err
	}
	if run != nil {
		facts = append(facts, playercontext.RunActivity(run))
	}
	other, err := r.readOther(ctx, owner, actor)
	if err != nil {
		return nil, err
	}
	return append(facts, other...), nil
}

// waitingRoomTalk is what every member of a round-0 room may do in its log
// (_skill.cgi:163–168, party.cgi:20–27).
var waitingRoomTalk = []string{"place_say", "place_whisper", "place_screenshot"}

// matchActor maps a waiting-room member to the actor its match's run shows.
func matchActor(id, name, color, leaderID string, hp, maxHP int, mp, maxMP *int) runhost.ObservedActor {
	a := runhost.ObservedActor{ID: id, Name: name, TeamID: color, HP: hp, MaxHP: maxHP, Leader: id == leaderID}
	// Rooms saved before MP was kept omit it.
	if mp != nil && maxMP != nil {
		a.MP, a.MaxMP = *mp, *maxMP
	}
	return a
}

func (r contextActivityReaders) readOther(ctx context.Context, owner, actor string) ([]playercontext.Activity, error) {
	facts := []playercontext.Activity{}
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
		if p.Status == party.StatusRecruiting {
			a.Actions = append(a.Actions, "party_invite")
			a.Actions = append(a.Actions, waitingRoomTalk...)
		}
		if p.Status == party.StatusRecruiting && a.Role == "leader" {
			start := "party_start"
			switch p.Kind {
			case party.KindChallenge:
				start = "challenge_party_start"
			case party.KindDungeon:
				start = "dungeon_party_start"
			}
			a.Actions = append(a.Actions, start, "party_kick")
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
			a.MatchRoom = &playercontext.MatchRoom{Name: pv.Room.Name, TargetWins: pv.Room.TargetWins}
			for _, m := range pv.Members {
				a.MatchRoom.Actors = append(a.MatchRoom.Actors, matchActor(m.CharacterID, m.CharacterName, m.TeamColor, pv.Room.LeaderCharacterID, m.HP, m.MaxHP, m.MP, m.MaxMP))
			}
			// かいし is offered to every member; only the leader's first one starts (vs_player.cgi:40–41,89–92).
			a.Actions = append(a.Actions, "pvp_team", "player_inspect", "pvp_invite", "pvp_start")
			a.Actions = append(a.Actions, waitingRoomTalk...)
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
		if gv.Room.Status == gvg.StatusRecruiting {
			a.MatchRoom = &playercontext.MatchRoom{Name: gv.Room.Name, TargetWins: gv.Room.TargetWins}
			for _, m := range gv.Members {
				a.MatchRoom.Actors = append(a.MatchRoom.Actors, matchActor(m.CharacterID, m.CharacterName, m.GuildColor, gv.Room.LeaderCharacterID, m.HP, m.MaxHP, m.MP, m.MaxMP))
			}
			// しらべる, さそう and かいし are offered to every member; only the leader's first かいし starts (vs_guild.cgi:31–58).
			a.Actions = append(a.Actions, "player_inspect", "gvg_invite", "gvg_start")
			a.Actions = append(a.Actions, waitingRoomTalk...)
			if a.Role == "leader" {
				a.Actions = append(a.Actions, "gvg_kick")
			}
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
		facts = append(facts, http.CasinoRoomActivity(view, controls))
	}
	return facts, nil
}
