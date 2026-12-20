package http

import (
	"fmt"
	"strings"

	"github.com/witchcraze/party2re/internal/casino"
)

// casinoRoomSpeaker is legacy's unnamed $npc_name: the lobby's ＠バニー does not host the rooms.
const casinoRoomSpeaker = "＠"

// casinoDeclarations are the typed verbs. High & Low shows ＠？？？ for all but
// the call (casino_highlow.cgi:95–126).
var casinoDeclarations = map[casino.GameType]map[string]string{
	casino.GameTypeIndian: {
		string(casino.ActionCall): "つづける", string(casino.ActionShowdown): "しょうぶ", string(casino.ActionFold): "おりる",
	},
	casino.GameTypeHighLow: {
		string(casino.HighLowActionCall): "つづける", string(casino.HighLowActionHigh): "？？？", string(casino.HighLowActionLow): "？？？", string(casino.HighLowActionFold): "？？？",
	},
}

// casinoPlayEcho is the row of a declared action. Doppel drops the typed mark
// and tells only whether one was chosen or changed (casino_doppel.cgi:41–55).
func casinoPlayEcho(room casino.Room, action string, o casino.RoundOutcome) commandEcho {
	e := commandEcho{speaker: casinoRoomSpeaker, reply: casinoOutcomeText(o)}
	paid := fmt.Sprintf("場にコインを%d枚出しました。", o.Paid)
	if room.GameType != casino.GameTypeDoppel {
		e.verb, e.outcome = casinoDeclarations[room.GameType][action], paid
		return e
	}
	e.row = "マークを選び直しました。"
	if o.Paid > 0 {
		e.row = "マークを決めました。" + paid
	}
	return e
}

// casinoOutcomeText is the room's announcement of what the action led to, one
// fact per line; empty while the round waits for other players.
func casinoOutcomeText(o casino.RoundOutcome) string {
	var lines []string
	add := func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }
	if o.RaisedBet > 0 {
		add("決着がつかず、次の周に進みます。1回に出すコインは%d枚になりました。", o.RaisedBet)
	}
	switch {
	case o.Settled && len(o.Payouts) == 0:
		add("勝者なしで決着しました。場のコインは誰にも渡りません。")
	case o.Settled && o.DoppelParent != "":
		add("親の%sさんのマークは%sでした。", o.DoppelParent, o.ParentMark)
		if o.Payouts[0].Name == o.DoppelParent {
			add("同じマークを選んだ人はいません。")
		}
	}
	for _, p := range o.Payouts {
		switch p.Call {
		case casino.HighLowActionHigh:
			add("ハイの最強カードは%sでした。", p.Card)
		case casino.HighLowActionLow:
			add("ロウの最弱カードは%sでした。", p.Card)
		}
		add("%sさんの勝ちです。コインを%d枚受け取りました。", p.Name, p.Coins)
	}
	for _, name := range o.Eliminated {
		add("%sさんはコインが尽きたため、部屋を出ました。", name)
	}
	if o.NewLeader != "" {
		add("新しいリーダーは%sさんです。", o.NewLeader)
	}
	return strings.Join(lines, "\n")
}
