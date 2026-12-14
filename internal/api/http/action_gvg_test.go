package http

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/core/scheduling"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

type gvgLeaveStub struct {
	GvGService
	leave func(ctx context.Context, charID, roomID string) (gvg.LeaveResult, error)
}

func (s gvgLeaveStub) LeaveRoom(ctx context.Context, charID, roomID string) (gvg.LeaveResult, error) {
	return s.leave(ctx, charID, roomID)
}

type gvgKickStub struct {
	GvGService
	err    error
	replay func() (*gvg.KickResult, error)
}

func (s gvgKickStub) KickMember(_ context.Context, roomID, leaderID, targetID string) (gvg.KickResult, error) {
	if roomID != "g1" || leaderID != "hero" || targetID != "ally" {
		return gvg.KickResult{}, errors.New("unexpected kick arguments")
	}
	return gvg.KickResult{RoomName: "clanwar", LeaderName: "Hero", TargetName: "Ally"}, s.err
}

func (s gvgKickStub) ReplayKick(context.Context, string, string, string) (*gvg.KickResult, error) {
	if s.replay != nil {
		return s.replay()
	}
	return nil, nil
}

func TestGvGKickGateway(t *testing.T) {
	for _, tc := range []struct {
		name    string
		err     error
		status  int
		message string
	}{
		{"kick", nil, 200, "Allyをきっくしました"},
		{"not leader", gvg.ErrNotRoomLeader, 403, "リーダーじゃないのできっくできません"},
		{"kick self", gvg.ErrCannotKickSelf, 422, "自分をきっくすることはできません"},
		{"started", gvg.ErrMatchAlreadyStarted, 422, "クエスト中はきっくできません"},
		{"room gone", gvg.ErrRoomNotFound, 404, "GvG room not found."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newGatewayFixture(t)
			pc := playercontext.NewService(f, f, timertest.NewMemoryService(), playercontext.WithActivities(func(context.Context, string, string) ([]playercontext.Activity, error) {
				return []playercontext.Activity{{Kind: "gvg", ID: "g1", Phase: gvg.StatusRecruiting, Role: "leader", Actions: []string{"gvg_leave", "gvg_kick"}}}, nil
			}))
			log := &fakePlaceLog{}
			router := f.router("rescue_request", timertest.NewMemoryService(), WithGvG(gvgKickStub{err: tc.err}), WithPlayerContext(pc), WithPlaceLog(log))
			status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"gvg_kick","params":{"room_id":"g1","target_character_id":"ally"}}`, nil)
			body := string(raw["result"]) + string(raw["error"])
			if status != tc.status || !strings.Contains(body, tc.message) {
				t.Fatalf("status %d: %s", status, body)
			}
			// Only an applied kick notifies the target in the quest log and
			// logs the leader's row in the room (_skill.cgi:816–828).
			if tc.err != nil {
				if len(log.rows) != 0 {
					t.Fatalf("refused kick logged %+v", log.rows)
				}
				return
			}
			room := placelog.Place{Kind: placelog.KindQuestRoom, ID: "g1"}
			if len(log.rows) != 2 || log.places[0] != (placelog.Place{Kind: placelog.KindFacility, ID: "quest"}) || log.places[1] != room ||
				log.rows[1].RecipientCharacterID != "ally" || log.rows[1].Text != "clanwarのリーダーHeroからきっくされました" ||
				log.rows[0].SpeakerCharacterID != "hero" || log.rows[0].RecipientCharacterID != "" || log.rows[0].Text != "＠きっく>Ally Allyをきっくしました" {
				t.Fatalf("kick log %+v at %+v", log.rows, log.places)
			}
		})
	}
}

type interruptedGvGMapping struct {
	*gvg.MemoryRoomRepository
	fail bool
}

func (r *interruptedGvGMapping) DeleteCharacterRoom(ctx context.Context, characterID, roomID string) error {
	if r.fail {
		r.fail = false
		return errors.New("mapping unavailable")
	}
	return r.MemoryRoomRepository.DeleteCharacterRoom(ctx, characterID, roomID)
}

func TestGvGKickGatewayRecoversOwnedResultWithoutLobbyActivity(t *testing.T) {
	ctx := context.Background()
	f := newGatewayFixture(t)
	rooms := &interruptedGvGMapping{MemoryRoomRepository: gvg.NewMemoryRoomRepository(), fail: true}
	room := gvg.GvGRoom{ID: "g1", Name: "clanwar", Status: gvg.StatusRecruiting, LeaderCharacterID: "hero", LeaderName: "Hero"}
	members := []gvg.GvGMember{{CharacterID: "hero", CharacterName: "Hero"}, {CharacterID: "ally", CharacterName: "Ally"}}
	if err := rooms.SaveRoom(ctx, room, members); err != nil {
		t.Fatal(err)
	}
	service, err := gvg.NewService(rooms, &struct{ gvg.GuildRepository }{}, &struct{ gvg.CharacterRepository }{})
	if err != nil {
		t.Fatal(err)
	}
	hasLobby := true
	pc := playercontext.NewService(f, f, timertest.NewMemoryService(), playercontext.WithActivities(func(context.Context, string, string) ([]playercontext.Activity, error) {
		if !hasLobby {
			return nil, nil
		}
		return []playercontext.Activity{{Kind: "gvg", ID: room.ID, Phase: gvg.StatusRecruiting, Role: "leader", Actions: []string{"gvg_kick"}}}, nil
	}))
	log := &fakePlaceLog{}
	router := f.router("rescue_request", timertest.NewMemoryService(), WithGvG(service), WithPlayerContext(pc), WithPlaceLog(log))
	const kick = `{"action":"gvg_kick","params":{"room_id":"g1","target_character_id":"ally"}}`
	if status, raw := gatewayRequest(t, router, "hero", "session", "application/json", kick, nil); status != 500 || len(log.rows) != 0 {
		t.Fatalf("interrupted kick: status=%d response=%s rows=%+v", status, raw, log.rows)
	}
	if err := service.RenewRoom(ctx, room.ID, "hero", nil); err != nil {
		t.Fatal(err)
	}
	if err := rooms.DeleteRoom(ctx, room.ID); err != nil {
		t.Fatal(err)
	}
	hasLobby = false
	for range 2 {
		status, raw := gatewayRequest(t, router, "hero", "session", "application/json", kick, nil)
		if status != 200 || !strings.Contains(string(raw["result"]), "Allyをきっくしました") {
			t.Fatalf("recovery: status=%d response=%s", status, raw)
		}
	}
	if len(log.rows) != 2 || log.rows[0].SpeakerCharacterID != "hero" || log.rows[1].RecipientCharacterID != "ally" {
		t.Fatalf("kick was not logged once: %+v", log.rows)
	}
}

func TestGvGKickReplaySkipsWaitingRoomEchoWhenPublicLogged(t *testing.T) {
	f := newGatewayFixture(t)
	reported := false
	stub := gvgKickStub{replay: func() (*gvg.KickResult, error) {
		already := reported
		reported = true
		return &gvg.KickResult{RoomName: "clanwar", LeaderName: "Hero", LeaderColor: "#00ff00", TargetName: "Ally", AlreadyReported: already, PublicLogged: true}, nil
	}}
	pc := playercontext.NewService(f, f, timertest.NewMemoryService())
	log := &fakePlaceLog{}
	router := f.router("rescue_request", timertest.NewMemoryService(), WithGvG(stub), WithPlayerContext(pc), WithPlaceLog(log))
	const kick = `{"action":"gvg_kick","params":{"room_id":"g1","target_character_id":"ally"}}`
	for range 2 {
		status, raw := gatewayRequest(t, router, "hero", "session", "application/json", kick, nil)
		if status != 200 || !strings.Contains(string(raw["result"]), "Allyをきっくしました") {
			t.Fatalf("replay: status=%d response=%s", status, raw)
		}
	}
	if len(log.rows) != 1 || log.places[0] != questLobbyPlace || log.rows[0].RecipientCharacterID != "ally" {
		t.Fatalf("expected only once-only private notice, got rows=%+v places=%+v", log.rows, log.places)
	}
}

type pvpLeaveStub struct {
	PvPService
	res pvp.LeaveResult
	err error
}

func (s pvpLeaveStub) LeaveRoom(context.Context, string, string) (pvp.LeaveResult, error) {
	return s.res, s.err
}

func TestGvGLeaveGateway(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		res        gvg.LeaveResult
		err        error
		status     int
		calls      int
		notice     string
	}{
		{"leave", `{"action":"gvg_leave","params":{"room_id":"g1"}}`, gvg.LeaveResult{}, nil, 200, 1, ""},
		{"paid delivery", `{"action":"gvg_leave","params":{"room_id":"g1"}}`, gvg.LeaveResult{Delivery: &gvg.DeliveryOutcome{ItemName: "癒しの湧き水", Paid: true}}, nil, 200, 1, "酒場から癒しの湧き水が届きました！"},
		{"unpaid delivery", `{"action":"gvg_leave","params":{"room_id":"g1"}}`, gvg.LeaveResult{Delivery: &gvg.DeliveryOutcome{ItemName: "完熟トマトジュース"}}, nil, 200, 1, "酒場から完熟トマトジュースが届きましたが、お金が足りませんでした"},
		{"missing room", `{"action":"gvg_leave","params":{}}`, gvg.LeaveResult{}, nil, 400, 0, ""},
		{"unknown param", `{"action":"gvg_leave","params":{"room_id":"g1","team":"red"}}`, gvg.LeaveResult{}, nil, 400, 0, ""},
		{"room gone", `{"action":"gvg_leave","params":{"room_id":"g1"}}`, gvg.LeaveResult{}, gvg.ErrRoomNotFound, 404, 1, ""},
		{"not member", `{"action":"gvg_leave","params":{"room_id":"g1"}}`, gvg.LeaveResult{}, gvg.ErrCharacterNotInRoom, 403, 1, ""},
		{"store down", `{"action":"gvg_leave","params":{"room_id":"g1"}}`, gvg.LeaveResult{}, errors.New("down"), 500, 1, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newGatewayFixture(t)
			calls := 0
			stub := gvgLeaveStub{leave: func(_ context.Context, charID, roomID string) (gvg.LeaveResult, error) {
				calls++
				if charID != "hero" || roomID != "g1" {
					t.Errorf("LeaveRoom(%q, %q)", charID, roomID)
				}
				return tc.res, tc.err
			}}
			pc := playercontext.NewService(f, f, timertest.NewMemoryService(), playercontext.WithActivities(func(context.Context, string, string) ([]playercontext.Activity, error) {
				return []playercontext.Activity{{Kind: "gvg", ID: "g1", Phase: gvg.StatusRecruiting, Role: "member", Actions: []string{"gvg_leave"}}}, nil
			}))
			router := f.router("rescue_request", timertest.NewMemoryService(), WithGvG(stub), WithPlayerContext(pc))
			status, raw := gatewayRequest(t, router, "hero", "session", "application/json", tc.body, nil)
			if status != tc.status || calls != tc.calls {
				t.Fatalf("status %d calls %d: %s", status, calls, raw)
			}
			if status == 200 {
				assertLeaveResult(t, raw, "戦闘から逃げ出しました", tc.notice)
			}
		})
	}
}

func TestPvPLeaveResult(t *testing.T) {
	for _, tc := range []struct {
		name            string
		res             pvp.LeaveResult
		message, notice string
	}{
		{"pre-start refund", pvp.LeaveResult{RefundedBet: 50}, "戦闘から逃げ出しました\n賭け金の 50 Gが返金されました", ""},
		{"after start with delivery", pvp.LeaveResult{Delivery: &pvp.DeliveryOutcome{ItemName: "癒しの湧き水", Paid: true}}, "戦闘から逃げ出しました", "酒場から癒しの湧き水が届きました！"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newGatewayFixture(t)
			pc := playercontext.NewService(f, f, timertest.NewMemoryService(), playercontext.WithActivities(func(context.Context, string, string) ([]playercontext.Activity, error) {
				return []playercontext.Activity{{Kind: "pvp", ID: "r1", Phase: pvp.StatusRecruiting, Role: "member", Actions: []string{"pvp_leave"}}}, nil
			}))
			router := f.router("rescue_request", timertest.NewMemoryService(), WithPvP(pvpLeaveStub{res: tc.res}), WithPlayerContext(pc))
			status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"pvp_leave","params":{"room_id":"r1"}}`, nil)
			if status != 200 {
				t.Fatalf("status %d %s", status, raw)
			}
			assertLeaveResult(t, raw, tc.message, tc.notice)
		})
	}
}

func assertLeaveResult(t *testing.T, raw map[string]json.RawMessage, message, notice string) {
	t.Helper()
	var result map[string]string
	if err := json.Unmarshal(raw["result"], &result); err != nil {
		t.Fatal(err)
	}
	got, has := result["delivery_notice"]
	if result["message"] != message || got != notice || has != (notice != "") {
		t.Fatalf("result = %v, want message %q notice %q", result, message, notice)
	}
}

// GvG かいし rejections carry vs_guild.cgi:52–130's texts.
func TestGvGRunRejectionTexts(t *testing.T) {
	for _, tc := range []struct {
		err           error
		status        int
		code, message string
	}{
		{gvg.RoundLimitError{Round: 11}, 422, "GVG_ROUND_LIMIT", "11 ラウンドまで決着がつきませんでした。＠にげるで解散してください"},
		{gvg.ErrNeedAtLeastTwoGuilds, 422, "GVG_NO_OPPONENT", "対戦するギルドがいません"},
		{gvg.ErrNotRoomLeader, 403, "GVG_NOT_LEADER", "一番始めの ＠かいし をすることができるのはリーダーのみです"},
		{gvg.ErrMatchFinished, 422, "GVG_MATCH_FINISHED", "※クエストは終了しました。＠にげるで解散してください"},
		{gvg.ErrNotDecided, 422, "GVG_NOT_DECIDED", "決着がついていません"},
	} {
		status, detail := runRejection(tc.err)
		if status != tc.status || detail.Code != tc.code || detail.Message != tc.message {
			t.Errorf("%v: %d %+v", tc.err, status, detail)
		}
	}
}

// Create and join rejections carry check_create_quest, add_member and
// _check_guild_battle's texts (quest.cgi:474–566,928–1101).
func TestGvGEntryRejectionTexts(t *testing.T) {
	for _, tc := range []struct {
		err           error
		status        int
		code, message string
	}{
		{gvg.ErrRoomNotFound, 404, "GVG_ROOM_NOT_FOUND", "参加しようとしたクエストは、解散してしまったようです"},
		{gvg.ErrInvalidPassword, 403, "GVG_PASSWORD_MISMATCH", "参加するための合言葉が違います"},
		{gvg.ErrMatchAlreadyStarted, 409, "GVG_NOT_RECRUITING", "クエスト途中から参加することはできません"},
		{gvg.ErrRoomFull, 409, "GVG_ROOM_FULL", "定員がいっぱいで参加することができません"},
		{gvg.ErrGuildMemberLimitExceeded, 409, "GVG_GUILD_LIMIT", "同じギルドメンバー５人以上は参加することができません"},
		{gvg.ErrActorNotInGuild, 422, "GVG_NOT_IN_GUILD", "ギルドに参加していません"},
		{gvg.ErrFriendlyGuildCannotBattle, 422, "GVG_FRIENDLY_GUILD", "仲良しギルドはギルド戦をすることはできません"},
		{gvg.ErrInvalidStage, 422, "GVG_INVALID_STAGE", "対戦場所が異常です"},
		{gvg.ErrInvalidTargetWins, 422, "GVG_INVALID_TARGET_WINS", "対戦回数が異常です"},
		{gvg.ErrInvalidSpeed, 400, "INVALID_ACTION_PARAMS", "Invalid action parameters."},
	} {
		if status, detail := gvgEntryRejection(tc.err); status != tc.status || detail.Code != tc.code || detail.Message != tc.message {
			t.Errorf("%v: %d %+v", tc.err, status, detail)
		}
	}
}

func TestWaitingRoomLeaveRows(t *testing.T) {
	type want = []placelog.Entry
	actor := placelog.Entry{SpeakerKind: placelog.SpeakerCharacter, SpeakerCharacterID: "hero", Name: "Hero", Text: "＠にげる"}
	handover := placelog.Entry{SpeakerKind: placelog.SpeakerNPC, Name: "＠", Color: npcColor, Text: "冒険のリーダーがAllyになりました"}
	for _, tc := range []struct {
		name            string
		room, newLeader string
		err, conflict   bool
		status          int
		rows            want
	}{
		{"member", "冒険", "", false, false, 200, want{actor}},
		{"leader", "冒険", "Ally", false, false, 200, want{handover, actor}},
		{"leader in an activity conflict", "冒険", "Ally", false, true, 200, want{handover, actor}},
		{"last member or replay", "", "", false, false, 200, nil},
		{"refusal", "", "", true, false, 404, nil},
	} {
		for kind, setup := range map[string]func() (Option, string){
			"party": func() (Option, string) {
				stub := &partyLobbyStub{leaveRes: party.LeaveResult{PartyName: tc.room, NewLeader: tc.newLeader}}
				if tc.err {
					stub.err = party.ErrNotFound
				}
				return WithParty(stub), "party_id"
			},
			"pvp": func() (Option, string) {
				stub := pvpLeaveStub{res: pvp.LeaveResult{RoomName: tc.room, NewLeader: tc.newLeader}}
				if tc.err {
					stub.err = pvp.ErrRoomNotFound
				}
				return WithPvP(stub), "room_id"
			},
			"gvg": func() (Option, string) {
				return WithGvG(gvgLeaveStub{leave: func(context.Context, string, string) (gvg.LeaveResult, error) {
					if tc.err {
						return gvg.LeaveResult{}, gvg.ErrRoomNotFound
					}
					return gvg.LeaveResult{RoomName: tc.room, NewLeader: tc.newLeader}, nil
				}}), "room_id"
			},
		} {
			t.Run(kind+" "+tc.name, func(t *testing.T) {
				f := newBankGatewayFixture(t).gatewayFixture
				f.char.Name = "Hero"
				if tc.conflict {
					f.actions = []scheduling.ScheduledAction{{ID: "overdue", State: scheduling.StateProcessing, ExecuteAt: time.Now().Add(-time.Hour)}}
				}
				pc := playercontext.NewService(f, f, timertest.NewMemoryService(), playercontext.WithActivities(func(context.Context, string, string) ([]playercontext.Activity, error) {
					return []playercontext.Activity{{Kind: kind, ID: "r1", Phase: "recruiting", Role: "member", Actions: []string{kind + "_leave"}}}, nil
				}))
				service, param := setup()
				place := placelog.Place{Kind: placelog.KindQuestRoom, ID: "r1"}
				log := &fakePlaceLog{byPlace: map[placelog.Place][]placelog.Entry{}}
				router := f.router("rescue_request", timertest.NewMemoryService(), service, WithPlayerContext(pc), WithPlaceLog(log))
				status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"`+kind+`_leave","params":{"`+param+`":"r1"}}`, nil)
				if status != tc.status {
					t.Fatalf("status %d %s", status, raw)
				}
				rows := log.byPlace[place]
				for i := range rows {
					rows[i].OccurredAt = time.Time{}
				}
				if !slices.Equal(rows, tc.rows) || len(log.byPlace) > 1 {
					t.Fatalf("log = %+v, want %+v", log.byPlace, tc.rows)
				}
			})
		}
	}
}
