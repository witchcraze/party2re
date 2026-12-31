package http

import (
	"fmt"
	"strings"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/home"
)

type homeSleepResponse struct {
	home.SleepResult
	Message string `json:"message"`
	commandEcho
}

type wakeResponse struct {
	Recovered bool              `json:"recovered"`
	Message   string            `json:"message"`
	Character characterResponse `json:"character"`
}

type homeItemUseResponse struct {
	*home.UseHomeItemResult
	Character *characterResponse `json:"character,omitempty"`
	Message   string             `json:"message"`
	commandEcho
}

func newHomeSleepResponse(r home.SleepResult) homeSleepResponse {
	msg := r.CharacterName + "は布団をかぶり、眠りにつきました。"
	return homeSleepResponse{SleepResult: r, Message: msg, commandEcho: commandEcho{outcome: msg}}
}

func newWakeResponse(r home.WakeResult) wakeResponse {
	msg := r.Character.Name + "はすでに目覚めています"
	if r.Recovered {
		msg = r.Character.Name + "は目を覚ましました。HPとMPが戻り、疲れが取れました。"
	}
	return wakeResponse{Recovered: r.Recovered, Message: msg, Character: toCharacterResponse(r.Character)}
}

// sleepingMessage formats the remaining sleep duration for ACTION_SLEEPING.
func sleepingMessage(remainingSeconds int) string {
	return fmt.Sprintf("You are sleeping (%dm%02ds remaining).", remainingSeconds/60, remainingSeconds%60)
}

// newHomeItemUseResponse composes ＠つかう's text. Legacy announces
// the item before a committed held or Depot category-2 callback,
// never before a Depot category-4 one or a no-effect reply (lib/home.cgi:287,323,329–333).
func newHomeItemUseResponse(r *home.UseHomeItemResult) homeItemUseResponse {
	response := homeItemUseResponse{UseHomeItemResult: r}
	if r.Character != nil {
		response.Character = new(toCharacterResponse(*r.Character))
	}
	var msg, actor string
	if response.Character != nil {
		actor = response.Character.Name
	}
	switch {
	case r.Inspection != nil:
		label := "武器名"
		if r.Kind == 2 {
			label = "防具名"
		}
		msg = fmt.Sprintf("%s：%s / 強さ：%d / 重さ：%d / 価格：%dG", label, r.ItemName, r.Inspection.Power, r.Inspection.Weight, r.Inspection.Price)
	case r.Outcome != nil:
		msg = homeItemEffectText(actor, r.ItemName, *r.Outcome)
		if r.Action == "consumed" && !r.Deferred {
			msg = r.ItemName + "を使用しました。" + msg
		}
	}
	response.Message = msg
	response.commandEcho = homeItemEcho(r, actor)
	return response
}

// homeItemEcho is ＠つかう's log row. Callbacks append to $com after the use
// announcement, a few answer as $npc_com, recipes assign $com and no-effect
// replies are a private $mes (lib/home.cgi:286–291,322–371; lib/_data.cgi).
func homeItemEcho(r *home.UseHomeItemResult, actor string) commandEcho {
	if r.Action != "consumed" || r.Outcome == nil {
		return commandEcho{} // an inspection, a rollback or the kept item237
	}
	used := ""
	if !r.Deferred {
		used = r.ItemName + "を使用しました。"
	}
	text := homeItemEffectText(actor, r.ItemName, *r.Outcome)
	switch r.Outcome.Effect {
	case home.HomeItemEffectNoEffect, home.HomeItemEffectOrbAlreadyOffered, home.HomeItemEffectFutureMemoryFull, home.HomeItemEffectNoSealedBox:
		return commandEcho{} // a committed Depot category-4 no-effect still sets $mes
	case home.HomeItemEffectRecipeLearned, home.HomeItemEffectRecipeExhausted:
		return commandEcho{row: text}
	case home.HomeItemEffectRewardItems, home.HomeItemEffectSealedBoxOpened, home.HomeItemEffectFutureMemory:
		return commandEcho{target: r.ItemName, outcome: used, reply: text}
	default:
		return commandEcho{target: r.ItemName, outcome: used + text}
	}
}

var homeStatLabels = map[string]string{
	home.HomeStatMaxHP: "ＨＰ", home.HomeStatMaxMP: "ＭＰ", home.HomeStatAttack: "攻撃力",
	home.HomeStatDefense: "守備力", home.HomeStatAgility: "素早さ", home.HomeStatSP: "SP",
}

func homeItemEffectText(actor, itemName string, o home.HomeItemOutcome) string {
	switch o.Effect {
	case home.HomeItemEffectNoEffect:
		return "何も起こりませんでした。"
	case home.HomeItemEffectStatGain:
		return fmt.Sprintf("%sの%sが%d上がりました。", actor, homeStatLabels[o.Stat], o.Amount)
	case home.HomeItemEffectLevelUpReserved:
		return "次のクエストでレベルが上がります。"
	case home.HomeItemEffectTiredReset:
		return fmt.Sprintf("%sの疲れがすっきり取れました。", actor)
	case home.HomeItemEffectGodVisit:
		if o.GodVisit == corecharacter.GodVisitUnderworld {
			return actor + "は黒い天馬に運ばれ、天界?へ着きました。"
		}
		return actor + "は天馬に運ばれ、天界へ着きました。"
	case home.HomeItemEffectOrbOffered:
		return itemName + "を復活の祭壇に納めました。"
	case home.HomeItemEffectOrbAlreadyOffered:
		return "そのオーブはもう納められています。"
	case home.HomeItemEffectSmallMedal:
		return "メダル伯爵にメダルを1枚納めました。"
	case home.HomeItemEffectSealRemoved:
		return fmt.Sprintf("武器から刻印がほどけ、%sは刻印晶を%d個回収しました。", actor, o.Amount)
	case home.HomeItemEffectFutureMemory:
		return "未来のカケラへ記憶を刻みました。"
	case home.HomeItemEffectFutureMemoryFull:
		return "記憶の枠がいっぱいで、これ以上は覚えられません。"
	case home.HomeItemEffectVeteranReward:
		return fmt.Sprintf("これまでの戦功として%d Gを受け取りました。", o.Amount)
	case home.HomeItemEffectPersonality:
		return fmt.Sprintf("%sは%sを読み終え、性格が「%s」になりました。", actor, itemName, o.Personality)
	case home.HomeItemEffectCostume:
		return fmt.Sprintf("%sは%sの装いに着替えました。", actor, cosplayLabel(itemName))
	case home.HomeItemEffectTransformScroll:
		return fmt.Sprintf("%sは%sに目を通しました。", actor, itemName)
	case home.HomeItemEffectMonsterForm:
		return fmt.Sprintf("%sは魔物そっくりの姿になりました。", actor)
	case home.HomeItemEffectWallpaper:
		return fmt.Sprintf("%sの自宅の壁紙が「%s」に替わりました。", actor, strings.TrimSuffix(itemName, "の壁紙"))
	case home.HomeItemEffectRecipeLearned:
		return fmt.Sprintf("%sは新しい錬金の組み合わせを覚えました。【%s × %s ＝ ？？？】", actor, o.Recipe.BaseName, o.Recipe.MaterialName)
	case home.HomeItemEffectRecipeExhausted:
		return "このレシピに載っている組み合わせはすべて習得済みです。"
	case home.HomeItemEffectRewardItems:
		if itemName == "太古の財宝" {
			return fmt.Sprintf("太古の財宝から%sが出てきました。", strings.Join(o.Items, "、"))
		}
		return fmt.Sprintf("%sを開けると、%sが出てきました。", itemName, strings.Join(o.Items, "、"))
	case home.HomeItemEffectSealedBoxOpened:
		return fmt.Sprintf("異封の鍵で異封の箱を開けました。中からは%sが見つかりました。", strings.Join(o.Items, "、"))
	case home.HomeItemEffectNoSealedBox:
		return "対応する箱が見当たりませんでした。"
	default: // HomeItemEffectNone
		return ""
	}
}

// itemRefusalMessage formats the Home item refusal for HOME_ITEM_CANNOT_USE.
func itemRefusalMessage(r home.ItemRefusal) string {
	if r.CombatOnly {
		return r.ItemName + " can only be used in battle."
	}
	return r.ItemName + " cannot be used at Home."
}

// cosplayLabel returns the costume label shown when changing into an outfit.
func cosplayLabel(itemName string) string {
	if itemName == "王族の衣装" {
		return "王様"
	}
	return strings.TrimSuffix(itemName, "の衣装")
}
