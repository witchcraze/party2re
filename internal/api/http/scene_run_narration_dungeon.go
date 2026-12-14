package http

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/runhost"
)

// dungeonNarrationTemplates are the move and map event lines (vs_dungeon.cgi,
// map/*/*.cgi), in runNarrationTemplates' notation.
var dungeonNarrationTemplates = map[corebattle.NarrationKind]string{
	dungeon.NarrateEnemyListed:       "{target},",
	dungeon.NarrateTreasureFound:     "{name} は宝箱を発見した！",
	dungeon.NarrateBossPresence:      "ただならぬ気配を感じる…。どうやら、このダンジョンのボスのようだ！\n",
	dungeon.NarrateHiddenPassage:     "なんと！壁ではなく隠し通路になっていた！",
	dungeon.NarrateNextFloor:         "{name}は次の階へと進んだ…",
	dungeon.NarrateLoginMessage:      "\n{name}",
	dungeon.NarrateRemedyTable:       "テーブルの上に何やらあやしげな薬や高度な医学書が散らばっている…",
	dungeon.NarrateRemedyBrewed:      "{actor}は本に書いてあることを解読し回復薬を作り出した！全員のＨＰとＭＰが回復した！",
	dungeon.NarrateMagicCircle:       "魔法陣が光り出した！",
	dungeon.NarrateRecoveryDevice:    "回復装置が作動した！",
	dungeon.NarrateUpstairs:          "{name}は上の階へと進んだ…",
	dungeon.NarrateDownstairs:        "{name}は下の階へと進んだ…",
	dungeon.NarrateDeeperIn:          "{name}は奥へと進んだ…",
	dungeon.NarrateKeyFound:          "扉の鍵を拾った！",
	dungeon.NarrateDoorPicked:        "{actor}は細いナイフと針金のようなもので、扉のカギ穴をガチャガチャした！…ガチャンッ！なんと、扉が開いたようだ！",
	dungeon.NarrateDoorUnlocked:      "{actor}は拾ったカギをトビラ扉に差し込んでみた！…ゴゴゴゴゴ…重い音をたてて扉が開いていく！",
	dungeon.NarrateDoorStuck:         "{actor}は扉を押したり引いたりしてみたが、ビクともしない…",
	dungeon.NarrateFloorBossPresence: "ただならぬ気配を感じる…。どうやら、このフロアのボスのようだ！\n",
	dungeon.NarratePitfall:           "！！！！？落とし穴だ！{actor}たちは穴に落ちてしまった！",
	dungeon.NarrateIllusionMist:      "！！！！？幻覚の霧が{actor}たちをつつみこんだ！",
	dungeon.NarrateMazeWarning:       "\nココハ死ノ大迷路　生キテ帰ッタ者ハ　誰モイナイ…\n　ワケデハナイ　敵ハ出ナイガ　１歩進ムゴトニ　命ガ削ラレテイクダロウ…",
	dungeon.NarrateDeadEndGift:       "\n残念　無念　行キ止マリ\n　シカシ　チョットダケサービス\n",
	dungeon.NarrateLeverPulled:       "{actor}はあやしげなレバーを引いてみた！…ゴゴゴゴゴゴゴ…どこかの壁がくずれる音がした！\nなんと、レバーのうしろの壁が崩れ、モンスターがおそいかかってきた！\n",
	dungeon.NarrateLeverUsed:         "レバーはすでに引かれている…",
	dungeon.NarrateLeverDisliked:     "{actor}の嫌いな食べ物はレバー…",
	dungeon.NarrateLeverLoved:        "{actor}の大好物はレバー…(‾¬‾)ジュルリ…",
	dungeon.NarratePoisonGas:         "！！！！？周りの壁から毒ガスがふきだしてきた！",
	dungeon.NarrateArrowRain:         "！！！！？頭上から矢の雨がふりそそいできた！",
	dungeon.NarrateGoldFound:         "{actor}は {amount}G 拾った！",
	dungeon.NarrateGoldLost:          "{actor}は {amount}G 落としてしまった！",
	dungeon.NarrateRockfall:          "！！！！？ガラガラガラッ！頭上から大きな岩が落ちてきた！",
	dungeon.NarrateRockfallForeseen:  "…しかし、{actor}たちはあらかじめ予想していたのでかわすことができた！",
	dungeon.NarrateRockfallDodged:    "！！！！？頭上から大きな岩が落ちてきた！…{actor}たちはかろうじてかわすことができた！",
	dungeon.NarrateCircleReacted:     "！！！！？床に描かれている魔法陣が反応した！",
	dungeon.NarrateDeadEndPassage:    "なんと！行き止まりではなく隠し通路になっていた！",
	dungeon.NarrateSwitchStepped:     "{actor}は何かスイッチのようなものを踏んでしまった！…ドゴオォォォォンッ！！…何かが壊れた音がした！",
	dungeon.NarrateRockSmashed:       "{actor}は全身の気を拳に集中させた…ドゴオォォォォォォォンッ！！！岩を破壊した！",
	dungeon.NarrateRockBlocked:       "大きな岩で道がふさがれている！",
	dungeon.NarrateParalysisGas:      "！！！！？しびれるようなガスが{actor}たちをつつみこんだ！",
	dungeon.NarrateHotGas:            "！！！！？高熱のガスがふきだしてきた！",
	dungeon.NarrateStrongerPresence:  "さきほどより強いパワーを感じる…。\n",
	dungeon.NarrateMagicReleased:     "魔力が解放された！",
	dungeon.NarrateLightWrapped:      "{name}を光が包み込む！",
	dungeon.NarrateDarkLightWrapped:  "{name}を黒い光が包み込む！",
	dungeon.NarrateMagicShifted:      "魔力の流れが変わったようだ…",
	dungeon.NarrateShipFound:         "{name}は沈んでいる船を見つけた！",
	dungeon.NarrateDeeperSea:         "{name}はさらに深い海底に潜り込んだ！",
	dungeon.NarrateFloorLeft:         "{actor}は{name}を後にした！",
	dungeon.NarrateExitNear:          "少し明るくなっている… この先から脱出できそうだ",
	dungeon.NarratePowderRoom:        "！！！！？火薬庫だ！",
	dungeon.NarrateSpring:            "何か音が聞こえる。…湧き水だ！",
	dungeon.NarrateFeetGlow:          "!!! 足元が光りだした！",
	dungeon.NarrateOddHollow:         "不自然なくぼみがある…",
	dungeon.NarrateMineDepleted:      "もう掘り出せるものがなさそうだ…",
	dungeon.NarrateMineNothing:       "目ぼしいものは掘り出せなかった…",
	dungeon.NarrateMineMonster:       "…? モンスターを掘り出してしまった！",
	dungeon.NarrateHiddenStairs:      "なんと{actor}は隠し階段を見つけた！",
	dungeon.NarrateHollowPushed:      "壁にあやしいくぼみがある…。{actor}はくぼみを押してみた！",
	dungeon.NarrateWallsLowered:      " ゴゴゴゴ… 通路の壁が埋まっていく！",
	dungeon.NarrateHollowNothing:     " しかし何もおきなかった",
	dungeon.NarrateWallsRaised:       " ゴゴゴゴ… 通路に壁がでてきた！",
	dungeon.NarrateHollowWarp:        " …！？　どうやらどこかにワープしたようだ",
	dungeon.NarrateChestFell:         "上から宝箱が降ってきた！",
	dungeon.NarrateWallAppeared:      "ゴゴゴゴ… いきなり壁があらわれた！",
	dungeon.NarrateTombDoorLocked:    "鍵がかかっていて扉があかない！",
	dungeon.NarrateTombDoorOpened:    "{actor}は鍵を使って扉をあけた！",
	dungeon.NarrateDreadAscent:       "{name}は上の階へと進んだ…　？後ろからすさまじい気配を感じる！ ",
	dungeon.NarrateTombKey:           "不思議な雰囲気の鍵が飾られている。{name}は鍵を持っていくことにした",
	dungeon.NarrateEerieAhead:        "この先から不気味な気配がする…",
	dungeon.NarrateAmbush:            "ただならぬ気配を感じる…！！！！？急にモンスターがおそいかかってきた！",
	dungeon.NarrateAmbushDodged:      "{actor}たちはとっさにかわした！",
	dungeon.NarrateGraveRobber:       "…誰かいる。墓荒らしだ！\n",
	dungeon.NarrateRested:            "少し休めそうな場所だ。{actor}は少し休んだ。",
	dungeon.NarrateRestedWell:        "どうやらここは休憩室のようだ。{actor}はゆっくりと休んだ。",
}

var (
	runDirections = map[string]string{
		string(dungeon.DirectionNorth): "北", string(dungeon.DirectionSouth): "南",
		string(dungeon.DirectionEast): "東", string(dungeon.DirectionWest): "西",
	}
	// runSigns are map6's signs by floor file (map/6/1.cgi, 2.cgi, 3–4.cgi, 5.cgi).
	runSigns = [...]string{
		"←Yes【小さいより大きい方がいい】No→", "←Yes【命よりお金が大事】No→", "←Yes【ワナは大嫌いだ】No→",
		"←Yes【宝箱が大好きだ】No→", "←Yes【強い敵と戦いたい】No→", "←Yes【猫より犬派だ】No→",
		"←ボス【立て札】宝→", "←壁【立て札】行き止まり→", "←実力【立て札】運→",
		"←小さい【立て札】大きい→", "←全員【立て札】１人→", "←宝【立て札】お金→",
	}
	runChannelColors = map[string]string{"blue": "青", "yellow": "黄色", "red": "赤", "white": "白"}
	// runCircleColors name map13's target by its channel bits (map/13/1.cgi).
	runCircleColors = [...]string{1: "白", "赤", "ピンク", "黄色", "レモンイエロー", "オレンジ", "山吹色", "青", "水色", "紫", "薄紫", "緑", "若葉色", "灰", "白金"}
)

// dungeonNarrationFact is a map line that depends on a value beyond a placeholder.
func dungeonNarrationFact(f runhost.LoggedNarration) string {
	switch f.Kind {
	case dungeon.NarrateStep:
		return runFactName(f.Actor) + "は " + runDirections[f.Name] + "へと進みました…"
	case dungeon.NarrateSign:
		return "\n" + runSigns[f.Amount]
	case dungeon.NarrateFadedCircle:
		return "ところどころ消えた" + runCircleColors[f.Amount] + "の魔法陣が書かれている…。"
	case dungeon.NarrateChannelLit:
		if f.Name == "white" {
			return "白い魔法陣が光り出した！"
		}
		return runChannelColors[f.Name] + "の魔法陣が光り出した！"
	case dungeon.NarrateChannelDimmed:
		return runChannelColors[f.Name] + "の魔法陣の光がおさまった"
	}
	return ""
}
