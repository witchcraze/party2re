package http

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/runhost"
)

// runNarrationText renders battle narration facts in the legacy wording of
// the routine that wrote them (_skill.cgi, _battle.cgi); markup is dropped.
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
		text := fmt.Sprintf("%sのテンションが %d％ になった！", target, f.Amount)
		switch f.Amount {
		case 50:
			text += target + "はハイテンションになった！"
		case 100:
			text += target + "はスーパーハイテンションになった！"
		}
		return text
	case corebattle.NarrateEarned, corebattle.NarrateTryEarned:
		text := "\n" + actor + "は"
		if f.Kind == corebattle.NarrateEarned {
			text = "\n" + actor + "たちはそれぞれ"
		}
		text += fmt.Sprintf(" %d の経験値と %d G", f.Reward.Experience, f.Reward.Currency)
		if f.Reward.Crystals > 0 || f.Amount == 1 {
			text += fmt.Sprintf(" と%dの刻印晶", f.Reward.Crystals)
		}
		return text + "を手に入れた！"
	case corebattle.NarrateReflect:
		return target + "は" + runReflectText[f.Category]
	case corebattle.NarrateNullify:
		return target + "は" + runNullifyText[f.Category]
	case corebattle.NarrateSealCured:
		return actor + "は" + runSealCuredText[f.Category] + "ようになりました！"
	case corebattle.NarrateSealed:
		return "しかし、" + actor + "は" + runSealedText[f.Category] + "が封じられていた"
	case corebattle.NarrateFullRecovery:
		if f.Stat == corebattle.StatMP {
			return target + "のＨＰとＭＰが全回復した！"
		}
		return target + "のＨＰが全回復した！"
	case corebattle.NarrateTravelInto:
		if f.Item != "" {
			return fmt.Sprintf("%sたちは、%sの中へと吸い込まれた！", actor, f.Item)
		}
		return fmt.Sprintf("%sたちは、%sに吸い込まれた！", actor, f.Name)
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
	case corebattle.NarrateDeathRoulette:
		text := "死のルーレットが廻りだした！…ピッ…ピッ…ピッピッピ-[>[" + target + "]"
		if f.Amount == 1 {
			text += " "
		}
		return text
	case corebattle.NarrateMimic:
		return target + "は" + runMimicText[f.Status] + "まねをはじめた！"
	case corebattle.NarrateSlot:
		return "【" + runSlotReels[f.Amount/100] + "】【" + runSlotReels[f.Amount/10%10] + "】【" + runSlotReels[f.Amount%10] + "】"
	case corebattle.NarrateDice:
		return fmt.Sprintf("[%d][%d][%d]", f.Amount/100, f.Amount/10%10, f.Amount%10)
	case corebattle.NarrateRainbow:
		return runRainbowColors[f.Amount] + "の光がふりそそぐ！"
	case corebattle.NarrateJoke:
		return "『" + runJokes[f.Amount] + "』…"
	case corebattle.NarrateOrder:
		return actor + "： " + runHelperMoves[f.Name]
	case corebattle.NarrateToolBought:
		return actor + "はひとっ走りして" + cmp.Or(f.Item, "なし") + "を買ってきた！"
	case corebattle.NarrateToolUnaffordable:
		return actor + "はひとっ走りして" + cmp.Or(f.Item, "なし") + "を買ってき…、ゴールドが足りなかった！"
	case corebattle.NarrateBookReturned:
		return cmp.Or(f.Item, "なし") + " を書庫に戻した "
	case corebattle.NarrateThumb:
		if f.Amount == 1 {
			return "皇帝の親指は…上！"
		}
		return "皇帝の親指は…下！"
	}
	return dungeonNarrationFact(f)
}

func runFactName(n *runhost.LoggedName) string {
	if n == nil {
		return ""
	}
	return runLoggedName(n)
}
