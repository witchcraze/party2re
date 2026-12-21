package http

import (
	"context"
	"fmt"

	"github.com/witchcraze/party2re/internal/playercontext"
)

// The town hub is the legacy default place and 交流広場 (party.cgi:18, lib/park.cgi).
var townFacility = facility{
	title: "交流広場", commands: []string{"park_divinate"}, read: (*Handler).townSceneData, placeLog: true,
	controlsOnly: true,
	present: func(_ *Handler, _ context.Context, _ playercontext.Result, data any) scenePresentation {
		return scenePresentation{next: data.(TownSceneData).Page.Next}
	},
	npc: &npcProfile{name: parkNPCName, words: parkWords, inspectWords: parkInspectWords},
}

// parkNPCName is the park's $npc_name.
const parkNPCName = "@町娘"

// parkWords are the park's @words; {name} is the actor and {job} the actor's job name.
var parkWords = []string{
	"{name}さん、こちらです。少しお話ししませんか？",
	"こんな青空の日は、つい遠回りしたくなりますね。",
	"日が傾くころにはひと雨来そうです。空の占いは苦手ですけど。",
	"{name}さんの好物を教えてくださいな。今夜のおかず、まだ決まらなくて。",
	"その足取り、{name}さんは今日も絶好調ですね♪",
	"次の行き先はもうお決まりですか？",
	"{name}さん、ちょっと手を貸して。今日の運勢を見てみますね。",
	"この間も「当たったよ」って言われたんです。外れた方は黙ってるのかしら？",
	"暇さえあれば占ってるんです。楽しくって、つい。",
	"{name}さんのお仕事を当ててみますね。ずばり、{job}！　合ってます？",
}

// parkInspectWords replace @words for ＠しらべる>@町娘, which legacy answers through
// ＠はなす, so the line is logged publicly unlike other facilities' inspection.
var parkInspectWords = []string{
	"そんなにきょろきょろして、落とし物ですか？",
	"ええと、よく見るにはまず私の眼鏡が……。",
	"眼鏡ならどうぞ。よく見えます？",
	"見つけましたよ、眼鏡！　あら、私のだわ。",
	"わっ、近いです！　少し離れてくださいな。",
}

// Fortunes keep legacy's repeated 大吉..大凶 run, which doubles their weight.
var fortunes = []string{
	"大吉", "吉", "中吉", "末吉", "小吉", "凶", "大凶",
	"大吉", "吉", "中吉", "末吉", "小吉", "凶", "大凶",
	"ハッピー", "アンハッピー", "オッパピー", "残念", "もうひと踏ん張り",
	"愛に恵まれる日", "思い切りが肝心", "波乱の予感",
}

var luckyColors = []string{
	"黒", "白", "青", "赤", "空", "ピンク", "紫", "緑", "灰",
	"ブルー", "水", "肌", "オレンジ", "黄", "茶", "ワインレッド",
	"猫", "海", "土", "森", "藍", "杏子", "イチゴ", "オリーブ",
	"金", "銀", "パール",
}

// divination is ＠うらない: a fortune and lucky colour for name, drawn by intn.
func divination(intn func(int) int, name string) string {
	return fmt.Sprintf("%sさん、今日の運勢は「%s」。幸運を呼ぶのは%s色ですよ♪",
		name, fortunes[intn(len(fortunes))], luckyColors[intn(len(luckyColors))])
}
