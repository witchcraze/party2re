package http

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/boss"
	"github.com/witchcraze/party2re/internal/challenge"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/runhost"
)

type questStageStub []adventure.Stage

func (s questStageStub) AvailableStages(corecharacter.Character) []adventure.Stage { return s }
func (s questStageStub) FindByID(id string) (adventure.Stage, error) {
	for _, st := range s {
		if st.ID == id {
			return st, nil
		}
	}
	return adventure.Stage{}, adventure.ErrStageNotFound
}

type questRunStub struct {
	rooms []runhost.QuestRoom
	err   error
}

func (s questRunStub) ListQuestRooms(context.Context) ([]runhost.QuestRoom, error) {
	return s.rooms, s.err
}

type questPvPStub struct {
	PvPService
	rooms []pvp.RoomSummary
}

func (s questPvPStub) ListRooms(context.Context) ([]pvp.RoomSummary, error) { return s.rooms, nil }

type questGvGStub struct {
	GvGService
	rooms []gvg.RoomSummary
}

func (s questGvGStub) ListRooms(context.Context) ([]gvg.RoomSummary, error) { return s.rooms, nil }

func questRouter(t *testing.T, f *gatewayFixture, store *gatewayNavigationStore, lobbies *partyLobbyStub, opts ...Option) (*Handler, playercontext.Selection) {
	t.Helper()
	service := playercontext.NewService(f, f, timer.NewMemoryService(), playercontext.WithNavigation(store,
		playercontext.SceneDefinition{ID: "town", Pageable: true},
		playercontext.SceneDefinition{ID: "quest", Parent: "town", SubjectKind: "party", Pageable: true,
			SubjectAvailable: func(_ context.Context, _, target string) (bool, error) {
				return slices.ContainsFunc(lobbies.parties, func(p party.PartySummary) bool { return p.ID == target }), nil
			}},
	))
	opts = append([]Option{WithNormalRuns(&runStub{t: t}), WithParty(lobbies), WithQuestStages(questStageStub{{ID: "stage-00", Name: "はじまりの森"}}), WithPlayerContext(service)}, opts...)
	h, err := NewHandler(f, f, &struct{ AdventureService }{}, navigationShopService{}, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return h, playercontext.Selection{Destination: "quest"}
}

func TestQuestSceneListsLobbiesAndCreatesOrJoins(t *testing.T) {
	f, store := newGatewayFixture(t), &gatewayNavigationStore{}
	lobbies := &partyLobbyStub{parties: []party.PartySummary{
		{ID: "open", Name: "Open", LeaderName: "Lead", MemberNames: []string{"Lead", "Ally"}, CurrentMembers: 2, MaxMembers: 4, StageID: "stage-00", StageName: "はじまりの森", Speed: 3, Status: party.StatusRecruiting},
		{ID: "full", Name: "Full", LeaderName: "Solo", MemberNames: []string{"Solo"}, CurrentMembers: 1, MaxMembers: 1, StageID: "stage-00", Speed: 18, Status: party.StatusRecruiting},
	}}
	h, quest := questRouter(t, f, store, lobbies)
	router := h.Router()

	// The town no longer offers quest creation; 冒険に出る does.
	_, town := navigationGET(t, router)
	if slices.Contains(actionIDs(town.AvailableActions), "adventure_start") || !slices.ContainsFunc(decodeSceneData[TownSceneData](t, town).Destinations, func(d SceneDestination) bool { return d.ID == "quest" }) {
		t.Fatalf("town: %v", actionIDs(town.AvailableActions))
	}
	if status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"party_create","params":{"name":"Q","stage_id":"stage-00","speed":3,"max_members":4}}`, nil); status != 409 || len(lobbies.calls) != 0 {
		t.Fatalf("town create: %d %s", status, raw)
	}

	store.selection = quest
	status, obs := navigationGET(t, router)
	data := decodeSceneData[QuestSceneData](t, obs)
	if status != 200 || obs.Scene.LocationID != "quest" || len(data.Stages) != 1 || data.Stages[0].ID != "stage-00" || len(data.Parties) != 2 ||
		!slices.Equal(data.Parties[0].MemberNames, []string{"Lead", "Ally"}) || data.Parties[0].SelectParams != (playercontext.Subject{Kind: "party", ID: "open"}) {
		t.Fatalf("quest scene: %d %+v", status, data)
	}
	if got := actionIDs(obs.AvailableActions); !slices.Contains(got, "adventure_start") || !slices.Contains(got, "party_create") || slices.Contains(got, "party_join") {
		t.Fatalf("quest choices: %v", got)
	}
	if status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"party_create","params":{"name":"Q","stage_id":"stage-00","speed":3,"max_members":2,"need_join":"hp_100_o","password":"pw"}}`, nil); status != 200 || !slices.Equal(lobbies.calls, []string{"create/hero/Q/stage-00/3/2/hp_100_o/pw"}) {
		t.Fatalf("create: %d %s %v", status, raw, lobbies.calls)
	}
	// 見学可 is checked by default (quest.cgi:357).
	lobbies.calls = nil
	if status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"party_create","params":{"name":"Q","stage_id":"stage-00","speed":3,"max_members":2,"allow_spectators":false}}`, nil); status != 200 || !slices.Equal(lobbies.calls, []string{"create/hero/Q/stage-00/3/2///no-visitors"}) {
		t.Fatalf("closed create: %d %s %v", status, raw, lobbies.calls)
	}

	// Selecting a lobby is not joining; party_join is bound to the selection.
	lobbies.calls = nil
	store.selection = playercontext.Selection{Destination: "quest", Subject: playercontext.Subject{Kind: "party", ID: "open"}}
	status, obs = navigationGET(t, router)
	selected := decodeSceneData[QuestSelectedSceneData](t, obs)
	join := slices.IndexFunc(obs.AvailableActions, func(a ContextAction) bool { return a.Action == "party_join" })
	if status != 200 || obs.Scene.Title != "Open" || selected.JoinParams.PartyID != "open" || join < 0 || obs.AvailableActions[join].ParamsTemplate["party_id"] != "open" || len(lobbies.calls) != 0 {
		t.Fatalf("selected: %d %+v", status, obs)
	}
	if status, _ := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"party_join","params":{"party_id":"full"}}`, nil); status == 200 || len(lobbies.calls) != 0 {
		t.Fatalf("unbound join accepted: %d", status)
	}
	if status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"party_join","params":{"party_id":"open","password":"pw"}}`, nil); status != 200 || !slices.Equal(lobbies.calls, []string{"join/open/hero/pw"}) {
		t.Fatalf("join: %d %s %v", status, raw, lobbies.calls)
	}

	// A full lobby is listed but not joinable (quest.cgi:159–163).
	store.selection = playercontext.Selection{Destination: "quest", Subject: playercontext.Subject{Kind: "party", ID: "full"}}
	if _, obs = navigationGET(t, router); slices.Contains(actionIDs(obs.AvailableActions), "party_join") {
		t.Fatalf("full lobby offered join: %v", actionIDs(obs.AvailableActions))
	}
}

type questTierStub struct {
	ChallengeService
	gotJobLevel *int
	available   []challenge.ChallengeTier
}

func (questTierStub) ListTiers() []challenge.ChallengeTier {
	return []challenge.ChallengeTier{{ID: "novice", Name: "Novice"}}
}

func (s questTierStub) AvailableTiers(jobLevel int) []challenge.ChallengeTier {
	if s.gotJobLevel != nil {
		*s.gotJobLevel = jobLevel
	}
	if s.available != nil {
		return s.available
	}
	return s.ListTiers()
}

// The ＠チャレンジ form (quest.cgi:418–429) creates a stage-fixed Challenge
// room; the stage, not the client, sets its cap and join condition.
func TestQuestSceneCreatesChallengeRooms(t *testing.T) {
	f, store := newGatewayFixture(t), &gatewayNavigationStore{}
	f.char.JobLevel = 4
	lobbies := &partyLobbyStub{}
	gotJobLevel := -1
	tiers := []challenge.ChallengeTier{{ID: "0", Name: "最弱逆襲"}, {ID: "1", Name: "怒羊牧場"}}
	h, quest := questRouter(t, f, store, lobbies, WithChallenge(questTierStub{gotJobLevel: &gotJobLevel, available: tiers}))
	router := h.Router()
	store.selection = quest
	status, obs := navigationGET(t, router)
	data := decodeSceneData[QuestSceneData](t, obs)
	wantStages := []QuestStage{{ID: "0", Name: "最弱逆襲"}, {ID: "1", Name: "怒羊牧場"}}
	if status != 200 || gotJobLevel != 4 || !slices.Equal(data.ChallengeStages, wantStages) || !slices.Contains(actionIDs(obs.AvailableActions), "challenge_create") || !slices.Contains(actionIDs(obs.AvailableActions), "challenge_start") {
		t.Fatalf("quest scene: %d job=%d %+v %v", status, gotJobLevel, data.ChallengeStages, actionIDs(obs.AvailableActions))
	}
	if status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"challenge_create","params":{"name":"T","stage_id":"3","speed":18,"password":"pw"}}`, nil); status != 200 || !slices.Equal(lobbies.calls, []string{"create/hero/T/3/18/0//pw/challenge"}) {
		t.Fatalf("create: %d %s %v", status, raw, lobbies.calls)
	}
	lobbies.err = challenge.ErrPendingLevelUp
	if status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"challenge_create","params":{"name":"T","stage_id":"3","speed":3}}`, nil); status != 422 || !strings.Contains(string(raw["error"]), "挑戦することはできません") {
		t.Fatalf("stocked level-up: %d %s", status, raw)
	}
	store.selection.Subject = playercontext.Subject{Kind: "party", ID: "open"}
	lobbies.parties = []party.PartySummary{{ID: "open", Kind: party.KindChallenge, CurrentMembers: 1, MaxMembers: 2, Status: party.StatusRecruiting}}
	if status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"party_join","params":{"party_id":"open"}}`, nil); status != 422 || !strings.Contains(string(raw["error"]), "参加することはできません") {
		t.Fatalf("joiner stocked level-up: %d %s", status, raw)
	}
}

// Legacy lists every room under $questdir (quest.cgi:80–170) with its type's
// facts: stage, Dungeon map, Challenge stage, PvP bet or the GvG marker
// (quest.cgi:117–126). Entry to runs and PvP/GvG rooms is not a Gateway
// command, so the scene offers none.
func TestQuestSceneListsRunsAndPvPGvGRooms(t *testing.T) {
	f, store := newGatewayFixture(t), &gatewayNavigationStore{}
	lobbies := &partyLobbyStub{parties: []party.PartySummary{{ID: "open", Name: "Open", CurrentMembers: 1, MaxMembers: 4, Status: party.StatusRecruiting}}}
	run := runhost.QuestRoom{Name: "Run", Speed: 3, StageID: "stage-00", Round: 2, LeaderName: "Lead", MemberNames: []string{"Lead", "Ally"}, MaxMembers: 4}
	arena := pvp.RoomSummary{ID: "arena", Name: "Arena", LeaderName: "Duel", MemberNames: []string{"Duel"}, CurrentMembers: 1, MaxMembers: 8, Bet: 10, NeedJoin: "joblv_3_u", Status: pvp.StatusRecruiting}
	guildBattle := gvg.RoomSummary{ID: "gvg", Name: "Siege", LeaderName: "Guild", MemberNames: []string{"Guild"}, CurrentMembers: 1, MaxMembers: 8, Status: gvg.StatusRecruiting}
	dungeonRun := runhost.QuestRoom{Name: "Cave", StageID: "native-map-1", Round: 1, LeaderName: "Delve", MemberNames: []string{"Delve"}, MaxMembers: 4}
	challengeRun := runhost.QuestRoom{Name: "Trial", StageID: "0", Round: 1, LeaderName: "Try", MemberNames: []string{"Try"}, MaxMembers: 2}
	pvpRun := runhost.QuestRoom{Name: "Duel", StageID: "0", Round: 1, LeaderName: "Red", MemberNames: []string{"Red", "Blue"}, MaxMembers: 2, NeedJoin: "joblv_3_u", Bet: 500}
	gvgRun := runhost.QuestRoom{Name: "War", StageID: "0", Round: 1, LeaderName: "Lord", MemberNames: []string{"Lord", "Foe"}, MaxMembers: 8}
	names := func(m map[string]string) func(string) string { return func(id string) string { return m[id] } }
	h, quest := questRouter(t, f, store, lobbies, WithQuestRuns(
		QuestRunKind{Kind: "normal", Runs: questRunStub{rooms: []runhost.QuestRoom{run, {Name: "Gone", StageID: "removed"}}}, StageName: names(map[string]string{"stage-00": "はじまりの森"})},
		QuestRunKind{Kind: "dungeon", Runs: questRunStub{rooms: []runhost.QuestRoom{dungeonRun}}, StageName: names(map[string]string{"native-map-1": "洞窟"})},
		QuestRunKind{Kind: "challenge", Runs: questRunStub{rooms: []runhost.QuestRoom{challengeRun}}, StageName: names(map[string]string{"0": "最弱逆襲"})},
		QuestRunKind{Kind: "pvp", Runs: questRunStub{rooms: []runhost.QuestRoom{pvpRun}}},
		QuestRunKind{Kind: "gvg", Runs: questRunStub{rooms: []runhost.QuestRoom{gvgRun}}},
	), WithPvP(questPvPStub{rooms: []pvp.RoomSummary{arena}}), WithGvG(questGvGStub{rooms: []gvg.RoomSummary{guildBattle}}))
	store.selection = quest
	status, obs := navigationGET(t, h.Router())
	data := decodeSceneData[QuestSceneData](t, obs)
	wantRuns := []QuestRun{
		{QuestRoom: run, Kind: "normal", StageName: "はじまりの森"}, {QuestRoom: runhost.QuestRoom{Name: "Gone", StageID: "removed"}, Kind: "normal"},
		{QuestRoom: dungeonRun, Kind: "dungeon", StageName: "洞窟"}, {QuestRoom: challengeRun, Kind: "challenge", StageName: "最弱逆襲"},
		{QuestRoom: pvpRun, Kind: "pvp"}, {QuestRoom: gvgRun, Kind: "gvg"},
	}
	if status != 200 || !reflect.DeepEqual(data.Runs, wantRuns) || !reflect.DeepEqual(data.Arenas, []pvp.RoomSummary{arena}) || !reflect.DeepEqual(data.GuildBattles, []gvg.RoomSummary{guildBattle}) {
		t.Fatalf("rooms: %d %+v", status, data)
	}
	if got := actionIDs(obs.AvailableActions); slices.ContainsFunc(got, func(id string) bool {
		return strings.HasPrefix(id, "pvp_") || strings.HasPrefix(id, "gvg_") || id == "run_operation"
	}) {
		t.Fatalf("room entry offered: %v", got)
	}

	// Only Party lobbies page; later pages repeat no other room.
	store.selection = playercontext.Selection{Destination: "quest", Offset: 1, Limit: 20}
	if status, obs = navigationGET(t, h.Router()); status != 200 || len(decodeSceneData[QuestSceneData](t, obs).Runs) != 0 {
		t.Fatalf("second page repeated runs: %d %+v", status, obs)
	}

	// A failed room source fails the scene instead of omitting its rows.
	failing, quest := questRouter(t, f, store, lobbies, WithQuestRuns(QuestRunKind{Kind: "pvp", Runs: questRunStub{err: errors.New("runs unavailable")}}))
	store.selection = quest
	if status, _ := navigationGET(t, failing.Router()); status == 200 {
		t.Fatal("scene hid a failed run listing")
	}
}

func TestQuestCreateJoinRejections(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		err        error
		status     int
	}{
		{"missing max members", `{"action":"party_create","params":{"name":"Q","stage_id":"stage-00","speed":3}}`, nil, 400},
		{"min/max level gone", `{"action":"party_create","params":{"name":"Q","stage_id":"stage-00","speed":3,"max_members":4,"min_level":5}}`, nil, 400},
		{"bad speed", `{"action":"party_create","params":{"name":"Q","stage_id":"stage-00","speed":7,"max_members":4}}`, party.ErrInvalidSpeed, 400},
		{"stage gate", `{"action":"party_create","params":{"name":"Q","stage_id":"stage-09","speed":3,"max_members":4}}`, adventure.ErrJobLevelRequirementNotMet, 422},
		{"already in party", `{"action":"party_create","params":{"name":"Q","stage_id":"stage-00","speed":3,"max_members":4}}`, party.ErrAlreadyInParty, 409},
		{"daily once", `{"action":"party_create","params":{"name":"Q","stage_id":"stage-26","speed":3,"max_members":4}}`, party.ErrDailyOnceAlreadyUsed, 422},
		{"challenge extra field", `{"action":"challenge_create","params":{"name":"T","stage_id":"3","speed":3,"max_members":4}}`, nil, 400},
		{"challenge job level", `{"action":"challenge_create","params":{"name":"T","stage_id":"3","speed":3}}`, challenge.ErrJobLevelTooLow, 422},
		{"challenge level limit", `{"action":"challenge_create","params":{"name":"T","stage_id":"3","speed":3}}`, challenge.ErrLevelTooHigh, 422},
		{"challenge unknown stage", `{"action":"challenge_create","params":{"name":"T","stage_id":"9","speed":3}}`, party.ErrStageNotFound, 400},
		{"full", `{"action":"party_join","params":{"party_id":"open"}}`, party.ErrPartyFull, 409},
		{"password", `{"action":"party_join","params":{"party_id":"open","password":"x"}}`, party.ErrInvalidPassword, 403},
		{"condition", `{"action":"party_join","params":{"party_id":"open"}}`, party.ErrNeedJoinNotMet, 422},
		{"started", `{"action":"party_join","params":{"party_id":"open"}}`, party.ErrPartyNotRecruiting, 409},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, store := newGatewayFixture(t), &gatewayNavigationStore{}
			lobbies := &partyLobbyStub{err: tc.err, parties: []party.PartySummary{{ID: "open", Name: "Open", CurrentMembers: 1, MaxMembers: 4, Status: party.StatusRecruiting}}}
			h, quest := questRouter(t, f, store, lobbies)
			store.selection = quest
			if strings.Contains(tc.body, `"party_join"`) {
				store.selection.Subject = playercontext.Subject{Kind: "party", ID: "open"}
			}
			status, raw := gatewayRequest(t, h.Router(), "hero", "session", "application/json", tc.body, nil)
			if status != tc.status || (tc.err != nil) != (len(lobbies.calls) == 1) {
				t.Fatalf("status %d calls %v %s", status, lobbies.calls, raw)
			}
		})
	}
}

type sealingRoomStub struct {
	rooms []boss.QuestRoom
	err   error
	joins []string
}

func (s *sealingRoomStub) Join(_ context.Context, player, actor, runID, key string) (runhost.Receipt, error) {
	s.joins = append(s.joins, runID+"/"+key)
	if s.err != nil {
		return runhost.Receipt{}, s.err
	}
	return runhost.Receipt{Command: runhost.Command{PlayerID: player, ActorID: actor, RunID: runID, ID: key, Action: "join"}, Version: 2, Round: 1}, nil
}

func (s *sealingRoomStub) QuestRooms(context.Context) ([]boss.QuestRoom, error) { return s.rooms, nil }

// quest.cgi:149–153: an open sealing room offers ＠さんか, a full or sealed
// one ＠けんがく; sealing_join is offered only while some room is joinable.
func TestQuestSceneListsSealingRooms(t *testing.T) {
	f, store := newGatewayFixture(t), &gatewayNavigationStore{}
	open := boss.QuestRoom{QuestRoom: runhost.QuestRoom{RoomID: "open", Name: "@A@", Round: 1, MemberNames: []string{}, MaxMembers: 6, AllowSpectators: true}, Joinable: true}
	full := boss.QuestRoom{QuestRoom: runhost.QuestRoom{RoomID: "full", Name: "@B@", Round: 1, MemberNames: []string{"x", "y"}, MaxMembers: 2, AllowSpectators: true}}
	rooms := &sealingRoomStub{rooms: []boss.QuestRoom{open, full}}
	h, quest := questRouter(t, f, store, &partyLobbyStub{}, WithRunHosts(&runStub{t: t}), WithSealingRooms(rooms))
	store.selection = quest
	status, obs := navigationGET(t, h.Router())
	data := decodeSceneData[QuestSceneData](t, obs)
	want := []QuestSealingRoom{{QuestRoom: open.QuestRoom, JoinParams: &QuestSealingJoinParams{RunID: "open"}}, {QuestRoom: full.QuestRoom, SpectateParams: &QuestSpectateParams{RoomID: "full"}}}
	if status != 200 || !reflect.DeepEqual(data.SealingRooms, want) || !slices.Contains(actionIDs(obs.AvailableActions), "sealing_join") {
		t.Fatalf("sealing rows: %d %+v %v", status, data.SealingRooms, actionIDs(obs.AvailableActions))
	}
	if status, raw := gatewayRequest(t, h.Router(), "hero", "session", "application/json", `{"action":"sealing_join","params":{"run_id":"open","command_id":"j"}}`, nil); status != 200 || !slices.Equal(rooms.joins, []string{"open/j"}) || strings.Contains(string(raw["result"]), "inspections") {
		t.Fatalf("join: %d %s %v", status, raw, rooms.joins)
	}

	rooms.rooms = []boss.QuestRoom{full}
	if _, obs = navigationGET(t, h.Router()); slices.Contains(actionIDs(obs.AvailableActions), "sealing_join") {
		t.Fatalf("no joinable room still offers sealing_join: %v", actionIDs(obs.AvailableActions))
	}
	rooms.rooms = []boss.QuestRoom{open}
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{boss.ErrSealed, 422, "クエスト途中から参加することはできません"},
		{boss.ErrNeedJoinNotMet, 422, "参加条件を満たしていません"},
		{runhost.ErrRoomFull, 422, "RUN_ROSTER_INVALID"},
		{runhost.ErrNotFound, 404, "RUN_NOT_FOUND"},
	} {
		rooms.err = tc.err
		if status, raw := gatewayRequest(t, h.Router(), "hero", "session", "application/json", `{"action":"sealing_join","params":{"run_id":"open","command_id":"k"}}`, nil); status != tc.status || !strings.Contains(string(raw["error"]), tc.code) {
			t.Fatalf("%v: %d %s", tc.err, status, raw)
		}
	}
}
