package http

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/runhost"
)

// spectatedRunStub holds one run room "run-1" with password "pw" and one
// room "closed" without 見学可.
type spectatedRunStub struct {
	reads  int
	pwHash string
}

func (s *spectatedRunStub) AdmitSpectator(_ context.Context, roomID, password string) error {
	switch {
	case roomID == "closed":
		return runhost.ErrSpectatorsNotAllowed
	case roomID != "run-1":
		return runhost.ErrNotFound
	case !runhost.PasswordMatches(s.pwHash, password):
		return runhost.ErrInvalidPassword
	}
	return nil
}

func (s *spectatedRunStub) SpectateRoom(_ context.Context, _, roomID string) (*runhost.Spectation, error) {
	s.reads++
	if roomID != "run-1" {
		return nil, nil
	}
	return &runhost.Spectation{RunID: "run-1", Name: "Quest", StageID: "stage-00", Round: 2, Speed: 3,
		Actors:  []runhost.ObservedActor{{ID: "a", Name: "Ann", HP: 5, MaxHP: 9, Leader: true}, {ID: "@m", Name: "スライム", HP: 3, MaxHP: 3, NPC: true, Enemy: true}},
		Choices: []runhost.OperationChoice{{Action: "whisper", Name: "ささやき", Kind: runhost.OperationWhisper}, {Action: "exit", Name: "にげる", Kind: runhost.OperationRoom}}}, nil
}

type spectatedLobbyStub struct{}

func (spectatedLobbyStub) AdmitSpectator(_ context.Context, lobbyID, _ string) error {
	if lobbyID != "lobby-1" {
		return party.ErrNotFound
	}
	return nil
}

func (spectatedLobbyStub) SpectateLobby(_ context.Context, lobbyID string) (*party.PartySummary, error) {
	if lobbyID != "lobby-1" {
		return nil, party.ErrNotFound
	}
	return &party.PartySummary{ID: "lobby-1", Name: "Waiting", MemberNames: []string{"Lead"}, CurrentMembers: 1, MaxMembers: 1, AllowSpectators: true}, nil
}

func TestSpectateEntersConfinedRoomScene(t *testing.T) {
	pwHash, err := runhost.HashPassword("pw")
	if err != nil {
		t.Fatal(err)
	}
	f, store := newGatewayFixture(t), &gatewayNavigationStore{selection: playercontext.Selection{Destination: "quest"}}
	runs, lobbies := &spectatedRunStub{pwHash: pwHash}, spectatedLobbyStub{}
	parties, placeLog := &partyLobbyStub{}, &fakePlaceLog{byPlace: map[placelog.Place][]placelog.Entry{}}
	service := playercontext.NewService(f, f, timer.NewMemoryService(), playercontext.WithNavigation(store,
		playercontext.SceneDefinition{ID: "town", Pageable: true},
		playercontext.SceneDefinition{ID: "quest", Parent: "town", SubjectKind: "party", Pageable: true,
			SubjectAvailable: func(context.Context, string, string) (bool, error) { return false, nil }},
		playercontext.SceneDefinition{ID: "spectate", Parent: "quest", SubjectKind: "room", Confined: true,
			SubjectAvailable: func(ctx context.Context, actor, room string) (bool, error) {
				return SpectatedRoomAvailable(ctx, runs, lobbies, actor, room)
			}},
	))
	h, err := NewHandler(f, f, &struct{ AdventureService }{}, navigationShopService{},
		WithNormalRuns(&runStub{t: t}), WithParty(parties), WithQuestStages(questStageStub{{ID: "stage-00", Name: "はじまりの森"}}),
		WithSpectating(runs, lobbies), WithPlayerContext(service), WithPlaceLog(placeLog))
	if err != nil {
		t.Fatal(err)
	}
	router := h.Router()
	spectate := func(body string) (int, string) {
		status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"run_spectate","params":`+body+`}`, nil)
		return status, string(raw["error"]) + string(raw["result"])
	}

	if _, obs := navigationGET(t, router); !slices.Contains(actionIDs(obs.AvailableActions), "run_spectate") {
		t.Fatalf("quest scene: %v", actionIDs(obs.AvailableActions))
	}
	for _, tc := range []struct{ body, code string }{
		{`{"room_id":"run-1","password":"bad"}`, "SPECTATE_PASSWORD_MISMATCH"},
		{`{"room_id":"run-1"}`, "SPECTATE_PASSWORD_MISMATCH"},
		{`{"room_id":"closed"}`, "SPECTATE_NOT_ALLOWED"},
		{`{"room_id":"gone"}`, "SPECTATE_ROOM_NOT_FOUND"},
	} {
		if status, raw := spectate(tc.body); status == 200 || !strings.Contains(raw, tc.code) || store.selection.Destination != "quest" {
			t.Fatalf("%s: %d %s %+v", tc.body, status, raw, store.selection)
		}
	}

	if status, raw := spectate(`{"room_id":"run-1","password":"pw"}`); status != 200 || !strings.Contains(raw, "Questを見学します") {
		t.Fatalf("spectate: %d %s", status, raw)
	}
	if want := (playercontext.Selection{Destination: "spectate", Subject: playercontext.Subject{Kind: "room", ID: "run-1"}}); store.selection != want {
		t.Fatalf("selection %+v", store.selection)
	}
	status, obs := navigationGET(t, router)
	data := decodeSceneData[SpectateSceneData](t, obs)
	if status != 200 || obs.Scene.LocationID != "spectate" || obs.Scene.Title != "Quest" || data.Run == nil || data.Lobby != nil ||
		len(data.Run.Actors) != 2 || data.Run.StageName != "はじまりの森" || len(data.Operations) != 2 || data.Operations[1].Submittable || !offered(obs, "place_say") {
		t.Fatalf("spectate scene: %d %+v", status, data)
	}
	// Only にげる (scene_back) leaves; no run command or other entry is offered.
	for _, id := range actionIDs(obs.AvailableActions) {
		if strings.HasPrefix(id, "scene_") && id != "scene_back" || strings.HasPrefix(id, "run_") || id == "adventure_start" {
			t.Fatalf("confined scene offered %s: %v", id, actionIDs(obs.AvailableActions))
		}
	}
	if status, _ := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"scene_enter","params":{"destination":"town"}}`, nil); status == 200 || store.selection.Destination != "spectate" {
		t.Fatalf("left by scene_enter: %d %+v", status, store.selection)
	}
	if status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"scene_back","params":{}}`, nil); status != 200 || store.selection != (playercontext.Selection{Destination: "quest"}) {
		t.Fatalf("scene_back: %d %s %+v", status, raw, store.selection)
	}

	// A waiting lobby is watched until its run starts, talking in its own log,
	// which renews the lobby.
	if status, raw := spectate(`{"room_id":"lobby-1"}`); status != 200 {
		t.Fatalf("lobby spectate: %d %s", status, raw)
	}
	if status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"place_say","params":{"text":"watching"}}`, nil); status != 200 {
		t.Fatalf("lobby place_say: %d %s", status, raw)
	}
	lobbyLog := placelog.Place{Kind: placelog.KindQuestRoom, ID: "lobby-1"}
	if rows := placeLog.byPlace[lobbyLog]; len(rows) != 1 || rows[0].Text != "watching" || !slices.Contains(parties.calls, "renew/lobby-1/hero") {
		t.Fatalf("lobby talk: %+v %v", placeLog.byPlace, parties.calls)
	}
	if _, obs = navigationGET(t, router); decodeSceneData[SpectateSceneData](t, obs).Lobby == nil || !offered(obs, "place_say") ||
		len(obs.Scene.PlaceLog) != 1 || obs.Scene.PlaceLog[0].Text != "watching" {
		t.Fatalf("lobby scene: %+v %v", obs.Scene, actionIDs(obs.AvailableActions))
	}
}
