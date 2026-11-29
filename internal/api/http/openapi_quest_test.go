package http_test

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	gamehttp "github.com/witchcraze/party2re/internal/api/http"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/pvp"
)

// Gateway scene data is not served by a REST route the response contract test
// covers, so the quest scene's lobby rows are checked against their schemas here.
func TestOpenAPIQuestSceneLobbyRows(t *testing.T) {
	var root map[string]any
	decoder := json.NewDecoder(bytes.NewReader(gamehttp.OpenAPISpec()))
	decoder.UseNumber()
	if err := decoder.Decode(&root); err != nil {
		t.Fatal(err)
	}
	schemas := root["components"].(map[string]any)["schemas"].(map[string]any)
	row := party.PartySummary{ID: "p", Name: "Q", LeaderCharacterID: "c", LeaderName: "L", MemberNames: []string{"L"}, StageID: "1", StageName: "S", Speed: 3, CurrentMembers: 1, MaxMembers: 2, Status: party.StatusRecruiting, CreatedAt: time.Unix(0, 0).UTC()}
	challenge := row
	challenge.Kind = party.KindChallenge
	subject := playercontext.Subject{Kind: "party", ID: "p"}
	for name, tc := range map[string]struct {
		schema string
		value  any
	}{
		"list": {"QuestSceneData", gamehttp.QuestSceneData{Parent: "town", Stages: []gamehttp.QuestStage{}, ChallengeStages: []gamehttp.QuestStage{{ID: "1", Name: "S"}},
			Parties: []gamehttp.QuestParty{{PartySummary: row, SelectParams: subject}, {PartySummary: challenge, SelectParams: subject}},
			Runs:    []gamehttp.QuestRun{}, Arenas: []pvp.RoomSummary{}, GuildBattles: []gvg.RoomSummary{}, Page: gamehttp.ScenePage{Mode: "offset", Limit: 20}}},
		"selected": {"QuestSelectedSceneData", gamehttp.QuestSelectedSceneData{Parent: "town", Party: challenge, JoinParams: gamehttp.QuestPartyParams{PartyID: "p"}}},
	} {
		raw, err := json.Marshal(tc.value)
		if err != nil {
			t.Fatal(err)
		}
		var payload map[string]any
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		if err := dec.Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if err := checkOpenAPIPayload(schemas, schemas[tc.schema].(map[string]any), payload); err != nil {
			t.Fatalf("%s %s: %v", name, raw, err)
		}
	}
	// An Adventure Party omits kind, as before Challenge rooms.
	if raw, err := json.Marshal(gamehttp.QuestParty{PartySummary: row, SelectParams: subject}); err != nil || bytes.Contains(raw, []byte(`"kind":`)) {
		t.Fatalf("adventure row: %s %v", raw, err)
	}
}
