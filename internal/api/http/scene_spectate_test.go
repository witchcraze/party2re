package http

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil/contexttest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

// spectatedRunStub holds one run room "run-1" with password "pw" and one
// room "closed" without 見学可.
type spectatedRunStub struct {
	reads, admissions int
	pwHash            string
	viewer            string
	left              []string
	delivery          *runhost.DeliveryOutcome
	leaveErr          error
	run, lobbyRun     *runhost.Spectation
	err               error
}

func (s *spectatedRunStub) AdmitSpectator(_ context.Context, roomID, password string) error {
	s.admissions++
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

func (s *spectatedRunStub) SpectateRoom(_ context.Context, viewer, roomID string) (*runhost.Spectation, error) {
	s.reads++
	s.viewer = viewer
	switch roomID {
	case "run-1":
		return s.run, s.err
	case "lobby-1":
		return s.lobbyRun, s.err
	}
	return nil, s.err
}

func (s *spectatedRunStub) LeaveRoom(_ context.Context, player, actor, roomID string) (*runhost.DeliveryOutcome, error) {
	s.left = append(s.left, player+"/"+actor+"/"+roomID)
	return s.delivery, s.leaveErr
}

type spectatedLobbyStub struct {
	reads int
	gone  bool
	room  any
	err   error
}

func (s *spectatedLobbyStub) find(_ context.Context, lobbyID string) (*runhost.WaitingRoom, error) {
	s.reads++
	if s.err != nil {
		return nil, s.err
	}
	if lobbyID != "lobby-1" || s.gone {
		return nil, nil
	}
	return &runhost.WaitingRoom{Spectation: runhost.Spectation{Kind: "normal", Name: "Waiting", StageID: "stage-00", Speed: 3,
		Actors: []runhost.ObservedActor{{ID: "lead", Name: "Lead", HP: 5, MaxHP: 10, Leader: true}}, Room: s.room}, AllowSpectators: true}, nil
}

func TestSpectateEntersConfinedRoomScene(t *testing.T) {
	pwHash, err := runhost.HashPassword("pw")
	if err != nil {
		t.Fatal(err)
	}
	f, store := newGatewayFixture(t), &gatewayNavigationStore{selection: playercontext.Selection{Destination: "quest"}}
	run := runhost.Spectation{RunID: "run-1", Kind: "normal", Name: "Quest", StageID: "stage-00", Round: 2, Speed: 3,
		Actors: []runhost.ObservedActor{
			{ID: "a", Name: "Ann", HP: 999, MaxHP: 1000, MP: 5, MaxMP: 10, Leader: true},
			{ID: "@m", Name: "スライム", HP: 1000, MaxHP: 1600, NPC: true, Enemy: true},
			{ID: "fallen", Name: "Fallen", MaxHP: 1000},
		},
		Choices: []runhost.OperationChoice{{Action: "whisper", Name: "ささやき", Kind: runhost.OperationWhisper}, {Action: "exit", Name: "にげる", Kind: runhost.OperationRoom}}}
	runs, lobbies := &spectatedRunStub{pwHash: pwHash, run: &run}, &spectatedLobbyStub{}
	rooms := runhost.SpectatedRooms{runs, runhost.WaitingRooms(lobbies.find)}
	parties, placeLog := &partyLobbyStub{}, &fakePlaceLog{byPlace: map[placelog.Place][]placelog.Entry{}}
	service := contexttest.NewService(f, f, timertest.NewMemoryService(), testNavigation(store,
		playercontext.SceneDefinition{ID: "town", Pageable: true},
		playercontext.SceneDefinition{ID: "quest", Parent: "town", SubjectKind: "party", Pageable: true,
			SubjectAvailable: func(context.Context, string, string) (bool, error) { return false, nil }},
		playercontext.SceneDefinition{ID: "spectate", Parent: "quest", SubjectKind: "room", Confined: true,
			ObserveSubject: playercontext.ObserveSpectatedRoom(rooms), AdmitSubject: rooms.AdmitSpectator},
	))
	h, err := NewTestHandler(f, f, &struct{ AdventureService }{}, navigationShopService{},
		WithNormalRuns(&runStub{t: t}), WithParty(parties), WithQuestStages(questStageStub{{ID: "stage-00", Name: "はじまりの森"}, {ID: "stage-15", Name: "鏡の世界"}}),
		WithDungeon(dungeonQuotaStub{&runStub{t: t}}), WithChallenge(challengeRunStub{ChallengeService: questTierStub{}, runs: &runStub{t: t}}),
		WithSpectating(rooms), WithPlayerContext(service), WithPlaceLog(placeLog))
	if err != nil {
		t.Fatal(err)
	}
	router := h.Router()
	spectate := func(body string) (int, map[string]json.RawMessage) {
		return gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"run_spectate","params":`+body+`}`, nil)
	}
	assertReads := func(wantRuns, wantLobbies int) {
		t.Helper()
		if runs.reads != wantRuns || lobbies.reads != wantLobbies {
			t.Fatalf("room reads: run=%d lobby=%d, want run=%d lobby=%d", runs.reads, lobbies.reads, wantRuns, wantLobbies)
		}
		runs.reads, lobbies.reads = 0, 0
	}
	refreshed := func(raw map[string]json.RawMessage) PlayerContextResponse {
		t.Helper()
		var obs PlayerContextResponse
		if err := json.Unmarshal(raw["context"], &obs); err != nil {
			t.Fatal(err)
		}
		return obs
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
		if status, raw := spectate(tc.body); status == 200 || !strings.Contains(string(raw["error"]), tc.code) || store.selection.Destination != "quest" {
			t.Fatalf("%s: %d %s %+v", tc.body, status, raw, store.selection)
		}
	}
	assertReads(0, 1)

	// The command confirms the observed room, then refreshes after saving.
	store.afterSave = func() {
		advanced := run
		advanced.Round++
		runs.run = &advanced
	}
	status, raw := spectate(`{"room_id":"run-1","password":"pw"}`)
	store.afterSave = nil
	if status != 200 || !strings.Contains(string(raw["result"]), "Questの見学を始めます。") {
		t.Fatalf("spectate: %d %s", status, raw)
	}
	if got := decodeSceneData[SpectateSceneData](t, refreshed(raw)); got.Run == nil || got.Run.Round != 3 || got.Lobby != nil {
		t.Fatalf("refresh did not see the updated run: %+v", got)
	}
	assertReads(2, 0)
	if runs.admissions != 5 {
		t.Fatalf("command admission checks: %d", runs.admissions)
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
	rawRun := decodeSceneData[map[string]json.RawMessage](t, obs)["run"]
	if strings.Contains(string(rawRun), `"self_vitality"`) || strings.Contains(string(rawRun), `"mp"`) || strings.Contains(string(rawRun), `"max_mp"`) ||
		data.Run.Actors[0].HP == nil || *data.Run.Actors[0].HP != 999 || data.Run.Actors[0].MaxHP != nil || data.Run.Actors[0].HPPercent != 99 ||
		data.Run.Actors[1].HP != nil || data.Run.Actors[1].MaxHP != nil || data.Run.Actors[1].HPPercent != 62 {
		t.Fatalf("spectator vitality: %s", rawRun)
	}
	assertReads(1, 0)
	if runs.viewer != "hero" || store.writes != 1 || placeLog.writes != 0 {
		t.Fatalf("observation viewer=%q or writes: selection=%d log=%d", runs.viewer, store.writes, placeLog.writes)
	}
	if status, _ := navigationGETForActor(t, router, "other"); status != 403 {
		t.Fatalf("unowned actor status = %d", status)
	}
	assertReads(0, 0)
	for _, tc := range []struct {
		name, kind, stageID, stageName, wantTitle string
		room                                      any
	}{
		{"normal_traveled", "normal", "stage-15", "鏡の世界", "鏡の世界 3階", adventure.StageObservation{StageName: "鏡の世界"}},
		{"dungeon", "dungeon", "native-map-1", "洞窟", "Quest", nil},
		{"challenge", "challenge", "novice", "Novice", "Quest", nil},
		{"pvp", "pvp", "stage-00", "", "Quest", nil},
		{"gvg", "gvg", "stage-00", "", "Quest", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runs.run.Kind, runs.run.StageID, runs.run.Room = tc.kind, tc.stageID, tc.room
			status, obs := navigationGET(t, router)
			if got := decodeSceneData[SpectateSceneData](t, obs); status != 200 || got.Run == nil || got.Run.StageID != tc.stageID || got.Run.StageName != tc.stageName || obs.Scene.Title != tc.wantTitle {
				t.Fatalf("stage name for %s: %d title=%q %+v", tc.name, status, obs.Scene.Title, got.Run)
			}
			if runs.reads != 1 || lobbies.reads != 0 {
				t.Fatalf("room reads: run=%d lobby=%d", runs.reads, lobbies.reads)
			}
			runs.reads = 0
		})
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
	// にげる asks the room first: a failure keeps the actor watching.
	for _, tc := range []struct {
		err  error
		want int
		code string
	}{
		{errors.New("store unavailable"), 500, ""},
		{errors.Join(runhost.ErrRecovery, runhost.ErrBusy), 500, ""}, // unknown commit
		{runhost.ErrCooldown, 409, "RUN_COOLDOWN"},
		{runhost.ErrBusy, 409, "ACTION_UNAVAILABLE"},
		{runhost.ErrConflict, 409, "ACTION_UNAVAILABLE"},
		{runhost.ErrForbidden, 403, "NAVIGATION_FORBIDDEN"},
	} {
		runs.leaveErr = tc.err
		status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"scene_back","params":{}}`, nil)
		if status != tc.want || store.selection.Destination != "spectate" || (tc.code != "" && !strings.Contains(string(raw["error"]), `"code":"`+tc.code+`"`)) {
			t.Fatalf("leave failed with %v: %d %s %+v", tc.err, status, raw, store.selection)
		}
	}
	runs.left, runs.leaveErr, runs.delivery = nil, nil, &runhost.DeliveryOutcome{ItemName: "シチュー", Paid: true}
	status, raw = gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"scene_back","params":{}}`, nil)
	if status != 200 || store.selection != (playercontext.Selection{Destination: "quest"}) || len(runs.left) != 1 || !strings.HasSuffix(runs.left[0], "/run-1") ||
		!strings.Contains(string(raw["result"]), `"destination":"quest"`) || !strings.Contains(string(raw["result"]), "シチュー") {
		t.Fatalf("scene_back: %d %s %+v left=%v", status, raw, store.selection, runs.left)
	}
	runs.delivery = nil
	runs.reads, lobbies.reads = 0, 0

	// A waiting lobby is watched until its run starts, talking in its own log,
	// which renews the lobby.
	logReads := len(placeLog.places)
	placeLog.err = errors.New("log unavailable")
	if status, raw := spectate(`{"room_id":"lobby-1"}`); status != 200 || !strings.Contains(string(raw["result"]), "Waitingの見学を始めます。") {
		t.Fatalf("lobby spectate: %d %s", status, raw)
	} else {
		assertLoopRefreshFailure(t, raw)
	}
	assertReads(2, 3)
	if len(placeLog.places)-logReads != 1 {
		t.Fatalf("waiting lobby entry read the log %d times", len(placeLog.places)-logReads)
	}
	placeLog.err = nil
	if status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"place_say","params":{"text":"watching"}}`, nil); status != 200 {
		t.Fatalf("lobby place_say: %d %s", status, raw)
	}
	lobbyLog := placelog.Place{Kind: placelog.KindQuestRoom, ID: "lobby-1"}
	if rows := placeLog.byPlace[lobbyLog]; len(rows) != 1 || rows[0].Text != "watching" || !slices.Contains(parties.calls, "renew/lobby-1/hero") {
		t.Fatalf("lobby talk: %+v %v", placeLog.byPlace, parties.calls)
	}
	runs.reads, lobbies.reads = 0, 0
	if _, obs = navigationGET(t, router); decodeSceneData[SpectateSceneData](t, obs).Lobby == nil || !offered(obs, "place_say") ||
		len(obs.Scene.PlaceLog) != 1 || obs.Scene.PlaceLog[0].Text != "watching" {
		t.Fatalf("lobby scene: %+v %v", obs.Scene, actionIDs(obs.AvailableActions))
	}
	assertReads(1, 1)
	for _, tc := range []struct {
		name      string
		room      any
		wantTitle string
	}{
		{"adventure", party.WaitingRoomHeader{Kind: "normal", StageName: "はじまりの森"}, "はじまりの森 0階"},
		{"challenge", party.WaitingRoomHeader{Kind: party.KindChallenge, StageName: "最弱逆襲"}, "最弱逆襲 Lv.0"},
		{"dungeon", party.WaitingRoomHeader{Kind: party.KindDungeon, StageName: "地下迷路", RoundLimit: 20}, "地下迷路 限界ターン 0/20"},
		{"fallback", nil, "Waiting"},
	} {
		t.Run("lobby_title/"+tc.name, func(t *testing.T) {
			lobbies.room = tc.room
			status, obs := navigationGET(t, router)
			if status != 200 || obs.Scene.Title != tc.wantTitle {
				t.Fatalf("waiting lobby title: %d %q, want %q", status, obs.Scene.Title, tc.wantTitle)
			}
			assertReads(1, 1)
		})
	}
	lobbies.room = nil
	runs.lobbyRun = &run
	if status, obs := navigationGET(t, router); status != 200 || obs.Scene.Title != "Quest" {
		t.Fatalf("started lobby: %d %+v", status, obs.Scene)
	}
	assertReads(1, 0)
	runs.lobbyRun, lobbies.gone = nil, true
	if status, obs := navigationGET(t, router); status != 200 || obs.Scene.Kind != "selection_unavailable" ||
		obs.Scene.Subject == nil || *obs.Scene.Subject != store.selection.Subject || offered(obs, "place_say") {
		t.Fatalf("disappeared lobby: %d %+v", status, obs.Scene)
	}
	assertReads(1, 1)
	runs.err = errors.New("runs unavailable")
	if status, _ := navigationGET(t, router); status != 500 {
		t.Fatalf("run read failure: %d", status)
	}
	assertReads(1, 0)
	runs.err, lobbies.err = nil, errors.New("lobbies unavailable")
	if status, _ := navigationGET(t, router); status != 500 {
		t.Fatalf("lobby read failure: %d", status)
	}
	assertReads(1, 1)
}
