package http

import (
	"cmp"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

var runStatLabels = map[corebattle.BattleStat]string{
	corebattle.StatAttack: "攻撃力", corebattle.StatDefense: "守備力", corebattle.StatAgility: "素早さ",
	corebattle.StatHP: "ＨＰ", corebattle.StatMP: "ＭＰ", corebattle.StatCMP: "ＣＭＰ", corebattle.StatHit: "命中率",
}

var runStatusLabels = map[string]string{
	corebattle.StatusParalyze: "麻痺", corebattle.StatusSleep: "眠り", corebattle.StatusConfusion: "混乱",
	corebattle.StatusPoison: "毒", corebattle.StatusDeadlyPoison: "猛毒", corebattle.StatusVirulentPoison: "劇毒",
	corebattle.StatusDofuu: "動封", corebattle.StatusKinju: "禁呪", corebattle.StatusSabaku: "鎖縛", corebattle.StatusCapture: "捕縛",
	corebattle.StatusPhysicalSeal: "攻封", corebattle.StatusMagicSeal: "魔封", corebattle.StatusDanceSeal: "踊封",
}

// runEffectLabels names temporary and extended effects as legacy tmp and ex_tmp.
var runEffectLabels = map[string]string{
	string(corebattle.TemporaryDefense): "防御", string(corebattle.TemporaryStrongDefense): "大防御", string(corebattle.TemporaryOneHitDefense): "単発防御",
	string(corebattle.TemporaryReflectAttack): "攻反撃", string(corebattle.TemporaryReflectMagic): "魔反撃",
	string(corebattle.TemporaryReflectBreath): "息反撃", string(corebattle.TemporaryReflectDance): "踊反撃",
	string(corebattle.TemporaryCover): "かばう", string(corebattle.TemporaryCovering): "かばい中",
	string(corebattle.TemporaryRevival): "復活", string(corebattle.TemporaryRegeneration): "回復",
	string(corebattle.TemporaryReduceAttack): "攻軽減", string(corebattle.TemporaryReduceMagic): "魔軽減", string(corebattle.TemporaryReduceBreath): "息軽減",
	string(corebattle.TemporaryDouble): "２倍", string(corebattle.TemporaryDeflect): "受流し", string(corebattle.TemporaryAbsorbMagic): "魔吸収",
	string(corebattle.TemporaryNullAttack): "攻無効", string(corebattle.TemporaryNullMagic): "魔無効", string(corebattle.TemporaryNullBreath): "息無効",
	string(corebattle.TemporaryPhantom): "朧幻", string(corebattle.TemporaryRage): "激昂", string(corebattle.TemporaryDeathMark): "死刻",
	string(corebattle.ExtendedFrenzy): "狂乱", string(corebattle.ExtendedAwakening): "覚醒", string(corebattle.ExtendedMagicSword): "魔剣",
	string(corebattle.ExtendedCrown): "栄冠", string(corebattle.ExtendedWarGod): "鬼神", string(corebattle.ExtendedFlame): "気炎",
	string(corebattle.ExtendedBow): "弓引", string(corebattle.ExtendedAdditional): "開悟", string(corebattle.ExtendedIncense): "薫香",
	string(corebattle.ExtendedPurification): "斎戒", string(corebattle.ExtendedInterception): "迎撃",
}

// runFieldNames are the legacy @fileds names (_data.cgi:2232–2245).
var runFieldNames = map[string]string{
	"cosmic": "大宇宙", "antlion": "ありじごく", "burn": "炎の大地", "phantom": "幻魔の踊り場", "grave": "死霊苑", "library": "エインの図書館",
	"fortress": "要塞", "sanctuary": "白雲の聖域", "snow": "夕暮の雪原", "sealed": "封印結界", "darkness": "暗黒空間", "den": "呪魂の魔窟",
}

func runEffectLabel(v string) string {
	return cmp.Or(runStatusLabels[v], runEffectLabels[v])
}

var runSealCuredText = map[corebattle.CallbackCategory]string{
	corebattle.CategoryPhysical: "物理攻撃を繰り出せる", corebattle.CategoryMagic: "魔法を唱えられる", corebattle.CategoryDance: "踊りを披露できる",
}

var runSealedText = map[corebattle.CallbackCategory]string{
	corebattle.CategoryPhysical: "物理攻撃", corebattle.CategoryMagic: "魔法", corebattle.CategoryDance: "踊り",
}

var runReflectText = map[corebattle.CallbackCategory]string{
	corebattle.CategoryPhysical: "攻撃をそのまま跳ね返した！", corebattle.CategoryMagic: "魔法をそのまま跳ね返した！",
	corebattle.CategoryBreath: "ブレスをそのまま跳ね返した！", corebattle.CategoryDance: "踊りをそのまま跳ね返した！",
}

var runNullifyText = map[corebattle.CallbackCategory]string{
	corebattle.CategoryPhysical: "物理攻撃を寄せつけない！", corebattle.CategoryMagic: "魔法を寄せつけない！",
}

// runMimicText names the reflected action phrase for NarrateMimic.
var runMimicText = map[string]string{
	string(corebattle.TemporaryReflectDance): "踊り返す", string(corebattle.TemporaryReflectBreath): "息を吹き返す",
	string(corebattle.TemporaryReflectMagic): "魔法を唱え返す", string(corebattle.TemporaryReflectAttack): "斬り返す",
}

// runSlotReels are skill_46's slot symbols; runRainbowColors name _rainbow's lights.
var (
	runSlotReels     = [...]string{"∞", "♪", "†", "★", "７"}
	runRainbowColors = [...]string{"赤", "橙", "黄色", "緑", "青", "藍色", "紫"}
)

// runJokes renders lighthearted pun lines for NarrateJoke.
var runJokes = [...]string{
	"宿屋に泊まろうと、やどーんと踏み込んだ！",
	"盾をなくした騎士は、たてもなく困った！",
	"杖をなくした魔道士は、つえー衝撃を受けた！",
	"剣を磨く鍛冶屋は、けんめいに働いた！",
	"宝箱を開けたら、たからかに笑いが響いた！",
	"薬草を煎じていたら、やくそうにもない煙が出た！",
	"洞窟の奥で、どうくつろごうか迷った！",
}

var runScents = [...]string{"爽快な", "香ばしい", "花の", "蜜のような", "奇妙な", "危うい", "清らかな", "野性的な"}

var runCharacters = [...]string{"頼もしい", "切れ者の", "気障な", "屈強な", "風変わりな", "油断ならない", "爽やかな", "荒削りな"}

// runChestValues names the appraised price bands for NarrateInspectValue.
var runChestValues = [...]string{"ほとんど値がつかない", "手頃な", "まずまずの", "上等な", "値が張る", "目玉が飛び出るほど高価な"}

// runHelperMoves are the calling jobs' order echoes (_skill.cgi skill_59–71, 80, 87),
// with their legacy spacing; spell names take their display labels.
var runHelperMoves = map[string]string{
	"attack": "＠こうげき ", "defend": "＠ぼうぎょ ", "slime-attack": "＠スラアタック ", "slime-strike": "＠スラストライク ",
	"scorch": "＠しゃくねつ ", "slash": "＠きりさく ", "smash": "＠たたきつぶす ", "shining-breath": "＠かがやくいき ",
	"mass-death": "＠全体即死術 ", "toxic-mist": "＠大毒霧 ", "deadly-fog": "＠もうどくのきり ", "bloodsuck": "＠きゅうけつ ",
	"mp-drain": "＠ＭＰドレイン ", "ultrasonic": "＠ちょうおんぱ ", "poison-powder": "＠どくのこな ",
	"numbing-powder": "＠しびれごな ", "sleep-powder": "＠ねむりごな ", "possess": "＠ひょうい ", "bind": "＠じゅばく ",
	"startle": "＠おどろかす", "scratch": "＠ひっかく ", "bite": "＠かみつく ", "charge": "＠とつげき ",
	"death-dance": "＠しのおどり ", "death": "＠デス ", "curse": "＠のろい ", "bubble-poison": "＠ドクドク ",
	"magma": "＠マグマ ", "hell-spark": "＠地獄雷 ", "demon-slash": "＠まじんぎり ", "great-fireball": "＠巨大火球 ",
	"full-heal": "＠完全治癒 ", "bird-kick": "＠駆鳥キック ", "bird-heal": "＠駆鳥ヒール ", "bird-dance": "＠駆鳥ダンス ",
	"squeeze": "＠しめあげる ", "intimidate": "＠いかく ",
	"mystic-arrow": "＠しんぴのや ", "random-arrow": "＠でたらめや ", "mystic-light": "＠しんぴのひかり ", "wag-finger": "＠ゆびをふる ",
}
