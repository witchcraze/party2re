package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/scheduling"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil/gvgtest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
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
		{"kick", nil, 200, "Allyを部屋から外しました。"},
		{"not leader", gvg.ErrNotRoomLeader, 403, "メンバーを外せるのはリーダーだけです。"},
		{"kick self", gvg.ErrCannotKickSelf, 422, "自分自身を部屋から外すことはできません。"},
		{"started", gvg.ErrMatchAlreadyStarted, 422, "進行中のため、メンバーを外せません。"},
		{"room gone", gvg.ErrRoomNotFound, 404, "ギルド戦の部屋が見つかりません"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newGatewayFixture(t)
			pc := playercontext.NewService(f, f, timertest.NewMemoryService(), StandingIn("town"), playercontext.WithActivities(func(context.Context, string, string) ([]playercontext.Activity, error) {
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
				log.rows[1].RecipientCharacterID != "ally" || log.rows[1].Text != "clanwarのリーダーHeroにより部屋から外されました。" ||
				log.rows[0].SpeakerCharacterID != "hero" || log.rows[0].RecipientCharacterID != "" || log.rows[0].Text != "＠きっく>Ally Allyを部屋から外しました。" {
				t.Fatalf("kick log %+v at %+v", log.rows, log.places)
			}
		})
	}
}

func TestGvGKickGatewayRecoversOwnedResultWithoutLobbyActivity(t *testing.T) {
	f := newGatewayFixture(t)
	hasLobby := true
	reported := false
	stub := gvgKickStub{
		err: errors.New("mapping unavailable"),
		replay: func() (*gvg.KickResult, error) {
			if hasLobby {
				return nil, nil
			}
			already := reported
			reported = true
			return &gvg.KickResult{RoomName: "clanwar", LeaderName: "Hero", TargetName: "Ally", AlreadyReported: already}, nil
		},
	}
	pc := playercontext.NewService(f, f, timertest.NewMemoryService(), StandingIn("town"), playercontext.WithActivities(func(context.Context, string, string) ([]playercontext.Activity, error) {
		if !hasLobby {
			return nil, nil
		}
		return []playercontext.Activity{{Kind: "gvg", ID: "g1", Phase: gvg.StatusRecruiting, Role: "leader", Actions: []string{"gvg_kick"}}}, nil
	}))
	log := &fakePlaceLog{}
	router := f.router("rescue_request", timertest.NewMemoryService(), WithGvG(stub), WithPlayerContext(pc), WithPlaceLog(log))
	const kick = `{"action":"gvg_kick","params":{"room_id":"g1","target_character_id":"ally"}}`
	if status, raw := gatewayRequest(t, router, "hero", "session", "application/json", kick, nil); status != 500 || len(log.rows) != 0 {
		t.Fatalf("interrupted kick: status=%d response=%s rows=%+v", status, raw, log.rows)
	}
	hasLobby = false
	for range 2 {
		status, raw := gatewayRequest(t, router, "hero", "session", "application/json", kick, nil)
		if status != 200 || !strings.Contains(string(raw["result"]), "Allyを部屋から外しました。") {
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
	pc := playercontext.NewService(f, f, timertest.NewMemoryService(), StandingIn("town"))
	log := &fakePlaceLog{}
	router := f.router("rescue_request", timertest.NewMemoryService(), WithGvG(stub), WithPlayerContext(pc), WithPlaceLog(log))
	const kick = `{"action":"gvg_kick","params":{"room_id":"g1","target_character_id":"ally"}}`
	for range 2 {
		status, raw := gatewayRequest(t, router, "hero", "session", "application/json", kick, nil)
		if status != 200 || !strings.Contains(string(raw["result"]), "Allyを部屋から外しました。") {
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
		{"paid delivery", `{"action":"gvg_leave","params":{"room_id":"g1"}}`, gvg.LeaveResult{Delivery: &gvg.DeliveryOutcome{ItemName: "癒しの湧き水", Paid: true}}, nil, 200, 1, "酒場から注文の癒しの湧き水が到着しました。"},
		{"unpaid delivery", `{"action":"gvg_leave","params":{"room_id":"g1"}}`, gvg.LeaveResult{Delivery: &gvg.DeliveryOutcome{ItemName: "完熟トマトジュース"}}, nil, 200, 1, "酒場から完熟トマトジュースが到着しましたが、所持金が足りず受け取れませんでした。"},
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
			pc := playercontext.NewService(f, f, timertest.NewMemoryService(), StandingIn("town"), playercontext.WithActivities(func(context.Context, string, string) ([]playercontext.Activity, error) {
				return []playercontext.Activity{{Kind: "gvg", ID: "g1", Phase: gvg.StatusRecruiting, Role: "member", Actions: []string{"gvg_leave"}}}, nil
			}))
			router := f.router("rescue_request", timertest.NewMemoryService(), WithGvG(stub), WithPlayerContext(pc))
			status, raw := gatewayRequest(t, router, "hero", "session", "application/json", tc.body, nil)
			if status != tc.status || calls != tc.calls {
				t.Fatalf("status %d calls %d: %s", status, calls, raw)
			}
			if status == 200 {
				assertLeaveResult(t, raw, "戦闘から離脱しました。", tc.notice)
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
		{"pre-start refund", pvp.LeaveResult{RefundedBet: 50}, "戦闘から離脱しました。\n賭け金50 Gを返却しました。", ""},
		{"after start with delivery", pvp.LeaveResult{Delivery: &pvp.DeliveryOutcome{ItemName: "癒しの湧き水", Paid: true}}, "戦闘から離脱しました。", "酒場から注文の癒しの湧き水が到着しました。"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newGatewayFixture(t)
			pc := playercontext.NewService(f, f, timertest.NewMemoryService(), StandingIn("town"), playercontext.WithActivities(func(context.Context, string, string) ([]playercontext.Activity, error) {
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

// GvG かいし rejections.
func TestGvGRunRejectionTexts(t *testing.T) {
	for _, tc := range []struct {
		err           error
		status        int
		code, message string
	}{
		{gvg.RoundLimitError{Round: 11}, 422, "GVG_ROUND_LIMIT", "11ラウンドになっても勝敗が決まりませんでした。「＠にげる」で部屋から出てください。"},
		{gvg.ErrNeedAtLeastTwoGuilds, 422, "GVG_NO_OPPONENT", "対戦相手となる別のギルドがそろっていません。"},
		{fmt.Errorf("start: %w", gvg.ErrNeedAtLeastTwoGuilds), 422, "GVG_NO_OPPONENT", "対戦相手となる別のギルドがそろっていません。"},
		{gvg.ErrNotRoomLeader, 403, "GVG_NOT_LEADER", "最初の「＠かいし」を実行できるのはリーダーだけです。"},
		{gvg.ErrMatchFinished, 422, "GVG_MATCH_FINISHED", "このギルド戦は終了しています。「＠にげる」で退室してください。"},
		{gvg.ErrNotDecided, 422, "GVG_NOT_DECIDED", "まだ勝負がついていません。"},
	} {
		status, detail := runRejection(tc.err)
		if status != tc.status || detail.Code != tc.code || detail.Message != tc.message {
			t.Errorf("%v: %d %+v", tc.err, status, detail)
		}
	}
}

// GvG create and join rejections (quest.cgi:474–566,928–1101).
func TestGvGEntryRejectionTexts(t *testing.T) {
	for _, tc := range []struct {
		err           error
		status        int
		code, message string
	}{
		{gvg.ErrRoomNotFound, 404, "GVG_ROOM_NOT_FOUND", "参加先のクエストはすでに解散しています。一覧を読み直してください。"},
		{gvg.ErrInvalidPassword, 403, "GVG_PASSWORD_MISMATCH", "合言葉が一致しないため、参加できません。入力を確認してください。"},
		{gvg.ErrMatchAlreadyStarted, 409, "GVG_NOT_RECRUITING", "すでに進行中のため、途中からは参加できません。"},
		{gvg.ErrRoomFull, 409, "GVG_ROOM_FULL", "満員のため参加できません。"},
		{gvg.ErrGuildMemberLimitExceeded, 409, "GVG_GUILD_LIMIT", "同じギルドから参加できるのは4人までです。"},
		{fmt.Errorf("join: %w", gvg.ErrGuildMemberLimitExceeded), 409, "GVG_GUILD_LIMIT", "同じギルドから参加できるのは4人までです。"},
		{gvg.ErrActorNotInGuild, 422, "GVG_NOT_IN_GUILD", "ギルドに所属していないため、ギルド戦には入れません。"},
		{gvg.ErrFriendlyGuildCannotBattle, 422, "GVG_FRIENDLY_GUILD", "所属ギルドが仲良しギルドのため、ギルド戦には入れません。"},
		{fmt.Errorf("create: %w", gvg.ErrFriendlyGuildCannotBattle), 422, "GVG_FRIENDLY_GUILD", "所属ギルドが仲良しギルドのため、ギルド戦には入れません。"},
		{gvg.ErrInvalidMaxMembers, 422, "GVG_INVALID_MEMBERS", "参加人数を選び直してください"},
		{gvg.ErrInvalidStage, 422, "GVG_INVALID_STAGE", "この会場では対戦できません"},
		{gvg.ErrInvalidTargetWins, 422, "GVG_INVALID_TARGET_WINS", "勝利に必要な回数を選び直してください"},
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
	handover := placelog.Entry{SpeakerKind: placelog.SpeakerNPC, Name: "＠", Color: npcColor, Text: "冒険のリーダーはAllyに引き継がれました。"}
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
				pc := playercontext.NewService(f, f, timertest.NewMemoryService(), StandingIn("town"), playercontext.WithActivities(func(context.Context, string, string) ([]playercontext.Activity, error) {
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

type failingSaveGvGRoomRepo struct {
	*gvgtest.MemoryRoomRepository
	failSave atomic.Bool
}

func (r *failingSaveGvGRoomRepo) SaveRoom(ctx context.Context, room gvg.GvGRoom, members []gvg.GvGMember) error {
	if r.failSave.Load() {
		return errors.New("injected gvg valkey save failure")
	}
	return r.MemoryRoomRepository.SaveRoom(ctx, room, members)
}

type stubGvGGuildRepo struct {
	guilds     map[string]guild.Guild
	charGuilds map[string]string
}

func (r *stubGvGGuildRepo) GetGuild(_ context.Context, id string) (guild.Guild, []guild.Member, error) {
	return r.guilds[id], nil, nil
}

func (r *stubGvGGuildRepo) GetGuildByCharacter(_ context.Context, charID string) (guild.Guild, guild.Member, error) {
	return r.guilds[r.charGuilds[charID]], guild.Member{CharacterID: charID}, nil
}

type stubGvGExitClaimRepo struct {
	claims map[string]gvg.ExitClaimState
}

func (r *stubGvGExitClaimRepo) FindRoomExitClaim(_ context.Context, roomID, charID, joinID string) (gvg.ExitClaimState, error) {
	st, ok := r.claims[roomID+":"+charID+":"+joinID]
	st.AlreadyClaimed = ok
	return st, nil
}

func (r *stubGvGExitClaimRepo) ClaimRoomExitForUpdate(_ context.Context, roomID, charID, joinID string) (gvg.ExitClaimState, error) {
	key := roomID + ":" + charID + ":" + joinID
	if st, ok := r.claims[key]; ok {
		st.AlreadyClaimed = true
		return st, nil
	}
	r.claims[key] = gvg.ExitClaimState{}
	return gvg.ExitClaimState{}, nil
}

func (r *stubGvGExitClaimRepo) MarkExitDeliveryDone(_ context.Context, roomID, charID, joinID string) error {
	key := roomID + ":" + charID + ":" + joinID
	st := r.claims[key]
	st.DeliveryDone = true
	r.claims[key] = st
	return nil
}

type stubGvGSettler struct{}

func (stubGvGSettler) ApplyPostBattleResult(context.Context, battle.ApplyPostBattleRequest) (battle.ApplyPostBattleResponse, error) {
	return battle.ApplyPostBattleResponse{}, nil
}

func TestGvGLeaveRecoveryPlaceLog(t *testing.T) {
	for _, tc := range []struct {
		name         string
		recoverByOwn bool
	}{
		{name: "recovered by own retry", recoverByOwn: true},
		{name: "recovered by another command", recoverByOwn: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			gw := newGatewayFixture(t)
			gw.char.Name, gw.char.PlayerID, gw.char.Color = "Hero", "p-hero", "#FF3333"
			ally := corecharacter.Character{ID: "ally", PlayerID: "p-ally", Name: "Ally", Color: "#33CCFF", Stats: corecharacter.Stats{HP: 100, MaxHP: 100}}
			rival := corecharacter.Character{ID: "rival", PlayerID: "p-rival", Name: "Rival", Color: "#33FF33", Stats: corecharacter.Stats{HP: 100, MaxHP: 100}}
			store := &pvpKickLogStore{
				pvpKickWaitStore: &pvpKickWaitStore{
					gatewayFixture: gw,
					Service:        timertest.NewMemoryService(),
					chars:          map[string]corecharacter.Character{"hero": gw.char, "ally": ally, "rival": rival},
					waits:          make(map[string]time.Time),
				},
			}
			rooms := &failingSaveGvGRoomRepo{MemoryRoomRepository: gvgtest.NewMemoryRoomRepository()}
			guilds := &stubGvGGuildRepo{
				guilds: map[string]guild.Guild{
					"g1": {ID: "g1", Name: "Crimson", Color: "#FF3333"},
					"g2": {ID: "g2", Name: "Azure", Color: "#33CCFF"},
				},
				charGuilds: map[string]string{"hero": "g1", "ally": "g1", "rival": "g2"},
			}
			svc, err := gvg.NewService(
				rooms, guilds, store,
				gvg.WithPostBattleSettler(stubGvGSettler{}),
				gvg.WithExitClaimRepository(&stubGvGExitClaimRepo{claims: map[string]gvg.ExitClaimState{}}),
				gvg.WithTransactionProvider(txtest.Passthrough{}),
			)
			if err != nil {
				t.Fatal(err)
			}
			nav := &gatewayNavigationStore{selection: playercontext.Selection{Destination: "quest"}}
			pc := playercontext.NewService(store, store, timertest.NewMemoryService(),
				playercontext.WithNavigation(nav, playercontext.SceneDefinition{ID: "town"}, playercontext.SceneDefinition{ID: "quest", Parent: "town"}),
				playercontext.WithActivities(func(ctx context.Context, _, actor string) ([]playercontext.Activity, error) {
					detail, err := svc.GetCharacterRoom(ctx, actor)
					if err != nil {
						return nil, nil
					}
					return []playercontext.Activity{{Kind: "gvg", ID: detail.Room.ID, Phase: detail.Room.Status, Round: detail.Room.Round, Role: "member", Actions: []string{"gvg_leave", "place_say"}}}, nil
				}),
			)
			placeLog := &fakePlaceLog{byPlace: map[placelog.Place][]placelog.Entry{}}
			h, err := NewTestHandler(store, store, &struct{ AdventureService }{}, &struct{ ShopService }{}, WithGvG(svc), WithPlayerContext(pc), WithPlaceLog(placeLog))
			if err != nil {
				t.Fatal(err)
			}
			router := h.Router()

			room, err := svc.CreateRoom(ctx, "hero", gvg.CreateRoomRequest{Name: "ClanWar", MaxMembers: 4, TargetWins: 1})
			if err != nil {
				t.Fatal(err)
			}
			for _, id := range []string{"ally", "rival"} {
				if _, err := svc.JoinRoom(ctx, id, room.Room.ID, ""); err != nil {
					t.Fatal(err)
				}
			}

			rooms.failSave.Store(true)
			if status, _ := gatewayRequest(t, router, "hero", "p-hero", "application/json", `{"action":"gvg_leave","params":{"room_id":"`+room.Room.ID+`"}}`, nil); status != http.StatusInternalServerError {
				t.Fatalf("expected 500 on SaveRoom failure, got %d", status)
			}
			rooms.failSave.Store(false)
			if len(placeLog.byPlace) != 0 {
				t.Fatalf("failed gvg_leave logged prematurely: %+v", placeLog.byPlace)
			}

			if tc.recoverByOwn {
				if status, raw := gatewayRequest(t, router, "hero", "p-hero", "application/json", `{"action":"gvg_leave","params":{"room_id":"`+room.Room.ID+`"}}`, nil); status != http.StatusOK {
					t.Fatalf("gvg_leave retry failed: %d %s", status, raw)
				}
			} else {
				if status, raw := gatewayRequest(t, router, "ally", "p-ally", "application/json", `{"action":"place_say","params":{"text":"hello"}}`, nil); status != http.StatusOK {
					t.Fatalf("place_say recovery failed: %d %s", status, raw)
				}
			}

			req := httptest.NewRequest(http.MethodGet, "/api/v1/characters/ally/context", nil)
			req.Header.Set("Authorization", "Bearer p-ally")
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("GET context(ally): %d %s", rec.Code, rec.Body.String())
			}
			var out PlayerContextResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
			got := out.Scene.PlaceLog
			for i := range got {
				got[i].OccurredAt = time.Time{}
			}
			want := []PlaceLogEntry{
				{SpeakerKind: "npc", Name: "＠", Color: npcColor, Text: "ClanWarのリーダーはAllyに引き継がれました。"},
				{SpeakerKind: "character", Name: "Hero", Color: "#FF3333", Text: "＠にげる"},
			}
			if !tc.recoverByOwn {
				want = append([]PlaceLogEntry{{SpeakerKind: "character", Name: "Ally", Color: "#33CCFF", Text: "hello"}}, want...)
			}
			if !slices.Equal(got, want) {
				t.Fatalf("scene.place_log = %+v, want %+v", got, want)
			}
			// Further retries add nothing.
			writesBefore := placeLog.writes
			if _, err := svc.LeaveRoom(ctx, "hero", room.Room.ID); !errors.Is(err, gvg.ErrCharacterNotInRoom) {
				t.Fatalf("repeated gvg LeaveRoom = %v, want ErrCharacterNotInRoom", err)
			}
			if placeLog.writes != writesBefore {
				t.Fatalf("repeated retry wrote extra place_log rows: %d -> %d", writesBefore, placeLog.writes)
			}
		})
	}
}

// The creation forms start from the schema defaults, which must be what the services apply to an omitted field
// (quest.cgi: $min_bet, the preselected maximum members and 1回先勝).
func TestQuestCreationSchemaDefaultsMatchServiceFallbacks(t *testing.T) {
	want := map[string]map[string]int{
		"pvp_create":     {"bet": pvp.MinBet, "max_members": pvp.MaxMembers, "target_wins": runhost.MinTargetWins},
		"gvg_create":     {"max_members": gvg.MaxMembers, "target_wins": runhost.MinTargetWins},
		"party_create":   {"max_members": party.MaxPartyMembers},
		"dungeon_create": {"max_members": party.MaxPartyMembers},
	}
	for action, fields := range want {
		var schema struct {
			Properties map[string]struct{ Default json.RawMessage }
		}
		if err := json.Unmarshal(contextParamsSchemas[action], &schema); err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		for name, value := range fields {
			if got := string(schema.Properties[name].Default); got != strconv.Itoa(value) {
				t.Errorf("%s.%s default = %q, want %d", action, name, got, value)
			}
		}
	}
}

func TestMatchTargetWinsBounds(t *testing.T) {
	for _, id := range []string{"pvp_create", "gvg_create"} {
		action, err := new(Handler).contextAction(t.Context(), id, nil, playercontext.Result{})
		if err != nil {
			t.Fatal(err)
		}
		for max, raw := range map[int]json.RawMessage{4: contextParamsSchemas[id], 3: action.ParamsSchema} {
			var schema struct {
				Properties map[string]struct{ Minimum, Maximum int }
			}
			if err := json.Unmarshal(raw, &schema); err != nil {
				t.Fatal(err)
			}
			if wins := schema.Properties["target_wins"]; wins.Minimum != 1 || wins.Maximum != max {
				t.Errorf("%s target_wins = %+v, want 1–%d", id, wins, max)
			}
		}
	}
}
