package contest

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"
)

// SettleContest concludes the active contest round, awards prizes to winners and voters,
// records the 1st-place entry to Hall of Fame, and rolls over to the next contest round.
func (s *Service) SettleContest(ctx context.Context, force bool) (SettlementResult, error) {
	var result SettlementResult

	err := s.txProvider.RunInTx(ctx, func(txCtx context.Context) error {
		now := s.nowFunc()
		activeRound, activeErr := s.contests.GetActiveRoundForUpdate(txCtx)
		if activeErr != nil && !errors.Is(activeErr, ErrContestNotFound) {
			return activeErr
		}

		// Case 1: No active round currently exists (e.g. initial round is preparing)
		if errors.Is(activeErr, ErrContestNotFound) {
			prepRound, prepErr := s.contests.GetPreparingRoundForUpdate(txCtx)
			if prepErr != nil {
				if errors.Is(prepErr, ErrContestNotFound) {
					p, err := s.ensurePreparingRoundInTx(txCtx)
					if err != nil {
						return err
					}
					prepRound = p
				} else {
					return prepErr
				}
			}

			if !force && now.Before(prepRound.EndTime) {
				return ErrContestNotReadyToSettle
			}

			entries, err := s.contests.ListEntriesByRound(txCtx, prepRound.Round)
			if err != nil {
				return err
			}

			result.Round = prepRound.Round
			if len(entries) < MinEntriesForContest {
				expectedStatus := prepRound.Status
				prepRound.EndTime = now.Add(ContestCycleDays * 24 * time.Hour)
				prepRound.UpdatedAt = now
				if err := s.contests.TransitionRound(txCtx, prepRound, expectedStatus); err != nil {
					return err
				}

				result.Postponed = true
				result.ExtendedUntil = prepRound.EndTime
				result.NextRound = prepRound.Round
				result.NextRoundEndTime = prepRound.EndTime
				result.EntryCount = len(entries)
				return nil
			}

			endTime, err := s.promotePreparingRound(txCtx, prepRound, now)
			if err != nil {
				return err
			}

			result.NextRound = prepRound.Round
			result.NextRoundEndTime = endTime
			result.EntryCount = len(entries)
			return nil
		}

		// Case 2: Active round exists
		if !force && now.Before(activeRound.EndTime) {
			return ErrContestNotReadyToSettle
		}

		entries, err := s.contests.ListEntriesByRound(txCtx, activeRound.Round)
		if err != nil {
			return err
		}

		result.Round = activeRound.Round

		// Lock preparing round upfront (along with activeRound) to strictly adhere to global lock hierarchy
		prepRound, prepErr := s.contests.GetPreparingRoundForUpdate(txCtx)
		if prepErr != nil && !errors.Is(prepErr, ErrContestNotFound) {
			return prepErr
		}
		var prepEntries []ContestEntry
		if prepErr == nil {
			var prepListErr error
			prepEntries, prepListErr = s.contests.ListEntriesByRound(txCtx, prepRound.Round)
			if prepListErr != nil {
				return prepListErr
			}
		}

		// Case 2a: Active round has 0 submissions (empty active round)
		if len(entries) == 0 {
			if prepErr == nil && len(prepEntries) >= MinEntriesForContest {
				// Drop the empty round, so the previous results stay readable (contest.cgi:121).
				if err := s.contests.DeleteRounds(txCtx, StatusActive); err != nil {
					return err
				}

				endTime, err := s.promotePreparingRound(txCtx, prepRound, now)
				if err != nil {
					return err
				}

				result.NextRound = prepRound.Round
				result.NextRoundEndTime = endTime
				result.EntryCount = len(prepEntries)
				return nil
			}

			endTime, err := s.postponeActiveRound(txCtx, activeRound, prepRound, prepErr == nil, now)
			if err != nil {
				return err
			}

			result.Postponed = true
			result.ExtendedUntil = endTime
			result.NextRound = activeRound.Round
			result.NextRoundEndTime = endTime
			result.EntryCount = len(entries)
			return nil
		}

		// Case 2b: Active round has 1 to 4 submissions (under quorum)
		if len(entries) < MinEntriesForContest {
			// If preparing round also under quorum or absent:
			// Postpone and extend active round and preparing round, retaining submissions.
			if prepErr != nil || len(prepEntries) < MinEntriesForContest {
				endTime, err := s.postponeActiveRound(txCtx, activeRound, prepRound, prepErr == nil, now)
				if err != nil {
					return err
				}

				result.Postponed = true
				result.ExtendedUntil = endTime
				result.NextRound = activeRound.Round
				result.NextRoundEndTime = endTime
				result.EntryCount = len(entries)
				return nil
			}

			// Preparing round reached quorum (5+ entries):
			// Conclude active round with prize distribution to preserve existing submissions and avoid infinite
			// postponement (submissions enter preparing, so active cannot grow). Hall of Fame archiving is omitted
			// because active entries < 5 (matching legacy contest.cgi:186), and preparing round advances to active.
		}

		// Sort entries descending by Votes, then ascending by CreatedAt
		sort.SliceStable(entries, func(i, j int) bool {
			if entries[i].Votes != entries[j].Votes {
				return entries[i].Votes > entries[j].Votes
			}
			return entries[i].CreatedAt.Before(entries[j].CreatedAt)
		})

		for i := range entries {
			entries[i].Ranking = i + 1
			if err := s.contests.SaveEntry(txCtx, entries[i]); err != nil {
				return err
			}
		}

		// Archive 1st place winner to Hall of Fame / Legend (requires quorum 5+ entries, matching legacy contest.cgi:186)
		if len(entries) >= MinEntriesForContest {
			winner := entries[0]
			legend := ContestLegend{
				Round:         activeRound.Round,
				EntryID:       winner.ID,
				Title:         winner.Title,
				CharacterID:   winner.CharacterID,
				CharacterName: winner.CharacterName,
				GuildName:     winner.GuildName,
				Votes:         winner.Votes,
				Capture:       normalizeCapture(winner.Capture),
				SettledAt:     now,
			}
			if err := s.contests.SaveLegend(txCtx, legend); err != nil {
				return err
			}
			result.WinnerLegend = &legend
		}

		voters, err := s.awardPrizes(txCtx, activeRound.Round, entries, now)
		if err != nil {
			return err
		}
		result.VotersRewarded = voters

		// The settled round replaces the previous results (contest.cgi:121-124,141-156).
		if err := s.contests.DeleteRounds(txCtx, StatusSettled); err != nil {
			return err
		}
		activeRound.Status = StatusSettled
		activeRound.UpdatedAt = now
		if err := s.contests.TransitionRound(txCtx, activeRound, StatusActive); err != nil {
			return err
		}

		// Next round handling: check if preparing round reached quorum
		if prepErr == nil {
			if len(prepEntries) >= MinEntriesForContest {
				endTime, err := s.promotePreparingRound(txCtx, prepRound, now)
				if err != nil {
					return err
				}

				result.NextRound = prepRound.Round
				result.NextRoundEndTime = endTime
			} else {
				// Less than quorum in preparing round: retain entries and extend deadline
				expectedStatus := prepRound.Status
				prepRound.EndTime = now.Add(ContestCycleDays * 24 * time.Hour)
				prepRound.UpdatedAt = now
				if err := s.contests.TransitionRound(txCtx, prepRound, expectedStatus); err != nil {
					return err
				}

				result.NextRound = prepRound.Round
				result.NextRoundEndTime = prepRound.EndTime
			}
		} else {
			// If no preparing round existed, create next preparing round
			nextPrep := ContestRound{
				Round:     activeRound.Round + 1,
				Status:    StatusPreparing,
				StartTime: now,
				EndTime:   now.Add(ContestCycleDays * 24 * time.Hour),
				CreatedAt: now,
				UpdatedAt: now,
			}
			if err := s.contests.SaveRound(txCtx, nextPrep); err != nil {
				return err
			}

			result.NextRound = nextPrep.Round
			result.NextRoundEndTime = nextPrep.EndTime
		}

		result.Rankings = entries
		result.PrizesDistributed = true
		result.EntryCount = len(entries)
		return nil
	})
	if err != nil {
		if errors.Is(err, ErrContestNotReadyToSettle) && s.scheduler != nil {
			if recErr := s.ReconcileSettlementSchedule(ctx); recErr != nil {
				return SettlementResult{}, fmt.Errorf("reconcile settlement schedule: %w", recErr)
			}
		}
		return SettlementResult{}, err
	}

	s.reconcileMu.Lock()
	s.verifiedRound = 0
	s.verifiedEndTime = time.Time{}
	s.reconcileMu.Unlock()

	if s.scheduler != nil && !result.NextRoundEndTime.IsZero() {
		if schedErr := s.ReconcileSettlementSchedule(ctx); schedErr != nil {
			return result, fmt.Errorf("%w: %v", ErrScheduleFailed, schedErr)
		}
	}

	return result, nil
}

func (s *Service) promotePreparingRound(ctx context.Context, prepRound ContestRound, now time.Time) (time.Time, error) {
	prepRound.Status = StatusActive
	prepRound.StartTime = now
	prepRound.EndTime = now.Add(ContestCycleDays * 24 * time.Hour)
	prepRound.UpdatedAt = now
	if err := s.contests.TransitionRound(ctx, prepRound, StatusPreparing); err != nil {
		return time.Time{}, err
	}

	nextPrep := ContestRound{
		Round:     prepRound.Round + 1,
		Status:    StatusPreparing,
		StartTime: prepRound.EndTime,
		EndTime:   prepRound.EndTime.Add(ContestCycleDays * 24 * time.Hour),
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := s.contests.SaveRound(ctx, nextPrep); err != nil {
		return time.Time{}, err
	}
	return prepRound.EndTime, nil
}

func (s *Service) postponeActiveRound(ctx context.Context, activeRound, prepRound ContestRound, hasPreparingRound bool, now time.Time) (time.Time, error) {
	expectedActiveStatus := activeRound.Status
	activeRound.EndTime = now.Add(ContestCycleDays * 24 * time.Hour)
	activeRound.UpdatedAt = now
	if err := s.contests.TransitionRound(ctx, activeRound, expectedActiveStatus); err != nil {
		return time.Time{}, err
	}
	if hasPreparingRound {
		expectedPrepStatus := prepRound.Status
		prepRound.EndTime = activeRound.EndTime
		prepRound.UpdatedAt = now
		if err := s.contests.TransitionRound(ctx, prepRound, expectedPrepStatus); err != nil {
			return time.Time{}, err
		}
	}
	return activeRound.EndTime, nil
}

// EnsurePreparingRound ensures a preparing round exists and returns it.
func (s *Service) EnsurePreparingRound(ctx context.Context) (ContestRound, error) {
	var prepRound ContestRound
	err := s.txProvider.RunInTx(ctx, func(txCtx context.Context) error {
		p, err := s.ensurePreparingRoundInTx(txCtx)
		if err != nil {
			return err
		}
		prepRound = p
		return nil
	})
	if err != nil {
		return ContestRound{}, err
	}
	return prepRound, nil
}

func (s *Service) ensurePreparingRoundInTx(txCtx context.Context) (ContestRound, error) {
	p, err := s.contests.GetPreparingRoundForUpdate(txCtx)
	if err == nil {
		return p, nil
	}
	if !errors.Is(err, ErrContestNotFound) {
		return ContestRound{}, err
	}

	now := s.nowFunc()
	nextRoundNum := 1
	startTime := now

	activeRound, activeErr := s.contests.GetActiveRoundForUpdate(txCtx)
	if activeErr == nil {
		nextRoundNum = activeRound.Round + 1
		startTime = activeRound.EndTime
	} else if !errors.Is(activeErr, ErrContestNotFound) {
		return ContestRound{}, activeErr
	} else {
		settled, settledErr := s.contests.GetLatestSettledRound(txCtx)
		if settledErr == nil {
			nextRoundNum = settled.Round + 1
		} else if !errors.Is(settledErr, ErrContestNotFound) {
			return ContestRound{}, settledErr
		}
	}

	prepRound := ContestRound{
		Round:     nextRoundNum,
		Status:    StatusPreparing,
		StartTime: startTime,
		EndTime:   startTime.Add(ContestCycleDays * 24 * time.Hour),
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := s.contests.SaveRound(txCtx, prepRound); err != nil {
		return ContestRound{}, err
	}
	return prepRound, nil
}
