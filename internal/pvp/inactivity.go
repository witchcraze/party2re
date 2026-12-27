package pvp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
)

// TimerService publishes monotonic sleep penalties without shortening longer sleep.
type TimerService interface {
	ExtendLockUntil(ctx context.Context, category, targetID string, until time.Time) error
	IsLocked(ctx context.Context, category, targetID string) (bool, error)
}

// ActivityReader reads each member's persisted last gameplay save.
type ActivityReader interface {
	LastSave(ctx context.Context, characterID string) (time.Time, error)
}

// WithTimerService configures the shared timer service for inactivity sleep penalties.
func WithTimerService(t TimerService) Option {
	return func(s *Service) { s.timers = t }
}

// WithActivityReader configures the last-save clock for inactivity sleep deadlines.
func WithActivityReader(reader ActivityReader) Option {
	return func(s *Service) { s.activity = reader }
}

// WithRoomIdle overrides the idle timeout and sleep.
func WithRoomIdle(idle timer.RoomIdle) Option {
	return func(s *Service) { s.idle = idle.OrDefault() }
}

func (s *Service) now() time.Time {
	if s.clock != nil {
		return s.clock().UTC()
	}
	return time.Now().UTC()
}

func (s *Service) isInactive(lastActivity, now time.Time) bool {
	return !lastActivity.IsZero() && now.After(lastActivity.Add(s.idle.Timeout))
}

func (s *Service) isCharacterSleeping(ctx context.Context, characterID string) (bool, error) {
	return s.timers.IsLocked(ctx, timer.CategorySleep, characterID)
}

func (s *Service) checkRecoveredInactive(lockedCtx context.Context, roomID string, last Transition) error {
	now := s.now()
	if !s.isInactive(last.LastActivityAt, now) {
		return nil
	}
	if _, roomErr := s.repo.GetRoom(lockedCtx, roomID); roomErr != nil && !errors.Is(roomErr, ErrRoomNotFound) {
		return roomErr
	}
	if _, cleanErr := s.cleanupInactiveRoom(lockedCtx, last, now); cleanErr != nil {
		return cleanErr
	}
	return ErrRoomNotFound
}

func (s *Service) commitActivityTransition(lockedCtx context.Context, last Transition, t Transition) error {
	if s.isInactive(last.LastActivityAt, t.LastActivityAt) {
		if _, cleanErr := s.cleanupInactiveRoom(lockedCtx, last, t.LastActivityAt); cleanErr != nil {
			return cleanErr
		}
		return ErrRoomNotFound
	}
	err := s.commitTransition(lockedCtx, t, nil)
	if errors.Is(err, ErrRoomInactive) {
		if _, cleanErr := s.cleanupInactiveRoom(lockedCtx, last, t.LastActivityAt); cleanErr != nil {
			return cleanErr
		}
		return ErrRoomNotFound
	}
	return err
}

// cleanupInactiveRoom executes legacy auto_delete_quest cleanup (quest.cgi:86-91,172-184):
// closes remaining escrow without refund, marks pending_wake for remaining members,
// publishes the sleep penalty, and releases room/claim state.
func (s *Service) cleanupInactiveRoom(ctx context.Context, last Transition, now time.Time) (Transition, error) {
	if last.Version == 0 || last.Detail.Room.Status == StatusDisbanded {
		return Transition{}, ErrRoomNotFound
	}
	memberIDs := make([]string, 0, len(last.Detail.Members))
	for _, m := range last.Detail.Members {
		memberIDs = append(memberIDs, m.CharacterID)
	}
	lockIDs := sortCharacterIDs(memberIDs)

	beforePool := last.Detail.Room.PrizePool
	detail := last.Detail
	detail.Room.Status = StatusDisbanded
	detail.Room.PrizePool = 0
	detail.Room.UpdatedAt = now
	detail.Room.LastActivityAt = now

	penaltyUntils := make(map[string]time.Time, len(lockIDs))
	var penaltyUntil time.Time
	for _, id := range lockIDs {
		until := now.Add(s.idle.Sleep)
		lastSave, err := s.activity.LastSave(ctx, id)
		if err != nil {
			return Transition{}, err
		}
		if !lastSave.IsZero() {
			until = lastSave.UTC().Add(s.idle.Sleep)
		}
		penaltyUntils[id] = until
		if until.After(penaltyUntil) {
			penaltyUntil = until
		}
	}
	if penaltyUntil.IsZero() {
		penaltyUntil = now.Add(s.idle.Sleep)
	}
	actorID := last.ActorID
	if len(memberIDs) > 0 {
		actorID = memberIDs[0]
	}
	t := Transition{
		Kind:           TransitionTimeout,
		ActorID:        actorID,
		Detail:         detail,
		RemovedIDs:     memberIDs,
		ForfeitedPool:  last.ForfeitedPool + beforePool,
		LastActivityAt: now,
		PenaltyUntil:   penaltyUntil,
		PenaltyUntils:  penaltyUntils,
	}
	if err := s.commitTransition(ctx, t, func(txCtx context.Context) error {
		for _, id := range lockIDs {
			c, err := s.characters.FindByIDForUpdate(txCtx, id)
			if errors.Is(err, corecharacter.ErrNotFound) {
				continue // a deleted member is skipped (system.cgi regist_you_data)
			}
			if err != nil {
				return err
			}
			c.PendingWake = true
			if err := s.characters.Update(txCtx, c); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return Transition{}, err
	}
	t.Version = last.Version + 1
	t.Pending = false
	return t, nil
}

// checkInactiveLocked verifies Valkey connectivity and cleans up the room if inactive.
func (s *Service) checkInactiveLocked(lockedCtx context.Context, roomID string) (RoomDetail, error) {
	detail, err := s.repo.GetRoom(lockedCtx, roomID)
	if err != nil && !errors.Is(err, ErrRoomNotFound) {
		return RoomDetail{}, err
	}
	last := lastTransitionFromContext(lockedCtx)
	if last.Version > 0 && last.Detail.Room.Status != StatusDisbanded && s.isInactive(last.LastActivityAt, s.now()) {
		if _, cleanErr := s.cleanupInactiveRoom(lockedCtx, last, s.now()); cleanErr != nil {
			return RoomDetail{}, cleanErr
		}
		return RoomDetail{}, ErrRoomNotFound
	}
	if err != nil {
		return RoomDetail{}, err
	}
	return detail, nil
}

// RenewRoom validates waiting-room admission under the room lock, runs publish
// (when provided) to append the room log, and then commits and publishes the
// activity transition: legacy times rooms out by their log's last write
// (quest.cgi:86–91). A failed publish leaves the transition deadline unchanged;
// after a committed publish, renewal or acknowledgement failure uses bounded
// recovery so callers do not blindly resubmit the same chat row.
func (s *Service) RenewRoom(ctx context.Context, roomID, characterID string, publish func(context.Context) error) error {
	return s.withRoomLock(ctx, roomID, func(lockedCtx context.Context) error {
		detail, err := s.checkInactiveLocked(lockedCtx, roomID)
		if err != nil {
			return err
		}
		if detail.Room.Round > 0 || detail.Room.Status != StatusRecruiting {
			return ErrMatchAlreadyStarted
		}
		if !detail.Room.AllowSpectators && !slices.ContainsFunc(detail.Members, func(m RoomMember) bool { return m.CharacterID == characterID }) {
			return ErrCharacterNotInRoom
		}
		if publish != nil {
			if err := publish(lockedCtx); err != nil {
				return err
			}
		}
		now := s.now()
		detail.Room.UpdatedAt, detail.Room.LastActivityAt = now, now
		last := lastTransitionFromContext(lockedCtx)
		t := Transition{Kind: TransitionRenew, ActorID: characterID, Detail: detail, LastActivityAt: now}
		if publish == nil {
			return s.commitActivityTransition(lockedCtx, last, t)
		}
		committed, err := s.commitSQL(lockedCtx, t, nil)
		if err != nil && !errors.Is(err, ErrTransitionConflict) && !errors.Is(err, ErrRoomInactive) && lockedCtx.Err() == nil {
			committed, err = s.commitSQL(lockedCtx, t, nil)
		}
		if err != nil {
			slog.WarnContext(lockedCtx, "waiting pvp room renewal commit failed after speech log append",
				slog.String("room_id", roomID), slog.String("character_id", characterID), slog.String("error", err.Error()))
			return nil
		}
		if _, err := s.publishTransition(lockedCtx, committed); err != nil {
			if lockedCtx.Err() == nil {
				_, err = s.publishTransition(lockedCtx, committed)
			}
			if err != nil {
				slog.WarnContext(lockedCtx, "waiting pvp room renewal publication failed after speech log append",
					slog.String("room_id", roomID), slog.String("character_id", characterID), slog.String("error", err.Error()))
			}
		}
		return nil
	})
}

// GetPendingSleepPenalty returns any unacknowledged PvP inactivity penalty deadline.
func (s *Service) GetPendingSleepPenalty(ctx context.Context, characterID string) (time.Time, bool, error) {
	roomID, err := s.transitions.FindCharacterClaim(ctx, characterID)
	if err != nil || roomID == "" {
		return time.Time{}, false, err
	}
	t, err := s.transitions.FindTransition(ctx, roomID)
	if err != nil {
		return time.Time{}, false, err
	}
	if t.Pending && t.Kind == TransitionTimeout && slices.Contains(t.RemovedIDs, characterID) {
		return t.penaltyUntilFor(characterID), true, nil
	}
	return time.Time{}, false, nil
}

// sweepBatchLimit bounds the rooms one scheduled sweep tick cleans up.
const sweepBatchLimit = 50

func (s *Service) getSweepAfter() OverdueCursor {
	if p := s.sweepAfter.Load(); p != nil {
		return *p
	}
	return OverdueCursor{}
}

func (s *Service) setSweepAfter(c OverdueCursor) {
	if c.RoomID == "" {
		s.sweepAfter.Store(nil)
		return
	}
	s.sweepAfter.Store(&c)
}

// SweepInactiveRooms times out overdue rooms that no member touches, standing in for
// legacy's cleanup on every quest-list view (quest.cgi:80-91) because GET stays read-only.
// Each room is re-checked under a non-blocking room lock so a busy room does not starve
// later candidates and remains eligible for the next sweep. It also prunes the index, where a
// publisher delayed past its room lock can leave an entry that no SQL claim leads back to.
func (s *Service) SweepInactiveRooms(ctx context.Context) error {
	cutoff := s.now().Add(-s.idle.Timeout)
	after := s.getSweepAfter()
	candidates, err := s.transitions.ListOverdueRooms(ctx, cutoff, after, sweepBatchLimit)
	if err == nil && len(candidates) == 0 && after.RoomID != "" {
		s.setSweepAfter(OverdueCursor{})
		candidates, err = s.transitions.ListOverdueRooms(ctx, cutoff, OverdueCursor{}, sweepBatchLimit)
	}
	if err != nil {
		return err
	}
	sweepCtx := withTryRoomLock(ctx)
	var errs []error
	completed := true
	var lastCursor OverdueCursor
	for _, c := range candidates {
		if err := ctx.Err(); err != nil {
			errs = append(errs, err)
			completed = false
			break
		}
		_, err := s.recoverRoom(sweepCtx, c.RoomID, "")
		// Only the sweep's own end stops it: a room whose lock was lost also reports a cancellation.
		if err != nil && ctx.Err() != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				lastCursor = c
			}
			errs = append(errs, fmt.Errorf("pvp room %s: %w", c.RoomID, err))
			completed = false
			break
		}
		lastCursor = c
		if err != nil && !errors.Is(err, ErrAcquireRoomLockTimeout) {
			errs = append(errs, fmt.Errorf("pvp room %s: %w", c.RoomID, err))
		}
	}
	if completed && len(candidates) < sweepBatchLimit {
		s.setSweepAfter(OverdueCursor{})
	} else if lastCursor.RoomID != "" {
		s.setSweepAfter(lastCursor)
	}
	if ctx.Err() == nil {
		if err := s.repo.PruneIndex(ctx, cutoff); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
