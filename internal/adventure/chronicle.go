package adventure

import (
	"context"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
)

// StageClearCount holds raw per-stage clear count data from the repository.
type StageClearCount struct {
	StageID       string
	SeasonalSubID int
	Season        string
	ClearCount    int
}

// StageClearStat is one stage's clear count in a character's adventure record.
type StageClearStat struct {
	StageID       string
	StageName     string
	SeasonalSubID int
	Season        string
	ClearCount    int
}

// AdventureChronicle is a character's per-stage clear record (home 冒険の記録).
type AdventureChronicle struct {
	Stages []StageClearStat
}

// GetChronicle reads a character's per-stage clear counts.
func (s *Service) GetChronicle(ctx context.Context, characterID string) (AdventureChronicle, error) {
	if characterID == "" {
		return AdventureChronicle{}, corecharacter.ErrNotFound
	}
	if _, err := s.characters.FindByID(ctx, characterID); err != nil {
		return AdventureChronicle{}, err
	}

	rawStats, err := s.adventures.GetStageClearCounts(ctx, characterID)
	if err != nil {
		return AdventureChronicle{}, err
	}

	stages := make([]StageClearStat, 0, len(rawStats))
	for _, ss := range rawStats {
		stageName := ss.StageID
		if s.stages != nil {
			if st, err := s.stages.FindByID(ss.StageID); err == nil {
				stageName = st.Name
			}
		}
		stages = append(stages, StageClearStat{
			StageID:       ss.StageID,
			StageName:     stageName,
			SeasonalSubID: ss.SeasonalSubID,
			Season:        ss.Season,
			ClearCount:    ss.ClearCount,
		})
	}
	return AdventureChronicle{Stages: stages}, nil
}
