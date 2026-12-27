package ranking

import (
	"context"
	"errors"
	"fmt"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
)

// GetJobPopularityRanking returns distribution statistics for all jobs from the published snapshot.
func (s *Service) GetJobPopularityRanking(ctx context.Context) (RankingPage[JobPopularityEntry], error) {
	board, err := s.loadPublished(ctx, RankingTypeJobPopularity)
	if err != nil {
		if errors.Is(err, ErrSnapshotNotFound) {
			return RankingPage[JobPopularityEntry]{
				RankingType: RankingTypeJobPopularity,
				Entries:     []JobPopularityEntry{},
			}, nil
		}
		return RankingPage[JobPopularityEntry]{}, err
	}
	entries, ok := board.data.([]JobPopularityEntry)
	if !ok {
		return RankingPage[JobPopularityEntry]{}, fmt.Errorf("unexpected snapshot data type %T for %s", board.data, RankingTypeJobPopularity)
	}
	if entries == nil {
		entries = []JobPopularityEntry{}
	}
	return RankingPage[JobPopularityEntry]{
		RankingType:  RankingTypeJobPopularity,
		Entries:      entries,
		Total:        board.total,
		Limit:        len(entries),
		Offset:       0,
		CalculatedAt: board.calculatedAt,
		IsSnapshot:   true,
	}, nil
}

// RecordJobPopularity increments cumulative popularity points for a job from a job change.
func (s *Service) RecordJobPopularity(ctx context.Context, jobID string, gender corecharacter.Gender, points int) error {
	if jobID == "" {
		return errors.New("job ID required")
	}
	if !gender.Valid() {
		return corecharacter.ErrInvalidGender
	}
	if points < 0 {
		points = 0
	}
	return s.repo.RecordJobPopularity(ctx, jobID, gender, points)
}
