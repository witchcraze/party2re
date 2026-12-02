package http

import (
	"fmt"

	"github.com/witchcraze/party2re/internal/battle"
	"github.com/witchcraze/party2re/internal/gvg"
)

type gvgRoundResponse struct {
	gvg.RoundResolution
	BattleLog []turnLogResponse `json:"battle_log,omitempty"`
}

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
				message = fmt.Sprintf("なんと %s が起き上がりこちらを見ている。しかし、%sのモンスター預かり所はいっぱいだった。%sは悲しそうに去っていった…", result.MonsterName, result.TamerName, result.MonsterName)
			} else if result.Success {
				message = fmt.Sprintf("なんと %s が起き上がりこちらを見ている。%sはうれしそうに%sのモンスター預かり所に向かった", result.MonsterName, result.MonsterName, result.TamerName)
			}
			response[id] = append(response[id], monsterTameResponse{MonsterTameResult: result, Message: message})
		}
	}
	return response
}
