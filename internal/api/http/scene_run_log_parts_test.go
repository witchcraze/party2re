package http

import (
	"reflect"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/runhost"
)

func TestRunLogParts(t *testing.T) {
	hero, foe := &runhost.LoggedName{Name: "Hero"}, &runhost.LoggedName{Name: "スライム", NPC: true}
	speaker := placelog.Entry{SpeakerKind: placelog.SpeakerCharacter, Name: "Hero"}
	type parts = []PlaceLogPart
	for name, tc := range map[string]struct {
		row  runhost.LogRow
		text string
		want parts
	}{
		"each kind is its own part and neighbours of one kind are one": {
			runhost.LogRow{Entry: speaker, Operation: &runhost.LoggedOperation{First: runhost.LoggedStep{Name: "こうげき", Target: foe}}, Narration: []runhost.LoggedNarration{
				{Kind: corebattle.NarrateCritical},
				{Kind: corebattle.NarrateDamage, Target: foe, Amount: 12},
				{Kind: corebattle.NarrateStatus, Target: foe, Status: corebattle.StatusPoison},
				{Kind: corebattle.NarrateDefeated, Target: foe},
				{Kind: corebattle.NarrateHealed, Target: hero, Stat: corebattle.StatHP, Amount: 3},
				{Kind: corebattle.NarrateStatUp, Target: hero, Stat: corebattle.StatAttack, Amount: 4},
				{Kind: corebattle.NarrateEarned, Actor: hero, Reward: &corebattle.Reward{Experience: 5, Currency: 6}},
			}},
			"＠こうげき>@スライム 渾身の一撃！@スライムに12のダメージ！@スライムは毒にかかった！@スライムを撃破した！HeroのＨＰが3戻った！Heroの攻撃力が4上がった！\nHeroたちはそれぞれ経験値5・6 Gを得た。",
			parts{
				{partPlain, "＠こうげき>@スライム 渾身の一撃！"},
				{partDamage, "@スライムに12のダメージ！"},
				{partAilment, "@スライムは毒にかかった！@スライムを撃破した！"},
				{partRecovery, "HeroのＨＰが3戻った！"},
				{partBoost, "Heroの攻撃力が4上がった！"},
				{partPlain, "\n"}, // the mark stands on the line of the words
				{partReward, "Heroたちはそれぞれ経験値5・6 Gを得た。"},
			},
		},
		"speech worded like battle": {row: runhost.LogRow{Entry: placelog.Entry{SpeakerKind: placelog.SpeakerCharacter, Name: "Hero", Text: "@スライムに12のダメージ！"}}, text: "@スライムに12のダメージ！"},
		"a line without events":     {row: runhost.LogRow{Entry: speaker, Narration: []runhost.LoggedNarration{{Kind: corebattle.NarrateNothing}}}, text: "何も起こらなかった。"},
		"a treasure": {
			runhost.LogRow{Entry: speaker, Treasure: &runhost.TreasureResult{Opener: "Hero", Item: "薬草", DeliveredTo: "depot"}},
			"宝箱から薬草が見つかった！薬草は預かり所へ送られた。", parts{{partReward, "宝箱から薬草が見つかった！薬草は預かり所へ送られた。"}},
		},
		"a treasure nobody could take": {row: runhost.LogRow{Entry: speaker, Treasure: &runhost.TreasureResult{Opener: "Hero", Item: "薬草", DeliveredTo: "lost"}},
			text: "宝箱から薬草が見つかった！しかし、Heroの預かり所に空きがなく、Heroは薬草を受け取れなかった。"},
		"an empty treasure": {row: runhost.LogRow{Entry: speaker, Treasure: &runhost.TreasureResult{Opener: "Hero"}}, text: "宝箱を開けたが、中は空だった。"},
		"a prize": {
			runhost.LogRow{Entry: speaker, Round: &runhost.RoundResult{Payout: &runhost.Payout{Names: []string{"Hero"}, Share: 7}, Started: 2}},
			"優勝したHeroへ賞金7 Gが贈られた！賞金は預かり所に届いている。第 2 ラウンド試合開始！", parts{{partReward, "優勝したHeroへ賞金7 Gが贈られた！"}, {partPlain, "賞金は預かり所に届いている。第 2 ラウンド試合開始！"}},
		},
	} {
		got := runLogEntries([]runhost.LogRow{tc.row})[0]
		if got.Text != tc.text {
			t.Errorf("%s: text = %q, want %q", name, got.Text, tc.text)
		}
		if !reflect.DeepEqual(got.Parts, tc.want) {
			t.Errorf("%s: parts = %+v, want %+v", name, got.Parts, tc.want)
		}
	}
}

// The end of a bad effect is good news, and the end of a good one is not.
func TestRunPartKindFollowsTheEffect(t *testing.T) {
	for _, tc := range []struct {
		kind   corebattle.NarrationKind
		status string
		want   string
	}{
		{corebattle.NarrateBurntOut, corebattle.StatusPoison, partRecovery},
		{corebattle.NarrateBurntOut, string(corebattle.TemporaryDefense), partAilment},
		{corebattle.NarrateBurntOut, string(corebattle.ExtendedWarGod), partAilment},
		{corebattle.NarrateArrowLight, corebattle.StatusSleep, partRecovery},
		{corebattle.NarrateEffectReleased, string(corebattle.TemporaryDeathMark), partRecovery},
		{corebattle.NarrateMelted, string(corebattle.TemporaryDouble), partRecovery},
		{corebattle.NarrateAllTemporary, string(corebattle.TemporaryDouble), partAilment},
		{corebattle.NarrateAllTemporary, string(corebattle.TemporaryDeflect), partBoost},
	} {
		if got := runPartKind(runhost.LoggedNarration{Kind: tc.kind, Status: tc.status}); got != tc.want {
			t.Errorf("%s of %s = %s, want %s", tc.kind, tc.status, got, tc.want)
		}
	}
}

func TestRunPartsMarkNoBlank(t *testing.T) {
	var p runParts
	p.add(partReward, "\n ")
	if p.published() != nil || p.text() != "\n " {
		t.Errorf("blank part = %+v", p)
	}
}
