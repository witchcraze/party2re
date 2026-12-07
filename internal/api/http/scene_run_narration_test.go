package http

import (
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/runhost"
)

// Each fact renders the wording of the legacy routine that writes it
// (_skill.cgi:863–997,8826–9232,9464–9714,10588–10630; _battle.cgi:28–137).
func TestRunNarrationLegacyWording(t *testing.T) {
	hero, foe := &runhost.LoggedName{Name: "Hero"}, &runhost.LoggedName{Name: "スライム", NPC: true}
	for _, tc := range []struct {
		fact runhost.LoggedNarration
		want string
	}{
		{runhost.LoggedNarration{Kind: corebattle.NarrateCritical}, "会心の一撃！！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateFollowUp}, "＠ついげき "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateTension, Target: hero, Amount: 5}, "Heroのテンションが 5％ になった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateTension, Target: hero, Amount: 50}, "Heroのテンションが 50％ になった！Heroはハイテンションになった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateTension, Target: hero, Amount: 100}, "Heroのテンションが 100％ になった！Heroはスーパーハイテンションになった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateTensionMax, Target: hero}, "Heroのテンションはこれ以上あがらないようだ"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateTensionBound, Target: hero}, "Heroは鎖縛によりテンションがあがらない！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDefenseStance, Target: hero, Item: "闘気の盾"}, " Heroは闘気の盾を構え、防御態勢を取った！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateConfusionOnset, Actor: hero}, "Heroの状態が混乱になりました！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateCover, Actor: hero, Target: &runhost.LoggedName{Name: "Mage"}}, "HeroがMageをかばった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateReflect, Target: foe, Category: corebattle.CategoryPhysical}, "@スライムは攻撃をはね返した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateReflect, Target: foe, Category: corebattle.CategoryDance}, "@スライムは踊り返した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateParry, Target: foe}, "@スライムは受流した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateParryFailed, Target: foe}, "しかし、@スライムは受流すのに失敗した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateAbsorbMP, Target: foe, Amount: 30}, "@スライムはＭＰを 30 吸収した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateNullify, Target: foe, Category: corebattle.CategoryMagic}, "@スライムは魔法をうけつけない！"},
		{runhost.LoggedNarration{Kind: corebattle.NarratePhantom, Target: foe}, "@スライムは幻だった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarratePhantomCatch, Target: foe}, "しかし、@スライムの実体をとらえた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarratePhantomSway, Target: foe}, "@スライムの姿が幻に揺れる…！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateSelfAttack, Actor: hero}, "Heroはわけもわからず自分を攻撃した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateGuard, Target: foe}, "@スライムは攻撃から身を守った！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateMiss, Target: foe}, "ミス！@スライムはかわした！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDispel, Target: foe}, "@スライムの効果がかき消された！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDamage, Target: foe, Amount: 12}, "@スライムに 12 のダメージ！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateItemGlow, Item: "封光鏡"}, "封光鏡が光りはじめた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDefeated, Target: foe}, "@スライムをたおした！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateStatUp, Target: hero, Stat: corebattle.StatDefense, Amount: 20}, "Heroの守備力が 20 あがった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateStatDown, Target: hero, Stat: corebattle.StatMP, Amount: 7}, "HeroのＭＰが 7 さがった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateCounter, Target: foe}, "@スライムの反撃！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateMeteor}, "流星がふりそそぐ！ "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateStumble, Actor: hero}, "Heroは足を取られた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDeathImmune, Target: foe}, "@スライムにはきかなかった…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateShieldRaise, Target: foe, Item: "闘気の盾"}, "@スライムは闘気の盾をかざした！ "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDied, Target: foe}, "@スライムは死んでしまった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDodged, Target: foe}, "@スライムはかわした！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateRevived, Target: foe}, "@スライムは瀕死でよみがえった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateUndying, Target: foe}, "@スライムは不死の呪いでよみがえった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateItemShine, Target: foe, Item: "ドクロのお守り"}, "@スライムのドクロのお守りが光りかがやく！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateItemEerie, Target: foe, Item: "呪いの仮面"}, "@スライムの呪いの仮面が不気味にかがやく！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateCursed, Target: foe}, "@スライムは呪われた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateLastStrike, Target: foe}, "@スライムの最期のいちげき！"},
		// _skill.cgi:1306–1323,1490–1499,6015–6114; _data.cgi:1641–1669.
		{runhost.LoggedNarration{Kind: corebattle.NarrateInspectContent, Target: foe, Item: "薬草"}, "宝箱の中身は 薬草 のようだ…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateInspectContent, Target: foe}, "宝箱の中身は からっぽ のようだ…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateInspectBox, Target: &runhost.LoggedName{Name: "普通の宝箱A", NPC: true}, Item: "薬草"}, "@普通の宝箱Aの中身は 薬草 のようだ…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateInspectBox, Target: &runhost.LoggedName{Name: "普通の宝箱A", NPC: true}}, "@普通の宝箱Aの中身は からっぽ のようだ…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateInspectScent, Target: foe}, "@スライムは いい においがする"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateInspectScent, Target: foe, Amount: 7}, "@スライムは ワイルドな においがする"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateInspectStats, Target: foe, Stats: &corebattle.InspectedStats{HP: 8, MaxHP: 9, MP: 1, MaxMP: 2, Base: corebattle.BattleBaseStats{Attack: 5, Defense: 3, Agility: 4}}}, "\n@スライム ＨＰ:8/9, ＭＰ:1/2, 攻撃力:5, 守備力:3, 素早さ:4"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateInspectValue, Target: foe}, "宝箱の中身は お金にならないアイテムのようだ…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateInspectValue, Target: foe, Amount: 1}, "宝箱の中身はまあまあのアイテムのようだ…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateInspectValue, Target: foe, Amount: 2}, "宝箱の中身はそれなりのアイテムのようだ…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateInspectValue, Target: foe, Amount: 3}, "宝箱の中身はなかなかのアイテムのようだ…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateInspectValue, Target: foe, Amount: 4}, "宝箱の中身は高額なアイテムのようだ…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateInspectValue, Target: foe, Amount: 5}, "宝箱の中身はとても高額なアイテムのようだ…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateInspectCharacter, Target: hero}, "Heroは かっこいい やつと見た!"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateInspectCharacter, Target: hero, Amount: 3}, "Heroは たくましい やつと見た!"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateSearchFound, Item: "薬草"}, "宝箱の中には薬草はあるようだ…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateSearchMissing, Item: "薬草"}, "宝箱の中には薬草はないようだ…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateSearchMissing, Target: foe}, "宝箱の中には@スライムはないようだ…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateInheritAnger, Actor: hero, Target: &runhost.LoggedName{Name: "Mage"}}, "HeroはMageの無念を継いだ！"},
	} {
		if got := runNarrationFact(tc.fact); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.fact.Kind, got, tc.want)
		}
	}
}
