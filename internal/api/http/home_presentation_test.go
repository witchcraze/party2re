package http

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/home"
)

func TestHomeSleepAndWakeMessages(t *testing.T) {
	if got := newHomeSleepResponse(home.SleepResult{Sleeping: true, CharacterName: "Hero"}).Message; got != "Heroは布団をかぶり、眠りにつきました。" {
		t.Errorf("sleep message = %q", got)
	}
	char := corecharacter.Character{ID: "hero", Name: "Hero"}
	if got := newWakeResponse(home.WakeResult{Recovered: true, Character: char}); !got.Recovered || got.Message != "Heroは目を覚ましました。HPとMPが戻り、疲れが取れました。" {
		t.Errorf("recovered wake = %+v", got)
	}
	if got := newWakeResponse(home.WakeResult{Character: char}); got.Recovered || got.Message != "Heroはすでに目覚めています" {
		t.Errorf("already awake wake = %+v", got)
	}
	if got := sleepingMessage(305); got != "You are sleeping (5m05s remaining)." {
		t.Errorf("sleeping message = %q", got)
	}
}

func TestHomeItemUseMessage(t *testing.T) {
	hero := &corecharacter.Character{ID: "hero", Name: "Hero"}
	outcome := func(o home.HomeItemOutcome) *home.HomeItemOutcome { return &o }
	consumed := func(name string, o home.HomeItemOutcome) *home.UseHomeItemResult {
		return &home.UseHomeItemResult{Action: "consumed", ItemName: name, Kind: 3, Consumed: true, Outcome: outcome(o), Character: hero}
	}
	tests := []struct {
		name   string
		result *home.UseHomeItemResult
		want   string
	}{
		{"weapon inspection", &home.UseHomeItemResult{Action: "inspect", ItemName: "銅の剣", Kind: 1, Inspection: &home.HomeItemInspection{Power: 14, Weight: 9, Price: 400}, Character: hero},
			"武器名：銅の剣 / 強さ：14 / 重さ：9 / 価格：400G"},
		{"armor inspection", &home.UseHomeItemResult{Action: "inspect", ItemName: "布の服", Kind: 2, Inspection: &home.HomeItemInspection{Power: 3, Price: 20}, Character: hero},
			"防具名：布の服 / 強さ：3 / 重さ：0 / 価格：20G"},
		{"held or Depot category-2 use is announced", consumed("命の木の実", home.HomeItemOutcome{Effect: home.HomeItemEffectStatGain, Stat: home.HomeStatMaxHP, Amount: 3}),
			"命の木の実を使用しました。HeroのＨＰが3上がりました。"},
		{"zero over-level gain", consumed("力の種", home.HomeItemOutcome{Effect: home.HomeItemEffectStatGain, Stat: home.HomeStatAttack}),
			"力の種を使用しました。Heroの攻撃力が0上がりました。"},
		{"no-stat item keeps only the announcement", consumed("命のブレスレット", home.HomeItemOutcome{Effect: home.HomeItemEffectNone}),
			"命のブレスレットを使用しました。"},
		{"Depot category-4 use is not announced", &home.UseHomeItemResult{Action: "consumed", ItemName: "異封の鍵", Kind: 3, Consumed: true, Deferred: true,
			Outcome: outcome(home.HomeItemOutcome{Effect: home.HomeItemEffectSealedBoxOpened, Items: []string{"A", "B"}}), Character: hero},
			"異封の鍵で異封の箱を開けました。中からはA、Bが見つかりました。"},
		{"Depot category-4 no-effect still consumes silently", &home.UseHomeItemResult{Action: "consumed", ItemName: "異封の鍵", Kind: 3, Consumed: true, Deferred: true,
			Outcome: outcome(home.HomeItemOutcome{Effect: home.HomeItemEffectNoSealedBox}), Character: hero},
			"対応する箱が見当たりませんでした。"},
		{"retained no-effect is not announced", &home.UseHomeItemResult{Action: "no_effect", ItemName: "水晶の原石", Kind: 3,
			Outcome: outcome(home.HomeItemOutcome{Effect: home.HomeItemEffectNoEffect}), Character: hero},
			"何も起こりませんでした。"},
		{"already offered orb", &home.UseHomeItemResult{Action: "no_effect", ItemName: "レッドオーブ", Kind: 3,
			Outcome: outcome(home.HomeItemOutcome{Effect: home.HomeItemEffectOrbAlreadyOffered}), Character: hero},
			"そのオーブはもう納められています。"},
		{"underworld reins", consumed("黒い天馬のたづな", home.HomeItemOutcome{Effect: home.HomeItemEffectGodVisit, GodVisit: corecharacter.GodVisitUnderworld}),
			"黒い天馬のたづなを使用しました。Heroは黒い天馬に運ばれ、天界?へ着きました。"},
		{"heaven reins", consumed("天馬のたづな", home.HomeItemOutcome{Effect: home.HomeItemEffectGodVisit, GodVisit: corecharacter.GodVisitHeaven}),
			"天馬のたづなを使用しました。Heroは天馬に運ばれ、天界へ着きました。"},
		{"costume label", consumed("王族の衣装", home.HomeItemOutcome{Effect: home.HomeItemEffectCostume}),
			"王族の衣装を使用しました。Heroは王様の装いに着替えました。"},
		{"costume suffix", consumed("冒険家の衣装", home.HomeItemOutcome{Effect: home.HomeItemEffectCostume}),
			"冒険家の衣装を使用しました。Heroは冒険家の装いに着替えました。"},
		{"transform scroll", consumed("変身の巻物", home.HomeItemOutcome{Effect: home.HomeItemEffectTransformScroll}),
			"変身の巻物を使用しました。Heroは変身の巻物に目を通しました。"},
		{"transformation staff", consumed("へんげの杖", home.HomeItemOutcome{Effect: home.HomeItemEffectMonsterForm}),
			"へんげの杖を使用しました。Heroは魔物そっくりの姿になりました。"},
		{"wallpaper", consumed("宇宙の壁紙", home.HomeItemOutcome{Effect: home.HomeItemEffectWallpaper}),
			"宇宙の壁紙を使用しました。Heroの自宅の壁紙が「宇宙」に替わりました。"},
		{"recipe", consumed("基本錬金レシピ", home.HomeItemOutcome{Effect: home.HomeItemEffectRecipeLearned, Recipe: &home.LearnedRecipe{BaseName: "薬草", MaterialName: "薬草"}}),
			"基本錬金レシピを使用しました。Heroは新しい錬金の組み合わせを覚えました。【薬草 × 薬草 ＝ ？？？】"},
		{"known recipes", consumed("基本錬金レシピ", home.HomeItemOutcome{Effect: home.HomeItemEffectRecipeExhausted}),
			"基本錬金レシピを使用しました。このレシピに載っている組み合わせはすべて習得済みです。"},
		{"bag", consumed("福袋", home.HomeItemOutcome{Effect: home.HomeItemEffectRewardItems, Items: []string{"福袋"}}),
			"福袋を使用しました。福袋を開けると、福袋が出てきました。"},
		{"ancient treasure", consumed("太古の財宝", home.HomeItemOutcome{Effect: home.HomeItemEffectRewardItems, Items: []string{"A", "B"}}),
			"太古の財宝を使用しました。太古の財宝からA、Bが出てきました。"},
		{"personality", consumed("エッチな本", home.HomeItemOutcome{Effect: home.HomeItemEffectPersonality, Personality: "ムッツリスケベ"}),
			"エッチな本を使用しました。Heroはエッチな本を読み終え、性格が「ムッツリスケベ」になりました。"},
		{"veteran reward", consumed("歴戦の褒章", home.HomeItemOutcome{Effect: home.HomeItemEffectVeteranReward, Amount: 10}),
			"歴戦の褒章を使用しました。これまでの戦功として10 Gを受け取りました。"},
		{"future memory without a slot", &home.UseHomeItemResult{Action: "no_effect", ItemName: "未来のカケラ", Kind: 3,
			Outcome: outcome(home.HomeItemOutcome{Effect: home.HomeItemEffectFutureMemoryFull}), Character: hero},
			"記憶の枠がいっぱいで、これ以上は覚えられません。"},
		{"seal removed", consumed("水晶の原石", home.HomeItemOutcome{Effect: home.HomeItemEffectSealRemoved, Amount: 25}),
			"水晶の原石を使用しました。武器から刻印がほどけ、Heroは刻印晶を25個回収しました。"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := newHomeItemUseResponse(tc.result).Message; got != tc.want {
				t.Errorf("message = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestHomeItemRefusalRejection(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{home.ItemRefusal{ItemName: "薬草", CombatOnly: true}, "薬草 can only be used in battle."},
		{fmt.Errorf("wrapped: %w", home.ItemRefusal{ItemName: "薬草"}), "薬草 cannot be used at Home."},
		{home.ErrCannotUseHere, "Choose an item that can be used at Home."},
	} {
		status, detail := homeActionRejection(tc.err)
		if status != http.StatusBadRequest || detail.Code != "HOME_ITEM_CANNOT_USE" || detail.Message != tc.want {
			t.Errorf("%v: %d %+v, want %q", tc.err, status, detail, tc.want)
		}
	}
}

func TestHomeStillSleepingRejection(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{home.StillSleepingError{Remaining: 125 * time.Second}, "Sleep duration has not elapsed; recovery is not ready (2m05s remaining)."},
		{fmt.Errorf("wrapped: %w", home.StillSleepingError{Remaining: 500 * time.Millisecond}), "Sleep duration has not elapsed; recovery is not ready (0m01s remaining)."},
		{home.StillSleepingError{Remaining: 0}, "Sleep duration has not elapsed; recovery is not ready."},
		{home.ErrStillSleeping, "Sleep duration has not elapsed; recovery is not ready."},
	} {
		status, detail := homeActionRejection(tc.err)
		if status != http.StatusConflict || detail.Code != "HOME_STILL_SLEEPING" || detail.Message != tc.want {
			t.Errorf("%v: %d %+v, want %q", tc.err, status, detail, tc.want)
		}
	}
}
