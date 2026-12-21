package pvp

import (
	"context"
	"slices"
)

// roomLockContextKey tracks acquired room locks in context for reentrancy.
type roomLockContextKey struct{}
type tryRoomLockContextKey struct{}

// RoomLockRepository provides room-level distributed locking for atomic multiplayer serialization.
type RoomLockRepository interface {
	WithRoomLock(ctx context.Context, roomID string, fn func(ctx context.Context) error) error
}

// isRoomLocked checks whether the context already holds the exclusive lock for roomID.
func isRoomLocked(ctx context.Context, roomID string) bool {
	if val, ok := ctx.Value(roomLockContextKey{}).(string); ok && val == roomID {
		return true
	}
	return false
}

func withTryRoomLock(ctx context.Context) context.Context {
	return context.WithValue(ctx, tryRoomLockContextKey{}, true)
}

func isTryRoomLock(ctx context.Context) bool {
	try, _ := ctx.Value(tryRoomLockContextKey{}).(bool)
	return try
}

// withRoomLockedContext returns a new context marked with the acquired roomID lock.
func withRoomLockedContext(ctx context.Context, roomID string) context.Context {
	return context.WithValue(ctx, roomLockContextKey{}, roomID)
}

type lastTransitionContextKey struct{}
type recoveredPendingContextKey struct{}

// withRoomLock executes fn inside an exclusive room lock if a room repository is configured.
func (s *Service) withRoomLock(ctx context.Context, roomID string, fn func(ctx context.Context) error) error {
	return s.withRoomLockFor(ctx, roomID, "", "", "", fn)
}

func (s *Service) withRoomLockFor(ctx context.Context, roomID string, skipKind TransitionKind, skipActorID, skipTargetID string, fn func(ctx context.Context) error) error {
	return s.repo.WithRoomLock(ctx, roomID, func(lockedCtx context.Context) error {
		t, err := s.transitions.FindTransition(lockedCtx, roomID)
		if err != nil {
			return err
		}
		recoveredPending := false
		if t.Pending {
			published, err := s.publishTransition(lockedCtx, t)
			if err != nil {
				return err
			}
			t = published
			t.Pending = false
			recoveredPending = true
			if t.Kind == TransitionLeave && !(skipKind == TransitionLeave && t.ActorID == skipActorID) {
				s.notifyRecoveredLeave(lockedCtx, t)
			}
			if t.Kind == TransitionKick && !(skipKind == TransitionKick && t.ActorID == skipActorID && slices.Contains(t.RemovedIDs, skipTargetID)) {
				s.notifyRecoveredKick(lockedCtx, t)
			}
		}
		lockedCtx = context.WithValue(lockedCtx, transitionVersionKey{}, t.Version)
		lockedCtx = context.WithValue(lockedCtx, lastTransitionContextKey{}, t)
		lockedCtx = context.WithValue(lockedCtx, recoveredPendingContextKey{}, recoveredPending)
		return fn(lockedCtx)
	})
}

func lastTransitionFromContext(ctx context.Context) Transition {
	t, _ := ctx.Value(lastTransitionContextKey{}).(Transition)
	return t
}

func recoveredPendingFromContext(ctx context.Context) bool {
	recovered, _ := ctx.Value(recoveredPendingContextKey{}).(bool)
	return recovered
}
