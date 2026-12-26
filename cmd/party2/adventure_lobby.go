package main

import (
	"context"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/party"
)

type adventureLobbyStages struct {
	*adventure.StageCatalog
	unlocks adventure.UnlockReader
}

func (s adventureLobbyStages) AdmitMode(ctx context.Context, creatorID, mode string) (string, error) {
	return adventure.AdmitCrawlMode(ctx, s.unlocks, creatorID, mode)
}

func (s adventureLobbyStages) FindLobbyStage(id string) (party.LobbyStage, error) {
	stage, err := s.FindByID(id)
	if err != nil {
		return party.LobbyStage{}, err
	}
	lobbyStage := party.LobbyStage{ID: stage.ID, Name: stage.Name, DailyOnce: stage.DailyOnce}
	if len(stage.Seasons) > 0 {
		lobbyStage.SelectSeason = func(rng func(int) int) string { return stage.SelectSeason(rng).Season }
	}
	return lobbyStage, nil
}
