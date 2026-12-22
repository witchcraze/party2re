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
	dungeon.NarrateTreasureFound:     "{name}が宝箱を見つけた！",
	dungeon.NarrateBossPresence:      "重苦しい威圧感が迫ってくる…。このダンジョンを統べるボスのようだ！\n",
	dungeon.NarrateHiddenPassage:     "壁に見えた場所は、先へ抜ける隠し通路だった！",
	dungeon.NarrateNextFloor:         "{name}は次のフロアへ足を踏み入れた…",
	dungeon.NarrateLoginMessage:      "\n{name}",
	dungeon.NarrateRemedyTable:       "机の上に見慣れない薬瓶と分厚い医書が広げられている…",
	dungeon.NarrateRemedyBrewed:      "{actor}は書物を読み解いて薬を調合した！味方全員のHPとMPが回復した！",
	dungeon.NarrateMagicCircle:       "床の魔法陣がまばゆく輝き始めた！",
	dungeon.NarrateRecoveryDevice:    "据え付けられた回復装置が動き出した！",
	dungeon.NarrateUpstairs:          "{name}は階段を上って上の階層へ移った…",
	dungeon.NarrateDownstairs:        "{name}は階段を下って下の階層へ移った…",
	dungeon.NarrateDeeperIn:          "{name}はさらに奥の区画へと踏み込んだ…",
	dungeon.NarrateKeyFound:          "扉を開けるための鍵を見つけた！",
	dungeon.NarrateDoorPicked:        "{actor}は細い道具を鍵穴に差し込み、手際よく錠を外した！扉が静かに開く。",
	dungeon.NarrateDoorUnlocked:      "{actor}が拾った鍵を回すと、重い音を立てて扉が開いた！",
	dungeon.NarrateDoorStuck:         "{actor}は扉に手をかけたが、固く閉ざされていて開かない…",
	dungeon.NarrateFloorBossPresence: "鋭い殺気が立ちこめている…。この階層を守るボスのようだ！\n",
	dungeon.NarratePitfall:           "足元の床が抜けた！{actor}たちは深い穴へ落ちてしまった！",
	dungeon.NarrateIllusionMist:      "怪しい霧が立ちこめ、{actor}たちの視界を惑わせる！",
	dungeon.NarrateMazeWarning:       "\nコノ先ハ　命ヲ削ル迷路ナリ…\n　ト言ッテモ　魔物ハ現レヌ　歩クゴトニ体力ガ減ルダケダ…",
	dungeon.NarrateDeadEndGift:       "\nオヤオヤ　行キ止マリノヨウダ\n　セメテ少シダケ　癒ヤシテヤロウ\n",
	dungeon.NarrateLeverPulled:       "{actor}は怪しいレバーを倒した！遠くで壁が崩れる音が響く。\n直後、レバーの裏手の壁が割れ、魔物が飛び出してきた！\n",
	dungeon.NarrateLeverUsed:         "このレバーはもう倒されたままだ…",
	dungeon.NarrateLeverDisliked:     "{actor}は食べ物のレバーがどうも苦手らしい…",
	dungeon.NarrateLeverLoved:        "{actor}は焼きレバーを思い出して思わず生つばを飲んだ…",
	dungeon.NarratePoisonGas:         "壁の隙間から猛毒のガスが流れ込んできた！",
	dungeon.NarrateArrowRain:         "天井の仕掛けが動き、無数の矢が飛んできた！",
	dungeon.NarrateGoldFound:         "{actor}は足元から{amount} Gを手に入れた！",
	dungeon.NarrateGoldLost:          "{actor}は所持金から{amount} Gを失ってしまった！",
	dungeon.NarrateRockfall:          "天井から大きな岩が崩れ落ちてきた！",
	dungeon.NarrateRockfallForeseen:  "しかし、{actor}たちは先読みして難なく避けた！",
	dungeon.NarrateRockfallDodged:    "上から大きな岩が降ってきたが、{actor}たちはぎりぎりで避けた！",
	dungeon.NarrateCircleReacted:     "足元の魔法陣が突如として起動した！",
	dungeon.NarrateDeadEndPassage:    "行き止まりに見えた先が、実は抜け道になっていた！",
	dungeon.NarrateSwitchStepped:     "{actor}が床の仕掛けを踏み抜いた！激しい地響きとともに、どこかで何かが砕ける音がした！",
	dungeon.NarrateRockSmashed:       "{actor}は気合を込めた一撃で、道をふさぐ大岩を砕いた！",
	dungeon.NarrateRockBlocked:       "巨大な岩が立ちはだかり、先へ進めない！",
	dungeon.NarrateParalysisGas:      "麻痺を呼ぶガスが{actor}たちの周囲に広がった！",
	dungeon.NarrateHotGas:            "焼けつくほどの熱気が一帯に噴き上がった！",
	dungeon.NarrateStrongerPresence:  "先ほどを上回る強大な気配が迫ってくる…。\n",
	dungeon.NarrateMagicReleased:     "封じられていた魔力が解き放たれた！",
	dungeon.NarrateLightWrapped:      "{name}の周囲がまばゆい光に満たされた！",
	dungeon.NarrateDarkLightWrapped:  "{name}の周囲が黒い光に覆われた！",
	dungeon.NarrateMagicShifted:      "辺りに漂う魔力の気配が入れ替わったようだ…",
	dungeon.NarrateShipFound:         "{name}は海底に眠る沈没船を発見した！",
	dungeon.NarrateDeeperSea:         "{name}はより深い海の底へと潜っていった！",
	dungeon.NarrateFloorLeft:         "{actor}は{name}から引き返した！",
	dungeon.NarrateExitNear:          "前方にわずかな光が差している。この先に出口がありそうだ。",
	dungeon.NarratePowderRoom:        "しまった、ここは火薬の貯蔵庫だ！",
	dungeon.NarrateSpring:            "水音が響いている。澄んだ泉を見つけた！",
	dungeon.NarrateFeetGlow:          "足元からまばゆい光が立ち上った！",
	dungeon.NarrateOddHollow:         "足元に奇妙なへこみがある…",
	dungeon.NarrateMineDepleted:      "この場所はもう採り尽くされているようだ…",
	dungeon.NarrateMineNothing:       "価値のあるものは見つからなかった…",
	dungeon.NarrateMineMonster:       "採掘の拍子に魔物を起こしてしまった！",
	dungeon.NarrateHiddenStairs:      "{actor}は目立たない隠し階段を発見した！",
	dungeon.NarrateHollowPushed:      "壁に不自然なへこみがある。{actor}はそこを押し込んでみた！",
	dungeon.NarrateWallsLowered:      "地響きとともに、通路をふさいでいた壁が床へ沈んでいく！",
	dungeon.NarrateHollowNothing:     "しかし、辺りに変化はなかった。",
	dungeon.NarrateWallsRaised:       "地響きとともに、通路のあちこちから壁がせり上がってきた！",
	dungeon.NarrateHollowWarp:        "視界が揺らぎ、別の場所へ飛ばされたようだ！",
	dungeon.NarrateChestFell:         "天井から宝箱が落ちてきた！",
	dungeon.NarrateWallAppeared:      "激しい音とともに、突如として壁がせり上がった！",
	dungeon.NarrateTombDoorLocked:    "扉には鍵が掛かっており、このままでは開かない！",
	dungeon.NarrateTombDoorOpened:    "{actor}は手に入れた鍵で扉を開いた！",
	dungeon.NarrateDreadAscent:       "{name}が上の階へ上がった途端、背後から恐ろしい気配が迫ってきた！ ",
	dungeon.NarrateTombKey:           "奇妙な細工の鍵が置かれている。{name}はそれを手にした。",
	dungeon.NarrateEerieAhead:        "奥の方から薄気味悪い気配が漂ってくる…",
	dungeon.NarrateAmbush:            "張り詰めた空気が走った直後、物陰から魔物が飛び出してきた！",
	dungeon.NarrateAmbushDodged:      "{actor}たちは素早く身を引いてかわした！",
	dungeon.NarrateGraveRobber:       "暗がりに人影がある。墓荒らしだ！\n",
	dungeon.NarrateRested:            "一息つけそうな一角だ。{actor}はしばし息を整えた。",
	dungeon.NarrateRestedWell:        "落ち着いた休憩室のようだ。{actor}は腰を下ろして十分に休養した。",
}

var (
	runDirections = map[string]string{
		string(dungeon.DirectionNorth): "北", string(dungeon.DirectionSouth): "南",
		string(dungeon.DirectionEast): "東", string(dungeon.DirectionWest): "西",
	}
	// runSigns are map6's signs by floor file (map/6/1.cgi, 2.cgi, 3–4.cgi, 5.cgi).
	runSigns = [...]string{
		"←はい【大きいほうが好みだ】いいえ→", "←はい【命よりも金を選ぶ】いいえ→", "←はい【わなだけは勘弁してほしい】いいえ→",
		"←はい【宝箱には目がない】いいえ→", "←はい【手強い相手と戦いたい】いいえ→", "←はい【犬のほうが猫より好きだ】いいえ→",
		"←ボス《道しるべ》お宝→", "←壁《道しるべ》行き止まり→", "←腕前《道しるべ》運試し→",
		"←小さめ《道しるべ》大きめ→", "←みんな《道しるべ》ひとり→", "←宝箱《道しるべ》ゴールド→",
	}
	runChannelColors = map[string]string{"blue": "青", "yellow": "黄色", "red": "赤", "white": "白"}
	// runCircleColors name map13's target by its channel bits (map/13/1.cgi).
	runCircleColors = [...]string{1: "白", "赤", "ピンク", "黄色", "レモンイエロー", "オレンジ", "山吹色", "青", "水色", "紫", "薄紫", "緑", "若葉色", "灰", "白金"}
)

// dungeonNarrationFact is a map line that depends on a value beyond a placeholder.
func dungeonNarrationFact(f runhost.LoggedNarration) string {
	switch f.Kind {
	case dungeon.NarrateStep:
		return runFactName(f.Actor) + "は" + runDirections[f.Name] + "へ歩を進めた…"
	case dungeon.NarrateSign:
		return "\n" + runSigns[f.Amount]
	case dungeon.NarrateFadedCircle:
		return runCircleColors[f.Amount] + "の魔法陣が描かれているが、あちこちかすれて途切れている…。"
	case dungeon.NarrateChannelLit:
		return runChannelColors[f.Name] + "の魔法陣が輝きを放った！"
	case dungeon.NarrateChannelDimmed:
		return runChannelColors[f.Name] + "の魔法陣から輝きが消えた。"
	}
	return ""
}
