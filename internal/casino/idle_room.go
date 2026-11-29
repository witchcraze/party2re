package casino

import (
	"context"
	"errors"
	"fmt"
	"time"
)

const idleRoomSleepDuration = time.Hour

func WithIdleRoomSleep(apply func(context.Context, string, time.Time) error) Option {
	return func(s *Service) { s.idleRoomSleep = apply }
}

// PurgeIdleRooms applies the legacy abandonment penalty before removing the roster.
func (s *Service) PurgeIdleRooms(ctx context.Context) error {
	return s.purgeIdleRooms(ctx, time.Now())
}

func (s *Service) purgeIdleRooms(ctx context.Context, now time.Time) error {
	if s.roomRepo == nil {
		return errors.New("room repository is required")
	}
	cutoff := now.Add(-IdleRoomTimeout)
	ids, err := s.roomRepo.ListIdleRoomIDs(ctx, cutoff)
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
				for _, member := range detail.Members {
					if member.IsSpectator {
						continue
					}
					// Join is the last known member action in older snapshots.
					lastAction := member.LastActionAt
					if lastAction.IsZero() {
						lastAction = member.JoinedAt
					}
					until := lastAction.Add(idleRoomSleepDuration)
					if !until.After(now) {
						continue
					}
					if s.idleRoomSleep == nil {
						return errors.New("idle room sleep writer is required")
					}
					if err := s.idleRoomSleep(lockedCtx, member.CharacterID, until); err != nil {
						return err
					}
				}
			}
			return s.roomRepo.DeleteRoom(lockedCtx, roomID)
		})
		if err != nil {
			errs = append(errs, fmt.Errorf("purge casino room %s: %w", roomID, err))
		}
	}
	return errors.Join(errs...)
}
