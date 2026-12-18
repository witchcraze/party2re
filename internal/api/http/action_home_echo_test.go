package http

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/home"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
)

// homeEchoRouter is an owned Home with a place log and the legacy action wait.
func homeEchoRouter(t *testing.T) (*homeSceneFixture, *gatewayNavigationStore, *fakePlaceLog, func(string) (int, map[string]json.RawMessage)) {
	t.Helper()
	log := &fakePlaceLog{}
	f, store, router := homeSceneRouterWith(t, true, WithPlaceLog(log), WithCharacterNames(letterNames{"Bob": "bob"}))
	f.char.Color = "#00ff00"
	run := func(body string) (int, map[string]json.RawMessage) {
		t.Helper()
		status, raw := gatewayRequest(t, router, "hero", "session", "application/json", body, nil)
		// Public rows keep the wait; private and rejected outcomes release it.
		if w := waitMS(t, raw); (w > 0) != (len(log.rows) > 0) {
			t.Fatalf("%s: wait %d with rows %+v", body, w, log.rows)
		}
		return status, raw
	}
	return f, store, log, run
}

func used(name string, o home.HomeItemOutcome, deferred bool) *home.UseHomeItemResult {
	return &home.UseHomeItemResult{Action: "consumed", ItemName: name, Kind: 3, Consumed: true, Deferred: deferred, Outcome: &o}
}

func TestHomeCommandsEcho(t *testing.T) {
	actor := func(text string) placelog.Entry {
		return placelog.Entry{SpeakerKind: placelog.SpeakerCharacter, SpeakerCharacterID: "hero", Name: "Hero", Color: "#00ff00", Text: text}
	}
	npc := func(name, text string) placelog.Entry {
		return placelog.Entry{SpeakerKind: placelog.SpeakerNPC, Name: name, Color: npcColor, Text: text}
	}
	recipe := used("基本錬金レシピ", home.HomeItemOutcome{Effect: home.HomeItemEffectRecipeLearned, Recipe: &home.LearnedRecipe{BaseName: "薬草", MaterialName: "毒消し草"}}, false)
	for _, tc := range []struct {
		name, body string
		item       *home.UseHomeItemResult
		want       []placelog.Entry // oldest first
	}{
		{"sleep", `{"action":"home_sleep","params":{"target_home_id":"hero"}}`, nil, []placelog.Entry{actor("＠ねる Heroはベッドにもぐりこんだ！")}},
		{"color", `{"action":"home_color","params":{"color":"#FF3333"}}`, nil,
			[]placelog.Entry{{SpeakerKind: placelog.SpeakerCharacter, SpeakerCharacterID: "hero", Name: "Hero", Color: "#FF3333", Text: "＠からー>#FF3333 カラーを#FF3333に変更しました"}}},
		{"item appends to the actor row", `{"action":"home_item_use","params":{"instance_id":"i1","source":"depot"}}`, nil,
			[]placelog.Entry{actor("＠つかう>小さなメダル 小さなメダルをつかった！メダル伯爵にメダルを１枚献上しました")}},
		{"item answers as the NPC", `{"action":"home_item_use","params":{"instance_id":"i1","source":"depot"}}`,
			used("福袋", home.HomeItemOutcome{Effect: home.HomeItemEffectRewardItems, Items: []string{"薬草"}}, false),
			[]placelog.Entry{actor("＠つかう>福袋 福袋をつかった！"), npc("＠", "なんと、福袋の中身は 薬草 だった！")}},
		{"deferred Depot item is not announced", `{"action":"home_item_use","params":{"instance_id":"i1","source":"depot"}}`,
			used("異封の鍵", home.HomeItemOutcome{Effect: home.HomeItemEffectSealedBoxOpened, Items: []string{"A"}}, true),
			[]placelog.Entry{actor("＠つかう>異封の鍵"), npc("＠", "異封の鍵をつかって異封の箱は開けた！　なんと中には A が入っていた")}},
		{"recipe replaces the row", `{"action":"home_item_use","params":{"instance_id":"i1","source":"depot"}}`, recipe,
			[]placelog.Entry{actor("Hero は錬金レシピを読んだ！【薬草 × 毒消し草 ＝ ？？？】の錬金方法を習得した！")}},
		{"teach", `{"action":"home_phrase_teach","params":{"phrase":"こんにちは"}}`, nil,
			[]placelog.Entry{actor("＠ことばをおしえる>こんにちは"), npc("ポチ", "こんにちは")}},
		{"forget", `{"action":"home_phrase_forget","params":{"phrase_id":"p1"}}`, nil,
			[]placelog.Entry{actor("＠ことばをわすれさせる>クエッ"), npc("＠", "クエッを忘れさせました！")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, _, log, run := homeEchoRouter(t)
			if tc.item != nil {
				tc.item.Character = &f.char
				f.itemResult = tc.item
			}
			status, raw := run(tc.body)
			if status != 200 || len(log.rows) != len(tc.want) || log.places[0] != (placelog.Place{Kind: "home", ID: "hero"}) {
				t.Fatalf("%d %s rows %+v places %v", status, raw["error"], log.rows, log.places)
			}
			for i, want := range tc.want {
				got := log.rows[len(log.rows)-1-i]
				got.OccurredAt = want.OccurredAt
				if got != want {
					t.Fatalf("row %d = %+v, want %+v", i, got, want)
				}
			}
		})
	}
}

func TestHomeSleepEchoesInTheVisitedHome(t *testing.T) {
	_, store, log, run := homeEchoRouter(t)
	store.selection = playercontext.Selection{Destination: "home", Subject: playercontext.Subject{Kind: "home", ID: "other"}}
	if status, raw := run(`{"action":"home_sleep","params":{"target_home_id":"other"}}`); status != 200 || len(log.rows) != 1 || log.places[0] != (placelog.Place{Kind: "home", ID: "other"}) {
		t.Fatalf("%d %s rows %+v places %v", status, raw["error"], log.rows, log.places)
	}
}

// Private $mes replies, inspections and rejections write nothing and keep no wait.
func TestHomePrivateOutcomesAppendNothing(t *testing.T) {
	noEffect := used("水晶の原石", home.HomeItemOutcome{Effect: home.HomeItemEffectNoEffect}, false)
	noEffect.Action, noEffect.Consumed = "no_effect", false
	for _, tc := range []struct {
		name, scene, body string
		item              *home.UseHomeItemResult
		status            int
	}{
		{"letter send", "home", `{"action":"home_letter_send","params":{"recipient_name":"Bob","content":"秘密"}}`, nil, 200},
		{"letter read", "home_inbox", `{"action":"home_letter_read","params":{"letter_id":"letter-1"}}`, nil, 200},
		{"letter delete", "home_inbox", `{"action":"home_letter_delete","params":{"letter_id":"letter-1"}}`, nil, 200},
		{"weapon inspection", "home", `{"action":"home_item_use","params":{"instance_id":"i1","source":"inventory"}}`,
			&home.UseHomeItemResult{Action: "inspect", ItemName: "銅の剣", Kind: 1, Inspection: &home.HomeItemInspection{Power: 14}}, 200},
		{"rolled-back no effect", "home", `{"action":"home_item_use","params":{"instance_id":"i1","source":"depot"}}`, noEffect, 200},
		{"committed Depot category-4 no effect", "home", `{"action":"home_item_use","params":{"instance_id":"i1","source":"depot"}}`,
			used("異封の鍵", home.HomeItemOutcome{Effect: home.HomeItemEffectNoSealedBox}, true), 200},
		{"rejection", "home", `{"action":"home_letter_send","params":{"recipient_name":"Nobody","content":"x"}}`, nil, 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, store, log, run := homeEchoRouter(t)
			store.selection = playercontext.Selection{Destination: tc.scene}
			if tc.item != nil {
				tc.item.Character = &f.char
				f.itemResult = tc.item
			}
			if status, raw := run(tc.body); status != tc.status || len(log.rows) != 0 {
				t.Fatalf("%d %s rows %+v", status, raw["error"], log.rows)
			}
			if rem, err := f.timers.GetRemainingLock(context.Background(), timer.CategoryActionWait, "hero"); err != nil || rem != 0 {
				t.Fatalf("wait kept: %v %v", rem, err)
			}
		})
	}
}
