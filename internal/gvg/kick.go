package gvg

import (
	"context"
	"errors"
	"strings"
	"time"
)

// ActionWaitWriter imposes the kick's legacy action wait.
type ActionWaitWriter interface {
	ImposeActionWaitUntil(ctx context.Context, characterID string, until time.Time) error
}

// SetActionWait configures the kick wait writer after service construction.
func (s *Service) SetActionWait(writer ActionWaitWriter) { s.actionWait = writer }

// KickMember is the leader's pre-start ＠きっく (_skill.cgi:796–837). Under the
// room lock and the run host's waiting-lobby boundary it removes the target
// with the 60-second action wait. Unlike ＠にげる it settles no exit and keeps
// the target's join GP in the pool. A committed first かいし rejects it.
// Transaction: WithWaitingLobby. Lock Order: runs(0) -> gvg_exit_claims(0) -> characters(2).
func (s *Service) KickMember(ctx context.Context, roomID, leaderID, targetID string) (KickResult, error) {
	roomID = strings.TrimSpace(roomID)
	if roomID == "" {
		return KickResult{}, ErrRoomNotFound
	}
	var result KickResult
	err := s.withRoomLock(ctx, roomID, func(lockedCtx context.Context) error {
		err := s.withWaitingLobby(lockedCtx, roomID, func(ctx context.Context) error {
			detail, err := s.repo.GetRoom(ctx, roomID)
			if err != nil {
				return err
			}
			if detail, err = s.recoverPendingRoundTransition(ctx, roomID, detail); err != nil {
				return err
			}
			if err := s.recoverCommittedDepartures(ctx, &detail, ""); err != nil {
				return err
			}
			// Legacy sets each message in turn, so the last failing check wins.
			switch {
			case detail.Room.Status != StatusRecruiting || detail.Room.Round > 0:
				return ErrMatchAlreadyStarted
			case detail.Room.LeaderCharacterID != leaderID:
				return ErrNotRoomLeader
			case targetID == leaderID:
				return ErrCannotKickSelf
			}
			target, found := findMember(detail.Members, targetID)
			if !found {
				return ErrCharacterNotInRoom
			}
			// The wait goes first, so a failed room write never frees the target without it.
			if s.actionWait != nil {
				if err := s.actionWait.ImposeActionWaitUntil(ctx, targetID, time.Now().UTC().Add(KickActionWait)); err != nil {
					return err
				}
			}
			result = KickResult{RoomName: detail.Room.Name, LeaderName: detail.Room.LeaderName, TargetName: target.CharacterName}
			removeMemberAndTransferLeader(&detail, targetID, false)
			detail.Room.UpdatedAt = time.Now().UTC()
			if err := s.repo.SaveRoom(ctx, detail.Room, detail.Members); err != nil {
				return err
			}
			return s.repo.DeleteCharacterRoom(ctx, targetID, roomID)
		})
		if errors.Is(err, errHandedOff) {
			return ErrMatchAlreadyStarted
		}
		return err
	})
	if err != nil {
		return KickResult{}, err
	}
	return result, nil
}
