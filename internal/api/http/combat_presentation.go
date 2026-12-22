package http

import (
	"fmt"

	"github.com/witchcraze/party2re/internal/battle"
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
			message := ""
			if result.BoxFull {
				message = fmt.Sprintf("倒れた%sが身を起こし、こちらへ歩み寄ってきた。だが、%sのモンスター預かり所には空きがなかった。%sは名残惜しそうに姿を消した。", result.MonsterName, result.TamerName, result.MonsterName)
			} else if result.Success {
				message = fmt.Sprintf("倒れた%sが身を起こし、こちらへ歩み寄ってきた。%sは仲間になりたそうに、%sのモンスター預かり所へと駆けていった。", result.MonsterName, result.MonsterName, result.TamerName)
			}
			response[id] = append(response[id], monsterTameResponse{MonsterTameResult: result, Message: message})
		}
	}
	return response
}
