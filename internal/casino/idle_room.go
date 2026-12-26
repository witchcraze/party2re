package casino

import (
	"context"
	"errors"
	"fmt"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/economy"
)

const (
	idleRoomBatchSize = 50
	idleDeferTimeout  = 5 * time.Second
	retireBatchSize   = 500
)

// ActivityReader reads each member's persisted last gameplay save.
type ActivityReader interface {
	LastSave(ctx context.Context, characterID string) (time.Time, error)
}

// SleepTimer publishes the idle penalty's sleep without shortening a longer one.
type SleepTimer interface {
	ExtendLockUntil(ctx context.Context, category, actor string, until time.Time) error
}

// WithIdleRoomSleep configures the idle sweep's sleep timer.
func WithIdleRoomSleep(sleep SleepTimer) Option {
	return func(s *Service) { s.idleRoomSleep = sleep }
}

// WithActivityReader configures the last-save clock for idle-room sleep deadlines.
func WithActivityReader(reader ActivityReader) Option {
	return func(s *Service) { s.activity = reader }
}

// WithRoomIdle overrides the idle timeout and sleep.
func WithRoomIdle(idle timer.RoomIdle) Option {
	return func(s *Service) { s.idle = idle.OrDefault() }
}

// PurgeIdleRooms applies the legacy abandonment penalty before removing the roster,
// and retires departure receipts no retry needs any more.
func (s *Service) PurgeIdleRooms(ctx context.Context) error {
	return s.purgeIdleRooms(ctx, time.Now())
}

func (s *Service) purgeIdleRooms(ctx context.Context, now time.Time) error {
	if s.roomRepo == nil {
		return errors.New("room repository is required")
	}
	cutoff := now.Add(-s.idle.Timeout)
	ids, err := s.roomRepo.ListIdleRoomIDs(ctx, cutoff, idleRoomBatchSize)
	if err != nil {
		return err
	}
	var errs []error
	for _, roomID := range ids {
		if err := ctx.Err(); err != nil {
			return errors.Join(append(errs, err)...)
		}
		err := s.withRoomLock(ctx, roomID, func(lockedCtx context.Context) error {
			if err := s.recoverRoomDeparture(lockedCtx, roomID); err != nil {
				return err
			}
			detail, err := s.roomRepo.GetRoomForPurge(lockedCtx, roomID)
			if errors.Is(err, ErrRoomNotFound) {
				return s.roomRepo.DeleteRoom(lockedCtx, roomID)
			}
			if err != nil {
				return err
			}
			if !detail.Room.UpdatedAt.Before(cutoff) {
				return nil
			}
			if detail.Room.Status != RoomStatusDisbanded {
				if err := s.sleepIdleParticipants(lockedCtx, detail.Members, now); err != nil {
					return err
				}
			}
			return s.roomRepo.DeleteRoom(lockedCtx, roomID)
		})
		if err != nil {
			errs = append(errs, fmt.Errorf("purge casino room %s: %w", roomID, err), s.deferIdleRoom(ctx, roomID, cutoff))
		}
	}
	if s.departures != nil && ctx.Err() == nil {
		if err := s.departures.RetireDepartures(ctx, s.idle.Retention(), retireBatchSize); err != nil {
			errs = append(errs, fmt.Errorf("retire casino departures: %w", err))
		}
	}
	return errors.Join(errs...)
}

func (s *Service) deferIdleRoom(ctx context.Context, roomID string, cutoff time.Time) error {
	if errors.Is(ctx.Err(), context.Canceled) {
		return nil
	}
	deferCtx := ctx
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		var cancel context.CancelFunc
		deferCtx, cancel = context.WithTimeout(context.WithoutCancel(ctx), idleDeferTimeout)
		defer cancel()
	}
	return s.roomRepo.DeferIdleRoom(deferCtx, roomID, cutoff)
}

// sleepIdleParticipants records each participant's wake obligation in SQL and
// publishes any unexpired sleep timer while the row lock hides PendingWake from
// an early Wake (party2/lib/casino.cgi:178-190).
func (s *Service) sleepIdleParticipants(ctx context.Context, members []RoomMember, now time.Time) error {
	ids := make([]string, 0, len(members))
	deadlines := make(map[string]time.Time, len(members))
	for _, member := range members {
		if member.IsSpectator {
			continue
		}
		// JoinRoom leaves LastActionAt unset until the first action.
		lastAction := member.LastActionAt
		if lastAction.IsZero() {
			lastAction = member.JoinedAt
		}
		until := lastAction.Add(s.idle.Sleep)
		if s.activity != nil {
			lastSave, err := s.activity.LastSave(ctx, member.CharacterID)
			if err != nil {
				return err
			}
			if !lastSave.IsZero() {
				until = lastSave.UTC().Add(s.idle.Sleep)
			}
		}
		if existing, ok := deadlines[member.CharacterID]; !ok || until.After(existing) {
			deadlines[member.CharacterID] = until
		}
		ids = append(ids, member.CharacterID)
	}
	if len(ids) == 0 {
		return nil
	}
	if s.charRepo == nil {
		return errors.New("character repository is required")
	}
	if s.idleRoomSleep == nil {
		return errors.New("idle room sleep writer is required")
	}
	return s.txProvider.RunInTx(ctx, func(txCtx context.Context) error {
		return economy.LockInOrder(txCtx, ids, func(txCtx context.Context, id string) error {
			c, err := s.charRepo.FindByIDForUpdate(txCtx, id)
			if errors.Is(err, corecharacter.ErrNotFound) {
				return nil // a deleted participant is skipped (system.cgi regist_you_data)
			}
			if err != nil {
				return err
			}
			c.PendingWake = true
			if err := s.charRepo.Update(txCtx, c); err != nil {
				return err
			}
			until := deadlines[id]
			if !until.After(now) {
				return nil
			}
			// Retries reuse the same absolute deadline; a longer sleep is preserved.
			return s.idleRoomSleep.ExtendLockUntil(txCtx, timer.CategorySleep, id, until)
		})
	})
}
