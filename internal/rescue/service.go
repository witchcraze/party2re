package rescue

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/id"
)

type RescueRepository interface {
	Save(ctx context.Context, record RescueRecord) error
	// FindOwed returns the character's unapplied penalty, or ErrNoRescueRecord.
	FindOwed(ctx context.Context, characterID string) (RescueRecord, error)
	// Settle removes a penalty that was applied or lapsed.
	Settle(ctx context.Context, id string) error
}

type CharacterRepository interface {
	FindByID(ctx context.Context, id string) (corecharacter.Character, error)
	FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error)
	Update(ctx context.Context, char corecharacter.Character) error
}

// SavedScene is the character's saved place; clearing it returns the character to the town.
type SavedScene interface {
	InTown(ctx context.Context, characterID string) (bool, error)
	Clear(ctx context.Context, characterID string) error
}

type TransactionProvider interface {
	RunInTx(ctx context.Context, fn func(ctx context.Context) error) error
}

// ActivityReader lists feature activities still owned by the character.
type ActivityReader interface {
	ActivityKinds(ctx context.Context, ownerID, characterID string) ([]string, error)
}

type TimerService interface {
	ExtendLockUntil(ctx context.Context, category, targetID string, until time.Time) error
	GetRemainingLock(ctx context.Context, category, targetID string) (time.Duration, error)
}

type Service struct {
	rescues    RescueRepository
	characters CharacterRepository
	scene      SavedScene
	timer      TimerService
	tx         TransactionProvider
	activities ActivityReader
	penalty    time.Duration
}

// SetPenalty replaces DefaultPenalty for new rescues; recorded deadlines keep theirs.
// A penalty below the recorded one-second unit is ignored.
func (s *Service) SetPenalty(penalty time.Duration) {
	if penalty >= time.Second {
		s.penalty = penalty
	}
}

// SetActivityReader wires the feature activity observation. Configure before serving requests.
func (s *Service) SetActivityReader(r ActivityReader) {
	s.activities = r
}

// ensureNoActivity rejects rescue while feature-owned state that rescue cannot end remains.
func (s *Service) ensureNoActivity(ctx context.Context, char corecharacter.Character) error {
	kinds, err := s.activities.ActivityKinds(ctx, char.PlayerID, char.ID)
	if err != nil {
		return err
	}
	if len(kinds) > 0 {
		return fmt.Errorf("%w: %s", ErrActivityRemaining, strings.Join(kinds, ","))
	}
	return nil
}

// ErrMissingDependency rejects a service built without one of its dependencies.
var ErrMissingDependency = errors.New("rescue dependency is missing")

func NewService(
	rescues RescueRepository,
	characters CharacterRepository,
	scene SavedScene,
	timer TimerService,
	tx TransactionProvider,
) (*Service, error) {
	if rescues == nil || characters == nil || scene == nil || timer == nil || tx == nil {
		return nil, ErrMissingDependency
	}
	return &Service{
		rescues:    rescues,
		characters: characters,
		scene:      scene,
		timer:      timer,
		tx:         tx,
		penalty:    DefaultPenalty,
	}, nil
}

// Unstuck returns the character to the town without a penalty.
// It returns ErrActivityRemaining without changes while feature activity remains.
func (s *Service) Unstuck(ctx context.Context, characterID string) error {
	characterID = strings.TrimSpace(characterID)
	if characterID == "" {
		return ErrInvalidCharacterID
	}
	return s.tx.RunInTx(ctx, func(ctx context.Context) error {
		char, err := s.characters.FindByIDForUpdate(ctx, characterID)
		if err != nil {
			return err
		}
		if err := s.ensureNoActivity(ctx, char); err != nil {
			return err
		}
		if err := s.scene.Clear(ctx, characterID); err != nil {
			return err
		}
		if char.GodVisit == "" {
			return nil
		}
		char.GodVisit = ""
		return s.characters.Update(ctx, char)
	})
}

// EmergencyRescue returns a character outside the town to it and adds the penalty to
// any remaining sleep. In the town it returns a 0-second result without changes.
// Remaining feature activity returns ErrActivityRemaining without changes, except that
// an unconfirmed penalty still receives its sleep.
//
// The owed deadline is committed to rescue_records before Valkey is touched; the scene
// and the sleep timer follow and the record is removed last. Any failure leaves the
// record, and the next rescue resumes it with the same deadline (#1100).
// Transaction: separate RunInTx boundaries for the durable receipt and its application.
// Lock Order: characters(2), held through application confirmation in the second boundary.
func (s *Service) EmergencyRescue(ctx context.Context, characterID, reason string, now time.Time) (RescueRecord, error) {
	if strings.TrimSpace(characterID) == "" {
		return RescueRecord{}, ErrInvalidCharacterID
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return RescueRecord{}, ErrInvalidReason
	}

	// A record that lapses while waiting to be applied is replaced once.
	for range 2 {
		rec, err := s.recordPenalty(ctx, characterID, reason, now)
		if err != nil || rec.ID == "" {
			return rec, err
		}
		lapsed, err := s.applyPenalty(ctx, rec)
		if err != nil {
			return RescueRecord{}, err
		}
		if !lapsed {
			return rec, nil
		}
		now = time.Now().UTC()
	}
	return RescueRecord{}, errPenaltyLapsed
}

// recordPenalty returns the unconfirmed penalty to resume, a new committed one, or an
// idle result without ID. The character row lock makes concurrent rescues share one record.
func (s *Service) recordPenalty(ctx context.Context, characterID, reason string, now time.Time) (RescueRecord, error) {
	rec := RescueRecord{CharacterID: characterID, Reason: reason, CreatedAt: now}
	err := s.tx.RunInTx(ctx, func(ctx context.Context) error {
		char, err := s.characters.FindByIDForUpdate(ctx, characterID)
		if err != nil {
			return err
		}
		owed, err := s.rescues.FindOwed(ctx, characterID)
		if err != nil && !errors.Is(err, ErrNoRescueRecord) {
			return err
		}
		if err == nil {
			// An activity started since then does not cancel the owed sleep.
			if owed.SleepUntil.After(now) {
				rec = owed
				return nil
			}
			// A lapsed record neither pays for this rescue nor grants a wake recovery.
			if err := s.rescues.Settle(ctx, owed.ID); err != nil {
				return err
			}
		}
		if err := s.ensureNoActivity(ctx, char); err != nil {
			return err
		}
		// A recorded god visit, not the saved scene, decides where the character stands.
		if char.GodVisit == "" {
			if inTown, err := s.scene.InTown(ctx, characterID); err != nil || inTown {
				return err
			}
		}
		remaining, err := s.timer.GetRemainingLock(ctx, timer.CategorySleep, characterID)
		if err != nil {
			return err
		}
		rec.ID = id.New()
		rec.PenaltySeconds = int(s.penalty / time.Second)
		rec.SleepUntil = now.Add(remaining).Add(s.penalty)
		return s.rescues.Save(ctx, rec)
	})
	if err != nil {
		return RescueRecord{}, err
	}
	return rec, nil
}

// applyPenalty revalidates the committed receipt under the character lock and holds
// it through confirmation. A delayed duplicate must not reset a scene entered later.
// It reports a receipt whose deadline passed before it could be applied: that receipt
// is retired without resetting the scene or granting a wake recovery.
func (s *Service) applyPenalty(ctx context.Context, rec RescueRecord) (lapsed bool, err error) {
	err = s.tx.RunInTx(ctx, func(ctx context.Context) error {
		char, err := s.characters.FindByIDForUpdate(ctx, rec.CharacterID)
		if err != nil {
			return err
		}
		owed, err := s.rescues.FindOwed(ctx, rec.CharacterID)
		if errors.Is(err, ErrNoRescueRecord) || err == nil && owed.ID != rec.ID {
			return nil // another call settled it
		}
		if err != nil {
			return err
		}
		if !owed.SleepUntil.After(time.Now()) {
			lapsed = true
			return s.rescues.Settle(ctx, rec.ID)
		}
		visit := char.GodVisit
		switch err := s.ensureNoActivity(ctx, char); {
		case err == nil:
			if err := s.scene.Clear(ctx, rec.CharacterID); err != nil {
				return err
			}
			char.GodVisit = ""
		case !errors.Is(err, ErrActivityRemaining):
			return err
		}
		if err := s.timer.ExtendLockUntil(ctx, timer.CategorySleep, rec.CharacterID, owed.SleepUntil); err != nil {
			return err
		}
		if !char.PendingWake || char.GodVisit != visit {
			char.PendingWake = true
			if err := s.characters.Update(ctx, char); err != nil {
				return err
			}
		}
		return s.rescues.Settle(ctx, rec.ID)
	})
	return lapsed, err
}
