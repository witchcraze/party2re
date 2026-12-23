package http

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/runhost"
)

// runNarrationText renders battle narration facts in order.
func runNarrationText(facts []runhost.LoggedNarration) string {
	var text strings.Builder
	for _, f := range facts {
		// These open a new line after earlier $npc_com text (_battle.cgi:250,375).
		if text.Len() > 0 && (f.Kind == corebattle.NarrateMonsterRose || f.Kind == corebattle.NarrateStockLevelUp) {
			text.WriteString("\n")
		}
		text.WriteString(runNarrationFact(f))
	}
	return text.String()
}

// runNarrationFact is one fact's text, or "" for a kind it does not know. The
// cases below are the sentences that depend on a value beyond a placeholder.
func runNarrationFact(f runhost.LoggedNarration) string {
	actor, target := runFactName(f.Actor), runFactName(f.Target)
	if t := cmp.Or(runNarrationTemplates[f.Kind], dungeonNarrationTemplates[f.Kind]); t != "" {
		return strings.NewReplacer("{actor}", actor, "{target}", target, "{item}", f.Item, "{name}", f.Name,
			"{amount}", strconv.Itoa(f.Amount), "{stat}", runStatLabels[f.Stat], "{status}", runStatusLabels[f.Status],
			"{effect}", runEffectLabel(f.Status), "{field}", runFieldNames[f.Field]).Replace(t)
	}
	switch f.Kind {
	case corebattle.NarrateTension:
		text := fmt.Sprintf("%sのテンションが%d％まで高まった！", target, f.Amount)
		switch f.Amount {
		case 50:
			text += target + "はハイテンションに達した！"
		case 100:
			text += target + "はスーパーハイテンションに達した！"
		}
		return text
	case corebattle.NarrateEarned, corebattle.NarrateTryEarned:
		text := "\n" + actor + "は"
		if f.Kind == corebattle.NarrateEarned {
			text = "\n" + actor + "たちはそれぞれ"
		}
		text += fmt.Sprintf("経験値%d・%d G", f.Reward.Experience, f.Reward.Currency)
		if f.Reward.Crystals > 0 || f.Amount == 1 {
			text += fmt.Sprintf("・刻印晶%d", f.Reward.Crystals)
		}
		return text + "を得た。"
	case corebattle.NarrateReflect:
		return target + "は" + runReflectText[f.Category]
	case corebattle.NarrateNullify:
		return target + "は" + runNullifyText[f.Category]
	case corebattle.NarrateSealCured:
		return actor + "は" + runSealCuredText[f.Category] + "ようになった！"
	case corebattle.NarrateSealed:
		return "しかし、" + actor + "は" + runSealedText[f.Category] + "を封じられていた！"
	case corebattle.NarrateFullRecovery:
		if f.Stat == corebattle.StatMP {
			return target + "のHPとMPが完全に回復した！"
		}
		return target + "のHPが完全に回復した！"
	case corebattle.NarrateTravelInto:
		if f.Item != "" {
			return fmt.Sprintf("%sたちは%sの中へ引き込まれた！", actor, f.Item)
		}
		return fmt.Sprintf("%sたちは%sへ引き込まれた！", actor, f.Name)
	case corebattle.NarrateInspectContent:
		if f.Item == "" {
			return "宝箱は空のようだ。"
		}
		return fmt.Sprintf("宝箱には%sが入っているようだ。", f.Item)
	case corebattle.NarrateInspectBox:
		if f.Item == "" {
			return fmt.Sprintf("%sは空のようだ。", target)
		}
		return fmt.Sprintf("%sには%sが入っているようだ。", target, f.Item)
	case corebattle.NarrateInspectScent:
		return fmt.Sprintf("%sから%s匂いがする。", target, runScents[f.Amount])
	case corebattle.NarrateInspectStats:
		// The legacy <br /> becomes a line break.
		s := f.Stats
		return fmt.Sprintf("\n%s ＨＰ:%d/%d, ＭＰ:%d/%d, 攻撃力:%d, 守備力:%d, 素早さ:%d", target, s.HP, s.MaxHP, s.MP, s.MaxMP, s.Base.Attack, s.Base.Defense, s.Base.Agility)
	case corebattle.NarrateInspectValue:
		return "中に入っているのは" + runChestValues[f.Amount] + "品らしい…"
	case corebattle.NarrateInspectCharacter:
		return fmt.Sprintf("%sは%s人物に見える。", target, runCharacters[f.Amount])
	case corebattle.NarrateSearchFound:
		return fmt.Sprintf("宝箱には%sが入っている気配がある。", cmp.Or(target, f.Item))
	case corebattle.NarrateSearchMissing:
		return fmt.Sprintf("宝箱に%sは入っていないようだ。", cmp.Or(target, f.Item))
	case corebattle.NarrateDeathRoulette:
		text := "死を告げるルーレットが勢いよく回る！……針が指したのは[" + target + "]！"
		if f.Amount == 1 {
			text += " "
		}
		return text
	case corebattle.NarrateMimic:
		return target + "は" + runMimicText[f.Status] + "構えを真似た！"
	case corebattle.NarrateSlot:
		return "【" + runSlotReels[f.Amount/100] + "】【" + runSlotReels[f.Amount/10%10] + "】【" + runSlotReels[f.Amount%10] + "】"
	case corebattle.NarrateDice:
		return fmt.Sprintf("[%d][%d][%d]", f.Amount/100, f.Amount/10%10, f.Amount%10)
	case corebattle.NarrateRainbow:
		return runRainbowColors[f.Amount] + "の光が降り注いだ！"
	case corebattle.NarrateJoke:
		return "『" + runJokes[f.Amount] + "』…"
	case corebattle.NarrateOrder:
		return actor + "： " + runHelperMoves[f.Name]
	case corebattle.NarrateToolBought:
		return actor + "は慌ただしく店へ走り、" + cmp.Or(f.Item, "なし") + "を買ってきた！"
	case corebattle.NarrateToolUnaffordable:
		return actor + "は" + cmp.Or(f.Item, "なし") + "を買いに走ったが、代金を払えずに戻ってきた！"
	case corebattle.NarrateBookReturned:
		return cmp.Or(f.Item, "なし") + "を書庫へ戻した。 "
	case corebattle.NarrateThumb:
		if f.Amount == 1 {
			return "皇帝の親指が上を向いた！"
		}
		return "皇帝の親指が下を向いた！"
	}
	return dungeonNarrationFact(f)
}

func runFactName(n *runhost.LoggedName) string {
	if n == nil {
		return ""
	}
	return runLoggedName(n)
}
