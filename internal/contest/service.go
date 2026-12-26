package contest

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	core_scheduling "github.com/witchcraze/party2re/internal/core/scheduling"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/notification"
	"github.com/witchcraze/party2re/internal/pagination"
	"github.com/witchcraze/party2re/internal/validation"
)

type Service struct {
	characters        CharacterRepository
	contests          ContestRepository
	guilds            GuildService
	news              notification.Publisher
	memories          corecharacter.MemoryRecorder
	prizes            PrizeDelivery
	scheduler         core_scheduling.Scheduler
	txProvider        TransactionProvider
	nowFunc           func() time.Time
	settlementActorID string
	reconcileMu       sync.Mutex
	verifiedRound     int
	verifiedEndTime   time.Time
}

type Option func(*Service)

func WithTransactionProvider(tp TransactionProvider) Option {
	return func(s *Service) {
		s.txProvider = tp
	}
}

func WithServiceScheduler(scheduler core_scheduling.Scheduler) Option {
	return func(s *Service) {
		s.scheduler = scheduler
	}
}

// SettlementActorID returns the actor ID used for contest settlement reservations.
func (s *Service) SettlementActorID() string {
	if s.settlementActorID != "" {
		return s.settlementActorID
	}
	return ContestSettlementActorID
}

func WithGuildService(gs GuildService) Option {
	return func(s *Service) {
		s.guilds = gs
	}
}

func WithNewsPublisher(np notification.Publisher) Option {
	return func(s *Service) {
		s.news = np
	}
}

// WithMemoryRecorder records prize placements in the winners' trajectories.
func WithMemoryRecorder(recorder corecharacter.MemoryRecorder) Option {
	return func(s *Service) {
		s.memories = recorder
	}
}

func NewService(
	characters CharacterRepository,
	contests ContestRepository,
	opts ...Option,
) (*Service, error) {
	if characters == nil {
		return nil, errors.New("characters repository is nil")
	}
	if contests == nil {
		return nil, errors.New("contests repository is nil")
	}

	s := &Service{
		characters: characters,
		contests:   contests,
		nowFunc:    func() time.Time { return time.Now().UTC().Truncate(time.Second) },
	}
	for _, opt := range opts {
		opt(s)
	}
	if s.txProvider == nil {
		return nil, errors.New("transaction provider is nil")
	}
	return s, nil
}

// GetOverview reads the current contest rounds and active submissions without
// writing; callers that self-heal the settlement schedule reconcile first.
func (s *Service) GetOverview(ctx context.Context) (ContestOverview, error) {
	overview := ContestOverview{
		MinEntries: MinEntriesForContest,
	}

	activeRound, err := s.contests.GetActiveRound(ctx)
	switch {
	case err == nil:
		overview.ActiveRound = &activeRound
		entries, err := s.contests.ListEntriesByRound(ctx, activeRound.Round)
		if err != nil {
			return ContestOverview{}, err
		}
		for _, e := range entries {
			overview.ActiveEntries = append(overview.ActiveEntries, OpenEntry{ID: e.ID, Title: e.Title, Capture: e.Capture})
		}
		overview.EntryCount = len(entries)
		overview.IsPostponed = len(entries) < MinEntriesForContest
	case !errors.Is(err, ErrContestNotFound):
		return ContestOverview{}, err
	}

	prepRound, err := s.contests.GetPreparingRound(ctx)
	switch {
	case err == nil:
		overview.PreparingRound = &prepRound
	case !errors.Is(err, ErrContestNotFound):
		return ContestOverview{}, err
	}

	return overview, nil
}

// EnterContest submits a photo entry for the upcoming/preparing contest round.
func (s *Service) EnterContest(
	ctx context.Context,
	characterID string,
	photoID string,
	title string,
) (ContestEntry, error) {
	// photo.cgi entori rejects any whitespace in the raw title (/　|\s/), edges included.
	characterID = strings.TrimSpace(characterID)
	photoID = strings.TrimSpace(photoID)
	title = validation.StripLegacyText(title)

	if characterID == "" {
		return ContestEntry{}, ErrCharacterNotFound
	}
	if photoID == "" {
		return ContestEntry{}, ErrPhotoNotFound
	}
	if err := ValidateTitle(title); err != nil {
		return ContestEntry{}, err
	}

	var entry ContestEntry
	var prepRoundEndTime time.Time
	err := s.txProvider.RunInTx(ctx, func(txCtx context.Context) error {
		char, err := s.characters.FindByID(txCtx, characterID)
		if err != nil {
			if errors.Is(err, corecharacter.ErrNotFound) {
				return ErrCharacterNotFound
			}
			return err
		}

		photo, err := s.contests.FindPhotoByID(txCtx, photoID)
		if err != nil {
			return err
		}
		if photo.CharacterID != characterID {
			return ErrForbidden
		}

		// Lock active round before preparing round (matching settlement lock order).
		activeRound, activeErr := s.contests.GetActiveRoundForUpdate(txCtx)
		if activeErr != nil && !errors.Is(activeErr, ErrContestNotFound) {
			return activeErr
		}
		if activeErr == nil && activeRound.Status == StatusActive {
			_, err := s.contests.FindEntryByRoundAndCharacter(txCtx, activeRound.Round, characterID)
			if err == nil {
				return ErrConsecutiveEntryDisallowed
			}
			if !errors.Is(err, ErrEntryNotFound) {
				return err
			}
		}

		// Ensure preparing round exists
		prepRound, err := s.ensurePreparingRoundInTx(txCtx)
		if err != nil {
			return err
		}
		prepRoundEndTime = prepRound.EndTime

		// Re-check consecutive entry while holding prepRound if a concurrent settlement
		// promoted a round to active before we acquired prepRound.
		if errors.Is(activeErr, ErrContestNotFound) {
			activeRound, err := s.contests.GetActiveRound(txCtx)
			if err != nil && !errors.Is(err, ErrContestNotFound) {
				return err
			}
			if err == nil && activeRound.Status == StatusActive {
				_, err := s.contests.FindEntryByRoundAndCharacter(txCtx, activeRound.Round, characterID)
				if err == nil {
					return ErrConsecutiveEntryDisallowed
				}
				if !errors.Is(err, ErrEntryNotFound) {
					return err
				}
			}
		}

		// Check if character already entered this preparing round
		if existing, err := s.contests.FindEntryByRoundAndCharacter(txCtx, prepRound.Round, characterID); err == nil {
			return AlreadyEnteredError{Title: existing.Title}
		} else if !errors.Is(err, ErrEntryNotFound) {
			return err
		}

		// Check if title already taken in this preparing round
		if _, err := s.contests.FindEntryByRoundAndTitle(txCtx, prepRound.Round, title); err == nil {
			return ErrDuplicateTitle
		} else if !errors.Is(err, ErrEntryNotFound) {
			return err
		}

		var guildRef GuildRef
		if s.guilds != nil {
			ref, ok, err := s.guilds.GuildOf(txCtx, characterID)
			if err != nil {
				return err
			}
			if ok {
				guildRef = ref
			}
		}

		now := s.nowFunc()
		entry = ContestEntry{
			ID:            id.New(),
			Round:         prepRound.Round,
			CharacterID:   char.ID,
			CharacterName: char.Name,
			GuildID:       guildRef.ID,
			GuildName:     guildRef.Name,
			Title:         title,
			PhotoID:       photo.ID,
			Capture:       normalizeCapture(photo.Capture),
			Votes:         0,
			Ranking:       0,
			CreatedAt:     now,
			UpdatedAt:     now,
		}

		return s.contests.SaveEntry(txCtx, entry)
	})
	if err != nil {
		return ContestEntry{}, err
	}

	if s.scheduler != nil && !prepRoundEndTime.IsZero() {
		if err := s.ReconcileSettlementSchedule(ctx); err != nil {
			return entry, fmt.Errorf("%w: %v", ErrScheduleFailed, err)
		}
	}

	return entry, nil

}

// Vote casts a vote for an entry in the currently active contest round.
func (s *Service) Vote(
	ctx context.Context,
	voterCharacterID string,
	entryID string,
	comment string,
) (ContestVote, error) {
	voterCharacterID = strings.TrimSpace(voterCharacterID)
	entryID = strings.TrimSpace(entryID)
	comment = validation.StripLegacyText(comment)

	if voterCharacterID == "" {
		return ContestVote{}, ErrCharacterNotFound
	}
	if entryID == "" {
		return ContestVote{}, ErrEntryNotFound
	}
	if err := ValidateComment(comment); err != nil {
		return ContestVote{}, err
	}
	comment = validation.SanitizeText(comment)

	var vote ContestVote
	err := s.txProvider.RunInTx(ctx, func(txCtx context.Context) error {
		voter, err := s.characters.FindByID(txCtx, voterCharacterID)
		if err != nil {
			if errors.Is(err, corecharacter.ErrNotFound) {
				return ErrCharacterNotFound
			}
			return err
		}

		activeRound, err := s.contests.GetActiveRoundForUpdate(txCtx)
		if err != nil {
			if errors.Is(err, ErrContestNotFound) {
				return ErrContestNotActive
			}
			return err
		}
		if activeRound.Status != StatusActive {
			return ErrContestNotActive
		}

		hasVoted, err := s.contests.HasVotedInRound(txCtx, activeRound.Round, voterCharacterID)
		if err != nil {
			return err
		}
		if hasVoted {
			return ErrAlreadyVoted
		}

		entry, err := s.contests.FindEntryByIDForUpdate(txCtx, entryID)
		if err != nil {
			return err
		}
		if entry.Round != activeRound.Round {
			return ErrEntryNotFound
		}

		now := s.nowFunc()
		vote = ContestVote{
			ID:                 id.New(),
			Round:              activeRound.Round,
			EntryID:            entry.ID,
			VoterCharacterID:   voter.ID,
			VoterCharacterName: voter.Name,
			Comment:            comment,
			CreatedAt:          now,
		}

		if err := s.contests.SaveVote(txCtx, vote); err != nil {
			return err
		}

		return s.contests.IncrementEntryVotes(txCtx, entry.ID)
	})
	if err != nil {
		return ContestVote{}, err
	}

	return vote, nil
}

// GetPastResults retrieves rankings and feedback from the latest settled contest round.
func (s *Service) GetPastResults(ctx context.Context) (*ContestRound, []ContestEntry, error) {
	round, err := s.contests.GetLatestSettledRound(ctx)
	if err != nil {
		if errors.Is(err, ErrContestNotFound) {
			return nil, []ContestEntry{}, nil
		}
		return nil, nil, err
	}

	entries, err := s.contests.ListEntriesByRound(ctx, round.Round)
	if err != nil {
		return nil, nil, err
	}

	// Attach comments to entries
	for i := range entries {
		votes, err := s.contests.ListVotesByEntryID(ctx, entries[i].ID)
		if err != nil {
			return nil, nil, err
		}
		for _, v := range votes {
			if v.Comment != "" {
				entries[i].Comments = append(entries[i].Comments, fmt.Sprintf("%s: %s", v.VoterCharacterName, v.Comment))
			}
		}
	}

	return &round, entries, nil
}

// GetLegends retrieves the Hall of Fame archive of past 1st-place winners.
func (s *Service) GetLegends(ctx context.Context, limit, offset int) (pagination.Page[ContestLegend], error) {
	limit, offset = pagination.Normalize(limit, offset)
	items, total, err := s.contests.ListLegends(ctx, limit, offset)
	if err != nil {
		return pagination.Page[ContestLegend]{}, err
	}
	return pagination.NewPage(items, total, limit, offset), nil
}

// GetActiveRound returns the current active contest round.
func (s *Service) GetActiveRound(ctx context.Context) (ContestRound, error) {
	return s.contests.GetActiveRound(ctx)
}

// GetRoundByNumber retrieves a contest round by its round number.
func (s *Service) GetRoundByNumber(ctx context.Context, round int) (ContestRound, error) {
	return s.contests.GetRoundByNumber(ctx, round)
}
