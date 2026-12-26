package gvg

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
	lobbyIdleBatchSize = 50
	idleDeferTimeout   = 5 * time.Second
	retireBatchSize    = 500
)

// SleepTimer publishes the idle penalty's sleep without shortening a longer one.
type SleepTimer interface {
	ExtendLockUntil(ctx context.Context, category, actor string, until time.Time) error
}

// ActivityReader reads each member's persisted last gameplay save.
type ActivityReader interface {
	LastSave(ctx context.Context, characterID string) (time.Time, error)
}

// WithSleepTimer configures the idle sweep's sleep publication.
func WithSleepTimer(sleep SleepTimer) Option {
	return func(s *Service) { s.sleep = sleep }
}

// WithActivityReader configures the last-save clock for waiting-lobby timeout deadlines.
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

// SweepIdle removes waiting rooms without room-log activity for longer
// than the idle timeout and puts their members to sleep (quest.cgi:86–91,172–184). It also
// resumes interrupted sweeps and retires exit claims no roster can name any more.
func (s *Service) SweepIdle(ctx context.Context) error {
	idleRepo, ok := unwrapRepo[idleRepository](s.repo)
	if !ok {
		return ErrInvalidDependencies
	}
	ids, err := idleRepo.dueRooms(ctx, s.idleCutoff(s.now()), lobbyIdleBatchSize)
	if err != nil {
		return err
	}
	var errs []error
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return errors.Join(append(errs, err)...)
		}
		if err := s.sweepRoom(ctx, id); err != nil && !errors.Is(err, errHandedOff) {
			errs = append(errs, fmt.Errorf("gvg room %s: %w", id, err), s.deferIdleRoom(ctx, id, s.now()))
		}
	}
	if ctx.Err() == nil {
		if err := s.exitClaims.RetireExitClaims(ctx, s.idle.Retention(), retireBatchSize); err != nil {
			errs = append(errs, fmt.Errorf("retire gvg exit claims: %w", err))
		}
	}
	return errors.Join(errs...)
}

func (s *Service) deferIdleRoom(ctx context.Context, roomID string, now time.Time) error {
	if errors.Is(ctx.Err(), context.Canceled) {
		return nil
	}
	deferCtx := ctx
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		var cancel context.CancelFunc
		deferCtx, cancel = context.WithTimeout(context.WithoutCancel(ctx), idleDeferTimeout)
		defer cancel()
	}
	idleRepo, ok := unwrapRepo[idleRepository](s.repo)
	if !ok {
		return ErrInvalidDependencies
	}
	return idleRepo.deferRoom(deferCtx, roomID, s.idleCutoff(now))
}

func (s *Service) sweepRoom(ctx context.Context, roomID string) error {
	return s.withRoomLock(ctx, roomID, func(ctx context.Context) error {
		// Prune an entry without a body before opening a SQL handoff transaction.
		_, err := s.repo.GetRoom(ctx, roomID)
		if errors.Is(err, ErrRoomNotFound) {
			return s.repo.DeleteRoom(ctx, roomID)
		}
		if err != nil {
			return err
		}
		var detail RoomDetail
		err = s.withWaitingLobby(ctx, roomID, func(ctx context.Context) error {
			var err error
			if detail, err = s.freezeIdleRoom(ctx, roomID); err != nil || detail.Room.sleepUntil.IsZero() {
				return err
			}
			return s.sleepTimedOutMembers(ctx, detail)
		})
		if err != nil || detail.Room.sleepUntil.IsZero() {
			return err
		}
		// The frozen roster is the retry evidence, so it goes last.
		for _, m := range detail.Members {
			if err := s.repo.DeleteCharacterRoom(ctx, m.CharacterID, roomID); err != nil {
				return err
			}
		}
		return s.repo.DeleteRoom(ctx, roomID)
	})
}

// freezeIdleRoom fixes an idle room's roster and sleep deadline for every retry.
// The result has no deadline when the room is still active or already empty.
func (s *Service) freezeIdleRoom(ctx context.Context, roomID string) (RoomDetail, error) {
	now := s.now()
	detail, err := s.repo.GetRoom(ctx, roomID)
	if err != nil || !detail.Room.sleepUntil.IsZero() || !s.isIdle(detail.Room, now) {
		return detail, err
	}
	if _, err := s.recoverCommittedDepartures(ctx, &detail, ""); err != nil {
		return RoomDetail{}, err
	}
	if len(detail.Members) == 0 {
		return detail, s.repo.DeleteRoom(ctx, roomID)
	}
	// Publishing a recovered departure renews the room like the departure itself.
	if !s.isIdle(detail.Room, now) {
		return detail, nil
	}
	detail.Room.sleepUntil = now.Add(s.idle.Sleep)
	sleepUntils := make(map[string]time.Time, len(detail.Members))
	for _, m := range detail.Members {
		until := detail.Room.sleepUntil
		lastSave, err := s.activity.LastSave(ctx, m.CharacterID)
		if err != nil {
			return RoomDetail{}, err
		}
		if !lastSave.IsZero() {
			until = lastSave.UTC().Add(s.idle.Sleep)
		}
		sleepUntils[m.CharacterID] = until
	}
	detail.Room.sleepUntils = sleepUntils
	return detail, s.repo.SaveRoom(ctx, detail.Room, detail.Members)
}

func (s *Service) isIdle(r GvGRoom, now time.Time) bool {
	return now.Sub(r.UpdatedAt) > s.idle.Timeout
}

func (s *Service) idleCutoff(now time.Time) time.Time { return now.Add(-s.idle.Timeout) }

// sleepTimedOutMembers records each member's wake obligation once per join and
// publishes the sleep while the row lock still hides the obligation from an
// early Wake. The exit claim keeps a retry after the commit from repeating it.
// Transaction: WithWaitingLobby. Lock Order: runs(0) -> gvg_exit_claims(0) -> characters(2, sorted).
func (s *Service) sleepTimedOutMembers(ctx context.Context, detail RoomDetail) error {
	var ids, owed []string
	for _, m := range detail.Members {
		ids = append(ids, m.CharacterID)
	}
	if err := economy.LockInOrder(ctx, ids, func(ctx context.Context, id string) error {
		// A deleted member is skipped (system.cgi regist_you_data); it cannot hold a claim.
		if _, err := s.characters.FindByID(ctx, id); errors.Is(err, corecharacter.ErrNotFound) {
			return nil
		} else if err != nil {
			return err
		}
		member, _ := findMember(detail.Members, id)
		claimed, err := s.exitClaims.ClaimRoomExit(ctx, detail.Room.ID, id, member.JoinID)
		if err != nil {
			return err
		}
		if claimed {
			owed = append(owed, id)
		}
		return nil
	}); err != nil {
		return err
	}
	now := s.now()
	return economy.LockInOrder(ctx, owed, func(ctx context.Context, id string) error {
		c, err := s.characters.FindByIDForUpdate(ctx, id)
		if err != nil {
			return err
		}
		c.PendingWake = true
		if err := s.characters.Update(ctx, c); err != nil {
			return err
		}
		until := detail.Room.sleepUntilFor(id)
		if !until.After(now) {
			return nil
		}
		return s.sleep.ExtendLockUntil(ctx, timer.CategorySleep, id, until)
	})
}
