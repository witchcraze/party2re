package http

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/witchcraze/party2re/internal/runhost"
)

func TestQuestNameTakenRejection(t *testing.T) {
	err := fmt.Errorf("create: %w", runhost.ErrNameTaken)
	for command, reject := range map[string]func(error) (int, ErrorDetail){
		"party_create": partyLobbyRejection, "dungeon_create": dungeonCreateRejection, "challenge_create": challengeCreateRejection,
		"pvp_create": pvpEntryRejection, "gvg_create": gvgEntryRejection,
		"adventure_start and challenge_start": runRejection, "dungeon_start": dungeonStartRejection,
	} {
		if status, detail := reject(err); status != http.StatusConflict || detail.Code != "QUEST_NAME_TAKEN" {
			t.Errorf("%s: %d %+v", command, status, detail)
		}
	}
}
