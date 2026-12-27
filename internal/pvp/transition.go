package pvp

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/placelog"
)

var ErrTransitionConflict = errors.New("colosseum transition changed; retry the operation")

// TransitionKind identifies the durable room transition recorded in pvp_room_transitions.
type TransitionKind string

const (
	TransitionCreate  TransitionKind = "create"
	TransitionJoin    TransitionKind = "join"
	TransitionSelect  TransitionKind = "select"
	TransitionLeave   TransitionKind = "leave"
	TransitionDisband TransitionKind = "disband"
	TransitionKick    TransitionKind = "kick"
	TransitionHost    TransitionKind = "host"
	TransitionRenew   TransitionKind = "renew"
	TransitionAbandon TransitionKind = "abandon"
	TransitionTimeout TransitionKind = "timeout"
)

// Transition is the durable financial claim and the exact publication to retry.
// PasswordHash is persisted separately because ColosseumRoom omits it from public JSON.
type Transition struct {
	Version        int
	Kind           TransitionKind
	ActorID        string
	Detail         RoomDetail
	PasswordHash   string
	AddedID        string
	RemovedIDs     []string
	ForfeitedPool  int
	LastActivityAt time.Time
	// IdleTimeout is the longest gap CommitTransition accepts since the previous
	// activity; the service sets it on every commit.
	IdleTimeout   time.Duration `json:"-"`
	PenaltyUntil  time.Time
	PenaltyUntils map[string]time.Time `json:"PenaltyUntils,omitempty"`
	Leave         *LeaveFacts          `json:"Leave,omitempty"`
	Kick          *KickFacts           `json:"Kick,omitempty"`
	Pending       bool
}

func (t Transition) penaltyUntilFor(characterID string) time.Time {
	if until, ok := t.PenaltyUntils[characterID]; ok {
		return until
	}
	return t.PenaltyUntil
}

// OverdueCursor positions ListOverdueRooms after a previously scanned room.
type OverdueCursor struct {
	LastActivityAt time.Time
	RoomID         string
}

// TransitionRepository commits a unique room version with its asset mutation.
// Removed membership claims remain reserved until publication is acknowledged.
type TransitionRepository interface {
	FindTransition(context.Context, string) (Transition, error)
	FindCharacterClaim(context.Context, string) (string, error)
	CommitTransition(context.Context, Transition, func(context.Context) error) error
	// AcknowledgeTransition reports whether this call settled the pending
	// transition; false without an error means another call already had. Settling a
	// disbanded room deletes its record, after which every version conflicts: room
	// IDs are never reused, so no late writer can continue it.
	AcknowledgeTransition(context.Context, string, int) (bool, error)
	// ListOverdueRooms returns up to limit rooms after cursor that are pending or whose activity predates cutoff, ordered by (last_activity_at, room_id).
	ListOverdueRooms(ctx context.Context, cutoff time.Time, after OverdueCursor, limit int) ([]OverdueCursor, error)
}

// IsActivityTransitionKind reports whether kind is a room-activity writer subject to inactivity guards.
func IsActivityTransitionKind(kind TransitionKind) bool {
	return kind == TransitionSelect || kind == TransitionKick || kind == TransitionHost || kind == TransitionRenew
}

func WithTransitionRepository(repo TransitionRepository) Option {
	return func(s *Service) { s.transitions = repo }
}

// GetCharacterClaim returns the room whose SQL participation claim still holds the character,
// including claims whose Valkey publication is missing. It does not publish or repair.
func (s *Service) GetCharacterClaim(ctx context.Context, characterID string) (string, error) {
	return s.transitions.FindCharacterClaim(ctx, characterID)
}

type transitionVersionKey struct{}

func (s *Service) commitTransition(ctx context.Context, t Transition, mutate func(context.Context) error) error {
	t, err := s.commitSQL(ctx, t, mutate)
	if err != nil {
		return err
	}
	published, err := s.publishTransition(ctx, t)
	if err != nil {
		return err
	}
	if t.Kind != TransitionTimeout && published.Kind == TransitionTimeout {
		if t.Kind == TransitionLeave && slices.Contains(published.RemovedIDs, t.ActorID) {
			return nil
		}
		return ErrRoomInactive
	}
	return nil
}

// commitSQL commits t as the room's next pending version; publication follows
// only after the caller's transaction commits.
func (s *Service) commitSQL(ctx context.Context, t Transition, mutate func(context.Context) error) (Transition, error) {
	version, _ := ctx.Value(transitionVersionKey{}).(int)
	if t.Detail.Room.FinancialVersion != version {
		return Transition{}, ErrTransitionConflict
	}
	t.Version = version + 1
	t.Detail.Room.FinancialVersion = t.Version
	t.Pending = true
	t.IdleTimeout = s.idle.Timeout
	t.PasswordHash = t.Detail.Room.PasswordHash
	if t.LastActivityAt.IsZero() {
		t.LastActivityAt = t.Detail.Room.LastActivityAt
	}
	if t.LastActivityAt.IsZero() {
		t.LastActivityAt = t.Detail.Room.CreatedAt
	}
	t.Detail.Room.LastActivityAt = t.LastActivityAt
	if mutate == nil {
		mutate = func(context.Context) error { return nil }
	}
	if err := s.transitions.CommitTransition(ctx, t, func(txCtx context.Context) error {
		return s.txProvider.RunInTx(txCtx, mutate)
	}); err != nil {
		return Transition{}, err
	}
	return t, nil
}

func (s *Service) publishTransition(ctx context.Context, t Transition) (Transition, error) {
	t.Detail.Room.PasswordHash = t.PasswordHash
	t.Detail.Room.FinancialVersion = t.Version
	t.Detail.Room.LastActivityAt = t.LastActivityAt
	if t.Detail.Room.Status == StatusDisbanded {
		if err := s.repo.DeleteRoom(ctx, t.Detail.Room.ID); err != nil {
			return Transition{}, err
		}
		for _, characterID := range t.RemovedIDs {
			if err := s.repo.DeleteCharacterRoom(ctx, characterID, t.Detail.Room.ID); err != nil {
				return Transition{}, err
			}
		}
		if t.Kind == TransitionTimeout {
			now := s.now()
			for _, characterID := range t.RemovedIDs {
				until := t.penaltyUntilFor(characterID)
				if !until.After(now) {
					continue
				}
				if err := s.timers.ExtendLockUntil(ctx, timer.CategorySleep, characterID, until); err != nil {
					return Transition{}, err
				}
			}
		}
		// Nothing follows a disbanded room, so a conflict means another call settled it.
		if _, err := s.transitions.AcknowledgeTransition(ctx, t.Detail.Room.ID, t.Version); err != nil && !errors.Is(err, ErrTransitionConflict) {
			return Transition{}, err
		}
		return t, nil
	}

	now := s.now()
	if s.isInactive(t.LastActivityAt, now) {
		if _, roomErr := s.repo.GetRoom(ctx, t.Detail.Room.ID); roomErr != nil && !errors.Is(roomErr, ErrRoomNotFound) {
			return Transition{}, roomErr
		}
		for _, characterID := range t.RemovedIDs {
			if err := s.repo.DeleteCharacterRoom(ctx, characterID, t.Detail.Room.ID); err != nil {
				return Transition{}, err
			}
		}
		if _, err := s.transitions.AcknowledgeTransition(ctx, t.Detail.Room.ID, t.Version); err != nil {
			return Transition{}, err
		}
		timeoutCtx := context.WithValue(ctx, transitionVersionKey{}, t.Version)
		return s.cleanupInactiveRoom(timeoutCtx, t, now)
	}

	ttl := s.idle.Timeout
	if !t.LastActivityAt.IsZero() {
		ttl = t.LastActivityAt.Add(s.idle.Timeout).Sub(now)
	}
	if ttl < time.Second {
		ttl = time.Second
	}

	ttlCtx := withRemainingTTL(ctx, ttl)
	if err := s.repo.SaveRoom(ttlCtx, t.Detail.Room, t.Detail.Members); err != nil {
		return Transition{}, err
	}
	for _, m := range t.Detail.Members {
		if err := s.repo.SetCharacterRoom(ttlCtx, m.CharacterID, t.Detail.Room.ID); err != nil {
			return Transition{}, err
		}
	}
	for _, characterID := range t.RemovedIDs {
		if err := s.repo.DeleteCharacterRoom(ctx, characterID, t.Detail.Room.ID); err != nil {
			return Transition{}, err
		}
	}
	if t.Kind == TransitionKick && !t.PenaltyUntil.IsZero() {
		for _, characterID := range t.RemovedIDs {
			if err := s.actionWait.ImposeActionWaitUntil(ctx, characterID, t.PenaltyUntil); err != nil {
				return Transition{}, err
			}
		}
	}
	settled, err := s.transitions.AcknowledgeTransition(ctx, t.Detail.Room.ID, t.Version)
	if err != nil {
		return Transition{}, err
	}
	// Only the settling call writes the rows, even when the room lock lapsed.
	if k := t.Kick; settled && k != nil {
		s.publishKick(ctx, placelog.Kick{
			Lobby:       placelog.QuestLobbyPlace,
			Room:        placelog.Place{Kind: placelog.KindQuestRoom, ID: k.RoomID},
			RoomName:    k.RoomName,
			LeaderID:    k.LeaderID,
			LeaderName:  k.LeaderName,
			LeaderColor: k.LeaderColor,
			TargetID:    k.TargetID,
			TargetName:  k.TargetName,
			OccurredAt:  k.OccurredAt,
		})
	}
	if l := t.Leave; settled && l != nil {
		s.publishLeave(ctx, placelog.Leave{
			Room:       placelog.Place{Kind: placelog.KindQuestRoom, ID: l.RoomID},
			RoomName:   l.RoomName,
			ActorID:    l.ActorID,
			ActorName:  l.ActorName,
			ActorColor: l.ActorColor,
			NewLeader:  l.NewLeader,
			OccurredAt: l.OccurredAt,
		})
	}
	return t, nil
}

// RecoverCharacterDeparture completes a pending kick publication and wait deadline
// when the character has an unacknowledged kick transition.
func (s *Service) RecoverCharacterDeparture(ctx context.Context, characterID string) error {
	roomID, err := s.transitions.FindCharacterClaim(ctx, characterID)
	if err != nil || roomID == "" {
		return err
	}
	t, err := s.transitions.FindTransition(ctx, roomID)
	if err != nil || !t.Pending || t.Kind != TransitionKick || !slices.Contains(t.RemovedIDs, characterID) {
		return err
	}
	return s.repo.WithRoomLock(ctx, roomID, func(lockedCtx context.Context) error {
		latest, err := s.transitions.FindTransition(lockedCtx, roomID)
		if err != nil || !latest.Pending {
			return err
		}
		_, err = s.publishTransition(lockedCtx, latest)
		return err
	})
}

// HasPendingKickWait reports whether characterID has an unacknowledged kick wait.
func (s *Service) HasPendingKickWait(ctx context.Context, characterID string) (bool, error) {
	roomID, err := s.transitions.FindCharacterClaim(ctx, characterID)
	if err != nil || roomID == "" {
		return false, err
	}
	t, err := s.transitions.FindTransition(ctx, roomID)
	if err != nil {
		return false, err
	}
	return t.Pending && t.Kind == TransitionKick && slices.Contains(t.RemovedIDs, characterID), nil
}

// recoverCharacter also finds creation that failed before publishing a reverse mapping,
// and triggers lazy inactivity cleanup when the claimed room's idle timeout has elapsed.
func (s *Service) recoverCharacter(ctx context.Context, characterID string) (Transition, error) {
	roomID, err := s.transitions.FindCharacterClaim(ctx, characterID)
	if err != nil || roomID == "" {
		return Transition{}, err
	}
	return s.recoverRoom(ctx, roomID, characterID)
}

// recoverRoom completes pending publication and times out an overdue room.
// An empty characterID (the scheduled sweep) times out regardless of membership.
func (s *Service) recoverRoom(ctx context.Context, roomID, characterID string) (Transition, error) {
	var recovered Transition
	err := s.repo.WithRoomLock(ctx, roomID, func(lockedCtx context.Context) error {
		t, err := s.transitions.FindTransition(lockedCtx, roomID)
		if err != nil {
			return err
		}
		if t.Pending {
			published, err := s.publishTransition(lockedCtx, t)
			if err != nil {
				return err
			}
			t = published
			t.Pending = false
			recovered = t
		}
		if t.Version > 0 && t.Detail.Room.Status != StatusDisbanded && (characterID == "" || hasRoomMember(t.Detail.Members, characterID)) && s.isInactive(t.LastActivityAt, s.now()) {
			if _, roomErr := s.repo.GetRoom(lockedCtx, roomID); roomErr != nil && !errors.Is(roomErr, ErrRoomNotFound) {
				return roomErr
			}
			lockedCtx = context.WithValue(lockedCtx, transitionVersionKey{}, t.Version)
			timeoutT, err := s.cleanupInactiveRoom(lockedCtx, t, s.now())
			if err != nil {
				return err
			}
			recovered = timeoutT
		}
		return nil
	})
	return recovered, err
}
