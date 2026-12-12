package character

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	corescheduling "github.com/witchcraze/party2re/internal/core/scheduling"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/logging"
)

const (
	// ActionTypeInactivityExpiry is the scheduled action type of the daily inactivity deletion.
	ActionTypeInactivityExpiry = "character_inactivity_expiry"

	inactivityExpiryActorID = "character:inactivity_expiry"
	// beginnerRetention is the shorter period of a character that never got started (login.cgi:215-218).
	beginnerRetention = 7 * 24 * time.Hour
)

var errStillActive = errors.New("character is no longer expired")

// RetentionEvidence is the stored state that decides whether a character expired.
type RetentionEvidence struct {
	CharacterID string
	Level       int
	JobLevel    int
	// LastSave is the gameplay save clock in UTC epoch seconds, zero when missing.
	LastSave int64
	// Baseline marks LastSave as the rollout instant instead of an actual save.
	Baseline bool
}

// expired reports whether either legacy period has strictly passed (login.cgi:214-218).
func (e RetentionEvidence) expired(now int64, retention time.Duration) bool {
	idle := now - e.LastSave
	return e.valid(now) && (idle > seconds(retention) ||
		e.JobLevel <= 0 && e.Level <= 2 && idle > seconds(beginnerRetention))
}

func (e RetentionEvidence) valid(now int64) bool { return e.LastSave > 0 && e.LastSave <= now }

func seconds(d time.Duration) int64 { return int64(d / time.Second) }

// ExpiryRepository reads retention evidence and deletes a character on condition.
type ExpiryRepository interface {
	ListRetentionEvidence(ctx context.Context) ([]RetentionEvidence, error)
	// LockRetentionEvidence locks the save clock against concurrent gameplay saves.
	LockRetentionEvidence(ctx context.Context, characterID string) (RetentionEvidence, error)
	// DeleteIf is Repository.Delete with confirm run after every other record is gone and
	// right before the character row; its error aborts the deletion.
	DeleteIf(ctx context.Context, id string, confirm func(context.Context) error) error
}

// InactivityExpiry deletes inactive characters once a day.
type InactivityExpiry struct {
	characters *Service
	repo       ExpiryRepository
	scheduler  corescheduling.Scheduler
	retention  time.Duration
	logger     logging.Logger
	now        func() time.Time
}

// NewInactivityExpiry builds the daily deletion. A zero retention disables it: it then
// reserves no run, and a run reserved earlier does nothing. now defaults to time.Now.
func NewInactivityExpiry(characters *Service, repo ExpiryRepository, scheduler corescheduling.Scheduler, retention time.Duration, logger logging.Logger, now func() time.Time) (*InactivityExpiry, error) {
	if characters == nil || characters.txProvider == nil || repo == nil || scheduler == nil || logger == nil {
		return nil, errors.New("inactivity expiry requires a transactional character service, repository, scheduler and logger")
	}
	if retention < 0 {
		return nil, errors.New("inactivity retention must not be negative")
	}
	if now == nil {
		now = time.Now
	}
	return &InactivityExpiry{characters: characters, repo: repo, scheduler: scheduler, retention: retention, logger: logger, now: now}, nil
}

// Reconcile ensures the next JST midnight run is reserved.
func (x *InactivityExpiry) Reconcile(ctx context.Context) error {
	if x.retention == 0 {
		return nil
	}
	now := x.now()
	next := timer.NextMidnightJST(now)
	return corescheduling.Reserve(ctx, x.scheduler, now, corescheduling.Reservation{
		ActionType: ActionTypeInactivityExpiry,
		ActorID:    inactivityExpiryActorID,
		IDPrefix:   ActionTypeInactivityExpiry + ":" + next.Format(time.DateOnly),
		ExecuteAt:  next,
	})
}

// Handle deletes every expired character, each in its own transaction. A character that
// fails or lacks valid evidence is kept and reported without stopping the others.
func (x *InactivityExpiry) Handle(ctx context.Context, _ corescheduling.ScheduledAction) error {
	if x.retention == 0 {
		return nil
	}
	evidence, err := x.repo.ListRetentionEvidence(ctx)
	if err != nil {
		return fmt.Errorf("list retention evidence: %w", err)
	}
	// Read after the list, so a save later than now means a faulty clock.
	now := x.now().Unix()
	// Every baseline must be valid before any wait is reported: without one the grace
	// period cannot be verified, so nothing is deleted.
	var rollout int64
	for _, e := range evidence {
		if !e.Baseline {
			continue
		}
		if !e.valid(now) {
			return fmt.Errorf("character %s has no valid rollout baseline (%d)", e.CharacterID, e.LastSave)
		}
		rollout = max(rollout, e.LastSave)
	}
	if grace := max(x.retention, beginnerRetention); rollout > 0 && now-rollout <= seconds(grace) {
		x.logger.Info(ctx, "Inactivity deletion waits for the rollout grace period",
			slog.Time("until", time.Unix(rollout, 0).UTC().Add(grace)))
		return nil
	}
	var errs []error
	for _, e := range evidence {
		if err := ctx.Err(); err != nil {
			return errors.Join(append(errs, err)...)
		}
		if !e.valid(now) {
			errs = append(errs, fmt.Errorf("character %s has no valid gameplay save clock (%d)", e.CharacterID, e.LastSave))
			continue
		}
		if !e.expired(now, x.retention) {
			continue
		}
		switch err := x.expire(ctx, e.CharacterID, now); {
		case err == nil:
			x.logger.Info(ctx, "Deleted inactive character",
				slog.String("character_id", e.CharacterID), slog.Time("last_save", time.Unix(e.LastSave, 0).UTC()))
		case errors.Is(err, errStillActive), errors.Is(err, ErrNotFound):
		default:
			errs = append(errs, fmt.Errorf("expire character %s: %w", e.CharacterID, err))
		}
	}
	return errors.Join(errs...)
}

// expire deletes the character unless it was played or advanced since it was listed.
// Transaction: RunInTx
// Lock Order: the character deletion's, then character_activity(9)
func (x *InactivityExpiry) expire(ctx context.Context, characterID string, now int64) error {
	return x.characters.runInTx(ctx, func(ctx context.Context) error {
		return x.characters.deleteCharacters(ctx, []string{characterID}, func(ctx context.Context, id string) error {
			// Gameplay commands write the save clock last and may not hold the characters
			// row, so it is locked only after everything such a command could hold.
			return x.repo.DeleteIf(ctx, id, func(ctx context.Context) error {
				e, err := x.repo.LockRetentionEvidence(ctx, id)
				if err == nil && !e.expired(now, x.retention) {
					return errStillActive
				}
				return err
			})
		})
	})
}
