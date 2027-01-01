package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/boss"
	"github.com/witchcraze/party2re/internal/challenge"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil/contexttest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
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

type questPvPStub struct {
	PvPService
	rooms         []pvp.RoomSummary
	calls         []string
	err           error
	alreadyJoined bool
}

func (s *questPvPStub) ListRooms(context.Context) ([]pvp.RoomSummary, error) { return s.rooms, nil }

func (s *questPvPStub) CreateRoom(_ context.Context, leader string, r pvp.CreateRoomRequest) (pvp.RoomDetail, error) {
	s.calls = append(s.calls, fmt.Sprintf("create/%s/%s/%s/%d/%d/%d/%d/%d/%s/%t", leader, r.Name, r.Password, r.Speed, r.Stage, r.MaxMembers, r.TargetWins, r.Bet, r.NeedJoin, r.AllowSpectators))
	room := pvp.ColosseumRoom{ID: "new", Name: r.Name, Stage: r.Stage, Speed: r.Speed, MaxMembers: r.MaxMembers, Bet: r.Bet}
	if r.Password != "" {
		room.PasswordHash = "verifier"
	}
	return pvp.RoomDetail{Room: room}, s.err
}

func (s *questPvPStub) JoinRoom(_ context.Context, actor, room, password string) (pvp.RoomDetail, error) {
	s.calls = append(s.calls, "join/"+actor+"/"+room+"/"+password)
	detail := pvp.RoomDetail{Room: pvp.ColosseumRoom{ID: room, Name: "Arena", Bet: 50, PasswordHash: "verifier"}}
	if !s.alreadyJoined {
		detail.JoinBetPaid = detail.Room.Bet
	}
	return detail, s.err
}

type questGvGStub struct {
	GvGService
	rooms []gvg.RoomSummary
	calls []string
	err   error
}

func (s *questGvGStub) ListRooms(context.Context) ([]gvg.RoomSummary, error) { return s.rooms, nil }

func (s *questGvGStub) CreateRoom(_ context.Context, leader string, r gvg.CreateRoomRequest) (gvg.RoomDetail, error) {
	s.calls = append(s.calls, fmt.Sprintf("create/%s/%s/%s/%d/%d/%d/%d/%s/%t", leader, r.Name, r.Password, r.Speed, r.Stage, r.MaxMembers, r.TargetWins, r.NeedJoin, r.AllowSpectators))
	room := gvg.GvGRoom{ID: "new", Name: r.Name, Stage: r.Stage, Speed: r.Speed, MaxMembers: r.MaxMembers}
	if r.Password != "" {
		room.PasswordHash = "verifier"
	}
	return gvg.RoomDetail{Room: room}, s.err
}

func (s *questGvGStub) JoinRoom(_ context.Context, actor, room, password string) (gvg.RoomDetail, error) {
	s.calls = append(s.calls, "join/"+actor+"/"+room+"/"+password)
	return gvg.RoomDetail{Room: gvg.GvGRoom{ID: room, Name: "War", PasswordHash: "verifier"}}, s.err
}

type questGuildStub struct {
	GuildService
	err error
}

func (s questGuildStub) GetByCharacter(context.Context, string) (guild.Guild, guild.Member, error) {
	return guild.Guild{ID: "g1"}, guild.Member{}, s.err
}

func questRouter(t *testing.T, f *gatewayFixture, store *gatewayNavigationStore, lobbies PartyService, opts ...Option) (*Handler, playercontext.Selection) {
	t.Helper()
	service := contexttest.NewService(f, timertest.NewMemoryService(), testNavigation(store,
		playercontext.SceneDefinition{ID: "town", Pageable: true},
		playercontext.SceneDefinition{ID: "quest", Parent: "town", SubjectKind: "party", Pageable: true,
			SubjectAvailable: func(ctx context.Context, _, target string) (bool, error) {
				_, err := lobbies.GetPartySummary(ctx, target)
				if errors.Is(err, party.ErrNotFound) {
					return false, nil
				}
				return err == nil, err
			}},
	))
	opts = append([]Option{WithNormalRuns(&runStub{t: t}), WithParty(lobbies), WithQuestStages(questStageStub{{ID: "stage-00", Name: "はじまりの森"}, {ID: "stage-15", Name: "鏡の世界"}}), WithPlayerContext(service)}, opts...)
	h, err := NewTestHandler(f, f, &struct{ AdventureService }{}, navigationShopService{}, opts...)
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
	h, quest := questRouter(t, f, store, lobbies, WithNormalRuns(&runStub{t: t, modes: []string{"try", "hard"}}))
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
	if status != 200 || obs.Scene.LocationID != "quest" || len(data.Stages) != 2 || data.Stages[0].ID != "stage-00" || len(data.Parties) != 2 ||
		!slices.Equal(data.Parties[0].MemberNames, []string{"Lead", "Ally"}) || data.Parties[0].SelectParams == nil || *data.Parties[0].SelectParams != (playercontext.Subject{Kind: "party", ID: "open"}) || data.Parties[1].SelectParams != nil {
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

	// The form offers the unlocked modes and submits the chosen one (quest.cgi:311–316,356).
	if !slices.Equal(data.Modes, []string{"normal", "try", "hard"}) {
		t.Fatalf("offered modes: %v", data.Modes)
	}
	lobbies.calls = nil
	if status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"party_create","params":{"name":"Q","stage_id":"stage-00","speed":3,"max_members":2,"mode":"hard"}}`, nil); status != 200 || !slices.Equal(lobbies.calls, []string{"create/hero/Q/stage-00/3/2///hard"}) {
		t.Fatalf("mode create: %d %s %v", status, raw, lobbies.calls)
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

func (questTierStub) ListQuestRooms(context.Context) ([]runhost.QuestRoom, error) { return nil, nil }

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
// The quest list names what sleep must cure, which the original said only when
// the command was sent (quest.cgi check_create_quest).
func TestQuestSceneSaysWhatKeepsTheCharacterHome(t *testing.T) {
	for _, tc := range []struct {
		name      string
		hp, tired int
		want      string
	}{{"ready", 1, 99, ""}, {"dead", 0, 0, "dead"}, {"exhausted", 1, 100, "fatigue"}, {"both", 0, 100, "fatigue"}} {
		t.Run(tc.name, func(t *testing.T) {
			f, store := newGatewayFixture(t), &gatewayNavigationStore{}
			h, quest := questRouter(t, f, store, &partyLobbyStub{})
			store.selection = quest
			f.char.Stats.HP, f.char.Tired = tc.hp, tc.tired
			status, obs := navigationGET(t, h.Router())
			verb := ""
			if tc.want != "" {
				verb = "パーティー"
			}
			if want := (SceneActionSupport{Action: "adventure_start", EntryEligible: tc.want == "", BlockedBy: tc.want, Verb: verb}); status != 200 || !slices.Contains(obs.Scene.Support.Actions, want) {
				t.Fatalf("support: %d %+v, want %+v", status, obs.Scene.Support.Actions, want)
			}
			for _, a := range obs.Scene.Support.Actions {
				if a.Action == "scene_back" && a.BlockedBy != "" {
					t.Fatalf("leaving is blocked: %+v", a)
				}
			}
		})
	}
}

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
	if status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"challenge_create","params":{"name":"T","stage_id":"3","speed":3}}`, nil); status != 422 || !strings.Contains(string(raw["error"]), "take a challenge while a level-up is pending") {
		t.Fatalf("stocked level-up: %d %s", status, raw)
	}
	lobbies.parties = []party.PartySummary{{ID: "open", Kind: party.KindChallenge, MemberNames: []string{"Lead"}, CurrentMembers: 1, MaxMembers: 2, Status: party.StatusRecruiting}}
	status, obs = navigationGET(t, router)
	rows := decodeSceneData[QuestSceneData](t, obs).Parties
	if status != 200 || len(rows) != 1 || rows[0].Kind != party.KindChallenge {
		t.Fatalf("challenge row: %d %+v", status, rows)
	}
	store.selection.Subject = playercontext.Subject{Kind: "party", ID: "open"}
	if status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"party_join","params":{"party_id":"open"}}`, nil); status != 422 || !strings.Contains(string(raw["error"]), "join while a level-up is pending") {
		t.Fatalf("joiner stocked level-up: %d %s", status, raw)
	}
}

func TestQuestPartyEntryPlaceLog(t *testing.T) {
	for _, tc := range []struct{ action, params, want string }{
		{"party_create", `{"name":"Q","stage_id":"stage-00","speed":3,"max_members":2,"password":"secret"}`, "＠パーティー>PublicRoom＠冒険場所>PublicStage＠参加人数>2人＠さくさく＠合言葉>必要"},
		{"dungeon_create", `{"name":"Q","stage_id":"native-map-16","speed":18,"max_members":2,"password":"secret"}`, "＠ダンジョン>PublicRoom＠冒険場所>PublicStage＠参加人数>2人＠まったり＠合言葉>必要"},
		{"challenge_create", `{"name":"Q","stage_id":"0","speed":25,"password":"secret"}`, "＠チャレンジ>PublicRoom＠冒険場所>PublicStage＠参加人数>2人＠じっくり＠合言葉>必要"},
		{"party_join", `{"party_id":"open","password":"secret"}`, "＠さんか>PublicRoom"},
	} {
		t.Run(tc.action, func(t *testing.T) {
			f, store := newGatewayFixture(t), &gatewayNavigationStore{}
			f.char.JobLevel = 1
			lobbies := &partyLobbyStub{parties: []party.PartySummary{{ID: "open", Name: "PublicRoom", MemberNames: []string{"Lead"}, CurrentMembers: 1, MaxMembers: 2}}}
			log := &fakePlaceLog{byPlace: map[placelog.Place][]placelog.Entry{}}
			h, quest := questRouter(t, f, store, lobbies, WithDungeon(dungeonQuotaStub{&runStub{t: t}}), WithPlaceLog(log))
			store.selection = quest
			speed := map[string]int{"party_create": 3, "dungeon_create": 18, "challenge_create": 25}[tc.action]
			lobbies.created = party.PartyDetail{Party: party.Party{ID: "new", Name: "PublicRoom", Speed: speed, MaxMembers: 2, PasswordHash: "verifier"},
				Members: []party.Member{}, StageName: "PublicStage"}
			if tc.action == "party_join" {
				store.selection.Subject = playercontext.Subject{Kind: "party", ID: "open"}
			}
			body := fmt.Sprintf(`{"action":%q,"params":%s}`, tc.action, tc.params)
			if status, raw := gatewayRequest(t, h.Router(), "hero", "session", "application/json", body, nil); status != 200 || strings.Contains(string(raw["result"]), "verifier") {
				t.Fatalf("status %d, result %s", status, raw)
			}
			assertQuestLogRow(t, log, f, tc.want)
		})
	}
}

func assertQuestLogRow(t *testing.T, log *fakePlaceLog, f *gatewayFixture, want string) {
	t.Helper()
	rows := log.byPlace[placelog.QuestLobbyPlace]
	if len(rows) != 1 || rows[0].Text != want || rows[0].SpeakerKind != placelog.SpeakerCharacter ||
		rows[0].SpeakerCharacterID != f.char.ID || rows[0].Name != f.char.Name || rows[0].Color != f.char.Color || rows[0].RecipientCharacterID != "" || log.writes != 1 {
		t.Fatalf("quest log = %+v, want public actor row %q", log.byPlace, want)
	}
}

// Legacy lists every room under $questdir (quest.cgi:80–170) with its type's
// facts: stage, Dungeon map, Challenge stage, PvP bet or the GvG marker
// (quest.cgi:117–126). Runs in progress take no entry command.
func TestQuestSceneListsRunsAndPvPGvGRooms(t *testing.T) {
	f, store := newGatewayFixture(t), &gatewayNavigationStore{}
	lobbies := &partyLobbyStub{parties: []party.PartySummary{{ID: "open", Name: "Open", MemberNames: []string{"Lead"}, CurrentMembers: 1, MaxMembers: 4, Status: party.StatusRecruiting}}}
	run := runhost.QuestRoom{Name: "Run", Speed: 3, StageID: "stage-00", Round: 2, LeaderName: "Lead", MemberNames: []string{"Lead", "Ally"}, MaxMembers: 4}
	traveledRun := runhost.QuestRoom{Name: "Mirror", Speed: 3, StageID: "stage-15", Round: 1, LeaderName: "Lead", MemberNames: []string{"Lead"}, MaxMembers: 1}
	arena := pvp.RoomSummary{ID: "arena", Name: "Arena", LeaderName: "Duel", MemberNames: []string{"Duel"}, CurrentMembers: 1, MaxMembers: 8, Bet: 10, NeedJoin: "joblv_3_u", Status: pvp.StatusRecruiting}
	guildBattle := gvg.RoomSummary{ID: "gvg", Name: "Siege", LeaderName: "Guild", MemberNames: []string{"Guild"}, CurrentMembers: 1, MaxMembers: 8, Status: gvg.StatusRecruiting}
	dungeonRun := runhost.QuestRoom{Name: "Cave", StageID: "native-map-1", Round: 1, LeaderName: "Delve", MemberNames: []string{"Delve"}, MaxMembers: 4}
	challengeRun := runhost.QuestRoom{Name: "Trial", StageID: "novice", Round: 1, LeaderName: "Try", MemberNames: []string{"Try"}, MaxMembers: 2}
	pvpRun := runhost.QuestRoom{Name: "Duel", StageID: "0", Round: 1, LeaderName: "Red", MemberNames: []string{"Red", "Blue"}, MaxMembers: 2, NeedJoin: "joblv_3_u", Bet: 500}
	gvgRun := runhost.QuestRoom{Name: "War", StageID: "0", Round: 1, LeaderName: "Lord", MemberNames: []string{"Lord", "Foe"}, MaxMembers: 8}
	removedStageRun := runhost.QuestRoom{Name: "Gone", StageID: "removed", MemberNames: []string{"Lead"}}
	h, quest := questRouter(t, f, store, lobbies,
		WithNormalRuns(&runStub{t: t, rooms: []runhost.QuestRoom{run, traveledRun, removedStageRun}}),
		WithDungeon(dungeonQuotaStub{&runStub{t: t, rooms: []runhost.QuestRoom{dungeonRun}}}),
		WithChallenge(challengeRunStub{ChallengeService: questTierStub{}, runs: &runStub{t: t, rooms: []runhost.QuestRoom{challengeRun}}}),
		WithPvPRuns(&runStub{t: t, rooms: []runhost.QuestRoom{pvpRun}}), WithGvGRuns(&runStub{t: t, rooms: []runhost.QuestRoom{gvgRun}}),
		WithPvP(&questPvPStub{rooms: []pvp.RoomSummary{arena}}), WithGvG(&questGvGStub{rooms: []gvg.RoomSummary{guildBattle}}))
	store.selection = quest
	status, obs := navigationGET(t, h.Router())
	data := decodeSceneData[QuestSceneData](t, obs)
	wantRuns := []QuestRun{
		{QuestRoom: run, Kind: "normal", StageName: "はじまりの森"}, {QuestRoom: traveledRun, Kind: "normal", StageName: "鏡の世界"}, {QuestRoom: removedStageRun, Kind: "normal"},
		{QuestRoom: dungeonRun, Kind: "dungeon", StageName: "洞窟"}, {QuestRoom: challengeRun, Kind: "challenge", StageName: "Novice"},
		{QuestRoom: pvpRun, Kind: "pvp"}, {QuestRoom: gvgRun, Kind: "gvg"},
	}
	if status != 200 || !reflect.DeepEqual(data.Runs, wantRuns) || !reflect.DeepEqual(data.Arenas, []QuestArena{{RoomSummary: arena, JoinParams: &QuestRoomParams{RoomID: "arena"}}}) || !reflect.DeepEqual(data.GuildBattles, []QuestGuildBattle{{RoomSummary: guildBattle, JoinParams: &QuestRoomParams{RoomID: "gvg"}}}) {
		t.Fatalf("rooms: %d %+v", status, data)
	}
	if got := actionIDs(obs.AvailableActions); slices.Contains(got, "run_operation") || !slices.Contains(got, "pvp_join") || !slices.Contains(got, "gvg_join") {
		t.Fatalf("room entry choices: %v", got)
	}

	// Only Party lobbies page; later pages repeat no other room.
	store.selection = playercontext.Selection{Destination: "quest", Offset: 1, Limit: 20}
	if status, obs = navigationGET(t, h.Router()); status != 200 || len(decodeSceneData[QuestSceneData](t, obs).Runs) != 0 {
		t.Fatalf("second page repeated runs: %d %+v", status, obs)
	}

	// A failed room source fails the scene instead of omitting its rows.
	failing, quest := questRouter(t, f, store, lobbies, WithPvPRuns(&runStub{t: t, roomsErr: errors.New("runs unavailable")}))
	store.selection = quest
	if status, _ := navigationGET(t, failing.Router()); status == 200 {
		t.Fatal("scene hid a failed run listing")
	}
}

// ＠とうぎじょう and ＠ギルドバトル create rooms and ＠さんか joins them from the
// quest list (quest.cgi:432–467,897–1080). Only guild members see the GvG form
// (quest.cgi:449); joining is offered while the list has a room.
func TestQuestScenePvPGvGEntry(t *testing.T) {
	f, store := newGatewayFixture(t), &gatewayNavigationStore{}
	arenas, battles := &questPvPStub{}, &questGvGStub{}
	guilds := questGuildStub{err: guild.ErrCharacterNotInGuild}
	log := &fakePlaceLog{byPlace: map[placelog.Place][]placelog.Entry{}}
	h, quest := questRouter(t, f, store, &partyLobbyStub{}, WithPvP(arenas), WithGvG(battles), WithGuild(&guilds), WithPlaceLog(log),
		WithQuestStages(questStageStub{{ID: "stage-01", Name: "Cave"}, {ID: "stage-02", Name: "Forest"}}))
	router := h.Router()
	store.selection = quest
	_, obs := navigationGET(t, router)
	if got := actionIDs(obs.AvailableActions); !slices.Contains(got, "pvp_create") || slices.Contains(got, "gvg_create") || slices.Contains(got, "pvp_join") || slices.Contains(got, "gvg_join") {
		t.Fatalf("empty list, no guild: %v", got)
	}

	guilds.err = nil
	arenas.rooms = []pvp.RoomSummary{{ID: "arena", MemberNames: []string{"Duel"}, CurrentMembers: 1, MaxMembers: 4}}
	battles.rooms = []gvg.RoomSummary{{ID: "siege", MemberNames: []string{"Guild"}, CurrentMembers: 1, MaxMembers: 4}}
	_, obs = navigationGET(t, router)
	if got := actionIDs(obs.AvailableActions); !slices.Contains(got, "gvg_create") || !slices.Contains(got, "pvp_join") || !slices.Contains(got, "gvg_join") {
		t.Fatalf("listed rooms, guild member: %v", got)
	}
	for _, tc := range []struct{ body, want, row string }{
		// 見学可 defaults to checked (quest.cgi:445,463).
		{`{"action":"pvp_create","params":{"name":"Arena","password":"pw","speed":3,"stage":2,"max_members":4,"target_wins":2,"bet":50,"need_join":"hp_100_o"}}`, "create/hero/Arena/pw/3/2/4/2/50/hp_100_o/true", "＠闘技場>Arena＠対戦場所>Forest＠賭け金>50 G＠参加人数>4人＠さくさく＠あいことば>必要"},
		{`{"action":"pvp_create","params":{"name":"Arena","speed":3,"stage":2,"max_members":4,"target_wins":4,"bet":50,"allow_spectators":false}}`, "create/hero/Arena//3/2/4/4/50//false", "＠闘技場>Arena＠対戦場所>Forest＠賭け金>50 G＠参加人数>4人＠さくさく"},
		{`{"action":"pvp_join","params":{"room_id":"arena","password":"pw"}}`, "join/hero/arena/pw", "＠さんか>Arena 賭け金の50 Gを納めました。"},
		{`{"action":"gvg_create","params":{"name":"War","speed":25,"stage":1,"max_members":6,"target_wins":3}}`, "create/hero/War//25/1/6/3//true", "＠ギルド戦>War＠対戦場所>Cave＠参加人数>6人＠じっくり"},
		{`{"action":"gvg_create","params":{"name":"War","speed":25,"stage":1,"max_members":6,"target_wins":4,"allow_spectators":false,"password":"pw"}}`, "create/hero/War/pw/25/1/6/4//false", "＠ギルド戦>War＠対戦場所>Cave＠参加人数>6人＠じっくり＠あいことば>必要"},
		{`{"action":"gvg_join","params":{"room_id":"siege","password":"pw"}}`, "join/hero/siege/pw", "＠さんか>War"},
	} {
		arenas.calls, battles.calls = nil, nil
		log.byPlace, log.writes = map[placelog.Place][]placelog.Entry{}, 0
		status, raw := gatewayRequest(t, router, "hero", "session", "application/json", tc.body, nil)
		calls := append(arenas.calls, battles.calls...)
		if status != 200 || !slices.Equal(calls, []string{tc.want}) || strings.Contains(string(raw["result"]), "verifier") {
			t.Fatalf("%s: %d %s %v", tc.body, status, raw, calls)
		}
		assertQuestLogRow(t, log, f, tc.row)
	}
	arenas.alreadyJoined = true
	if status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"pvp_join","params":{"room_id":"arena","password":"pw"}}`, nil); status != 200 || log.writes != 1 {
		t.Fatalf("already joined: %d %s, log %v", status, raw, log.byPlace)
	}
	if status, _ := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"pvp_create","params":{"name":"Arena"}}`, nil); status != 400 {
		t.Fatalf("missing bet: %d", status)
	}
	arenas.err, battles.err = pvp.ErrInvalidStage, gvg.ErrActorNotInGuild
	for body, text := range map[string]string{
		`{"action":"pvp_create","params":{"name":"Arena","bet":10,"stage":9}}`: "Invalid arena.",
		`{"action":"gvg_join","params":{"room_id":"siege"}}`:                   "You must belong to a guild to enter a guild battle.",
	} {
		if status, raw := gatewayRequest(t, router, "hero", "session", "application/json", body, nil); status != 422 || !strings.Contains(string(raw["error"]), text) {
			t.Fatalf("%s: %d %s", body, status, raw)
		}
	}
	if log.writes != 1 {
		t.Fatalf("rejected match entry wrote a row: %+v", log.byPlace)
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
		{"unknown mode", `{"action":"party_create","params":{"name":"Q","stage_id":"stage-00","speed":3,"max_members":4,"mode":"easy"}}`, adventure.ErrInvalidCrawlMode, 400},
		{"locked mode", `{"action":"party_create","params":{"name":"Q","stage_id":"stage-00","speed":3,"max_members":4,"mode":"try"}}`, adventure.ErrCrawlModeLocked, 422},
		{"dungeon mode", `{"action":"dungeon_create","params":{"name":"Q","stage_id":"native-map-1","speed":3,"max_members":4,"mode":"normal"}}`, nil, 400},
		{"challenge mode", `{"action":"challenge_create","params":{"name":"T","stage_id":"3","speed":3,"mode":"normal"}}`, nil, 400},
		{"stage gate", `{"action":"party_create","params":{"name":"Q","stage_id":"stage-09","speed":3,"max_members":4}}`, adventure.ErrJobLevelRequirementNotMet, 422},
		{"already in party", `{"action":"party_create","params":{"name":"Q","stage_id":"stage-00","speed":3,"max_members":4}}`, party.ErrAlreadyInParty, 409},
		{"daily once", `{"action":"party_create","params":{"name":"Q","stage_id":"stage-26","speed":3,"max_members":4}}`, timer.ErrOnceQuotaUsed, 422},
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
			lobbies := &partyLobbyStub{err: tc.err, parties: []party.PartySummary{{ID: "open", Name: "Open", MemberNames: []string{"Lead"}, CurrentMembers: 1, MaxMembers: 4, Status: party.StatusRecruiting}}}
			log := &fakePlaceLog{}
			h, quest := questRouter(t, f, store, lobbies, WithPlaceLog(log))
			store.selection = quest
			if strings.Contains(tc.body, `"party_join"`) {
				store.selection.Subject = playercontext.Subject{Kind: "party", ID: "open"}
			}
			status, raw := gatewayRequest(t, h.Router(), "hero", "session", "application/json", tc.body, nil)
			if status != tc.status || (tc.err != nil) != (len(lobbies.calls) == 1) || log.writes != 0 {
				t.Fatalf("status %d calls %v %s", status, lobbies.calls, raw)
			}
		})
	}
}

type dungeonQuotaStub struct{ *runStub }

func (dungeonQuotaStub) FindDungeon(id string) (dungeon.Dungeon, error) {
	if id != "native-map-1" {
		return dungeon.Dungeon{}, dungeon.ErrDungeonNotFound
	}
	return dungeon.Dungeon{ID: id, Name: "洞窟"}, nil
}

func (dungeonQuotaStub) ListDungeons(context.Context, corecharacter.Character) ([]dungeon.Dungeon, error) {
	return []dungeon.Dungeon{{ID: "native-map-16", Name: "sealed"}}, nil
}

func TestOnceQuotaRejectionMappingPreservesRouteCodes(t *testing.T) {
	for _, tc := range []struct {
		name    string
		body    string
		code    string
		message string
	}{
		{"adventure_start", `{"action":"adventure_start","params":{"name":"Q","stage_id":"stage-26","speed":3,"command_id":"c1"}}`, "ADVENTURE_DAILY_LIMIT", "Daily adventure entry already used."},
		{"dungeon_start", `{"action":"dungeon_start","params":{"name":"Q","stage_id":"native-map-16","speed":3,"command_id":"c1"}}`, "DUNGEON_ONCE_USED", onceQuotaUsedMessage},
		{"party_create", `{"action":"party_create","params":{"name":"Q","stage_id":"stage-26","speed":3,"max_members":4}}`, "PARTY_DAILY_ONCE_USED", onceQuotaUsedMessage},
		{"dungeon_create", `{"action":"dungeon_create","params":{"name":"Q","stage_id":"native-map-16","speed":3,"max_members":4}}`, "PARTY_DAILY_ONCE_USED", onceQuotaUsedMessage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, lobbyErr := range []error{
				timer.ErrOnceQuotaUsed,
				fmt.Errorf("%w: internal detail must not leak", timer.ErrOnceQuotaUsed),
			} {
				f, store := newGatewayFixture(t), &gatewayNavigationStore{}
				runs := &runStub{t: t, err: timer.ErrOnceQuotaUsed}
				lobbies := &partyLobbyStub{err: lobbyErr}
				h, quest := questRouter(t, f, store, lobbies, WithNormalRuns(runs), WithDungeon(dungeonQuotaStub{runs}))
				store.selection = quest
				status, raw := gatewayRequest(t, h.Router(), "hero", "session", "application/json", tc.body, nil)
				var got ErrorDetail
				if err := json.Unmarshal(raw["error"], &got); err != nil {
					t.Fatalf("unmarshal error detail %s: %v", raw["error"], err)
				}
				if status != 422 || got.Code != tc.code || got.Message != tc.message {
					t.Fatalf("status=%d detail=%+v want 422 {Code:%q Message:%q}", status, got, tc.code, tc.message)
				}
				if strings.Contains(got.Message, timer.ErrOnceQuotaUsed.Error()) {
					t.Fatalf("response message leaked sentinel text: %q", got.Message)
				}
			}
		})
	}
}

type sealingRoomStub struct {
	rooms        []boss.QuestRoom
	err          error
	joins        []string
	omitRoomName bool
}

func (s *sealingRoomStub) Join(_ context.Context, player, actor, runID, key string) (runhost.Receipt, error) {
	s.joins = append(s.joins, runID+"/"+key)
	if s.err != nil {
		return runhost.Receipt{}, s.err
	}
	roomName := "@A@"
	if s.omitRoomName {
		roomName = ""
	}
	return runhost.Receipt{Command: runhost.Command{PlayerID: player, ActorID: actor, RunID: runID, ID: key, Action: "join"}, Version: 2, Round: 1, JoinedRoomName: roomName}, nil
}

func (s *sealingRoomStub) QuestRooms(context.Context) ([]boss.QuestRoom, error) { return s.rooms, nil }

// quest.cgi:149–153: an open sealing room offers ＠さんか, a full or sealed
// one ＠けんがく; sealing_join is offered only while some room is joinable.
func TestQuestSceneListsSealingRooms(t *testing.T) {
	f, store := newGatewayFixture(t), &gatewayNavigationStore{}
	open := boss.QuestRoom{QuestRoom: runhost.QuestRoom{RoomID: "open", Name: "@A@", Round: 1, MemberNames: []string{}, MaxMembers: 6, AllowSpectators: true}, Joinable: true}
	full := boss.QuestRoom{QuestRoom: runhost.QuestRoom{RoomID: "full", Name: "@B@", Round: 1, MemberNames: []string{"x", "y"}, MaxMembers: 2, AllowSpectators: true}}
	rooms := &sealingRoomStub{rooms: []boss.QuestRoom{open, full}}
	log := &fakePlaceLog{byPlace: map[placelog.Place][]placelog.Entry{}}
	runs := &runStub{t: t}
	h, quest := questRouter(t, f, store, &partyLobbyStub{}, WithRunHosts(runs), WithSealingRooms(rooms), WithPlaceLog(log))
	store.selection = quest
	status, obs := navigationGET(t, h.Router())
	data := decodeSceneData[QuestSceneData](t, obs)
	want := []QuestSealingRoom{{QuestRoom: open.QuestRoom, JoinParams: &QuestSealingJoinParams{RunID: "open"}}, {QuestRoom: full.QuestRoom, SpectateParams: &QuestSpectateParams{RoomID: "full"}}}
	if status != 200 || !reflect.DeepEqual(data.SealingRooms, want) || !slices.Contains(actionIDs(obs.AvailableActions), "sealing_join") {
		t.Fatalf("sealing rows: %d %+v %v", status, data.SealingRooms, actionIDs(obs.AvailableActions))
	}
	const join = `{"action":"sealing_join","params":{"run_id":"open","command_id":"j"}}`
	if status, raw := gatewayRequest(t, h.Router(), "hero", "session", "application/json", join, nil); status != 200 || !slices.Equal(rooms.joins, []string{"open/j"}) || strings.Contains(string(raw["result"]), "monster_tames") {
		t.Fatalf("join: %d %s %v", status, raw, rooms.joins)
	}
	assertQuestLogRow(t, log, f, "＠さんか>@A@")
	runs.receipts = map[string]runhost.Receipt{"open/j": {Command: runhost.Command{PlayerID: "owner", ActorID: "hero", RunID: "open", ID: "j", Action: "join"}, Version: 2, Round: 1}}
	if status, raw := gatewayRequest(t, h.Router(), "hero", "session", "application/json", join, nil); status != 200 || len(rooms.joins) != 1 || log.writes != 1 {
		t.Fatalf("replay: %d %s, calls %v, log %v", status, raw, rooms.joins, log.byPlace)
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
		{boss.ErrSealed, 422, "This sealing room is already sealed."},
		{boss.ErrNeedJoinNotMet, 422, "You do not meet the join condition."},
		{runhost.ErrRoomFull, 422, "RUN_ROSTER_INVALID"},
		{runhost.ErrNotFound, 404, "RUN_NOT_FOUND"},
	} {
		rooms.err = tc.err
		if status, raw := gatewayRequest(t, h.Router(), "hero", "session", "application/json", `{"action":"sealing_join","params":{"run_id":"open","command_id":"k"}}`, nil); status != tc.status || !strings.Contains(string(raw["error"]), tc.code) {
			t.Fatalf("%v: %d %s", tc.err, status, raw)
		}
	}
	if log.writes != 1 {
		t.Fatalf("rejected sealing join wrote a row: %+v", log.byPlace)
	}
}

// The ＠闘技場/＠ギルド戦 form lists stages up to job level + 2 (at most 14),
// then 22 from job level 6 and 24 from job level 50 (quest.cgi:207–227).
func TestQuestSceneMatchStages(t *testing.T) {
	var catalog questStageStub
	for i := 0; i <= 27; i++ {
		catalog = append(catalog, adventure.Stage{ID: fmt.Sprintf("stage-%02d", i), Name: fmt.Sprintf("S%d", i)})
	}
	h := &Handler{questStages: catalog}
	stages := func(jobLevel int) []int {
		var got []int
		for _, s := range h.matchStages(jobLevel) {
			if s.Name != fmt.Sprintf("S%d", s.Stage) {
				t.Fatalf("stage %d named %q", s.Stage, s.Name)
			}
			got = append(got, s.Stage)
		}
		return got
	}
	for jobLevel, want := range map[int][]int{
		0:  {0, 1, 2},
		6:  {0, 1, 2, 3, 4, 5, 6, 7, 8, 22},
		12: {0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 22},
		50: {0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 22, 24},
	} {
		if got := stages(jobLevel); !slices.Equal(got, want) {
			t.Errorf("job level %d: %v, want %v", jobLevel, got, want)
		}
	}
}

func TestSealingJoinPlaceLogAnnouncement(t *testing.T) {
	open := boss.QuestRoom{QuestRoom: runhost.QuestRoom{RoomID: "open", Name: "@A@", Round: 1, MemberNames: []string{}, MaxMembers: 6, AllowSpectators: true}, Joinable: true}
	const join = `{"action":"sealing_join","params":{"run_id":"open","command_id":"j"}}`

	t.Run("confirmed_attempt_announces_once_and_replay_adds_none", func(t *testing.T) {
		f, store := newGatewayFixture(t), &gatewayNavigationStore{}
		rooms := &sealingRoomStub{rooms: []boss.QuestRoom{open}}
		log := &fakePlaceLog{byPlace: map[placelog.Place][]placelog.Entry{}}
		runs := &runStub{t: t}
		h, quest := questRouter(t, f, store, &partyLobbyStub{}, WithRunHosts(runs), WithSealingRooms(rooms), WithPlaceLog(log))
		store.selection = quest

		if status, raw := gatewayRequest(t, h.Router(), "hero", "session", "application/json", join, nil); status != 200 || !slices.Equal(rooms.joins, []string{"open/j"}) {
			t.Fatalf("confirmed join: %d %s %v", status, raw, rooms.joins)
		}
		assertQuestLogRow(t, log, f, "＠さんか>@A@")

		runs.receipts = map[string]runhost.Receipt{"open/j": {Command: runhost.Command{PlayerID: "owner", ActorID: "hero", RunID: "open", ID: "j", Action: "join"}, Version: 2, Round: 1}}
		if status, raw := gatewayRequest(t, h.Router(), "hero", "session", "application/json", join, nil); status != 200 || log.writes != 1 || len(log.byPlace[placelog.QuestLobbyPlace]) != 1 {
			t.Fatalf("replay join: %d %s, writes=%d log=%+v", status, raw, log.writes, log.byPlace)
		}
	})

	t.Run("rolled_back_competing_recovery_adds_no_row", func(t *testing.T) {
		f, store := newGatewayFixture(t), &gatewayNavigationStore{}
		rooms := &sealingRoomStub{rooms: []boss.QuestRoom{open}, omitRoomName: true}
		log := &fakePlaceLog{byPlace: map[placelog.Place][]placelog.Entry{}}
		runs := &runStub{t: t}
		h, quest := questRouter(t, f, store, &partyLobbyStub{}, WithRunHosts(runs), WithSealingRooms(rooms), WithPlaceLog(log))
		store.selection = quest

		if status, raw := gatewayRequest(t, h.Router(), "hero", "session", "application/json", join, nil); status != 200 || log.writes != 0 || len(log.byPlace[placelog.QuestLobbyPlace]) != 0 {
			t.Fatalf("competing recovery: %d %s, writes=%d log=%+v", status, raw, log.writes, log.byPlace)
		}
	})

	t.Run("log_append_failure_keeps_committed_result", func(t *testing.T) {
		f, store := newGatewayFixture(t), &gatewayNavigationStore{}
		rooms := &sealingRoomStub{rooms: []boss.QuestRoom{open}}
		log := &fakePlaceLog{byPlace: map[placelog.Place][]placelog.Entry{}, err: errors.New("valkey unavailable")}
		runs := &runStub{t: t}
		h, quest := questRouter(t, f, store, &partyLobbyStub{}, WithRunHosts(runs), WithSealingRooms(rooms), WithPlaceLog(log))
		store.selection = quest

		status, raw := gatewayRequest(t, h.Router(), "hero", "session", "application/json", join, nil)
		if status != 200 || !strings.Contains(string(raw["result"]), `"run_id":"open"`) || !strings.Contains(string(raw["result"]), `"command_id":"j"`) {
			t.Fatalf("log failure join: %d %s", status, raw)
		}
		if log.writes != 0 || len(log.byPlace[placelog.QuestLobbyPlace]) != 0 {
			t.Fatalf("failed log wrote rows: writes=%d log=%+v", log.writes, log.byPlace)
		}
	})
}

func TestSealingJoinCommandIDValidation(t *testing.T) {
	open := boss.QuestRoom{QuestRoom: runhost.QuestRoom{RoomID: "open", Name: "@A@", Round: 1, MemberNames: []string{}, MaxMembers: 6, AllowSpectators: true}, Joinable: true}
	f, store := newGatewayFixture(t), &gatewayNavigationStore{}
	rooms := &sealingRoomStub{rooms: []boss.QuestRoom{open}}
	runs := &runStub{t: t}
	var activityCalls int
	quest := playercontext.Selection{Destination: "quest"}
	pc := contexttest.NewService(f, timertest.NewMemoryService(),
		testNavigation(store, playercontext.SceneDefinition{ID: "town"}, playercontext.SceneDefinition{ID: "quest", Parent: "town"}),
		playercontext.WithActivities(func(context.Context, string, string) ([]playercontext.Activity, error) {
			activityCalls++
			return nil, nil
		}),
	)
	h, err := NewTestHandler(f, f, &struct{ AdventureService }{}, &struct{ ShopService }{},
		WithPlayerContext(pc), WithRunHosts(runs), WithSealingRooms(rooms),
	)
	if err != nil {
		t.Fatal(err)
	}
	router := h.Router()

	valid128Bytes := strings.Repeat("界", 42) + "ab"
	invalid129Bytes := strings.Repeat("界", 43)
	reqBody := func(id string) string {
		return fmt.Sprintf(`{"action":"sealing_join","params":{"run_id":"open","command_id":%q}}`, id)
	}

	// Eligible (in quest lobby with joinable room): invalid IDs fail before receipt and preflight.
	store.selection = quest
	for _, invalid := range []string{"", "   ", "\t", "\u3000", strings.Repeat("a", 129), invalid129Bytes} {
		runs.receiptCalls, rooms.joins, activityCalls = 0, nil, 0
		status, raw := gatewayRequest(t, router, "hero", "session", "application/json", reqBody(invalid), nil)
		if status != http.StatusBadRequest || runs.receiptCalls != 0 || len(rooms.joins) != 0 || activityCalls != 0 {
			t.Fatalf("eligible command_id=%q: status=%d receipt=%d joins=%v activity=%d body=%s", invalid, status, runs.receiptCalls, rooms.joins, activityCalls, raw)
		}
		assertGatewayError(t, raw, "INVALID_ACTION_PARAMS")
		assertNoGatewayContext(t, raw)
	}

	// Valid 128-byte multibyte command_id succeeds and preserves exact byte identity.
	runs.receiptCalls, rooms.joins = 0, nil
	status, raw := gatewayRequest(t, router, "hero", "session", "application/json", reqBody(valid128Bytes), nil)
	if status != http.StatusOK || !slices.Equal(rooms.joins, []string{"open/" + valid128Bytes}) {
		t.Fatalf("valid 128-byte join: status=%d joins=%v body=%s", status, rooms.joins, raw)
	}

	// Unavailable (in town, no joinable sealing action): invalid IDs still return 400 without preflight.
	store.selection = playercontext.Selection{Destination: "town"}
	for _, invalid := range []string{"   ", invalid129Bytes} {
		runs.receiptCalls, rooms.joins, activityCalls = 0, nil, 0
		status, raw := gatewayRequest(t, router, "hero", "session", "application/json", reqBody(invalid), nil)
		if status != http.StatusBadRequest || runs.receiptCalls != 0 || len(rooms.joins) != 0 || activityCalls != 0 {
			t.Fatalf("unavailable command_id=%q: status=%d receipt=%d joins=%v activity=%d body=%s", invalid, status, runs.receiptCalls, rooms.joins, activityCalls, raw)
		}
		assertGatewayError(t, raw, "INVALID_ACTION_PARAMS")
		assertNoGatewayContext(t, raw)
	}

	// Unavailable with valid ID and no receipt returns 409 ACTION_UNAVAILABLE.
	runs.receiptCalls, rooms.joins, activityCalls = 0, nil, 0
	status, raw = gatewayRequest(t, router, "hero", "session", "application/json", reqBody("fresh-valid-id"), nil)
	if status != http.StatusConflict || runs.receiptCalls != 1 || activityCalls == 0 || len(rooms.joins) != 0 {
		t.Fatalf("unavailable valid join: status=%d receipt=%d activity=%d joins=%v body=%s", status, runs.receiptCalls, activityCalls, rooms.joins, raw)
	}
	assertGatewayError(t, raw, "ACTION_UNAVAILABLE")

	// Unavailable with valid ID and owned receipt still replays before eligibility.
	runs.receipts = map[string]runhost.Receipt{
		"open/" + valid128Bytes: {Command: runhost.Command{PlayerID: "owner", ActorID: "hero", RunID: "open", ID: valid128Bytes, Action: "join"}, Version: 2, Round: 1},
	}
	runs.receiptCalls, rooms.joins = 0, nil
	status, raw = gatewayRequest(t, router, "hero", "session", "application/json", reqBody(valid128Bytes), nil)
	if status != http.StatusOK || !strings.Contains(string(raw["result"]), fmt.Sprintf(`"command_id":%q`, valid128Bytes)) || runs.receiptCalls != 1 || len(rooms.joins) != 0 {
		t.Fatalf("owned replay join: status=%d receipt=%d joins=%v body=%s", status, runs.receiptCalls, rooms.joins, raw)
	}
}

func TestSoloQuestStartPlaceLogAnnouncement(t *testing.T) {
	for _, tc := range []struct {
		name         string
		action       string
		params       string
		announcement runhost.SoloAnnouncement
		want         string
	}{
		{
			name:         "challenge_unprotected",
			action:       "challenge_start",
			params:       `{"name":"SoloTrial","stage_id":"0","speed":3,"command_id":"k5"}`,
			announcement: runhost.SoloAnnouncement{Name: "SoloTrial", StageName: "試練の塔", Speed: 3},
			want:         "＠チャレンジ>SoloTrial＠冒険場所>試練の塔＠参加人数>1人＠さくさく",
		},
		{
			name:         "adventure_unprotected",
			action:       "adventure_start",
			params:       `{"name":"SoloParty","stage_id":"stage-00","speed":3,"command_id":"k1"}`,
			announcement: runhost.SoloAnnouncement{Name: "SoloParty", StageName: "はじまりの森", Speed: 3, HasPassword: false},
			want:         "＠パーティー>SoloParty＠冒険場所>はじまりの森＠参加人数>1人＠さくさく",
		},
		{
			name:         "adventure_protected",
			action:       "adventure_start",
			params:       `{"name":"SecretParty","stage_id":"stage-00","speed":18,"command_id":"k2","password":"secret"}`,
			announcement: runhost.SoloAnnouncement{Name: "SecretParty", StageName: "はじまりの森", Speed: 18, HasPassword: true},
			want:         "＠パーティー>SecretParty＠冒険場所>はじまりの森＠参加人数>1人＠まったり＠合言葉>必要",
		},
		{
			name:         "dungeon_unprotected",
			action:       "dungeon_start",
			params:       `{"name":"SoloDelve","stage_id":"native-map-16","speed":25,"command_id":"k3"}`,
			announcement: runhost.SoloAnnouncement{Name: "SoloDelve", StageName: "幻影の迷宮", Speed: 25, HasPassword: false},
			want:         "＠ダンジョン>SoloDelve＠冒険場所>幻影の迷宮＠参加人数>1人＠じっくり",
		},
		{
			name:         "dungeon_protected",
			action:       "dungeon_start",
			params:       `{"name":"SecretDelve","stage_id":"native-map-16","speed":18,"command_id":"k4","password":"secret"}`,
			announcement: runhost.SoloAnnouncement{Name: "SecretDelve", StageName: "幻影の迷宮", Speed: 18, HasPassword: true},
			want:         "＠ダンジョン>SecretDelve＠冒険場所>幻影の迷宮＠参加人数>1人＠まったり＠合言葉>必要",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, store := newGatewayFixture(t), &gatewayNavigationStore{}
			f.char.JobLevel = 1
			log := &fakePlaceLog{byPlace: map[placelog.Place][]placelog.Entry{}}
			inRun := false
			ann := tc.announcement
			runs := &runStub{
				t:            t,
				announcement: &ann,
				onEnroll:     func() { inRun = true },
			}
			quest := playercontext.Selection{Destination: "quest"}
			store.selection = quest
			pc := contexttest.NewService(f, timertest.NewMemoryService(),
				testNavigation(store,
					playercontext.SceneDefinition{ID: "town", Pageable: true},
					playercontext.SceneDefinition{ID: "quest", Parent: "town", Pageable: true},
				),
				playercontext.WithActivities(func(context.Context, string, string) ([]playercontext.Activity, error) {
					if !inRun {
						return nil, nil
					}
					return []playercontext.Activity{{Kind: "adventure", ID: "run", Phase: "running", Role: "leader", Actions: []string{"run_operation", "run_exit"}}}, nil
				}),
			)
			h, err := NewTestHandler(f, f, &struct{ AdventureService }{}, &struct{ ShopService }{},
				WithNormalRuns(runs),
				WithChallenge(challengeRunStub{ChallengeService: questTierStub{}, runs: runs}),
				WithDungeon(dungeonQuotaStub{runs}),
				WithParty(&partyLobbyStub{}),
				WithQuestStages(questStageStub{{ID: "stage-00", Name: "はじまりの森"}}),
				WithPlayerContext(pc),
				WithPlaceLog(log),
			)
			if err != nil {
				t.Fatal(err)
			}

			body := fmt.Sprintf(`{"action":%q,"params":%s}`, tc.action, tc.params)
			status, raw := gatewayRequest(t, h.Router(), "hero", "session", "application/json", body, nil)
			if status != http.StatusOK || strings.Contains(string(raw["result"]), "secret") {
				t.Fatalf("fresh solo start: status=%d raw=%s", status, raw)
			}
			// Announcement lands in placelog.QuestLobbyPlace even though the actor entered the solo run during Enroll.
			if len(log.byPlace) != 1 {
				t.Fatalf("unexpected log places: %+v", log.byPlace)
			}
			assertQuestLogRow(t, log, f, tc.want)
			// Another character in the quest lobby sees the public announcement.
			otherView, err := log.Read(context.Background(), placelog.QuestLobbyPlace, "other-char")
			if err != nil || len(otherView) != 1 || otherView[0].Text != tc.want {
				t.Fatalf("other character quest log = %+v, err=%v", otherView, err)
			}

			// Replay of the committed key returns 200 and adds no second row.
			runs.replay = &runhost.Receipt{
				Command: runhost.Command{PlayerID: "owner", ActorID: "hero", RunID: "run", ID: "enroll", Action: "enroll"},
				Version: 1,
			}
			if status, raw := gatewayRequest(t, h.Router(), "hero", "session", "application/json", body, nil); status != http.StatusOK || log.writes != 1 || len(log.byPlace[placelog.QuestLobbyPlace]) != 1 {
				t.Fatalf("replay solo start: status=%d raw=%s writes=%d log=%+v", status, raw, log.writes, log.byPlace)
			}
		})
	}

	t.Run("rejection_adds_no_row", func(t *testing.T) {
		f, store := newGatewayFixture(t), &gatewayNavigationStore{}
		f.char.JobLevel = 1
		log := &fakePlaceLog{byPlace: map[placelog.Place][]placelog.Entry{}}
		runs := &runStub{t: t, err: adventure.ErrStageNotFound}
		h, quest := questRouter(t, f, store, &partyLobbyStub{}, WithNormalRuns(runs), WithDungeon(dungeonQuotaStub{runs}), WithPlaceLog(log))
		store.selection = quest

		if status, _ := gatewayRequest(t, h.Router(), "hero", "session", "application/json", `{"action":"adventure_start","params":{"name":"Bad","stage_id":"stage-00","speed":3,"command_id":"rej"}}`, nil); status != http.StatusUnprocessableEntity || log.writes != 0 || len(log.byPlace[placelog.QuestLobbyPlace]) != 0 {
			t.Fatalf("rejected solo start: status=%d writes=%d log=%+v", status, log.writes, log.byPlace)
		}
	})

	t.Run("duplicate_enroll_without_announcement_adds_no_row", func(t *testing.T) {
		f, store := newGatewayFixture(t), &gatewayNavigationStore{}
		f.char.JobLevel = 1
		log := &fakePlaceLog{byPlace: map[placelog.Place][]placelog.Entry{}}
		runs := &runStub{t: t} // SoloAnnouncement == nil
		h, quest := questRouter(t, f, store, &partyLobbyStub{}, WithNormalRuns(runs), WithDungeon(dungeonQuotaStub{runs}), WithPlaceLog(log))
		store.selection = quest

		if status, _ := gatewayRequest(t, h.Router(), "hero", "session", "application/json", `{"action":"dungeon_start","params":{"name":"Dup","stage_id":"native-map-16","speed":3,"command_id":"dup"}}`, nil); status != http.StatusOK || log.writes != 0 || len(log.byPlace[placelog.QuestLobbyPlace]) != 0 {
			t.Fatalf("duplicate enroll: status=%d writes=%d log=%+v", status, log.writes, log.byPlace)
		}
	})

	t.Run("log_append_failure_keeps_committed_result", func(t *testing.T) {
		f, store := newGatewayFixture(t), &gatewayNavigationStore{}
		f.char.JobLevel = 1
		log := &fakePlaceLog{byPlace: map[placelog.Place][]placelog.Entry{}, err: errors.New("valkey unavailable")}
		ann := runhost.SoloAnnouncement{Name: "SoloParty", StageName: "はじまりの森", Speed: 3}
		runs := &runStub{t: t, announcement: &ann}
		h, quest := questRouter(t, f, store, &partyLobbyStub{}, WithNormalRuns(runs), WithPlaceLog(log))
		store.selection = quest

		status, raw := gatewayRequest(t, h.Router(), "hero", "session", "application/json", `{"action":"adventure_start","params":{"name":"SoloParty","stage_id":"stage-00","speed":3,"command_id":"kfail"}}`, nil)
		if status != http.StatusOK || !strings.Contains(string(raw["result"]), `"run_id":"run"`) {
			t.Fatalf("log failure solo start: status=%d raw=%s", status, raw)
		}
	})
}

// quest.cgi:154–167: open waiting rooms offer ＠さんか (select_params/join_params)
// and never ＠けんがく; full waiting rooms and started runs offer ＠けんがく
// (spectate_params) only when AllowSpectators is true, and are still listed
// without either params when closed to visitors (見学×).
func TestQuestSceneSplitsRoomsByJoinAndWatch(t *testing.T) {
	f, store := newGatewayFixture(t), &gatewayNavigationStore{}
	lobbies := &partyLobbyStub{parties: []party.PartySummary{
		{ID: "p-open", Name: "OpenP", MemberNames: []string{"Lead"}, CurrentMembers: 1, MaxMembers: 4, AllowSpectators: true, Status: party.StatusRecruiting},
		{ID: "p-full", Name: "FullP", MemberNames: []string{"Lead", "Ally"}, CurrentMembers: 2, MaxMembers: 2, AllowSpectators: true, Status: party.StatusRecruiting},
		{ID: "p-closed", Name: "ClosedP", MemberNames: []string{"Lead", "Ally"}, CurrentMembers: 2, MaxMembers: 2, AllowSpectators: false, Status: party.StatusRecruiting},
	}}
	arenas := &questPvPStub{rooms: []pvp.RoomSummary{
		{ID: "a-open", Name: "OpenA", MemberNames: []string{"Lead"}, CurrentMembers: 1, MaxMembers: 2, AllowSpectators: true, Status: pvp.StatusRecruiting},
		{ID: "a-full", Name: "FullA", MemberNames: []string{"Lead", "Foe"}, CurrentMembers: 2, MaxMembers: 2, AllowSpectators: true, Status: pvp.StatusRecruiting},
		{ID: "a-closed", Name: "ClosedA", MemberNames: []string{"Lead", "Foe"}, CurrentMembers: 2, MaxMembers: 2, AllowSpectators: false, Status: pvp.StatusRecruiting},
	}}
	battles := &questGvGStub{rooms: []gvg.RoomSummary{
		{ID: "g-open", Name: "OpenG", MemberNames: []string{"Lead"}, CurrentMembers: 1, MaxMembers: 4, AllowSpectators: true, Status: gvg.StatusRecruiting},
		{ID: "g-full", Name: "FullG", MemberNames: []string{"Lead", "Foe"}, CurrentMembers: 2, MaxMembers: 2, AllowSpectators: true, Status: gvg.StatusRecruiting},
		{ID: "g-closed", Name: "ClosedG", MemberNames: []string{"Lead", "Foe"}, CurrentMembers: 2, MaxMembers: 2, AllowSpectators: false, Status: gvg.StatusRecruiting},
	}}
	runs := &runStub{t: t, rooms: []runhost.QuestRoom{
		{RoomID: "r-watch", Name: "WatchR", Round: 1, MemberNames: []string{"Lead"}, MaxMembers: 4, AllowSpectators: true},
		{RoomID: "r-closed", Name: "ClosedR", Round: 1, MemberNames: []string{"Lead"}, MaxMembers: 4, AllowSpectators: false},
	}}
	h, quest := questRouter(t, f, store, lobbies,
		WithNormalRuns(runs),
		WithPvP(arenas),
		WithGvG(battles),
	)
	store.selection = quest
	status, obs := navigationGET(t, h.Router())
	if status != http.StatusOK {
		t.Fatalf("status = %d", status)
	}
	data := decodeSceneData[QuestSceneData](t, obs)

	if len(data.Parties) != 3 ||
		!reflect.DeepEqual(data.Parties[0].SelectParams, &playercontext.Subject{Kind: "party", ID: "p-open"}) || data.Parties[0].SpectateParams != nil ||
		data.Parties[1].SelectParams != nil || !reflect.DeepEqual(data.Parties[1].SpectateParams, &QuestSpectateParams{RoomID: "p-full"}) ||
		data.Parties[2].SelectParams != nil || data.Parties[2].SpectateParams != nil {
		t.Fatalf("parties = %+v", data.Parties)
	}
	if len(data.Arenas) != 3 ||
		!reflect.DeepEqual(data.Arenas[0].JoinParams, &QuestRoomParams{RoomID: "a-open"}) || data.Arenas[0].SpectateParams != nil ||
		data.Arenas[1].JoinParams != nil || !reflect.DeepEqual(data.Arenas[1].SpectateParams, &QuestSpectateParams{RoomID: "a-full"}) ||
		data.Arenas[2].JoinParams != nil || data.Arenas[2].SpectateParams != nil {
		t.Fatalf("arenas = %+v", data.Arenas)
	}
	if len(data.GuildBattles) != 3 ||
		!reflect.DeepEqual(data.GuildBattles[0].JoinParams, &QuestRoomParams{RoomID: "g-open"}) || data.GuildBattles[0].SpectateParams != nil ||
		data.GuildBattles[1].JoinParams != nil || !reflect.DeepEqual(data.GuildBattles[1].SpectateParams, &QuestSpectateParams{RoomID: "g-full"}) ||
		data.GuildBattles[2].JoinParams != nil || data.GuildBattles[2].SpectateParams != nil {
		t.Fatalf("guild_battles = %+v", data.GuildBattles)
	}
	if len(data.Runs) != 2 ||
		!reflect.DeepEqual(data.Runs[0].SpectateParams, &QuestSpectateParams{RoomID: "r-watch"}) ||
		data.Runs[1].SpectateParams != nil {
		t.Fatalf("runs = %+v", data.Runs)
	}
	if got := actionIDs(obs.AvailableActions); !slices.Contains(got, "pvp_join") || !slices.Contains(got, "gvg_join") {
		t.Fatalf("open rooms should offer join: %v", got)
	}

	// When every arena and guild battle is full, pvp_join and gvg_join are hidden.
	arenas.rooms = arenas.rooms[1:]
	battles.rooms = battles.rooms[1:]
	_, obs = navigationGET(t, h.Router())
	if got := actionIDs(obs.AvailableActions); slices.Contains(got, "pvp_join") || slices.Contains(got, "gvg_join") {
		t.Fatalf("full rooms should hide pvp_join/gvg_join: %v", got)
	}
}
