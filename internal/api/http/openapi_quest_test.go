package http_test

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	gamehttp "github.com/witchcraze/party2re/internal/api/http"
	"github.com/witchcraze/party2re/internal/casino"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/runhost"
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
	row := party.PartySummary{ID: "p", Name: "Q", LeaderCharacterID: "c", LeaderName: "L", MemberNames: []string{"L"}, StageID: "1", StageName: "S", Mode: "calm", Speed: 3, CurrentMembers: 1, MaxMembers: 2, Status: party.StatusRecruiting, CreatedAt: time.Unix(0, 0).UTC()}
	challenge := row
	challenge.Kind, challenge.Mode = party.KindChallenge, ""
	subject := playercontext.Subject{Kind: "party", ID: "p"}
	arena := pvp.RoomSummary{ID: "a", Name: "A", LeaderCharacterID: "c", LeaderName: "L", MemberNames: []string{"L"}, Speed: 3, Stage: 0, CurrentMembers: 1, MaxMembers: 2, Bet: 10, TargetWins: 1, AllowSpectators: true, Status: pvp.StatusRecruiting, CreatedAt: time.Unix(0, 0).UTC()}
	guildBattle := gvg.RoomSummary{ID: "g", Name: "G", LeaderCharacterID: "c", LeaderName: "L", MemberNames: []string{"L"}, Speed: 3, Stage: 0, CurrentMembers: 1, MaxMembers: 2, TargetWins: 1, AllowSpectators: true, Status: gvg.StatusRecruiting, CreatedAt: time.Unix(0, 0).UTC()}
	for name, tc := range map[string]struct {
		schema string
		value  any
	}{
		"list": {"QuestSceneData", gamehttp.QuestSceneData{Parent: "town", Stages: []gamehttp.QuestStage{}, Modes: []string{"normal", "try"}, ChallengeStages: []gamehttp.QuestStage{{ID: "1", Name: "S"}}, DungeonStages: []gamehttp.QuestStage{}, MatchStages: []gamehttp.QuestMatchStage{{Stage: 0, Name: "S"}},
			Parties: []gamehttp.QuestParty{{PartySummary: row, SelectParams: &subject}, {PartySummary: challenge, SpectateParams: &gamehttp.QuestSpectateParams{RoomID: "p"}}, {PartySummary: row}},
			Runs:    []gamehttp.QuestRun{}, SealingRooms: []gamehttp.QuestSealingRoom{}, Arenas: []gamehttp.QuestArena{{RoomSummary: arena, JoinParams: &gamehttp.QuestRoomParams{RoomID: "a"}}}, GuildBattles: []gamehttp.QuestGuildBattle{{RoomSummary: guildBattle, JoinParams: &gamehttp.QuestRoomParams{RoomID: "g"}}}, Destinations: []gamehttp.SceneDestination{}, Page: gamehttp.ScenePage{Mode: "offset", Limit: 20}}},
		"selected": {"QuestSelectedSceneData", gamehttp.QuestSelectedSceneData{Parent: "town", Party: challenge, JoinParams: gamehttp.QuestPartyParams{PartyID: "p"}}},
		"spectated run": {"SpectateSceneData", gamehttp.SpectateSceneData{Parent: "quest", RoomID: "r", Name: "Q", Operations: []gamehttp.RunOperationView{{Operation: "exit", Name: "にげる", Kind: "room"}},
			Run: &gamehttp.SpectatedRunView{RunID: "r", StageID: "1", StageName: "S", Round: 2, Speed: 3, Actors: []gamehttp.RunActorView{{ID: "a", Name: "A"}}, Boxes: []gamehttp.RunBoxView{}}}},
		"spectated lobby": {"SpectateSceneData", gamehttp.SpectateSceneData{Parent: "quest", RoomID: "p", Name: "Q", Operations: []gamehttp.RunOperationView{}, Lobby: &gamehttp.SpectatedRunView{StageID: "1", Speed: 3, Actors: []gamehttp.RunActorView{{ID: "a", Name: "A"}}, Boxes: []gamehttp.RunBoxView{}}}},
		"open sealing row": {"QuestSealingRoom", gamehttp.QuestSealingRoom{QuestRoom: runhost.QuestRoom{RoomID: "r", Name: "@S@", Speed: 12, StageID: "king1", NeedJoin: "hp_400_o", Round: 1, LeaderName: "B", MemberNames: []string{}, MaxMembers: 6, AllowSpectators: true},
			JoinParams: &gamehttp.QuestSealingJoinParams{RunID: "r"}}},
		"sealed sealing row": {"QuestSealingRoom", gamehttp.QuestSealingRoom{QuestRoom: runhost.QuestRoom{RoomID: "r", Name: "@S@", Speed: 12, StageID: "king1", Round: 2, LeaderName: "B", MemberNames: []string{"A"}, MaxMembers: 6, AllowSpectators: true},
			SpectateParams: &gamehttp.QuestSpectateParams{RoomID: "r"}}},
		"join result":     {"RunJoinResult", gamehttp.RunJoinResult{RunID: "r", CommandID: "c", Version: 2, Round: 1}},
		"run row":         {"QuestRun", gamehttp.QuestRun{QuestRoom: runhost.QuestRoom{RoomID: "r", Name: "Q", Speed: 3, StageID: "1", Round: 1, LeaderName: "L", MemberNames: []string{"L"}, MaxMembers: 1, AllowSpectators: true, HasPassword: true}, Kind: "normal", StageName: "S", SpectateParams: &gamehttp.QuestSpectateParams{RoomID: "r"}}},
		"pvp run row":     {"QuestRun", gamehttp.QuestRun{QuestRoom: runhost.QuestRoom{RoomID: "p", Name: "D", Speed: 3, StageID: "0", Round: 2, LeaderName: "L", MemberNames: []string{"L", "M"}, MaxMembers: 2, NeedJoin: "joblv_3_u", Bet: 500}, Kind: "pvp"}},
		"watchable arena": {"PvPRoomSummary", gamehttp.QuestArena{RoomSummary: arena, SpectateParams: &gamehttp.QuestSpectateParams{RoomID: "a"}}},
		"closed arena":    {"PvPRoomSummary", gamehttp.QuestArena{RoomSummary: arena}},
		"watchable gvg":   {"GvGRoomSummary", gamehttp.QuestGuildBattle{RoomSummary: guildBattle, SpectateParams: &gamehttp.QuestSpectateParams{RoomID: "g"}}},
		"closed gvg":      {"GvGRoomSummary", gamehttp.QuestGuildBattle{RoomSummary: guildBattle}},
		"waiting party": {"ActivitySceneData", gamehttp.ActivitySceneData{
			Activities: []playercontext.Activity{{Kind: "party", ID: "p", Role: "member", Phase: "recruiting", Actions: []string{}}},
			Party:      &gamehttp.MatchRoomView{RoomName: "Q", Actors: []gamehttp.RunActorView{{ID: "a", Name: "A", TeamID: "allies"}}, KickTargets: []casino.KickTarget{}},
		}},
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
	if raw, err := json.Marshal(gamehttp.QuestParty{PartySummary: row, SelectParams: &subject}); err != nil || bytes.Contains(raw, []byte(`"kind":`)) {
		t.Fatalf("adventure row: %s %v", raw, err)
	}
}
