package http

import (
	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/runhost"
)

type monsterTameResponse struct {
	battle.MonsterTameResult
	Message string `json:"message"`
}

func toMonsterTames(results map[string][]battle.MonsterTameResult) map[string][]monsterTameResponse {
	if len(results) == 0 {
		return nil
	}
	response := make(map[string][]monsterTameResponse, len(results))
	for id, tames := range results {
		for _, result := range tames {
			actor := &runhost.LoggedName{Name: result.TamerName}
			message := ""
			if result.BoxFull {
				message = runNarrationText([]runhost.LoggedNarration{
					{Kind: corebattle.NarrateMonsterRose, Actor: actor, Name: result.MonsterName},
					{Kind: corebattle.NarrateMonsterTurnedAway, Actor: actor, Name: result.MonsterName},
				})
			} else if result.Success {
				message = runNarrationText([]runhost.LoggedNarration{
					{Kind: corebattle.NarrateMonsterRose, Actor: actor, Name: result.MonsterName},
					{Kind: corebattle.NarrateMonsterJoined, Actor: actor, Name: result.MonsterName},
				})
			}
			result.Registered, result.Completed = false, false // The run log announces these.
			response[id] = append(response[id], monsterTameResponse{MonsterTameResult: result, Message: message})
		}
	}
	return response
}
