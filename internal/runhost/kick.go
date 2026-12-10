package runhost

import (
	"context"
	"errors"
	"slices"
	"time"
)

// ErrKickSelf rejects the leader's ＠きっく of itself (_skill.cgi:799).
var ErrKickSelf = errors.New("run leader cannot kick itself")

// kickWait is the kicked member's action wait (_skill.cgi:815).
const kickWait = 60 * time.Second

// ActionWait imposes a character's action wait, which lives outside SQL.
type ActionWait interface {
	ImposeActionWaitUntil(ctx context.Context, characterID string, until time.Time) error
}

// KickNotice is the private quest-place notice a round-0 ＠きっく owes its
// target (_skill.cgi:827–828); HTTP writes it after the command commits.
type KickNotice struct {
	Room     string `json:"room"`
	Leader   string `json:"leader"`
	TargetID string `json:"target_id"`
}

// SetActionWait connects the kicked member's wait; nil imposes none.
func (s *Service[R, P]) SetActionWait(w ActionWait) { s.cfg.ActionWait = w }

// kickable reports whether actor's ＠きっく is listed: the leader before
// round 1 (_skill.cgi:163–164).
func (r *State) kickable(actor string) bool {
	return r.Round == 0 && r.LeaderID == actor
}

// kick validates the leader's target (_skill.cgi:796–813). The command
// removes the target after settlement.
func (r *State) kick(cmd Command, result *roomOperation) error {
	if a := r.Actor(cmd.ActorID); a == nil || a.HP <= 0 {
		return ErrActorUnconscious
	}
	if cmd.TargetID == cmd.ActorID {
		return ErrKickSelf
	}
	target := r.Actor(cmd.TargetID)
	if target == nil || !slices.Contains(r.Roster, cmd.TargetID) {
		return ErrForbidden
	}
	result.kicked, result.Kicked = cmd.TargetID, target.Name
	return nil
}

// removeKicked imposes the kicked member's wait, then removes the member
// without settlement, back to the quest place (_skill.cgi:814–817). A wait
// imposed by a command that does not commit outlives it, as in the lobby kick.
func (s *Service[R, P]) removeKicked(ctx context.Context, r *State, id string, now time.Time) error {
	if s.cfg.ActionWait != nil {
		if err := s.cfg.ActionWait.ImposeActionWaitUntil(ctx, id, now.Add(kickWait)); err != nil {
			return err
		}
	}
	r.removeMembers([]string{id})
	return nil
}
