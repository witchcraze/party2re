package http

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/witchcraze/party2re/internal/casino"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

// Public lobby commands write the actor's row and any ＠バニー reply to the
// lobby and keep the wait (lib/system.cgi:637-676).
func TestCasinoLobbyCommandsEcho(t *testing.T) {
	actor := func(text string) placelog.Entry {
		return placelog.Entry{SpeakerKind: placelog.SpeakerCharacter, SpeakerCharacterID: "hero", Name: "Hero", Color: "#00ff00", Text: text}
	}
	bunny := func(text string) placelog.Entry {
		return placelog.Entry{SpeakerKind: placelog.SpeakerNPC, Name: "@バニー", Color: npcColor, Text: text}
	}
	for _, tc := range []struct {
		name, action, params string
		want                 []placelog.Entry // oldest first
	}{
		{"exchange", "casino_exchange", `{"coins":6}`, []placelog.Entry{actor("＠りょうがえ>6"), bunny("はい、コイン6枚です。お確かめくださいね☆")}},
		{"one prize", "casino_prize_exchange", `{"cost_coins":100,"count":1}`, []placelog.Entry{actor("＠こうかん>100枚"), bunny("{item}を1個、Heroさんの預かり所へ届けました。お代のコイン100枚、確かにいただきましたよ☆")}},
		{"prizes", "casino_prize_exchange", `{"cost_coins":100,"count":2}`, []placelog.Entry{actor("＠こうかん>100枚×2"), bunny("{item}を2個、Heroさんの預かり所へ届けました。お代のコイン200枚、確かにいただきましたよ☆")}},
		{"doppel with password", "casino_room_create", `{"name":"cards","game_type":"doppel","speed":18,"max_players":2,"rate":10,"password":"pw","allow_spectators":true}`,
			[]placelog.Entry{actor("＠ドッペル>cards＠賭けコイン10枚＠参加人数>2人＠まったり＠合言葉>必要")}},
		{"indian", "casino_room_create", `{"name":"poker","game_type":"indian","speed":12,"max_players":4,"rate":10,"allow_spectators":false}`,
			[]placelog.Entry{actor("＠インディアン>poker＠レート10＠参加人数>4人＠さくさく")}},
		{"highlow", "casino_room_create", `{"name":"hl","game_type":"highlow","speed":28,"max_players":3,"rate":5,"allow_spectators":true}`,
			[]placelog.Entry{actor("＠ハイロウ>hl＠レート5＠参加人数>3人＠じっくり")}},
		{"join drops the password", "casino_room_join", `{"room_id":"room","password":"secret"}`, []placelog.Entry{actor("＠さんか>poker-room")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			log, run := casinoEchoRouter(t)
			prize, _ := casino.GetPrizeByCost(100)
			status, raw := run(tc.action, tc.params)
			if status != 200 || waitMS(t, raw) <= 0 || len(log.rows) != len(tc.want) || log.places[0] != casinoLobbyPlace {
				t.Fatalf("%d %s wait %d rows %+v places %v", status, raw["error"], waitMS(t, raw), log.rows, log.places)
			}
			for i, want := range tc.want {
				got := log.rows[len(log.rows)-1-i]
				got.OccurredAt = want.OccurredAt
				want.Text = strings.ReplaceAll(want.Text, "{item}", prize.ItemName)
				if got != want {
					t.Fatalf("row %d = %+v, want %+v", i, got, want)
				}
			}
		})
	}
}

// Private $mes replies (＠けんがく, ＄すろっと) and rejections write nothing;
// ＠けんがく still waits through reload (lib/system.cgi:438-440).
func TestCasinoLobbyPrivateOutcomesAppendNothing(t *testing.T) {
	for _, tc := range []struct {
		name, action, params string
		status               int
		waits                bool
	}{
		{"spectate", "casino_room_spectate", `{"room_id":"room","password":"secret"}`, 200, true},
		{"slot", "casino_slot", `{"bet":1}`, 200, false},
		{"wrong password", "casino_room_join", `{"room_id":"room","password":"guess"}`, 403, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			log, run := casinoEchoRouter(t)
			status, raw := run(tc.action, tc.params)
			if status != tc.status || len(log.rows) != 0 {
				t.Fatalf("%d %s rows %+v", status, raw["error"], log.rows)
			}
			if status == 200 && (waitMS(t, raw) > 0) != tc.waits {
				t.Fatalf("wait %d", waitMS(t, raw))
			}
			if tc.action == "casino_room_spectate" {
				var res struct {
					Message string `json:"message"`
				}
				if err := json.Unmarshal(raw["result"], &res); err != nil || res.Message != "poker-roomの見学を始めます。" {
					t.Fatalf("spectate message %q err %v", res.Message, err)
				}
			}
		})
	}
}

// casinoEchoRouter is the lobby with room "room" (named poker-room), a place log and the legacy action wait.
func casinoEchoRouter(t *testing.T) (*fakePlaceLog, func(action, params string) (int, map[string]json.RawMessage)) {
	t.Helper()
	f := newCasinoSceneFixture(t)
	var waits timer.Service = timertest.NewMemoryService()
	f.waits = &waits
	f.room("room", casino.GameTypeIndian, false)
	room, err := f.rooms.GetRoom(context.Background(), "room")
	if err != nil {
		t.Fatal(err)
	}
	room.Name = "poker-room" // distinct from the ID, which rows must not show
	if err := f.rooms.UpdateRoom(context.Background(), *room); err != nil {
		t.Fatal(err)
	}
	f.char.Name, f.char.Color = "Hero", "#00ff00"
	f.reads.CasinoService = &casinoCounter{CasinoService: f.service, spin: casino.SpinResult{Reels: [3]casino.SlotSymbol{casino.SymbolCherry, casino.SymbolNote, casino.SymbolSeven}}} // exchanges and slots need the economy
	log := &fakePlaceLog{}
	router := f.router(WithPlaceLog(log))
	return log, func(action, params string) (int, map[string]json.RawMessage) {
		t.Helper()
		if strings.HasPrefix(action, "casino_room_") && action != "casino_room_create" {
			f.store.selection.Subject = playercontext.Subject{Kind: "room", ID: "room"} // entry is offered for the selected room
		}
		return gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"`+action+`","params":`+params+`}`, nil)
	}
}
