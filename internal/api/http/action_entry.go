package http

import (
	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/alchemy"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
)

const alchemyClaimCommand = "＠れんきんでかんせいしたものをうけとる"

// sceneEnterResult keeps the selection fields and adds what entry itself delivered.
type sceneEnterResult struct {
	playercontext.Selection
	AlchemyClaim    *AlchemyClaimResult          `json:"alchemy_claim,omitempty"`
	AdventureRecord *adventure.RecordEntryResult `json:"adventure_record,omitempty"`
}

func newSceneEnterResult(entry playercontext.SceneEntry) sceneEnterResult {
	result := sceneEnterResult{Selection: entry.Selection}
	switch delivered := entry.Delivered.(type) {
	case alchemy.ClaimResult:
		reply := alchemyClaimReply(delivered)
		result.AlchemyClaim = &reply
	case adventure.RecordEntryResult:
		result.AdventureRecord = &delivered
	}
	return result
}

// alchemyClaimRows renders a delivered synthesis with the ＠ line legacy logs for it (alchemy.cgi:185).
func alchemyClaimRows(char corecharacter.Character, claimed any) []placelog.Entry {
	claim, ok := claimed.(alchemy.ClaimResult)
	if !ok {
		return nil
	}
	return placeLogRows(char, alchemyClaimCommand, alchemyFacility.npc.name, alchemyClaimReply(claim).Message, "")
}
