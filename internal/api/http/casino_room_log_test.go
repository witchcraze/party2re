package http

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"

	"github.com/witchcraze/party2re/internal/casino"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

// casinoTable seats Hero (leader), Peer and Third; only Hero plays through the Gateway.
func casinoTable(t *testing.T, game casino.GameType) (*casinoSceneFixture, *fakePlaceLog, http.Handler) {
	t.Helper()
	f, log, _, router := casinoLogRouter(t)
	f.char.Name = "Hero"
	f.room("room", game, true)
	if err := f.rooms.AddMember(context.Background(), casino.RoomMember{RoomID: "room", CharacterID: "third"}); err != nil {
		t.Fatal(err)
	}
	f.editMembers(func(m *casino.RoomMember) {
		m.CharacterName = map[string]string{"hero": "Hero", "peer": "Peer", "third": "Third"}[m.CharacterID]
	})
	return f, log, router
}

func (f *casinoSceneFixture) editMembers(edit func(*casino.RoomMember)) {
	f.t.Helper()
	ctx := context.Background()
	room, err := f.rooms.GetRoom(ctx, "room")
	if err != nil {
		f.t.Fatal(err)
	}
	members, err := f.rooms.ListMembers(ctx, "room")
	if err != nil {
		f.t.Fatal(err)
	}
	for i := range members {
		edit(&members[i])
	}
	if err := f.rooms.UpdateRoomDetail(ctx, casino.RoomDetail{Room: *room, Members: members}); err != nil {
		f.t.Fatal(err)
	}
}

func casinoCommand(t *testing.T, router http.Handler, action, params string) int {
	t.Helper()
	status, _ := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"`+action+`","params":{"room_id":"room"`+params+`}}`, nil)
	return status
}

// Each Hero command adds its public row and the room's announcement; nothing
// hidden from the other players is named before the game settles.
func TestCasinoGamesAnnounceToTheRoomLog(t *testing.T) {
	const paid = "場にコインを10枚出しました。"
	type play struct{ actor, action string }
	for _, tc := range []struct {
		name  string
		game  casino.GameType
		coins int64          // Hero's balance after the start, when not the default
		cards map[string]int // dealt cards, Doppel excepted
		plays []play         // "leave" is casino_room_leave
		want  []string       // rows after the start, oldest first
	}{
		{"indian raises then settles", casino.GameTypeIndian, 0, map[string]int{"hero": 12, "peer": 2, "third": 6},
			[]play{{"peer", "call"}, {"third", "call"}, {"hero", "call"}, {"peer", "showdown"}, {"third", "fold"}, {"hero", "call"}},
			[]string{"＠つづける " + paid, "決着がつかず、次の周に進みます。1回に出すコインは20枚になりました。",
				"＠つづける 場にコインを20枚出しました。", "Heroさんの勝ちです。コインを90枚受け取りました。"}},
		{"indian waits for the others", casino.GameTypeIndian, 0, nil, []play{{"hero", "fold"}}, []string{"＠おりる " + paid}},
		{"indian eliminates the leader", casino.GameTypeIndian, 10, map[string]int{"hero": 1, "peer": 12, "third": 6},
			[]play{{"peer", "showdown"}, {"third", "showdown"}, {"hero", "showdown"}},
			[]string{"＠しょうぶ " + paid, "Peerさんの勝ちです。コインを30枚受け取りました。\nHeroさんはコインが尽きたため、部屋を出ました。\n新しいリーダーはPeerさんです。"}},
		{"highlow hides the high call", casino.GameTypeHighLow, 0, nil, []play{{"hero", "high"}}, []string{"＠？？？ " + paid}},
		{"highlow hides the low call", casino.GameTypeHighLow, 0, nil, []play{{"hero", "low"}}, []string{"＠？？？ " + paid}},
		{"highlow hides the fold", casino.GameTypeHighLow, 0, nil, []play{{"hero", "fold"}}, []string{"＠？？？ " + paid}},
		{"highlow splits the pot", casino.GameTypeHighLow, 0, map[string]int{"hero": 12, "peer": 2, "third": 6},
			[]play{{"peer", "low"}, {"third", "call"}, {"hero", "high"}},
			[]string{"＠？？？ " + paid, "ハイの最強カードはＫでした。\nHeroさんの勝ちです。コインを15枚受け取りました。\nロウの最弱カードは３でした。\nPeerさんの勝ちです。コインを15枚受け取りました。"}},
		{"highlow everyone folds", casino.GameTypeHighLow, 0, nil, []play{{"peer", "fold"}, {"third", "fold"}, {"hero", "fold"}},
			[]string{"＠？？？ " + paid, "勝者なしで決着しました。場のコインは誰にも渡りません。"}},
		{"doppel hides the mark", casino.GameTypeDoppel, 0, nil, []play{{"hero", "★"}, {"hero", "●"}},
			[]string{"マークを決めました。" + paid, "マークを選び直しました。"}},
		{"doppel child wins and leads", casino.GameTypeDoppel, 0, nil, []play{{"peer", "●"}, {"third", "★"}, {"hero", "●"}},
			[]string{"マークを決めました。" + paid, "親のHeroさんのマークは●でした。\nPeerさんの勝ちです。コインを30枚受け取りました。\n新しいリーダーはPeerさんです。"}},
		{"doppel parent wins", casino.GameTypeDoppel, 0, nil, []play{{"peer", "★"}, {"third", "◆"}, {"hero", "●"}},
			[]string{"マークを決めました。" + paid, "親のHeroさんのマークは●でした。\n同じマークを選んだ人はいません。\nHeroさんの勝ちです。コインを30枚受け取りました。"}},
		// nigeru assigns $npc_com, so the handover replaces the settlement (_casino.cgi:230-235).
		{"leader leaves and settles", casino.GameTypeIndian, 0, map[string]int{"hero": 12, "peer": 2, "third": 6},
			[]play{{"peer", "showdown"}, {"third", "showdown"}, {"hero", "leave"}}, []string{"＠にげる", "新しいリーダーはPeerさんです。"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, log, router := casinoTable(t, tc.game)
			if status := casinoCommand(t, router, "casino_room_start", ""); status != 200 {
				t.Fatalf("start: %d", status)
			}
			if tc.cards != nil {
				f.editMembers(func(m *casino.RoomMember) { m.Card = tc.cards[m.CharacterID] })
			}
			if tc.coins != 0 {
				f.accounts.coins = map[string]int64{"hero": tc.coins}
			}
			for _, p := range tc.plays {
				status := 200
				switch {
				case p.action == "leave":
					status = casinoCommand(t, router, "casino_room_leave", "")
				case p.actor == "hero":
					status = casinoCommand(t, router, "casino_room_action", `,"action":"`+p.action+`"`)
				default:
					if _, err := f.service.PlayRoomAction(context.Background(), "room", p.actor, p.action); err != nil {
						t.Fatal(err)
					}
				}
				if status != 200 {
					t.Fatalf("%v: %d", p, status)
				}
			}
			var got []string
			for _, row := range slices.Backward(log.byPlace[casinoRoomPlace("room")]) {
				if npc := row.SpeakerKind == placelog.SpeakerNPC; row.RecipientCharacterID != "" || npc != (row.Name == "＠") || !npc && row.Name != "Hero" {
					t.Fatalf("row speaker: %+v", row)
				}
				got = append(got, row.Text)
			}
			if want := append([]string{"＠かいし", "ゲームが始まりました。"}, tc.want...); !slices.Equal(got, want) {
				t.Fatalf("rows:\n%q\nwant:\n%q", got, want)
			}
			if len(log.byPlace) != 1 {
				t.Fatalf("rows outside the room: %+v", log.byPlace)
			}
		})
	}
}

// Rejections write nothing, and a lost row never fails a committed command.
func TestCasinoRoomLogRejectionAndAppendFailure(t *testing.T) {
	f, log, router := casinoTable(t, casino.GameTypeIndian)
	if status := casinoCommand(t, router, "casino_room_action", `,"action":"call"`); status != http.StatusConflict || len(log.byPlace) != 0 {
		t.Fatalf("play before the start: %d %+v", status, log.byPlace)
	}
	if status := casinoCommand(t, router, "casino_room_start", ""); status != 200 {
		t.Fatalf("start: %d", status)
	}
	if status := casinoCommand(t, router, "casino_room_action", `,"action":"bluff"`); status != http.StatusBadRequest || len(log.byPlace[casinoRoomPlace("room")]) != 2 {
		t.Fatalf("invalid declaration: %d %+v", status, log.byPlace)
	}
	log.err = errors.New("log down")
	if status := casinoCommand(t, router, "casino_room_action", `,"action":"call"`); status != 200 {
		t.Fatalf("append failure failed the declaration: %d", status)
	}
	if m, err := f.rooms.GetMember(context.Background(), "room", "hero"); err != nil || m.Action != casino.MemberAction(casino.ActionCall) || f.accounts.coins["hero"] != 990 {
		t.Fatalf("append failure undid the declaration: %+v %v %v", m, f.accounts.coins, err)
	}
}

// An exit offered by an activity conflict still writes to the room it leaves.
func TestCasinoExitFromActivityConflictLogsInTheRoom(t *testing.T) {
	f, log, router := casinoTable(t, casino.GameTypeIndian)
	f.facts = []playercontext.Activity{
		{Kind: "casino", ID: "room", Role: "leader", Phase: string(casino.RoomStatusWaiting), Actions: []string{"casino_room_leave", "casino_room_start"}},
		{Kind: "pvp", ID: "arena", Role: "member", Phase: "recruiting"},
	}
	if status, response := navigationGET(t, router); status != 200 || response.Scene.Kind != "activity_conflict" {
		t.Fatalf("scene before the exit: %d %s", status, response.Scene.Kind)
	}
	if status := casinoCommand(t, router, "casino_room_leave", ""); status != 200 {
		t.Fatalf("leave: %d", status)
	}
	rows := log.byPlace[casinoRoomPlace("room")]
	if len(log.byPlace) != 1 || len(rows) != 2 || rows[1].Text != "＠にげる" || rows[0].Text != "新しいリーダーはPeerさんです。" {
		t.Fatalf("rows: %+v", log.byPlace)
	}
}

// A spectator's and the last participant's exits are private but keep the
// wait reload sets (_casino.cgi:209-228).
func TestCasinoPrivateExitsKeepTheWait(t *testing.T) {
	for _, spectating := range []bool{false, true} {
		f, log, _, _ := casinoLogRouter(t)
		var waits timer.Service = timertest.NewMemoryService()
		f.waits = &waits
		router := f.router(WithPlaceLog(log))
		f.room("room", casino.GameTypeIndian, !spectating)
		var err error
		if spectating {
			_, err = f.service.SpectateRoom(context.Background(), "room", "hero", "secret")
		} else {
			err = f.rooms.RemoveMember(context.Background(), "room", "peer")
		}
		if err != nil {
			t.Fatal(err)
		}
		status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"casino_room_leave","params":{"room_id":"room"}}`, nil)
		if status != 200 || waitMS(t, raw) <= 0 || len(log.byPlace) != 0 {
			t.Fatalf("spectating %v: %d wait %d rows %+v", spectating, status, waitMS(t, raw), log.byPlace)
		}
	}
}
