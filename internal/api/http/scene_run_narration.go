package http

import (
	"cmp"
	"fmt"
	"strings"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/runhost"
)

// runNarrationText renders battle narration facts in the legacy wording of
// the routine that wrote them (_skill.cgi, _battle.cgi); markup is dropped.
func runNarrationText(facts []runhost.LoggedNarration) string {
	var text strings.Builder
	for _, f := range facts {
		text.WriteString(runNarrationFact(f))
	}
	return text.String()
}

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
	corebattle.CategoryPhysical: "物理攻撃ができる", corebattle.CategoryMagic: "魔法が使える", corebattle.CategoryDance: "踊れる",
}

var runSealedText = map[corebattle.CallbackCategory]string{
	corebattle.CategoryPhysical: "物理攻撃", corebattle.CategoryMagic: "魔法", corebattle.CategoryDance: "踊り",
}

var runReflectText = map[corebattle.CallbackCategory]string{
	corebattle.CategoryPhysical: "攻撃をはね返した！", corebattle.CategoryMagic: "魔法をはね返した！",
	corebattle.CategoryBreath: "ブレスをはね返した！", corebattle.CategoryDance: "踊り返した！",
}

var runNullifyText = map[corebattle.CallbackCategory]string{
	corebattle.CategoryPhysical: "攻撃をうけつけない！", corebattle.CategoryMagic: "魔法をうけつけない！",
}

// runMimicText is skill_36's wording by the reflecting temporary effect.
var runMimicText = map[string]string{
	string(corebattle.TemporaryReflectDance): "踊る", string(corebattle.TemporaryReflectBreath): "息を吐く",
	string(corebattle.TemporaryReflectMagic): "魔法を唱える", string(corebattle.TemporaryReflectAttack): "攻撃する",
}

// runSlotReels are skill_46's slot symbols; runRainbowColors name _rainbow's lights.
var (
	runSlotReels     = [...]string{"∞", "♪", "†", "★", "７"}
	runRainbowColors = [...]string{"赤", "橙", "黄色", "緑", "青", "藍色", "紫"}
)

var runScents = [...]string{"いい", "おいしそうな", "バラの", "あまい", "変な", "やばい", "さわやかな", "ワイルドな"}

var runCharacters = [...]string{"かっこいい", "優秀な", "キザな", "たくましい", "変な", "やばい", "さわやかな", "ワイルドな"}

// runChestValues names the price bands; the lowest keeps its legacy space.
var runChestValues = [...]string{" お金にならない", "まあまあの", "それなりの", "なかなかの", "高額な", "とても高額な"}

// runNarrationFact is one fact's text, or "" for a kind it does not know.
func runNarrationFact(f runhost.LoggedNarration) string {
	actor, target := runFactName(f.Actor), runFactName(f.Target)
	switch f.Kind {
	case corebattle.NarrateCritical:
		return "会心の一撃！！"
	case corebattle.NarrateFollowUp:
		return "＠ついげき "
	case corebattle.NarrateTension:
		text := fmt.Sprintf("%sのテンションが %d％ になった！", target, f.Amount)
		switch f.Amount {
		case 50:
			text += target + "はハイテンションになった！"
		case 100:
			text += target + "はスーパーハイテンションになった！"
		}
		return text
	case corebattle.NarrateTensionMax:
		return target + "のテンションはこれ以上あがらないようだ"
	case corebattle.NarrateTensionBound:
		return target + "は鎖縛によりテンションがあがらない！"
	case corebattle.NarrateDefenseStance:
		return fmt.Sprintf(" %sは%sを構え、防御態勢を取った！", target, f.Item)
	case corebattle.NarrateConfusionOnset:
		return actor + "の状態が混乱になりました！"
	case corebattle.NarrateCover:
		return fmt.Sprintf("%sが%sをかばった！", actor, target)
	case corebattle.NarrateReflect:
		return target + "は" + runReflectText[f.Category]
	case corebattle.NarrateParry:
		return target + "は受流した！"
	case corebattle.NarrateParryFailed:
		return "しかし、" + target + "は受流すのに失敗した！"
	case corebattle.NarrateAbsorbMP:
		return fmt.Sprintf("%sはＭＰを %d 吸収した！", target, f.Amount)
	case corebattle.NarrateNullify:
		return target + "は" + runNullifyText[f.Category]
	case corebattle.NarratePhantom:
		return target + "は幻だった！"
	case corebattle.NarratePhantomCatch:
		return "しかし、" + target + "の実体をとらえた！"
	case corebattle.NarratePhantomSway:
		return target + "の姿が幻に揺れる…！"
	case corebattle.NarrateSelfAttack:
		return actor + "はわけもわからず自分を攻撃した！"
	case corebattle.NarrateGuard:
		return target + "は攻撃から身を守った！"
	case corebattle.NarrateMiss:
		return "ミス！" + target + "はかわした！"
	case corebattle.NarrateDispel:
		return target + "の効果がかき消された！"
	case corebattle.NarrateDamage:
		return fmt.Sprintf("%sに %d のダメージ！", target, f.Amount)
	case corebattle.NarrateItemGlow:
		return f.Item + "が光りはじめた！"
	case corebattle.NarrateDefeated:
		return target + "をたおした！"
	case corebattle.NarrateStatUp:
		return fmt.Sprintf("%sの%sが %d あがった！", target, runStatLabels[f.Stat], f.Amount)
	case corebattle.NarrateStatDown:
		return fmt.Sprintf("%sの%sが %d さがった！", target, runStatLabels[f.Stat], f.Amount)
	case corebattle.NarrateCounter:
		return target + "の反撃！"
	case corebattle.NarrateMeteor:
		return "流星がふりそそぐ！ "
	case corebattle.NarrateStumble:
		return actor + "は足を取られた！"
	case corebattle.NarrateDeathImmune:
		return target + "にはきかなかった…"
	case corebattle.NarrateShieldRaise:
		return fmt.Sprintf("%sは%sをかざした！ ", target, f.Item)
	case corebattle.NarrateDied:
		return target + "は死んでしまった！"
	case corebattle.NarrateDeathMark:
		return target + "に死の刻印が浮かびあがった！ "
	case corebattle.NarrateImmobile:
		return "しかし、" + target + "は動くことができない！"
	case corebattle.NarrateParalysisCured:
		return target + "のしびれがなくなりました！"
	case corebattle.NarrateParalyzed:
		return target + "はしびれて動くことができない！"
	case corebattle.NarrateWoke:
		return target + "は眠りからさめました！"
	case corebattle.NarrateAsleep:
		return target + "は眠っている！"
	case corebattle.NarrateChainFreed:
		return target + "は鎖から解放されました！"
	case corebattle.NarrateConfusionCured:
		return target + "は混乱がなおりました！"
	case corebattle.NarrateConfused:
		return target + "は混乱している！"
	case corebattle.NarrateStatusDamage:
		return fmt.Sprintf("%sは%sにより %d のダメージをうけた！", target, runStatusLabels[f.Status], f.Amount)
	case corebattle.NarrateFell:
		return target + "は倒れた！"
	case corebattle.NarratePoisonCured:
		return target + "は毒がなおりました！"
	case corebattle.NarrateAbsorbed:
		return fmt.Sprintf(" %sの%sが%sに吸収される！ ", target, runEffectLabel(f.Status), f.Item)
	case corebattle.NarrateBurntOut:
		return fmt.Sprintf(" %sの%sは燃え尽きた！", target, runEffectLabel(f.Status))
	case corebattle.NarrateReappeared:
		return target + "が再びあらわれた！"
	case corebattle.NarrateItemRadiant:
		return fmt.Sprintf("%sの%sがかがやきだす！", target, f.Item)
	case corebattle.NarrateItemActivated:
		return " " + f.Item + "起動！ "
	case corebattle.NarrateFrenzyStrike:
		return " " + target + "の狂気のこうげき！"
	case corebattle.NarrateBecame:
		return target + "は" + runEffectLabel(f.Status) + "になった！"
	case corebattle.NarrateFieldExpired:
		return "　" + runFieldNames[f.Field] + "の効果が切れた！"
	case corebattle.NarrateAntiFieldEnded:
		return "　フィールド無効効果が切れた！"
	case corebattle.NarrateDodged:
		return target + "はかわした！"
	case corebattle.NarrateRevived:
		return target + "は瀕死でよみがえった！"
	case corebattle.NarrateUndying:
		return target + "は不死の呪いでよみがえった！"
	case corebattle.NarrateItemShine:
		return fmt.Sprintf("%sの%sが光りかがやく！", target, f.Item)
	case corebattle.NarrateItemEerie:
		return fmt.Sprintf("%sの%sが不気味にかがやく！", target, f.Item)
	case corebattle.NarrateCursed:
		return target + "は呪われた！"
	case corebattle.NarrateLastStrike:
		return target + "の最期のいちげき！"
	case corebattle.NarrateInheritAnger:
		return fmt.Sprintf("%sは%sの無念を継いだ！", actor, target)
	case corebattle.NarrateSealCured:
		return actor + "は" + runSealCuredText[f.Category] + "ようになりました！"
	case corebattle.NarrateSealed:
		return "しかし、" + actor + "は" + runSealedText[f.Category] + "が封じられていた"
	case corebattle.NarrateRecoil:
		return fmt.Sprintf("%sは反動で %d のダメージをうけた！", actor, f.Amount)
	case corebattle.NarrateHealed:
		return fmt.Sprintf("%sの%sが %d 回復した！", target, runStatLabels[f.Stat], f.Amount)
	case corebattle.NarrateRageCleared:
		return target + "の激昂が解除された！"
	case corebattle.NarrateStatCapped:
		return target + "にはこれ以上効果はないようだ…"
	case corebattle.NarrateStatBound:
		return target + "は鎖縛により" + runStatLabels[f.Stat] + "があがらない！"
	case corebattle.NarrateStatFloored:
		return target + "にはこれ以上効果がないようだ… "
	case corebattle.NarrateStatus:
		return target + "の状態が" + runEffectLabel(f.Status) + "になりました！"
	case corebattle.NarrateStatusCured:
		return target + "の" + runStatusLabels[f.Status] + "が治りました！"
	case corebattle.NarrateNoEffect:
		return target + "には効果がないようだ…"
	case corebattle.NarrateRevival:
		return "なんと、" + target + "が生き返りました！"
	case corebattle.NarrateRevivalFailed:
		return "しかし、" + target + "は生き返らなかった…"
	case corebattle.NarrateBackToLife:
		return target + "が生き返った！"
	case corebattle.NarrateFullRecovery:
		if f.Stat == corebattle.StatMP {
			return target + "のＨＰとＭＰが全回復した！"
		}
		return target + "のＨＰが全回復した！"
	case corebattle.NarrateLifeOffered:
		return actor + "は自分の命をささげました！"
	case corebattle.NarrateLifeDance:
		return actor + "の命をかけた踊り！"
	case corebattle.NarrateExhausted:
		return actor + "は力尽きた…"
	case corebattle.NarrateRebirthFlame:
		return "＠転生の炎＠"
	case corebattle.NarrateSelfDestruct:
		return actor + "は自爆した！"
	case corebattle.NarrateToolUsed:
		return f.Item + " をつかった！"
	case corebattle.NarrateToolDrawn:
		return f.Item + " を引き出した！"
	case corebattle.NarrateGolemGuard:
		return target + "はゴーレムに守られている！"
	case corebattle.NarrateMagicWall:
		return target + "は魔法の壁で守られた！"
	case corebattle.NarrateMagicWalled:
		return target + "は魔法の壁に守られた！"
	case corebattle.NarrateMagicLight:
		return target + "は魔法の光で守られた！"
	case corebattle.NarrateMysticLight:
		return target + "は不思議な光に包まれた！"
	case corebattle.NarrateMysticWind:
		return target + "は不思議な風に包まれた！"
	case corebattle.NarrateGentleLight:
		return target + "は優しい光に包まれた！"
	case corebattle.NarrateRevivalHerb:
		return target + "は復活の草を食べた！"
	case corebattle.NarrateWeakened:
		return target + "は弱体化した！"
	case corebattle.NarrateBraced:
		return target + "は身を固めている"
	case corebattle.NarrateGuardStance:
		return target + "は守りのかまえをとった！"
	case corebattle.NarrateFortified:
		return target + "は守りを固めた！"
	case corebattle.NarrateLight:
		return target + "は光に包まれた！"
	case corebattle.NarrateMagicProof:
		return target + "は魔法をうけつけない体になった！"
	case corebattle.NarrateCounterStance:
		return target + "は反撃のかまえをとった！"
	case corebattle.NarrateTailwind:
		return target + "の周りに追い風が吹いている！"
	case corebattle.NarrateAngelGuard:
		return target + "は天使の加護がついた！"
	case corebattle.NarrateCovering:
		return fmt.Sprintf("%sは%sをかばっている", actor, target)
	case corebattle.NarrateAwakened:
		return target + "は新たな力に目覚めた！"
	case corebattle.NarrateInterception:
		return target + "は迎撃体勢をとった！"
	case corebattle.NarrateIncense:
		return target + "は御香を焚いていい香りにつつまれた！"
	case corebattle.NarrateWarGod:
		return target + "を凄まじい闘気がおおう！"
	case corebattle.NarrateMirrorShare:
		return fmt.Sprintf("%sに%sの状態を映した！", target, actor)
	case corebattle.NarrateCalmed:
		return fmt.Sprintf("%sは心が安らいだ。%sのテンションが元にもどりました！", target, target)
	case corebattle.NarrateTensionReset:
		return target + "のテンションをもとに戻した！"
	case corebattle.NarrateTensionDrop:
		return "全員のテンションが下がった…"
	case corebattle.NarrateHitRestored:
		return actor + "たちの命中率が回復した"
	case corebattle.NarrateAgilityReset:
		return actor + "の素早さが元に戻った！"
	case corebattle.NarrateTimeRewound:
		return "時がさかのぼり敵味方全員のＨＰ・ＭＰ、ステータスが回復した！"
	case corebattle.NarrateRegret:
		return fmt.Sprintf("%sは%sをにぎりしめた！………%sは後悔した…", actor, f.Item, actor)
	case corebattle.NarrateNetted:
		return target + "にネットがからまる！"
	case corebattle.NarrateHurled:
		return fmt.Sprintf("%sは%sを全力で投げた！ ", actor, f.Item)
	case corebattle.NarrateHelperVanish:
		return "しかし、" + f.Item + "は消滅した…"
	case corebattle.NarrateHelperJoined:
		return target + "が戦闘に参加した！"
	case corebattle.NarrateHelperFailed:
		return target + "を呼び出すのに失敗した…"
	case corebattle.NarrateEnemyAppeared:
		return target + "があらわれた！"
	case corebattle.NarrateNothing:
		return "しかし、何も起こらなかった…"
	case corebattle.NarrateMonsterForm:
		return actor + "はモンスターに姿を変えた！"
	case corebattle.NarrateScrollImage:
		return fmt.Sprintf("%sに%sの姿がうつる！ ", f.Item, target)
	case corebattle.NarrateFormFailed:
		return "しかし、姿を変えるのに失敗しました… "
	case corebattle.NarrateTransformed:
		return fmt.Sprintf("%sは%sに姿を変えました！", actor, target)
	case corebattle.NarrateJobMemory:
		return fmt.Sprintf("%sは%sの記憶を呼び起こした！", actor, f.Name)
	case corebattle.NarrateTravelInto:
		if f.Item != "" {
			return fmt.Sprintf("%sたちは、%sの中へと吸い込まれた！", actor, f.Item)
		}
		return fmt.Sprintf("%sたちは、%sに吸い込まれた！", actor, f.Name)
	case corebattle.NarrateTravelInvited:
		return fmt.Sprintf("%sたちは、%sに招待された！", actor, f.Name)
	case corebattle.NarrateTravelReached:
		return fmt.Sprintf("%sたちは、%sにたどり着いた！", actor, f.Name)
	case corebattle.NarrateTravelSky:
		return actor + "たちは、不思議な光に包まれ空高くまいあがっていく…。"
	case corebattle.NarrateKeyRaised:
		return fmt.Sprintf("%sは%sをかざした！…鍵はまばゆい光を放ちあたり一面を包み込んでいく！", actor, f.Item)
	case corebattle.NarrateWingThrown:
		return fmt.Sprintf("%sは%sを空高く放り投げた！", actor, f.Item)
	case corebattle.NarrateErased:
		return "しかし、不思議な力にかきけされた！"
	case corebattle.NarrateWarped:
		return fmt.Sprintf("%sは %s の%d階にワープしました\n", actor, f.Name, f.Amount)
	case corebattle.NarrateInspectContent:
		return fmt.Sprintf("宝箱の中身は %s のようだ…", cmp.Or(f.Item, "からっぽ"))
	case corebattle.NarrateInspectBox:
		return fmt.Sprintf("%sの中身は %s のようだ…", target, cmp.Or(f.Item, "からっぽ"))
	case corebattle.NarrateInspectScent:
		return fmt.Sprintf("%sは %s においがする", target, runScents[f.Amount])
	case corebattle.NarrateInspectStats:
		// The legacy <br /> becomes a line break.
		s := f.Stats
		return fmt.Sprintf("\n%s ＨＰ:%d/%d, ＭＰ:%d/%d, 攻撃力:%d, 守備力:%d, 素早さ:%d", target, s.HP, s.MaxHP, s.MP, s.MaxMP, s.Base.Attack, s.Base.Defense, s.Base.Agility)
	case corebattle.NarrateInspectValue:
		return "宝箱の中身は" + runChestValues[f.Amount] + "アイテムのようだ…"
	case corebattle.NarrateInspectCharacter:
		return fmt.Sprintf("%sは %s やつと見た!", target, runCharacters[f.Amount])
	case corebattle.NarrateSearchFound:
		return fmt.Sprintf("宝箱の中には%sはあるようだ…", cmp.Or(target, f.Item))
	case corebattle.NarrateSearchMissing:
		return fmt.Sprintf("宝箱の中には%sはないようだ…", cmp.Or(target, f.Item))
	case corebattle.NarrateRevivalSpaced:
		return "なんと、" + target + "が 生き返り ました！"
	case corebattle.NarrateDeathRoulette:
		text := "死のルーレットが廻りだした！…ピッ…ピッ…ピッピッピ-[>[" + target + "]"
		if f.Amount == 1 {
			text += " "
		}
		return text
	case corebattle.NarrateFatBird:
		return "＠デブ駆鳥＠"
	case corebattle.NarrateBirdKick:
		return "＠駆鳥キック＠"
	case corebattle.NarrateHealingWind:
		return "＠癒しの風＠"
	case corebattle.NarrateGuardWall:
		return "＠守りの壁＠"
	case corebattle.NarrateRubyLight:
		return "＠ルビーの光＠"
	case corebattle.NarrateMegaFlare:
		return "＠メガフレア＠"
	case corebattle.NarrateEnlightened:
		return actor + "は真理を悟った！"
	case corebattle.NarrateAllyPower:
		return actor + "は仲間のみんなから力を受けとった！"
	case corebattle.NarrateDeflectStance:
		return target + " は攻撃を受流すかまえをとった"
	case corebattle.NarrateAllDispelled:
		return "全ての効果がかき消された！"
	case corebattle.NarrateMimic:
		return target + "は" + runMimicText[f.Status] + "まねをはじめた！"
	case corebattle.NarrateGearSealed:
		return target + "の武器と防具の強さを封印した！"
	case corebattle.NarrateArmorSealed:
		return target + "の防具の強さを封じた！"
	case corebattle.NarrateHitRecovered:
		return target + "の命中率が回復した"
	case corebattle.NarrateFrog:
		return target + "はカエルの姿になった！"
	case corebattle.NarrateSlot:
		return "【" + runSlotReels[f.Amount/100] + "】【" + runSlotReels[f.Amount/10%10] + "】【" + runSlotReels[f.Amount%10] + "】"
	case corebattle.NarrateDice:
		return fmt.Sprintf("[%d][%d][%d]", f.Amount/100, f.Amount/10%10, f.Amount%10)
	case corebattle.NarrateWeaponShine:
		return target + "の武器が光り輝く！"
	case corebattle.NarrateResisted:
		return target + "にはきかなかった！"
	case corebattle.NarrateLifeLost:
		return target + "は生命力を失った！"
	case corebattle.NarrateSpecialThread:
		return target + "は特殊な糸で守られた！"
	case corebattle.NarratePuppet:
		return fmt.Sprintf("%sは%sをあやつった！%s: ＠こうげき ", actor, target, target)
	case corebattle.NarrateBlindfold:
		return fmt.Sprintf("%sは%sに目隠しをし%sの命中率がさがった！", actor, target, target)
	case corebattle.NarrateGag:
		return fmt.Sprintf("%sは%sの口をふさぎ%sは魔封になりました！", actor, target, target)
	case corebattle.NarrateTrance:
		return actor + "はトランス状態になった！"
	case corebattle.NarrateArrowLight:
		return actor + "の" + runEffectLabel(f.Status) + "が光となって消えていく！ "
	case corebattle.NarrateCosmic:
		return "大宇宙の力が解放される！"
	case corebattle.NarrateTimeFlowed:
		return "一瞬にして時は流れた！"
	case corebattle.NarrateAntlion:
		return "ありじごくを展開した！"
	case corebattle.NarrateRainbow:
		return runRainbowColors[f.Amount] + "の光がふりそそぐ！"
	case corebattle.NarrateRainbowGuard:
		return " " + target + "は天使の加護がついた！"
	case corebattle.NarrateRainbowCalm:
		return target + "は心を落ちつかせ命中率が回復した "
	}
	return ""
}

func runFactName(n *runhost.LoggedName) string {
	if n == nil {
		return ""
	}
	return runLoggedName(n)
}
