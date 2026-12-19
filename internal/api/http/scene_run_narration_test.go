package http

import (
	"slices"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/runhost"
)

// Each fact renders the wording of the legacy routine that writes it
// (_skill.cgi:863–997,8826–9232,9464–9714,10588–10630; _battle.cgi:28–137).
func TestRunNarrationLegacyWording(t *testing.T) {
	hero, foe := &runhost.LoggedName{Name: "Hero"}, &runhost.LoggedName{Name: "スライム", NPC: true}
	helper := &runhost.LoggedName{Name: "援護者"}
	for _, tc := range []struct {
		fact runhost.LoggedNarration
		want string
	}{
		{runhost.LoggedNarration{Kind: corebattle.NarrateCurseStarted, Actor: foe, Target: hero}, "@スライムを禍々しい呪いがつつみこむ！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateCurseWeakened, Actor: foe, Target: hero}, "Heroの呪いが弱まった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateCurseReleased, Actor: foe, Target: hero}, "@スライムの呪いがおそいかかる！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateSoulExtracted, Actor: foe, Target: hero}, "Heroの霊魂を抜き出した！ "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateSpecterAbsorbed, Actor: foe, Target: hero}, "@スライムがHeroに吸収されていく！"},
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
		{runhost.LoggedNarration{Kind: corebattle.NarrateDeathMark, Target: hero}, "Heroに死の刻印が浮かびあがった！ "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDodged, Target: foe}, "@スライムはかわした！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateRevived, Target: foe}, "@スライムは瀕死でよみがえった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateUndying, Target: foe}, "@スライムは不死の呪いでよみがえった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateItemShine, Target: foe, Item: "ドクロのお守り"}, "@スライムのドクロのお守りが光りかがやく！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateItemEerie, Target: foe, Item: "呪いの仮面"}, "@スライムの呪いの仮面が不気味にかがやく！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateCursed, Target: foe}, "@スライムは呪われた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateLastStrike, Target: foe}, "@スライムの最期のいちげき！"},
		// _battle.cgi:678–1140, delete_all_field, delete_anti_field; _npc_action.cgi:225–464.
		{runhost.LoggedNarration{Kind: corebattle.NarrateImmobile, Target: hero}, "しかし、Heroは動くことができない！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateParalysisCured, Target: hero}, "Heroのしびれがなくなりました！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateParalyzed, Target: hero}, "Heroはしびれて動くことができない！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateWoke, Target: foe}, "@スライムは眠りからさめました！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateAsleep, Target: foe}, "@スライムは眠っている！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateChainFreed, Target: hero}, "Heroは鎖から解放されました！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateConfusionCured, Target: hero}, "Heroは混乱がなおりました！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateConfused, Target: hero}, "Heroは混乱している！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateStatusDamage, Target: hero, Status: corebattle.StatusKinju, Amount: 10}, "Heroは禁呪により 10 のダメージをうけた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateStatusDamage, Target: hero, Status: corebattle.StatusPoison, Amount: 9}, "Heroは毒により 9 のダメージをうけた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateFell, Target: hero}, "Heroは倒れた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarratePoisonCured, Target: hero}, "Heroは毒がなおりました！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateStatusCured, Target: hero, Status: corebattle.StatusSleep}, "Heroの眠りが治りました！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateHealed, Target: hero, Stat: corebattle.StatCMP, Amount: 4}, "HeroのＣＭＰが 4 回復した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateAbsorbed, Target: hero, Status: string(corebattle.TemporaryCovering), Item: "特攻ハチマキ"}, " Heroのかばい中が特攻ハチマキに吸収される！ "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateBurntOut, Target: hero, Status: string(corebattle.ExtendedFrenzy)}, " Heroの狂乱は燃え尽きた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateBurntOut, Target: hero, Status: corebattle.StatusDeadlyPoison}, " Heroの猛毒は燃え尽きた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateReappeared, Target: hero}, "Heroが再びあらわれた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateItemRadiant, Target: hero, Item: "時の砂"}, "Heroの時の砂がかがやきだす！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateItemActivated, Item: "絆の指輪"}, " 絆の指輪起動！ "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateFrenzyStrike, Target: hero}, " Heroの狂気のこうげき！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateBecame, Target: hero, Status: string(corebattle.TemporaryReflectDance)}, "Heroは踊反撃になった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateFieldExpired, Field: "library"}, "　エインの図書館の効果が切れた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateAntiFieldEnded}, "　フィールド無効効果が切れた！"},
		// _skill.cgi:1306–1323,1490–1499,6015–6114; _data.cgi:1641–1669.
		{runhost.LoggedNarration{Kind: corebattle.NarrateInspectContent, Target: foe, Item: "薬草"}, "宝箱の中身は 薬草 のようだ…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateInspectContent, Target: foe}, "宝箱の中身は からっぽ のようだ…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateInspectBox, Target: &runhost.LoggedName{Name: "普通の宝箱A", NPC: true}, Item: "薬草"}, "@普通の宝箱Aの中身は 薬草 のようだ…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateInspectBox, Target: &runhost.LoggedName{Name: "普通の宝箱A", NPC: true}}, "@普通の宝箱Aの中身は からっぽ のようだ…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateInspectScent, Target: foe}, "@スライムは いい においがする"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateInspectScent, Target: foe, Amount: 7}, "@スライムは ワイルドな においがする"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateInspectStats, Target: foe, Stats: &corebattle.InspectedStats{HP: 1000, MaxHP: 1530, MP: 11, MaxMP: 20, Base: corebattle.BattleBaseStats{Attack: 5, Defense: 3, Agility: 4}}}, "\n@スライム ＨＰ:1000/1530, ＭＰ:11/20, 攻撃力:5, 守備力:3, 素早さ:4"},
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
		// _skill.cgi:321–736,758–764,9011–9420,9575–9610; _data.cgi:623–2194.
		{runhost.LoggedNarration{Kind: corebattle.NarrateSealCured, Actor: hero, Category: corebattle.CategoryMagic}, "Heroは魔法が使えるようになりました！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateSealed, Actor: hero, Category: corebattle.CategoryPhysical}, "しかし、Heroは物理攻撃が封じられていた"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateRecoil, Actor: hero, Amount: 8}, "Heroは反動で 8 のダメージをうけた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateHealed, Target: hero, Stat: corebattle.StatMP, Amount: 30}, "HeroのＭＰが 30 回復した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateStatBound, Target: hero, Stat: corebattle.StatAgility}, "Heroは鎖縛により素早さがあがらない！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateStatus, Target: foe, Status: corebattle.StatusVirulentPoison}, "@スライムの状態が劇毒になりました！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateStatusCured, Target: hero, Status: corebattle.StatusMagicSeal}, "Heroの魔封が治りました！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateFullRecovery, Target: hero, Stat: corebattle.StatHP}, "HeroのＨＰが全回復した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateFullRecovery, Target: hero, Stat: corebattle.StatMP}, "HeroのＨＰとＭＰが全回復した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateRageCleared, Target: hero}, "Heroの激昂が解除された！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateStatCapped, Target: hero}, "Heroにはこれ以上効果はないようだ…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateStatFloored, Target: foe}, "@スライムにはこれ以上効果がないようだ… "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateNoEffect, Target: hero}, "Heroには効果がないようだ…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateRevival, Target: hero}, "なんと、Heroが生き返りました！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateRevivalFailed, Target: hero}, "しかし、Heroは生き返らなかった…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateBackToLife, Target: hero}, "Heroが生き返った！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateLifeOffered, Actor: hero}, "Heroは自分の命をささげました！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateLifeDance, Actor: hero}, "Heroの命をかけた踊り！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateExhausted, Actor: hero}, "Heroは力尽きた…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateRebirthFlame}, "＠転生の炎＠"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateSelfDestruct, Actor: hero}, "Heroは自爆した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateToolUsed, Item: "薬草"}, "薬草 をつかった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateRegret, Actor: hero, Item: "薬草"}, "Heroは薬草をにぎりしめた！………Heroは後悔した…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateNetted}, "にネットがからまる！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateTransformed, Actor: hero, Target: foe}, "Heroは@スライムに姿を変えました！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateJobMemory, Actor: hero, Name: "戦士"}, "Heroは戦士の記憶を呼び起こした！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateTravelInto, Actor: hero, Item: "薬草"}, "Heroたちは、薬草の中へと吸い込まれた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateTravelInto, Actor: hero, Name: "草原"}, "Heroたちは、草原に吸い込まれた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateWarped, Actor: &runhost.LoggedName{Name: "朝の一行"}, Name: "草原", Amount: 3}, "朝の一行は 草原 の3階にワープしました\n"},
		// _skill.cgi skill_29–58, _rainbow; _data.cgi:628–639.
		{runhost.LoggedNarration{Kind: corebattle.NarrateRevivalSpaced, Target: hero}, "なんと、Heroが 生き返り ました！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDeathRoulette, Target: hero}, "死のルーレットが廻りだした！…ピッ…ピッ…ピッピッピ-[>[Hero]"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDeathRoulette, Target: hero, Amount: 1}, "死のルーレットが廻りだした！…ピッ…ピッ…ピッピッピ-[>[Hero] "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateFatBird}, "＠デブ駆鳥＠"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateBirdKick}, "＠駆鳥キック＠"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateHealingWind}, "＠癒しの風＠"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateGuardWall}, "＠守りの壁＠"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateRubyLight}, "＠ルビーの光＠"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateMegaFlare}, "＠メガフレア＠"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateEnlightened, Actor: hero}, "Heroは真理を悟った！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateAllyPower, Actor: hero}, "Heroは仲間のみんなから力を受けとった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDeflectStance, Target: hero}, "Hero は攻撃を受流すかまえをとった"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateAllDispelled}, "全ての効果がかき消された！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateMimic, Target: hero, Status: string(corebattle.TemporaryReflectDance)}, "Heroは踊るまねをはじめた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateMimic, Target: hero, Status: string(corebattle.TemporaryReflectBreath)}, "Heroは息を吐くまねをはじめた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateMimic, Target: hero, Status: string(corebattle.TemporaryReflectMagic)}, "Heroは魔法を唱えるまねをはじめた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateMimic, Target: hero, Status: string(corebattle.TemporaryReflectAttack)}, "Heroは攻撃するまねをはじめた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateGearSealed, Target: foe}, "@スライムの武器と防具の強さを封印した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateArmorSealed, Target: foe}, "@スライムの防具の強さを封じた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateHitRecovered, Target: hero}, "Heroの命中率が回復した"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateFrog, Target: foe}, "@スライムはカエルの姿になった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateSlot, Amount: 31}, "【∞】【★】【♪】"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateSlot, Amount: 444}, "【７】【７】【７】"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDice, Amount: 316}, "[3][1][6]"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateWeaponShine, Target: hero}, "Heroの武器が光り輝く！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateResisted, Target: foe}, "@スライムにはきかなかった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateLifeLost, Target: foe}, "@スライムは生命力を失った！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateSpecialThread, Target: hero}, "Heroは特殊な糸で守られた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarratePuppet, Actor: hero, Target: foe}, "Heroは@スライムをあやつった！@スライム: ＠こうげき "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateBlindfold, Actor: hero, Target: foe}, "Heroは@スライムに目隠しをし@スライムの命中率がさがった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateGag, Actor: hero, Target: foe}, "Heroは@スライムの口をふさぎ@スライムは魔封になりました！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateTrance, Actor: hero}, "Heroはトランス状態になった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateArrowLight, Actor: hero, Status: corebattle.StatusPoison}, "Heroの毒が光となって消えていく！ "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateArrowLight, Actor: hero, Status: string(corebattle.TemporaryReduceMagic)}, "Heroの魔軽減が光となって消えていく！ "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateStatus, Target: foe, Status: string(corebattle.TemporaryReduceMagic)}, "@スライムの状態が魔軽減になりました！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateCosmic}, "大宇宙の力が解放される！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateTimeFlowed}, "一瞬にして時は流れた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateAntlion}, "ありじごくを展開した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateRainbow, Amount: 2}, "黄色の光がふりそそぐ！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateRainbow, Amount: 5}, "藍色の光がふりそそぐ！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateRainbowGuard, Target: hero}, " Heroは天使の加護がついた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateRainbowCalm, Target: hero}, "Heroは心を落ちつかせ命中率が回復した "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateParryStance, Target: hero}, "Heroは攻撃を受流すかまえをとった"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateReckless, Actor: hero}, "Heroは守りを気にせずすてみで攻撃！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateComposed, Actor: hero}, "Heroは心を落ちつかせ命中率が回復した"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateSpirited, Actor: hero}, "Heroは気合に満ち溢れている！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateMPGiven, Actor: hero, Target: &runhost.LoggedName{Name: "Mage"}, Amount: 100}, "HeroはＭＰをMageに 100 あたえた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateFellAsleep, Actor: hero}, "Heroは眠りだした"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateBlownKiss, Actor: hero, Target: foe}, "Heroは@スライムに投げキッスをし@スライムは痺れました！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateLured, Actor: hero, Target: foe}, "Heroは@スライムを誘惑した！@スライムは動きが止まった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDangerousPlay, Actor: hero, Target: foe}, "Heroの危険な遊びにより@スライムは猛毒になりました！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateJoke}, "『教会に行くのは今日かい？』…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateJoke, Amount: 3}, "『守備強化を使ってすかられた』…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateJoke, Amount: 6}, "『賢者を発見じゃ！』…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateLaughing, Target: foe}, "@スライムは笑い転げた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateBowDrawn, Actor: hero}, "Heroは集中し、弓を引き絞った！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateFelled, Target: foe}, "@スライムを倒した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateFrenzied, Actor: hero}, "Heroは破壊衝動にかられた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateStatLowered, Target: hero, Stat: corebattle.StatDefense, Amount: 40}, "Heroの守備力が 40 さがりました！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateStatLowered, Target: hero, Stat: corebattle.StatHP, Amount: 250}, "HeroのＨＰが 250 さがりました！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDarkness}, "辺りが闇につつまれる！ "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateFollowThrough, Actor: hero, Name: "あんこく"}, " Heroはそのままあんこくをくりだした！ "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateMagicSword, Actor: hero}, "Heroの武器が魔力をおびる！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateStandGuard, Actor: hero}, "Heroは仲間の前に立ちはだかった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDeathAura, Actor: hero}, "Heroは死ぬ気のオーラにつつまれた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateCloneMade, Actor: hero}, "Heroの分身を作り出した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateCloneDamage, Actor: hero}, " Heroは分身にダメージを移し替えた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateCloneStatus, Actor: hero, Status: corebattle.StatusPoison}, "Heroは分身に毒を移し替えた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateWeaponSealed, Target: foe}, "@スライムの武器の強さを封じた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateOrder, Actor: helper, Name: "attack"}, "援護者： ＠こうげき "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateOrder, Actor: helper, Name: "mass-death"}, "援護者： ＠全体即死術 "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateOrder, Actor: helper, Name: "startle"}, "援護者： ＠おどろかす"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateOrder, Actor: helper, Name: "bird-dance"}, "援護者： ＠駆鳥ダンス "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateHelperFled, Target: helper}, "援護者が戦闘から逃げ出した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateHelperBraced, Target: helper}, "援護者は身を固めた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateMerged, Actor: hero, Target: helper}, "Heroと援護者は合体した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateMultiplied, Actor: helper, Target: helper}, "援護者は増殖して援護者を生み出した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDoused, Target: foe}, "@スライムはあやしい液体がかかった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateGhostFlood}, "ゴーストがあふれだす！ "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateHaunted, Actor: helper, Target: foe}, "援護者は@スライムにとりついた！@スライム: ＠こうげき "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateStatusBecame, Target: foe, Status: corebattle.StatusDofuu}, "@スライムは動封になりました！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateChantFailed}, "詠唱失敗！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateHPQuartered, Target: foe}, "@スライムはＨＰが1/4になった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateHPReversed, Target: foe}, "@スライムのＨＰが入れ替わった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateOrder, Actor: helper, Name: "squeeze"}, "援護者： ＠しめあげる "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateMolted, Target: helper}, " 援護者： ＠だっぴ 援護者は成長し、脱皮した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDuel, Actor: hero, Target: foe}, "Heroと@スライムの一騎討ち！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDuelStrike, Actor: foe}, "@スライムのこうげき　"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDuelWon, Actor: hero}, "Heroは勝利した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDuelLost, Actor: hero}, "Heroは負けてしまった…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDuelDraw}, "勝負がつかなかった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateCrowned, Actor: hero}, "Heroは勝利の栄冠に輝く！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateThumb, Amount: 1}, "皇帝の親指は…上！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateThumb}, "皇帝の親指は…下！"},
		{runhost.LoggedNarration{Kind: corebattle.NarratePierced, Target: foe}, "@スライムを貫いた！ "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateCurseReturned, Target: foe, Status: corebattle.StatusSleep}, "@スライムに眠りの呪いを返した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateHPOffered, Actor: hero, Amount: 90}, "HeroはＨＰを 90 捧げた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateLotusLeaf, Target: hero}, "Heroは蓮の葉に守られた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDance, Actor: hero}, "Heroの舞い！ "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateSharpDance, Actor: hero}, "Heroの鋭い舞い！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateFiredUp, Target: hero}, "Heroは闘気にあふれた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateBurnAll}, "炎が全てを燃やし尽くす！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateEffectReleased, Target: hero, Status: string(corebattle.TemporaryReduceAttack)}, "Heroの攻軽減を解除しました！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateLibrary}, "書物の魔力が解放される！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateGoldGained, Amount: 15}, "15 Gを手に入れました！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateToolBought, Actor: hero, Item: "やくそう"}, "Heroはひとっ走りしてやくそうを買ってきた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateToolUnaffordable, Actor: hero}, "Heroはひとっ走りしてなしを買ってき…、ゴールドが足りなかった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateNoReaction}, "しかしなにもおこらない…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateEffectsErased, Target: hero}, "Heroへの効果がかき消された！"},
		{runhost.LoggedNarration{Kind: corebattle.NarratePassageFound}, "なんと、抜け道を見つけた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarratePassageMissing}, "しかし、抜け道は見つからなかった…。"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateMisfired}, "誤爆してしまった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateBlownAway, Target: foe}, "@スライムを吹き飛ばした！"},
		{runhost.LoggedNarration{Kind: corebattle.NarratePickedUp, Actor: hero, Item: "やくそう"}, "Heroはやくそうを拾った！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateTreasureScented, Actor: hero}, "Heroは他の宝のありかを嗅ぎつけた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateNoTreasure}, "しかし、宝は見つからなかった…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateTimeMoves}, "時が動き始める！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDragonForm, Actor: hero}, "Heroはドラゴンに変身した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateAttackSpread, Target: hero}, "Heroの攻撃力が分散する！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateOrder, Actor: helper, Name: "mystic-arrow"}, "援護者： ＠しんぴのや "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateFormShifted, Actor: hero}, "Heroはカラクリを変形させた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateFormReverted, Actor: hero}, "Heroのカラクリが変形した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateNothingAtAll}, "………。しかし、何も起こらなかった…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateBookReturned, Item: "炎の書"}, "炎の書 を書庫に戻した "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateAllTemporary, Status: string(corebattle.TemporaryDouble)}, "なんと、全員の状態が ２倍 になりました！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateAllStatus, Status: corebattle.StatusSleep}, "なんと、全員が 眠り 状態になりました！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateRevivedPlain, Target: hero}, "Heroが生き返った"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateAllHealed}, "全員のＨＰが回復した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateAllHeavy}, "なんと、全員の体がなまりのように重くなった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateAllDying}, "なんと、空から流星が降りそそいだ！全員のＨＰが 1 になった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarratePuppetMade, Actor: foe, Target: hero}, "Heroは@スライムのあやつり人形となった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarratePuppetMade, Actor: foe}, "は@スライムのあやつり人形となった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateEscaped, Actor: foe}, "@スライムは逃げ出した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateHatched, Actor: foe}, "なんと、タマゴにヒビが…！@スライムの封印が完全に解けてしまった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateShadowDance, Actor: foe}, "@スライムの影が踊る！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateBlackMist, Actor: foe}, "@スライムは黒い霧におおわれた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateIllusionDispelled}, "まやかしを打ち払った…？"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateSoulMarked, Target: hero}, "Heroの魂に死が刻まれた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateFading, Actor: foe}, "@スライムの存在がおぼろげになっていく…！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateThoughtsCollapsed}, "全ての思想が崩壊した…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateBarrierBlown}, "バリアをはじきとばした！ "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateSoulPurified, Actor: foe}, "@スライムの魂が清められていく！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateNewWorld}, "新たな天地を呼び起こした！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateWorldCracked}, "古い天地にひびを入れた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateBarrierCut}, "バリアを切り裂いた！ "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateMaelstrom}, "全ての効果を大渦がさらう！"},
		{runhost.LoggedNarration{Kind: corebattle.NarratePhantomFailed, Target: hero}, "Heroの幻影を作るのに失敗した…"},
		{runhost.LoggedNarration{Kind: corebattle.NarratePhantomMade, Target: hero}, "Heroの幻影を作りだした！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateVanished, Target: helper}, "援護者は消え去った！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateSnowfall, Target: hero}, "Heroの頭上に雪の塊が降ってきた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateSnowman, Target: hero}, "Heroは雪だるまの姿になった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateGoddessDescends}, "氷の女神像を依代に、氷の女神が光臨する！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateIceVanished, Target: foe}, "@スライムは消え去った… "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateJoinedSpaced, Target: foe}, "@スライムが戦闘に参加した！ "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateNetScattered, Actor: foe}, "@スライムは辺り一面に糸を撒き散らした！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateMelted, Target: hero, Status: string(corebattle.TemporaryDefense)}, "Heroの 防御が溶けていく… "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDreadStance, Actor: foe}, "@スライムはおぞましいかまえをとった！ "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateShield, Target: foe}, "シールドが@スライムをおおう！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateBanished, Target: hero}, "Heroが異空間へと吸い込まれた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateGoldBlessed, Actor: hero}, "Heroはゴールドをちょっとおまけされた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateEXPBlessed, Actor: hero}, "Heroは経験値をちょっとおまけされた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateEarned, Actor: hero, Reward: &corebattle.Reward{Experience: 25, Currency: 21}}, "\nHeroたちはそれぞれ 25 の経験値と 21 Gを手に入れた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateEarned, Actor: hero, Amount: 1, Reward: &corebattle.Reward{Experience: 25, Currency: 21}}, "\nHeroたちはそれぞれ 25 の経験値と 21 G と0の刻印晶を手に入れた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateTryEarned, Actor: hero, Reward: &corebattle.Reward{Experience: 25, Currency: 21}}, "\nHeroは 25 の経験値と 21 Gを手に入れた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateTryEarned, Actor: hero, Reward: &corebattle.Reward{Experience: 25, Currency: 21, Crystals: 3}}, "\nHeroは 25 の経験値と 21 G と3の刻印晶を手に入れた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateMonsterTurnedAway, Actor: hero, Name: "スライム"}, "しかし、Heroのモンスター預かり所はいっぱいだった。スライムは悲しそうに去っていった…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateChallengeStarted, Actor: &runhost.LoggedName{Name: "朝の一行"}, Name: "初級", Amount: 2}, "朝の一行は 初級 Lv.2 に挑戦！\n"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateRecordRaised, Name: "初級", Amount: 1}, "初級の記録を更新しました！【Lv.1クリア】\n"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateResealed, Actor: &runhost.LoggedName{Name: "@全てを憎む者@"}}, "@全てを憎む者@を再び封印することに成功しました！イベント広場で祝賀会が開催されます！\n"},
		{runhost.LoggedNarration{Kind: corebattle.NarratePathAhead}, "　…？　まだ奥に道があるようだ"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateWorldDarkened, Actor: hero}, "\nHeroたちは、ただならぬ雰囲気を感じた…。なんと！世界から光が消え去り、世界は真っ黒な闇におおわれてしまった！"},
	} {
		if got := runNarrationFact(tc.fact); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.fact.Kind, got, tc.want)
		}
	}
}

func TestRunCursePrecedesOperation(t *testing.T) {
	npc := &runhost.LoggedName{Name: "ファラオ", NPC: true}
	row := runhost.LogRow{
		Operation: &runhost.LoggedOperation{First: runhost.LoggedStep{Name: "あふれるのろい"}},
		Narration: []runhost.LoggedNarration{
			{Kind: corebattle.NarrateCurseReleased, Actor: npc},
			{Kind: corebattle.NarrateDamage, Target: &runhost.LoggedName{Name: "Hero"}, Amount: 360},
			{Kind: corebattle.NarrateCurseEnded},
			{Kind: corebattle.NarrateCurseStarted, Actor: npc},
		},
	}
	got := runLogEntries([]runhost.LogRow{row})[0].Text
	if got != "@ファラオの呪いがおそいかかる！Heroに 360 のダメージ！\n＠あふれるのろい @ファラオを禍々しい呪いがつつみこむ！" {
		t.Fatal(got)
	}
}

// One $npc_com accumulates the tame and the level-up; the speaker is the
// monster's base name (_battle.cgi:244–258,308–383).
func TestRunVictoryNoticesShareTheNPCRow(t *testing.T) {
	hero := &runhost.LoggedName{Name: "Hero"}
	gain := func(stat corebattle.BattleStat, n int) runhost.LoggedNarration {
		return runhost.LoggedNarration{Kind: corebattle.NarrateStatGrowth, Stat: stat, Amount: n}
	}
	gains := []runhost.LoggedNarration{gain(corebattle.StatHP, 5), gain(corebattle.StatMP, 4), gain(corebattle.StatAttack, 3), gain(corebattle.StatDefense, 2), gain(corebattle.StatAgility, 1)}
	row := runhost.LogRow{Entry: placelog.Entry{SpeakerKind: placelog.SpeakerNPC}, Narration: slices.Concat([]runhost.LoggedNarration{
		{Kind: corebattle.NarrateMonsterRose, Actor: hero, Name: "スライム"},
		{Kind: corebattle.NarrateMonsterJoined, Actor: hero, Name: "スライム"},
		{Kind: corebattle.NarrateSkillOrb, Item: "スキルの宝珠"},
		{Kind: corebattle.NarrateLevelUp, Actor: hero, Amount: 2},
	}, gains, []runhost.LoggedNarration{{Kind: corebattle.NarrateSkillLearned, Actor: hero, Name: "ためる"}})}
	stock := runhost.LogRow{Entry: row.Entry, Narration: slices.Concat([]runhost.LoggedNarration{
		{Kind: corebattle.NarrateSkillOrb, Item: "スキルの宝珠"}, {Kind: corebattle.NarrateStockLevelUp, Actor: hero, Amount: 4},
	}, gains)}
	got := runLogEntries([]runhost.LogRow{row, stock})
	const total = "ＨＰ＋5 ＭＰ＋4 攻撃力＋3 守備力＋2 素早さ＋1 "
	if got[0].Name != "スライム" || got[0].Text != "なんとスライム が起き上がりこちらを見ている。スライムはうれしそうにHeroのモンスター預かり所に向かったスキルの宝珠が光った！ Heroのレベルが上がった♪Lv.2になった！"+total+"\nHeroは新しく ためる を覚えた！" {
		t.Errorf("tame and level-up row: %q %q", got[0].Name, got[0].Text)
	}
	if got[1].Text != "スキルの宝珠が光った！ \nHeroのレベルが上がった♪Lv.4になった！"+total {
		t.Errorf("stock row: %q", got[1].Text)
	}
}

// Map lines render the wording of vs_dungeon.cgi:99 and map/*/*.cgi.
func TestRunMapNarrationLegacyWording(t *testing.T) {
	hero, quest := &runhost.LoggedName{Name: "Hero"}, &runhost.LoggedName{Name: "探検隊"}
	for _, tc := range []struct {
		fact runhost.LoggedNarration
		want string
	}{
		{runhost.LoggedNarration{Kind: dungeon.NarrateStep, Actor: quest, Name: "north"}, "探検隊は 北へと進みました…"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateStep, Actor: quest, Name: "south"}, "探検隊は 南へと進みました…"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateStep, Actor: quest, Name: "east"}, "探検隊は 東へと進みました…"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateStep, Actor: quest, Name: "west"}, "探検隊は 西へと進みました…"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateEnemyListed, Target: &runhost.LoggedName{Name: "スライムA", NPC: true}}, "@スライムA,"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateTreasureFound, Actor: hero, Name: "探検隊"}, "探検隊 は宝箱を発見した！"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateBossPresence, Actor: hero, Name: "探検隊"}, "ただならぬ気配を感じる…。どうやら、このダンジョンのボスのようだ！\n"},
		{runhost.LoggedNarration{Kind: dungeon.NarratePitfall, Actor: hero}, "！！！！？落とし穴だ！Heroたちは穴に落ちてしまった！"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateNextFloor, Actor: hero, Name: "探検隊"}, "探検隊は次の階へと進んだ…"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateFloorLeft, Actor: quest, Name: "沈没船"}, "探検隊は沈没船を後にした！"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateLoginMessage, Name: "やあ"}, "\nやあ"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateSign, Amount: 0}, "\n←Yes【小さいより大きい方がいい】No→"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateSign, Amount: 11}, "\n←宝【立て札】お金→"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateGoldFound, Actor: hero, Amount: 120}, "Heroは 120G 拾った！"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateFadedCircle, Amount: 1}, "ところどころ消えた白の魔法陣が書かれている…。"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateFadedCircle, Amount: 15}, "ところどころ消えた白金の魔法陣が書かれている…。"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateChannelLit, Name: "white"}, "白い魔法陣が光り出した！"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateChannelLit, Name: "yellow"}, "黄色の魔法陣が光り出した！"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateChannelDimmed, Name: "white"}, "白の魔法陣の光がおさまった"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateResetRevival, Target: hero}, "Heroが生き返った "},
	} {
		if got := runNarrationFact(tc.fact); got != tc.want {
			t.Errorf("%s = %q, want %q", tc.fact.Kind, got, tc.want)
		}
	}
}

// Job-96 puppets keep their legacy `@人形<A–Z>` name (_skill.cgi:7198); run
// log rendering must not prepend a second `@`.
func TestRunLogPuppetNPCPrefix(t *testing.T) {
	puppet := &runhost.LoggedName{Name: "@人形K", NPC: true}
	slime := &runhost.LoggedName{Name: "スライム", NPC: true}
	hero := &runhost.LoggedName{Name: "Hero"}

	if got := runLoggedName(puppet); got != "@人形K" {
		t.Errorf("runLoggedName(puppet) = %q, want %q", got, "@人形K")
	}
	if got := runLoggedName(slime); got != "@スライム" {
		t.Errorf("runLoggedName(slime) = %q, want %q", got, "@スライム")
	}
	if got := runLoggedName(hero); got != "Hero" {
		t.Errorf("runLoggedName(hero) = %q, want %q", got, "Hero")
	}

	rows := []runhost.LogRow{
		{
			Entry: placelog.Entry{SpeakerKind: placelog.SpeakerNPC, Name: "@人形K"},
			Operation: &runhost.LoggedOperation{
				First: runhost.LoggedStep{Name: "こうげき", Target: hero},
			},
			Narration: []runhost.LoggedNarration{
				{Kind: corebattle.NarrateDamage, Target: hero, Amount: 10},
			},
		},
		{
			Entry: placelog.Entry{SpeakerKind: placelog.SpeakerCharacter, Name: "Hero"},
			Operation: &runhost.LoggedOperation{
				First: runhost.LoggedStep{Name: "こうげき", Target: puppet},
			},
			Narration: []runhost.LoggedNarration{
				{Kind: corebattle.NarrateDamage, Target: puppet, Amount: 12},
			},
		},
		{
			Entry: placelog.Entry{SpeakerKind: placelog.SpeakerNPC, Name: "スライム"},
			Operation: &runhost.LoggedOperation{
				First: runhost.LoggedStep{Name: "こうげき", Target: puppet},
			},
		},
	}
	got := runLogEntries(rows)
	if got[0].Name != "@人形K" {
		t.Errorf("puppet speaker Name = %q, want %q", got[0].Name, "@人形K")
	}
	if got[1].Text != "＠こうげき>@人形K @人形Kに 12 のダメージ！" {
		t.Errorf("puppet target Text = %q, want %q", got[1].Text, "＠こうげき>@人形K @人形Kに 12 のダメージ！")
	}
	if got[2].Name != "@スライム" || got[2].Text != "＠こうげき>@人形K" {
		t.Errorf("slime speaker row = (%q, %q), want (%q, %q)", got[2].Name, got[2].Text, "@スライム", "＠こうげき>@人形K")
	}
}
