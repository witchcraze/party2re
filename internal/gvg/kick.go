package gvg

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
)

// ActionWaitWriter imposes the kick's legacy action wait.
type ActionWaitWriter interface {
	ImposeActionWaitUntil(ctx context.Context, characterID string, until time.Time) error
}

// WithActionWait configures the kick wait writer.
func WithActionWait(writer ActionWaitWriter) Option {
	return func(s *Service) {
		s.actionWait = writer
	}
}

type kickPublication struct {
	LeaderID, TargetID, JoinID string
	Until                      time.Time
	Result                     KickResult
}

type kickReceipt struct {
	kickPublication
	Reported      bool
	PublicLogged  bool `json:",omitempty"`
	AwaitingRetry bool `json:",omitempty"`
}

// KickMember is the leader's pre-start ＠きっく (_skill.cgi:796–837). Under the
// room lock and the run host's waiting-lobby boundary it removes the target
// with the 60-second action wait. Unlike ＠にげる it settles no exit and keeps
// the target's join GP in the pool. A committed first かいし rejects it.
// Transaction: WithWaitingLobby. Lock Order: runs(0) -> gvg_exit_claims(0) -> characters(2).
func (s *Service) KickMember(ctx context.Context, roomID, leaderID, targetID string) (KickResult, error) {
	result, err := s.kickMember(ctx, roomID, leaderID, targetID, false)
	if err != nil {
		return KickResult{}, err
	}
	return *result, nil
}

// ReplayKick returns an owned kick outcome even when the leader has left the lobby.
func (s *Service) ReplayKick(ctx context.Context, roomID, leaderID, targetID string) (*KickResult, error) {
	return s.kickMember(ctx, roomID, leaderID, targetID, true)
}

func (s *Service) kickMember(ctx context.Context, roomID, leaderID, targetID string, replayOnly bool) (*KickResult, error) {
	roomID = strings.TrimSpace(roomID)
	if roomID == "" {
		return nil, ErrRoomNotFound
	}
	var result *KickResult
	err := s.withRoomLock(ctx, roomID, func(lockedCtx context.Context) error {
		if replayOnly {
			detail, err := s.repo.GetRoom(lockedCtx, roomID)
			if err != nil && !errors.Is(err, ErrRoomNotFound) {
				return err
			}
			if err != nil || !matchesKick(detail.Room.kick, leaderID, targetID) {
				result, err = s.readKickResult(lockedCtx, roomID, leaderID, targetID, detail.Members)
				return err
			}
		}
		err := s.withWaitingLobby(lockedCtx, roomID, func(ctx context.Context) error {
			detail, err := s.repo.GetRoom(ctx, roomID)
			if err != nil {
				return err
			}
			if matchesKick(detail.Room.kick, leaderID, targetID) {
				completed, _, err := s.finishKick(ctx, &detail, false)
				if err != nil {
					return err
				}
				result = s.reportKickResult(ctx, roomID, completed, detail.Members)
			} else {
				result, err = s.readKickResult(ctx, roomID, leaderID, targetID, detail.Members)
			}
			if result != nil || err != nil || replayOnly {
				return err
			}
			if _, err := s.recoverCommittedDepartures(ctx, &detail, ""); err != nil {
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
			leader, _ := findMember(detail.Members, leaderID)
			now := time.Now().UTC()
			detail.Room.kick = &kickPublication{
				LeaderID: leaderID, TargetID: targetID, JoinID: memberJoinKey(target),
				Until:  now.Add(KickActionWait),
				Result: KickResult{RoomName: detail.Room.Name, LeaderName: detail.Room.LeaderName, LeaderColor: leader.characterColor, TargetName: target.CharacterName},
			}
			removeMemberAndTransferLeader(&detail, targetID, false)
			detail.Room.UpdatedAt = now
			if err := s.repo.SaveRoom(ctx, detail.Room, detail.Members); err != nil {
				return fmt.Errorf("publish gvg kick roster: %w", err)
			}
			completed, _, err := s.finishKick(ctx, &detail, false)
			if err != nil {
				return err
			}
			result = s.reportKickResult(ctx, roomID, completed, detail.Members)
			return nil
		})
		if errors.Is(err, errHandedOff) || errors.Is(err, ErrRoomNotFound) {
			var readErr error
			result, readErr = s.readKickResult(lockedCtx, roomID, leaderID, targetID, nil)
			if result != nil || readErr != nil || replayOnly {
				return readErr
			}
		}
		if errors.Is(err, errHandedOff) {
			return ErrMatchAlreadyStarted
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (s *Service) getKickReceipt(ctx context.Context, roomID, targetID string) (kickReceipt, error) {
	if repo, ok := unwrapRepo[kickReceiptRepository](s.repo); ok {
		return repo.getKickReceipt(ctx, roomID, targetID)
	}
	return kickReceipt{}, ErrInvalidDependencies
}

func (s *Service) saveKickReceipt(ctx context.Context, roomID string, receipt kickReceipt) error {
	if repo, ok := unwrapRepo[kickReceiptRepository](s.repo); ok {
		return repo.saveKickReceipt(ctx, roomID, receipt)
	}
	return ErrInvalidDependencies
}

// finishKick reports whether this call completed the pending publication.
func (s *Service) finishKick(ctx context.Context, detail *RoomDetail, awaitingRetry bool) (kickReceipt, bool, error) {
	pending := detail.Room.kick
	if pending == nil {
		return kickReceipt{}, false, nil
	}
	roomID := detail.Room.ID
	receipt, err := s.getKickReceipt(ctx, roomID, pending.TargetID)
	if err != nil {
		return kickReceipt{}, false, err
	}
	completed := receipt.JoinID != pending.JoinID
	if completed {
		mapped, err := s.repo.GetCharacterRoom(ctx, pending.TargetID)
		if err != nil && !errors.Is(err, ErrRoomNotFound) {
			return kickReceipt{}, false, err
		}
		if _, present := findMember(detail.Members, pending.TargetID); !present && (mapped == "" || mapped == roomID) {
			if s.actionWait != nil {
				if err := s.actionWait.ImposeActionWaitUntil(ctx, pending.TargetID, pending.Until); err != nil {
					return kickReceipt{}, false, err
				}
			}
			if err := s.repo.DeleteCharacterRoom(ctx, pending.TargetID, roomID); err != nil {
				return kickReceipt{}, false, err
			}
		}
		receipt = kickReceipt{kickPublication: *pending, AwaitingRetry: awaitingRetry}
		if err := s.saveKickReceipt(ctx, roomID, receipt); err != nil {
			return kickReceipt{}, false, err
		}
	}
	if awaitingRetry && !receipt.Reported && !receipt.PublicLogged {
		appendPendingKick(&detail.Room.pendingKicks, receipt.kickPublication)
	}
	detail.Room.kick = nil
	return receipt, completed, nil
}

func appendPendingKick(pending *[]kickPublication, kick kickPublication) {
	if slices.ContainsFunc(*pending, func(existing kickPublication) bool {
		return existing.TargetID == kick.TargetID && existing.JoinID == kick.JoinID
	}) {
		return
	}
	*pending = append(*pending, kick)
}

func (s *Service) unloggedKicks(ctx context.Context, roomID string, pending []kickPublication) ([]kickPublication, error) {
	if len(pending) == 0 {
		return nil, nil
	}
	out := make([]kickPublication, 0, len(pending))
	for _, k := range pending {
		receipt, err := s.getKickReceipt(ctx, roomID, k.TargetID)
		if err != nil {
			return nil, err
		}
		if receipt.JoinID == k.JoinID && (receipt.Reported || receipt.PublicLogged) {
			continue
		}
		out = append(out, k)
	}
	return out, nil
}

func (s *Service) markKicksPublicLogged(ctx context.Context, roomID string, kicks []kickPublication) {
	for _, k := range kicks {
		receipt, err := s.getKickReceipt(ctx, roomID, k.TargetID)
		if err != nil {
			slog.WarnContext(ctx, "gvg kick public-log claim read failed", slog.String("room_id", roomID), slog.Any("error", err))
			continue
		}
		if receipt.JoinID != k.JoinID || receipt.PublicLogged {
			continue
		}
		receipt.PublicLogged = true
		if err := s.saveKickReceipt(ctx, roomID, receipt); err != nil {
			slog.WarnContext(ctx, "gvg kick public-log claim save failed", slog.String("room_id", roomID), slog.Any("error", err))
		}
	}
}

func matchesKick(kick *kickPublication, leaderID, targetID string) bool {
	return kick != nil && kick.JoinID != "" && kick.LeaderID == leaderID && kick.TargetID == targetID
}

func (s *Service) readKickResult(ctx context.Context, roomID, leaderID, targetID string, members []GvGMember) (*KickResult, error) {
	receipt, err := s.getKickReceipt(ctx, roomID, targetID)
	if err != nil || !matchesKick(&receipt.kickPublication, leaderID, targetID) {
		return nil, err
	}
	return s.reportKickResult(ctx, roomID, receipt, members), nil
}

func (s *Service) reportKickResult(ctx context.Context, roomID string, receipt kickReceipt, members []GvGMember) *KickResult {
	// An interrupted publication can still belong to the leader's retry after a rejoin.
	if _, present := findMember(members, receipt.TargetID); present && !receipt.AwaitingRetry {
		return nil
	}
	result := receipt.Result
	result.AlreadyReported = receipt.Reported
	result.PublicLogged = receipt.PublicLogged
	if !receipt.Reported {
		receipt.Reported = true
		receipt.PublicLogged = true
		receipt.AwaitingRetry = false
		if err := s.saveKickReceipt(ctx, roomID, receipt); err != nil {
			// The kick has committed. Avoid publishing display logs without a confirmed claim.
			slog.WarnContext(ctx, "gvg kick notice claim failed", slog.Any("error", err))
			result.AlreadyReported = true
		}
	}
	return &result
}
