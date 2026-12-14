package party

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/runhost"
)

const (
	lobbyIdleTimeout   = 30 * time.Minute
	lobbyIdleSleep     = time.Hour
	lobbyIdleBatchSize = 50
	idleDeferTimeout   = 5 * time.Second
)

type SleepTimer interface {
	ExtendLockUntil(ctx context.Context, category, actor string, until time.Time) error
}

// ActivityReader reads each member's persisted last gameplay save.
type ActivityReader interface {
	LastSave(ctx context.Context, characterID string) (time.Time, error)
}

type LobbyTimeoutRepository interface {
	DueLobbies(ctx context.Context, now time.Time, limit int) ([]string, error)
	BeginLobbyTimeout(ctx context.Context, id string, now time.Time, memberDeadlines map[string]time.Time) ([]Member, map[string]time.Time, error)
	RetryLobbyTimeout(ctx context.Context, id string, now time.Time) error
	RenewLobby(ctx context.Context, id, characterID string, now time.Time) error
}

func WithIdleSweep(store LobbyTimeoutRepository, sleep SleepTimer) Option {
	return func(s *Service) {
		s.idleStore = store
		s.sleep = sleep
	}
}

// WithActivityReader configures the last-save clock for waiting-lobby timeout deadlines.
func WithActivityReader(reader ActivityReader) Option {
	return func(s *Service) {
		s.activity = reader
	}
}

// SweepIdle handles waiting lobbies on the existing worker tick, including
// interrupted sleep publication. Quest list reads leave timeouts to the worker.
func (s *Service) SweepIdle(ctx context.Context) error {
	ids, err := s.idleStore.DueLobbies(ctx, s.now(), lobbyIdleBatchSize)
	if err != nil {
		return err
	}
	var errs []error
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return errors.Join(append(errs, err)...)
		}
		err := s.sweepLobby(ctx, id)
		if err == nil {
			continue
		}
		errs = append(errs, s.retryLobbyTimeout(ctx, id, s.now()))
		if !errors.Is(err, ErrPartyNotRecruiting) && !errors.Is(err, runhost.ErrBusy) {
			errs = append(errs, fmt.Errorf("party %s: %w", id, err))
		}
	}
	return errors.Join(errs...)
}

func (s *Service) retryLobbyTimeout(ctx context.Context, id string, now time.Time) error {
	if errors.Is(ctx.Err(), context.Canceled) {
		return nil
	}
	deferCtx := ctx
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		var cancel context.CancelFunc
		deferCtx, cancel = context.WithTimeout(context.WithoutCancel(ctx), idleDeferTimeout)
		defer cancel()
	}
	return s.idleStore.RetryLobbyTimeout(deferCtx, id, now)
}

func (s *Service) sweepLobby(ctx context.Context, id string) error {
	return s.repo.WithPartyAdventureLock(ctx, id, func(ctx context.Context) error {
		// Prune missing entries without opening a SQL handoff transaction.
		p, err := s.repo.GetParty(ctx, id)
		if errors.Is(err, ErrNotFound) {
			_, _, err := s.idleStore.BeginLobbyTimeout(ctx, id, s.now(), nil)
			return err
		}
		if err != nil {
			return err
		}

		var timedOut bool
		err = s.withWaitingLobbyTx(ctx, id, func(ctx context.Context) error {
			now := s.now()
			var memberDeadlines map[string]time.Time
			if p.sleepUntil == 0 && s.activity != nil {
				currentMembers, err := s.repo.GetMembers(ctx, id)
				if errors.Is(err, ErrNotFound) {
					_, _, err := s.idleStore.BeginLobbyTimeout(ctx, id, now, nil)
					return err
				}
				if err != nil {
					return err
				}
				memberDeadlines = make(map[string]time.Time, len(currentMembers))
				for _, m := range currentMembers {
					lastSave, err := s.activity.LastSave(ctx, m.CharacterID)
					if err != nil {
						return err
					}
					if !lastSave.IsZero() {
						memberDeadlines[m.CharacterID] = lastSave.UTC().Add(lobbyIdleSleep)
					}
				}
			}
			members, deadlines, err := s.idleStore.BeginLobbyTimeout(ctx, id, now, memberDeadlines)
			if err != nil || deadlines == nil {
				return err
			}
			if err := runhost.MarkWaitingLobbyTimedOut(ctx); err != nil {
				return err
			}
			timedOut = true
			return s.sleepTimedOutMembers(ctx, members, deadlines)
		})
		if errors.Is(err, runhost.ErrLobbyTimedOut) {
			if err := s.repo.DeleteParty(ctx, id); err != nil {
				return err
			}
			s.disposeLobby(ctx, id)
			return nil
		}
		if err != nil || !timedOut {
			return err
		}
		// The frozen roster is the retry evidence, so it outlives the SQL commit.
		if err := s.repo.DeleteParty(ctx, id); err != nil {
			return err
		}
		s.disposeLobby(ctx, id)
		return nil
	})
}

// sleepTimedOutMembers records each member's wake obligation and publishes the
// sleep while the row lock still hides that obligation from an early Wake.
// Transaction: withWaitingLobbyTx. Lock Order: run(0) -> characters(2, sorted).
func (s *Service) sleepTimedOutMembers(ctx context.Context, members []Member, deadlines map[string]time.Time) error {
	// Waiting rosters contain only characters.
	ids := make([]string, len(members))
	for i, member := range members {
		ids[i] = member.CharacterID
	}
	now := s.now()
	return economy.LockInOrder(ctx, ids, func(ctx context.Context, id string) error {
		c, err := s.charRepo.FindByIDForUpdate(ctx, id)
		if errors.Is(err, corecharacter.ErrNotFound) {
			return nil // a deleted member is skipped (system.cgi regist_you_data)
		}
		if err != nil {
			return err
		}
		c.PendingWake = true
		if err := s.charRepo.Update(ctx, c); err != nil {
			return err
		}
		until := deadlines[id]
		if !until.After(now) {
			return nil
		}
		// Retries reuse the same absolute deadline; a longer sleep is preserved.
		return s.sleep.ExtendLockUntil(ctx, timer.CategorySleep, id, until)
	})
}

// RenewLobby validates waiting-lobby admission under the handoff boundary,
// runs publish (when provided) to append the room log, and then extends the
// lobby's idle deadline: legacy times rooms out by their log's last write
// (quest.cgi:86–91). A failed publish leaves the deadline unchanged; after a
// committed publish, renewal retries once and falls back to a bounded warning
// so callers do not blindly resubmit the same chat row.
func (s *Service) RenewLobby(ctx context.Context, partyID, characterID string, publish func(context.Context) error) error {
	if s.idleStore == nil {
		return errors.New("party lobby idle store is not configured")
	}
	if _, err := s.repo.GetParty(ctx, partyID); err != nil {
		return err
	}
	err := s.repo.WithPartyAdventureLock(ctx, partyID, func(ctx context.Context) error {
		return s.withWaitingLobby(ctx, partyID, func(ctx context.Context) error {
			detail, err := s.GetParty(ctx, partyID)
			if err != nil {
				return err
			}
			if detail.Party.Status != StatusRecruiting || detail.Party.sleepUntil != 0 {
				return ErrPartyNotRecruiting
			}
			if !detail.Party.AllowSpectators && !slices.ContainsFunc(detail.Members, func(m Member) bool { return m.CharacterID == characterID }) {
				return ErrCharacterNotInParty
			}
			if publish != nil {
				if err := publish(ctx); err != nil {
					return err
				}
			}
			err = s.idleStore.RenewLobby(ctx, partyID, characterID, s.now())
			if err == nil {
				return nil
			}
			if publish == nil {
				return err
			}
			if !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrPartyNotRecruiting) && !errors.Is(err, ErrCharacterNotInParty) && ctx.Err() == nil {
				err = s.idleStore.RenewLobby(ctx, partyID, characterID, s.now())
			}
			if err != nil {
				slog.WarnContext(ctx, "waiting party lobby renewal failed after speech log append",
					slog.String("party_id", partyID), slog.String("character_id", characterID), slog.String("error", err.Error()))
			}
			return nil
		})
	})
	var handed runhost.HandedOffError
	if errors.As(err, &handed) || errors.Is(err, runhost.ErrLobbyTimedOut) {
		return ErrPartyNotRecruiting
	}
	return err
}
