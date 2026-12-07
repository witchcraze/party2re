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
	corebattle.StatAttack: "攻撃力", corebattle.StatDefense: "守備力", corebattle.StatAgility: "素早さ", corebattle.StatMP: "ＭＰ",
}

var runReflectText = map[corebattle.CallbackCategory]string{
	corebattle.CategoryPhysical: "攻撃をはね返した！", corebattle.CategoryMagic: "魔法をはね返した！",
	corebattle.CategoryBreath: "ブレスをはね返した！", corebattle.CategoryDance: "踊り返した！",
}

var runNullifyText = map[corebattle.CallbackCategory]string{
	corebattle.CategoryPhysical: "攻撃をうけつけない！", corebattle.CategoryMagic: "魔法をうけつけない！",
}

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
	}
	return ""
}

func runFactName(n *runhost.LoggedName) string {
	if n == nil {
		return ""
	}
	return runLoggedName(n)
}
