package runhost

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/economy"
)

// prepareExit is nigeru's settlement input (_battle.cgi:1184): the actor's own
// HP/MP, the room's exit bonus and fatigue.
func (s *Service[R, P]) prepareExit(run *R, actor string, maxHP, maxMP int, request *battle.ApplyPostBattleRequest) error {
	r := P(run).Host()
	a := r.Actor(actor)
	if a == nil {
		return ErrNotParticipant
	}
	p := r.Recipients[actor]
	if p.Disposition != "" && !r.HoldsPlace(actor) {
		return ErrConflict
	}
	// Ordinary exit forfeits only unfinished conditional stock; unconditional earnings survive.
	p.Conditional = Earnings{}
	bonus, fatigue, err := s.cfg.Room.Exit(run, actor)
	if err != nil {
		return err
	}
	p.Pending, err = AddEarnings(p.Pending, bonus)
	if err != nil {
		return err
	}
	p.Disposition = "exit"
	r.Recipients[actor] = p
	request.ExitFatigue = fatigue
	request.BattleResult.RemainingHP = map[string]int{actor: min(a.HP, maxHP)}
	request.BattleResult.RemainingMP = map[string]int{actor: min(a.MP, maxMP)}
	return nil
}

// exitSurvives reports whether the room outlives actor's exit (_battle.cgi:1331).
func (s *Service[R, P]) exitSurvives(run *R) bool {
	r := P(run).Host()
	return len(r.Roster) > 1 || (s.cfg.SystemRoom != nil && s.cfg.SystemRoom.Retain(run))
}

// finishExit runs the exit effects after settlement, then removes the actor
// and hands leadership to the next roster member.
func (s *Service[R, P]) finishExit(ctx context.Context, run *R, actor string) (*DeliveryOutcome, error) {
	delivery, err := s.cfg.ExitEffects(ctx, actor)
	if err != nil {
		return nil, err
	}
	r := P(run).Host()
	r.Roster = slices.DeleteFunc(r.Roster, func(id string) bool { return id == actor })
	r.removeActors([]string{actor})
	if r.LeaderID == actor {
		r.LeaderID = ""
		if len(r.Roster) > 0 {
			r.LeaderID = r.Roster[0]
		}
	}
	// The last exit's deletion check (_battle.cgi:1331); SaveRun disposes an unretained empty run.
	if len(r.Roster) == 0 {
		r.Retained = s.cfg.SystemRoom != nil && s.cfg.SystemRoom.Retain(run)
	}
	return delivery, nil
}

// ActivityReader reads each member's persisted last gameplay save.
type ActivityReader interface {
	LastSave(ctx context.Context, characterID string) (time.Time, error)
}

func (s *Service[R, P]) timeout(ctx context.Context, run *R, now time.Time) error {
	r := P(run).Host()
	// Command already holds the character locks; keep deterministic iteration order.
	ids := slices.Clone(r.Roster)
	slices.Sort(ids)
	for _, id := range ids {
		c, err := s.cfg.Characters.FindByID(ctx, id)
		if errors.Is(err, corecharacter.ErrNotFound) {
			continue // a deleted member is skipped (system.cgi regist_you_data)
		}
		if err != nil {
			return err
		}
		until := now.Add(s.cfg.Idle.Sleep)
		lastSave, err := s.cfg.Activity.LastSave(ctx, id)
		if err != nil {
			return err
		}
		if !lastSave.IsZero() {
			until = lastSave.UTC().Add(s.cfg.Idle.Sleep)
		}
		p := r.Recipients[id]
		p.Disposition, p.TimerPending, p.PenaltyUntil = "timeout", until.After(now), until
		r.Recipients[id] = p
		c.PendingWake = true
		if err := s.cfg.Characters.Update(ctx, c); err != nil {
			return err
		}
	}
	// Idle deletion removes a room in any state (quest.cgi auto_delete_quest).
	r.TimedOut, r.Retained = true, false
	return nil
}

// RecoverTimeout projects fixed deadlines and releases only completed ownership.
// It never restarts a penalty or treats timeout as personal exit.
// Transaction: WithRunForUpdate. Lock Order: run(0) -> characters(2, sorted) -> recipients/claims(8).
func (s *Service[R, P]) RecoverTimeout(ctx context.Context, player, actor, runID string) error {
	if err := s.authorize(ctx, player, actor); err != nil {
		return err
	}
	return s.recoverTimeout(ctx, runID, func(r *State) error {
		if p, ok := r.Recipients[actor]; !ok || p.PlayerID != player {
			return ErrForbidden
		}
		return nil
	})
}

// recoverTimeout is RecoverTimeout after authorization; the idle sweep passes a nil owner check.
func (s *Service[R, P]) recoverTimeout(ctx context.Context, runID string, owner func(*State) error) error {
	return s.cfg.Store.WithRunForUpdate(ctx, runID, false, func(ctx context.Context) error {
		run, err := s.cfg.Store.FindRun(ctx, runID)
		if err != nil {
			return err
		}
		if run == nil {
			return nil
		}
		r := P(run).Host()
		if owner != nil {
			if err := owner(r); err != nil {
				return err
			}
		}
		if !r.TimedOut {
			return ErrConflict
		}
		var ids []string
		ctx = commandContext(ctx, r.ID)
		if err := economy.LockInOrder(ctx, r.Roster, func(ctx context.Context, id string) error {
			if _, err := s.cfg.Characters.FindByIDForUpdate(ctx, id); errors.Is(err, corecharacter.ErrNotFound) {
				return nil // a deleted member is skipped (system.cgi regist_you_data)
			} else if err != nil {
				return err
			}
			ids = append(ids, id)
			return nil
		}); err != nil {
			return err
		}
		now := s.cfg.Clock.Now()
		for _, id := range ids {
			p := r.Recipients[id]
			if !p.TimerPending {
				continue
			}
			if p.PenaltyUntil.After(now) {
				if err := s.cfg.Penalty.ExtendLockUntil(ctx, timer.CategorySleep, id, p.PenaltyUntil); err != nil {
					return err
				}
			}
			p.TimerPending = false
			r.Recipients[id] = p
			if err := s.cfg.Store.SaveRunRecipient(ctx, r.ID, id, p); err != nil {
				return err
			}
		}
		version := r.Version
		r.Version++
		r.Roster, r.LeaderID = nil, ""
		return s.cfg.Store.SaveRun(ctx, *run, version)
	})
}

func (s *Service[R, P]) GetActorPenalty(ctx context.Context, player, actor string) (*ActorRun, error) {
	if err := s.authorize(ctx, player, actor); err != nil {
		return nil, err
	}
	facts, err := s.cfg.Store.FindPenalty(ctx, actor)
	if err != nil || facts == nil {
		return facts, err
	}
	if facts.Recipient.PlayerID != player {
		return nil, ErrForbidden
	}
	return facts, nil
}

// PendingSleepPenalty exposes an actor's durable timeout penalty deadline and
// pending-projection flag for Home sleep enforcement; full run observations
// still require ownership.
func (s *Service[R, P]) PendingSleepPenalty(ctx context.Context, actor string) (time.Time, bool, error) {
	facts, err := s.cfg.Store.FindPenalty(ctx, actor)
	if err != nil || facts == nil {
		return time.Time{}, false, err
	}
	return facts.Recipient.PenaltyUntil, facts.Recipient.TimerPending, nil
}

// banishedTeam is the color of a banished player's line. Legacy gives it the
// NPC color, but read_member lists no fallen member of another color, so the
// line stands on neither side (_battle.cgi:486–494).
const banishedTeam = "banished"

// HoldsPlace reports whether actor's banished line still stands in the room.
func (r *State) HoldsPlace(actor string) bool {
	a := r.Actor(actor)
	return a != nil && a.TeamID == banishedTeam
}

// places lists the banished players whose line still stands.
func (r *State) places() []string {
	var ids []string
	for _, a := range r.Battle.Actors {
		if a.TeamID == banishedTeam {
			ids = append(ids, a.ID)
		}
	}
	return ids
}

// Occupied is the head count add_member and the quest list read: members and
// standing banished lines (quest.cgi:977–1002).
func (r *State) Occupied() int { return len(r.Roster) + len(r.places()) }

// freesPlaces reports whether the command rebuilt legacy @members from the two
// sides, which drops the banished lines on neither: an NPC's response, unless a
// formation had listed them as enemies (_npc_action.cgi:151, _skill.cgi:894–930),
// job78's treasure retry or job79's time skip (_skill.cgi:6210–6215,6269).
func (fx *Effects) freesPlaces() bool {
	return fx.Responder != "" && !fx.Reformed || slices.ContainsFunc(fx.Narration, func(f LoggedNarration) bool {
		return f.Kind == corebattle.NarrateTreasureScented || f.Kind == corebattle.NarrateTimeMoves
	})
}

// banish ends the membership of the players a room NPC banished in this command
// (vs_king.cgi dejon): no exit settlement and no deletion check. Their fallen
// lines stay as places, because npc_turn restores the party after the action;
// a line already standing is charged again. freed drops the lines that stood
// before this command.
func (s *Service[R, P]) banish(ctx context.Context, run *R, freed bool) ([]string, error) {
	r := P(run).Host()
	standing := r.places()
	var gone []string
	for _, id := range slices.Concat(r.Roster, standing) {
		a := r.Actor(id)
		if a == nil || !a.Banished {
			continue
		}
		if s.cfg.SystemRoom == nil {
			return nil, ErrMissingDependency
		}
		a.Banished = false
		if a.TeamID != banishedTeam {
			a.TeamID = banishedTeam
			gone = append(gone, id)
		}
		c, err := s.cfg.Characters.FindByID(ctx, id)
		if errors.Is(err, corecharacter.ErrNotFound) {
			continue // a deleted member is skipped (system.cgi regist_you_data)
		}
		if err != nil {
			return nil, err
		}
		if err := s.cfg.SystemRoom.Banish(run, &c); err != nil {
			return nil, err
		}
		if err := s.cfg.Characters.Update(ctx, c); err != nil {
			return nil, err
		}
	}
	r.removeMembers(gone)
	if freed {
		r.removeActors(standing)
	}
	return gone, nil
}

// removeMembers ends ids' membership without settlement, forfeiting unfinished
// conditional stock; unreleased earnings stay in the ledger.
func (r *State) removeMembers(ids []string) {
	for _, id := range ids {
		p := r.Recipients[id]
		p.Disposition, p.Conditional = DispositionRemoved, Earnings{}
		r.Recipients[id] = p
		delete(r.LastActions, id)
		delete(r.Records, id)
	}
	r.Roster = slices.DeleteFunc(r.Roster, func(id string) bool { return slices.Contains(ids, id) })
}

func (r *State) removeActors(ids []string) {
	r.Battle.Actors = slices.DeleteFunc(r.Battle.Actors, func(a corebattle.LifetimeActor) bool { return slices.Contains(ids, a.ID) })
}

// releasePuppets removes the members job96's あやつる converted this command
// (_skill.cgi skill_96): no settlement, and unfinished conditional stock is
// forfeited as at Dejon. The character watches the run until にげる.
func (r *State) releasePuppets() {
	var gone []string
	for i := range r.Battle.Actors {
		a := &r.Battle.Actors[i]
		id := a.PuppetOf
		if id == "" {
			continue
		}
		a.PuppetOf = ""
		p := r.Recipients[id]
		p.Disposition, p.Conditional = "puppet", Earnings{}
		r.Recipients[id] = p
		delete(r.LastActions, id)
		delete(r.Records, id)
		gone = append(gone, id)
	}
	r.Roster = slices.DeleteFunc(r.Roster, func(id string) bool { return slices.Contains(gone, id) })
}

// releaseWatchers ends every watch when the run stops serving its watchers,
// as legacy's deleted room sends them away; their stock stays retained.
func (r *State) releaseWatchers() []string {
	var ids []string
	for id, p := range r.Recipients {
		if p.Disposition == "puppet" {
			p.Disposition = DispositionRemoved
			r.Recipients[id] = p
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

// leaveWatching is a watcher's にげる: the spectator path, which writes nothing
// back to the character (_battle.cgi:1201–1206).
func (r *State) leaveWatching(cmd Command) error {
	if cmd.Action != "exit" {
		return ErrInvalidAction
	}
	p := r.Recipients[cmd.ActorID]
	p.Disposition = DispositionRemoved
	r.Recipients[cmd.ActorID] = p
	return nil
}
