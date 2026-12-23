package http

import (
	"slices"
	"strings"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/runhost"
)

// Each fact renders the wording for its battle narration kind.
func TestRunNarrationLegacyWording(t *testing.T) {
	hero, foe := &runhost.LoggedName{Name: "Hero"}, &runhost.LoggedName{Name: "スライム", NPC: true}
	helper := &runhost.LoggedName{Name: "援護者"}
	for _, tc := range []struct {
		fact runhost.LoggedNarration
		want string
	}{
		{runhost.LoggedNarration{Kind: corebattle.NarrateCurseStarted, Actor: foe, Target: hero}, "@スライムの周囲に不吉な呪いが渦巻き始めた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateCurseWeakened, Actor: foe, Target: hero}, "Heroを縛る呪いの力が弱まった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateCurseReleased, Actor: foe, Target: hero}, "@スライムに溜まっていた呪いが弾けた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateSoulExtracted, Actor: foe, Target: hero}, "Heroの体から霊魂を引き抜いた！ "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateSpecterAbsorbed, Actor: foe, Target: hero}, "@スライムはHeroへと吸い込まれた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateCritical}, "渾身の一撃！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateFollowUp}, "＠ついげき "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateTension, Target: hero, Amount: 5}, "Heroのテンションが5％まで高まった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateTension, Target: hero, Amount: 50}, "Heroのテンションが50％まで高まった！Heroはハイテンションに達した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateTension, Target: hero, Amount: 100}, "Heroのテンションが100％まで高まった！Heroはスーパーハイテンションに達した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateTensionMax, Target: hero}, "Heroのテンションは上限に達している。"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateTensionBound, Target: hero}, "鎖縛に阻まれ、Heroのテンションが上がらない！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDefenseStance, Target: hero, Item: "闘気の盾"}, " Heroは闘気の盾を前に構え、守りを固めた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateConfusionOnset, Actor: hero}, "Heroは混乱してしまった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateCover, Actor: hero, Target: &runhost.LoggedName{Name: "Mage"}}, "HeroがMageの前に出てかばった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateReflect, Target: foe, Category: corebattle.CategoryPhysical}, "@スライムは攻撃をそのまま跳ね返した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateReflect, Target: foe, Category: corebattle.CategoryDance}, "@スライムは踊りをそのまま跳ね返した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateParry, Target: foe}, "@スライムは巧みに攻撃をいなした！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateParryFailed, Target: foe}, "しかし、@スライムは攻撃をいなしきれなかった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateAbsorbMP, Target: foe, Amount: 30}, "@スライムはMPを30奪い取った！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateNullify, Target: foe, Category: corebattle.CategoryMagic}, "@スライムは魔法を寄せつけない！"},
		{runhost.LoggedNarration{Kind: corebattle.NarratePhantom, Target: foe}, "@スライムの姿は幻影だった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarratePhantomCatch, Target: foe}, "しかし、@スライムの本物を見抜いた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarratePhantomSway, Target: foe}, "@スライムの輪郭が陽炎のように揺らいだ！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateSelfAttack, Actor: hero}, "Heroは錯乱して自らに斬りかかった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateGuard, Target: foe}, "@スライムは攻撃を防ぎきった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateMiss, Target: foe}, "@スライムは攻撃をかわした！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDispel, Target: foe}, "@スライムにかかっていた効果がすべて消えた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDamage, Target: foe, Amount: 12}, "@スライムに12のダメージ！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateItemGlow, Item: "封光鏡"}, "封光鏡が光を帯びた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDefeated, Target: foe}, "@スライムを撃破した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateStatUp, Target: hero, Stat: corebattle.StatDefense, Amount: 20}, "Heroの守備力が20上がった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateStatDown, Target: hero, Stat: corebattle.StatMP, Amount: 7}, "HeroのＭＰが7下がった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateCounter, Target: foe}, "@スライムがすかさず反撃に出た！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateMeteor}, "空から流星群が降り注ぐ！ "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateStumble, Actor: hero}, "Heroは体勢を崩してしまった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDeathImmune, Target: foe}, "@スライムには通じなかった…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateShieldRaise, Target: foe, Item: "闘気の盾"}, "@スライムは闘気の盾を掲げて身を守った！ "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDied, Target: foe}, "@スライムは倒れてしまった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDeathMark, Target: hero}, "Heroに死の印が刻まれた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDodged, Target: foe}, "@スライムは身をかわした！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateRevived, Target: foe}, "@スライムは瀕死の状態で立ち上がった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateUndying, Target: foe}, "不死の呪いが@スライムを蘇らせた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateItemShine, Target: foe, Item: "ドクロのお守り"}, "@スライムのドクロのお守りが光を放った！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateItemEerie, Target: foe, Item: "呪いの仮面"}, "@スライムの呪いの仮面が妖しく光った！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateCursed, Target: foe}, "@スライムに呪いが降りかかった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateLastStrike, Target: foe}, "@スライムが最後に一撃を放った！"},
		// _battle.cgi:678–1140, delete_all_field, delete_anti_field; _npc_action.cgi:225–464.
		{runhost.LoggedNarration{Kind: corebattle.NarrateImmobile, Target: hero}, "Heroは動けなかった。"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateParalysisCured, Target: hero}, "Heroのしびれが解けた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateParalyzed, Target: hero}, "Heroはしびれて動けない！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateWoke, Target: foe}, "@スライムは目を覚ました！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateAsleep, Target: foe}, "@スライムは眠っている。"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateChainFreed, Target: hero}, "Heroは鎖から解き放たれた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateConfusionCured, Target: hero}, "Heroは正気に戻った！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateConfused, Target: hero}, "Heroは混乱している。"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateStatusDamage, Target: hero, Status: corebattle.StatusKinju, Amount: 10}, "Heroは禁呪で10のダメージを受けた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateStatusDamage, Target: hero, Status: corebattle.StatusPoison, Amount: 9}, "Heroは毒で9のダメージを受けた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateFell, Target: hero}, "Heroはその場に崩れ落ちた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarratePoisonCured, Target: hero}, "Heroの毒が抜けた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateStatusCured, Target: hero, Status: corebattle.StatusSleep}, "Heroの眠りが回復した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateHealed, Target: hero, Stat: corebattle.StatCMP, Amount: 4}, "HeroのＣＭＰが4戻った！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateAbsorbed, Target: hero, Status: string(corebattle.TemporaryCovering), Item: "特攻ハチマキ"}, "特攻ハチマキがHeroのかばい中を吸い取った！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateBurntOut, Target: hero, Status: string(corebattle.ExtendedFrenzy)}, "Heroの狂乱は尽きて消えた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateBurntOut, Target: hero, Status: corebattle.StatusDeadlyPoison}, "Heroの猛毒は尽きて消えた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateReappeared, Target: hero}, "Heroが姿を見せた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateItemRadiant, Target: hero, Item: "時の砂"}, "Heroの時の砂がまばゆく光った！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateItemActivated, Item: "絆の指輪"}, " 絆の指輪の力が発動した！ "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateFrenzyStrike, Target: hero}, "Heroが荒々しく斬りかかった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateBecame, Target: hero, Status: string(corebattle.TemporaryReflectDance)}, "Heroは踊反撃状態になった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateFieldExpired, Field: "library"}, "エインの図書館の効果が終わった。"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateAntiFieldEnded}, "フィールド無効の効果が終わった。"},
		// _skill.cgi:1306–1323,1490–1499,6015–6114; _data.cgi:1641–1669.
		{runhost.LoggedNarration{Kind: corebattle.NarrateInspectContent, Target: foe, Item: "薬草"}, "宝箱には薬草が入っているようだ。"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateInspectContent, Target: foe}, "宝箱は空のようだ。"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateInspectBox, Target: &runhost.LoggedName{Name: "普通の宝箱A", NPC: true}, Item: "薬草"}, "@普通の宝箱Aには薬草が入っているようだ。"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateInspectBox, Target: &runhost.LoggedName{Name: "普通の宝箱A", NPC: true}}, "@普通の宝箱Aは空のようだ。"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateInspectScent, Target: foe}, "@スライムから爽快な匂いがする。"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateInspectScent, Target: foe, Amount: 7}, "@スライムから野性的な匂いがする。"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateInspectStats, Target: foe, Stats: &corebattle.InspectedStats{HP: 1000, MaxHP: 1530, MP: 11, MaxMP: 20, Base: corebattle.BattleBaseStats{Attack: 5, Defense: 3, Agility: 4}}}, "\n@スライム ＨＰ:1000/1530, ＭＰ:11/20, 攻撃力:5, 守備力:3, 素早さ:4"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateInspectValue, Target: foe}, "中に入っているのはほとんど値がつかない品らしい…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateInspectValue, Target: foe, Amount: 1}, "中に入っているのは手頃な品らしい…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateInspectValue, Target: foe, Amount: 2}, "中に入っているのはまずまずの品らしい…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateInspectValue, Target: foe, Amount: 3}, "中に入っているのは上等な品らしい…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateInspectValue, Target: foe, Amount: 4}, "中に入っているのは値が張る品らしい…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateInspectValue, Target: foe, Amount: 5}, "中に入っているのは目玉が飛び出るほど高価な品らしい…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateInspectCharacter, Target: hero}, "Heroは頼もしい人物に見える。"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateInspectCharacter, Target: hero, Amount: 3}, "Heroは屈強な人物に見える。"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateSearchFound, Item: "薬草"}, "宝箱には薬草が入っている気配がある。"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateSearchMissing, Item: "薬草"}, "宝箱に薬草は入っていないようだ。"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateSearchMissing, Target: foe}, "宝箱に@スライムは入っていないようだ。"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateInheritAnger, Actor: hero, Target: &runhost.LoggedName{Name: "Mage"}}, "HeroはMageの思いを受け継いだ！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateSealCured, Actor: hero, Category: corebattle.CategoryMagic}, "Heroは魔法を唱えられるようになった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateSealed, Actor: hero, Category: corebattle.CategoryPhysical}, "しかし、Heroは物理攻撃を封じられていた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateRecoil, Actor: hero, Amount: 8}, "反動でHeroに8のダメージ！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateHealed, Target: hero, Stat: corebattle.StatMP, Amount: 30}, "HeroのＭＰが30戻った！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateStatBound, Target: hero, Stat: corebattle.StatAgility}, "鎖縛に阻まれ、Heroの素早さが上がらない！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateStatus, Target: foe, Status: corebattle.StatusVirulentPoison}, "@スライムは劇毒にかかった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateStatusCured, Target: hero, Status: corebattle.StatusMagicSeal}, "Heroの魔封が回復した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateFullRecovery, Target: hero, Stat: corebattle.StatHP}, "HeroのHPが完全に回復した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateFullRecovery, Target: hero, Stat: corebattle.StatMP}, "HeroのHPとMPが完全に回復した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateRageCleared, Target: hero}, "Heroの激昂が収まった。"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateStatCapped, Target: hero}, "Heroの能力はこれ以上上がらないようだ…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateStatFloored, Target: foe}, "@スライムの能力はこれ以上下がらないようだ… "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateNoEffect, Target: hero}, "Heroには効かなかった…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateRevival, Target: hero}, "Heroが蘇生した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateRevivalFailed, Target: hero}, "Heroは蘇生しなかった。"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateBackToLife, Target: hero}, "Heroが息を吹き返した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateLifeOffered, Actor: hero}, "Heroは自らの命を差し出した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateLifeDance, Actor: hero}, "Heroは命を削って舞い踊った！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateExhausted, Actor: hero}, "Heroは燃え尽きて倒れた…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateRebirthFlame}, "＠転生の炎＠"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateSelfDestruct, Actor: hero}, "Heroは爆発して倒れた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateToolUsed, Item: "薬草"}, "薬草を使った！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateRegret, Actor: hero, Item: "薬草"}, "Heroは薬草を握りしめたが、すぐに後悔した。"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateNetted}, "網がに絡みついた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateTransformed, Actor: hero, Target: foe}, "Heroは@スライムの姿に変わった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateJobMemory, Actor: hero, Name: "戦士"}, "Heroに戦士の記憶が蘇った！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateTravelInto, Actor: hero, Item: "薬草"}, "Heroたちは薬草の中へ引き込まれた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateTravelInto, Actor: hero, Name: "草原"}, "Heroたちは草原へ引き込まれた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateWarped, Actor: &runhost.LoggedName{Name: "朝の一行"}, Name: "草原", Amount: 3}, "朝の一行は草原の3階へ転移した。\n"},
		// _skill.cgi skill_29–58, _rainbow; _data.cgi:628–639.
		{runhost.LoggedNarration{Kind: corebattle.NarrateRevivalSpaced, Target: hero}, "Heroが再び立ち上がった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDeathRoulette, Target: hero}, "死を告げるルーレットが勢いよく回る！……針が指したのは[Hero]！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDeathRoulette, Target: hero, Amount: 1}, "死を告げるルーレットが勢いよく回る！……針が指したのは[Hero]！ "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateFatBird}, "＠デブ駆鳥＠"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateBirdKick}, "＠駆鳥キック＠"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateHealingWind}, "＠癒しの風＠"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateGuardWall}, "＠守りの壁＠"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateRubyLight}, "＠ルビーの光＠"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateMegaFlare}, "＠メガフレア＠"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateEnlightened, Actor: hero}, "Heroは研ぎ澄まされた境地に達した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateAllyPower, Actor: hero}, "Heroは仲間たちの想いを力に変えた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDeflectStance, Target: hero}, "Heroは攻撃をいなす構えをとった。"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateAllDispelled}, "場にかかっていた効果がすべて消し飛んだ！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateMimic, Target: hero, Status: string(corebattle.TemporaryReflectDance)}, "Heroは踊り返す構えを真似た！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateMimic, Target: hero, Status: string(corebattle.TemporaryReflectBreath)}, "Heroはブレスを返す構えを真似た！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateMimic, Target: hero, Status: string(corebattle.TemporaryReflectMagic)}, "Heroは魔法を唱え返す構えを真似た！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateMimic, Target: hero, Status: string(corebattle.TemporaryReflectAttack)}, "Heroは斬り返す構えを真似た！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateGearSealed, Target: foe}, "@スライムの武器と防具の力が封じられた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateArmorSealed, Target: foe}, "@スライムの防具の力が封じられた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateHitRecovered, Target: hero}, "Heroの狙いが戻った。"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateFrog, Target: foe}, "@スライムはカエルに変えられてしまった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateSlot, Amount: 31}, "【∞】【★】【♪】"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateSlot, Amount: 444}, "【７】【７】【７】"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDice, Amount: 316}, "[3][1][6]"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateWeaponShine, Target: hero}, "Heroの武器がまばゆく輝いた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateResisted, Target: foe}, "@スライムにはまるで効かなかった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateLifeLost, Target: foe}, "@スライムの生命力が削がれた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateSpecialThread, Target: hero}, "丈夫な糸がHeroを包み込んだ！"},
		{runhost.LoggedNarration{Kind: corebattle.NarratePuppet, Actor: hero, Target: foe}, "Heroが@スライムを操った！@スライム: ＠こうげき "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateBlindfold, Actor: hero, Target: foe}, "Heroは@スライムの視界を奪い、@スライムの命中率を下げた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateGag, Actor: hero, Target: foe}, "Heroは@スライムの口を封じ、@スライムを魔封状態にした！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateTrance, Actor: hero}, "Heroの秘めた力が目覚め、トランス状態に入った！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateArrowLight, Actor: hero, Status: corebattle.StatusPoison}, "Heroの毒が光の粒となってほどけた！ "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateArrowLight, Actor: hero, Status: string(corebattle.TemporaryReduceMagic)}, "Heroの魔軽減が光の粒となってほどけた！ "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateStatus, Target: foe, Status: string(corebattle.TemporaryReduceMagic)}, "@スライムは魔軽減にかかった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateCosmic}, "果てしない大宇宙の力が解き放たれた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateTimeFlowed}, "時の流れが一気に駆け抜けた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateAntlion}, "足元に巨大なありじごくが広がった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateRainbow, Amount: 2}, "黄色の光が降り注いだ！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateRainbow, Amount: 5}, "藍色の光が降り注いだ！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateRainbowGuard, Target: hero}, "Heroを天使が守ってくれる。"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateRainbowCalm, Target: hero}, "Heroは息を整え、狙いを取り戻した。 "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateParryStance, Target: hero}, "Heroは攻撃をいなす構えをとった。"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateReckless, Actor: hero}, "Heroは防御を捨てて捨て身で踏み込んだ！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateComposed, Actor: hero}, "Heroは息を整え、狙いを取り戻した。"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateSpirited, Actor: hero}, "Heroの全身に気迫がみなぎっている！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateMPGiven, Actor: hero, Target: &runhost.LoggedName{Name: "Mage"}, Amount: 100}, "HeroはMageへMPを100分け与えた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateFellAsleep, Actor: hero}, "Heroはその場で眠りについた。"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateBlownKiss, Actor: hero, Target: foe}, "Heroの投げキッスを受け、@スライムはしびれて動けなくなった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateLured, Actor: hero, Target: foe}, "Heroの誘惑に気を取られ、@スライムは動きを止めた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDangerousPlay, Actor: hero, Target: foe}, "Heroの危ういいたずらで、@スライムは猛毒に侵された！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateJoke}, "『宿屋に泊まろうと、やどーんと踏み込んだ！』…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateJoke, Amount: 3}, "『剣を磨く鍛冶屋は、けんめいに働いた！』…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateJoke, Amount: 6}, "『洞窟の奥で、どうくつろごうか迷った！』…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateLaughing, Target: foe}, "@スライムは腹を抱えて笑い出した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateBowDrawn, Actor: hero}, "Heroは呼吸を止め、弓をいっぱいに引き絞った！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateFelled, Target: foe}, "@スライムを仕留めた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateFrenzied, Actor: hero}, "Heroは抑えきれない衝動に駆られた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateStatLowered, Target: hero, Stat: corebattle.StatDefense, Amount: 40}, "Heroの守備力が40低下した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateStatLowered, Target: hero, Stat: corebattle.StatHP, Amount: 250}, "HeroのＨＰが250低下した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDarkness}, "周囲が深い闇に閉ざされた！ "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateFollowThrough, Actor: hero, Name: "あんこく"}, " Heroは続けざまにあんこくを放った！ "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateMagicSword, Actor: hero}, "Heroの武器に魔力が宿った！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateStandGuard, Actor: hero}, "Heroは仲間をかばうように前へ出た！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDeathAura, Actor: hero}, "Heroは決死のオーラをまとった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateCloneMade, Actor: hero}, "Heroは自らの分身を呼び出した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateCloneDamage, Actor: hero}, " Heroの負ったダメージを分身が肩代わりした！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateCloneStatus, Actor: hero, Status: corebattle.StatusPoison}, "Heroの毒を分身が肩代わりした！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateWeaponSealed, Target: foe}, "@スライムの武器の力が封じられた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateOrder, Actor: helper, Name: "attack"}, "援護者： ＠こうげき "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateOrder, Actor: helper, Name: "mass-death"}, "援護者： ＠全体即死術 "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateOrder, Actor: helper, Name: "startle"}, "援護者： ＠おどろかす"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateOrder, Actor: helper, Name: "bird-dance"}, "援護者： ＠駆鳥ダンス "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateHelperFled, Target: helper}, "援護者は戦場から退散した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateHelperBraced, Target: helper}, "援護者は低く構えて身を守った！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateMerged, Actor: hero, Target: helper}, "Heroと援護者が一つに融合した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateMultiplied, Actor: helper, Target: helper}, "援護者が分裂し、新たな援護者が現れた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDoused, Target: foe}, "@スライムに怪しげな液体が降りかかった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateGhostFlood}, "無数のゴーストが溢れ出した！ "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateHaunted, Actor: helper, Target: foe}, "援護者が@スライムに憑りついた！@スライム: ＠こうげき "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateStatusBecame, Target: foe, Status: corebattle.StatusDofuu}, "@スライムは動封状態になった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateChantFailed}, "詠唱が途切れてしまった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateHPQuartered, Target: foe}, "@スライムのHPが4分の1まで削られた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateHPReversed, Target: foe}, "@スライムのHPの値が反転した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateOrder, Actor: helper, Name: "squeeze"}, "援護者： ＠しめあげる "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateMolted, Target: helper}, " 援護者： ＠だっぴ 援護者は一皮むけて大きく成長した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDuel, Actor: hero, Target: foe}, "Heroと@スライムの一騎討ちが始まった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDuelStrike, Actor: foe}, "@スライムが斬りかかる！ "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDuelWon, Actor: hero}, "Heroが一騎討ちを制した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDuelLost, Actor: hero}, "Heroは力及ばず敗れた…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDuelDraw}, "決着はつかなかった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateCrowned, Actor: hero}, "Heroの頭上に勝利の栄冠が輝いた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateThumb, Amount: 1}, "皇帝の親指が上を向いた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateThumb}, "皇帝の親指が下を向いた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarratePierced, Target: foe}, "@スライムの守りを突き抜いた！ "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateCurseReturned, Target: foe, Status: corebattle.StatusSleep}, "@スライムへ眠りの呪いを跳ね返した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateHPOffered, Actor: hero, Amount: 90}, "Heroは代償としてHPを90差し出した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateLotusLeaf, Target: hero}, "大きな蓮の葉がHeroを包み込んだ！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDance, Actor: hero}, "Heroが華麗に舞う！ "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateSharpDance, Actor: hero}, "Heroが鋭い身のこなしで舞い斬った！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateFiredUp, Target: hero}, "Heroの体に熱い闘気が満ちた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateBurnAll}, "激しい炎があたり一面を焼き払う！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateEffectReleased, Target: hero, Status: string(corebattle.TemporaryReduceAttack)}, "Heroにかかっていた攻軽減が解けた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateLibrary}, "書物に秘められた魔力が解き放たれた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateGoldGained, Amount: 15}, "15 Gを得た！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateToolBought, Actor: hero, Item: "やくそう"}, "Heroは慌ただしく店へ走り、やくそうを買ってきた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateToolUnaffordable, Actor: hero}, "Heroはなしを買いに走ったが、代金を払えずに戻ってきた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateNoReaction}, "しかし、何の反応もなかった…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateEffectsErased, Target: hero}, "Heroへの効果がすべて打ち消された！"},
		{runhost.LoggedNarration{Kind: corebattle.NarratePassageFound}, "隠し抜け道を見つけた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarratePassageMissing}, "辺りを探したが、抜け道はないようだ…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateMisfired}, "手元が狂って誤爆した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateBlownAway, Target: foe}, "@スライムを大きく吹き飛ばした！"},
		{runhost.LoggedNarration{Kind: corebattle.NarratePickedUp, Actor: hero, Item: "やくそう"}, "Heroは足元からやくそうを拾い上げた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateTreasureScented, Actor: hero}, "Heroは別の宝の気配を嗅ぎ取った！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateNoTreasure}, "あちこち探したが、お宝は出てこなかった…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateTimeMoves}, "止まっていた時が動き出した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDragonForm, Actor: hero}, "Heroは竜の姿へと変じた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateAttackSpread, Target: hero}, "Heroの攻撃力が仲間へ行き渡る！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateOrder, Actor: helper, Name: "mystic-arrow"}, "援護者： ＠しんぴのや "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateFormShifted, Actor: hero}, "Heroはカラクリの形態を切り替えた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateFormReverted, Actor: hero}, "Heroのカラクリが元の形態に戻った！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateNothingAtAll}, "しばらく待ったが、何も起きなかった。"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateBookReturned, Item: "炎の書"}, "炎の書を書庫へ戻した。 "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateAllTemporary, Status: string(corebattle.TemporaryDouble)}, "全員に２倍の効果がかかった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateAllStatus, Status: corebattle.StatusSleep}, "全員が眠り状態に陥った！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateRevivedPlain, Target: hero}, "Heroが復帰した。"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateAllHealed}, "全員のHPが回復した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateAllHeavy}, "全員の体にずっしりとした重みがのしかかった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateAllDying}, "空から降り注いだ流星で、全員のHPが1まで削られた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarratePuppetMade, Actor: foe, Target: hero}, "Heroは@スライムに操られる人形になってしまった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarratePuppetMade, Actor: foe}, "は@スライムに操られる人形になってしまった！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateEscaped, Actor: foe}, "@スライムはその場から逃げ去った！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateHatched, Actor: foe}, "タマゴに亀裂が走った！@スライムの封印が完全に解かれた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateShadowDance, Actor: foe}, "@スライムの影が怪しく揺らめく！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateBlackMist, Actor: foe}, "@スライムの姿が漆黒の霧に覆われた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateIllusionDispelled}, "まやかしを振り払った…のか？"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateSoulMarked, Target: hero}, "Heroの魂に滅びの印が刻まれた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateFading, Actor: foe}, "@スライムの輪郭が薄れていく…！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateThoughtsCollapsed}, "すべての思念が音を立てて崩れ去った…"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateBarrierBlown}, "結界を弾き飛ばした！ "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateSoulPurified, Actor: foe}, "@スライムの魂が澄んだ光に洗われていく！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateNewWorld}, "新たな天地が姿を現した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateWorldCracked}, "古き天地に深い亀裂が走った！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateBarrierCut}, "結界を真っ二つに切り裂いた！ "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateMaelstrom}, "渦巻く奔流があらゆる効果を飲み込んだ！"},
		{runhost.LoggedNarration{Kind: corebattle.NarratePhantomFailed, Target: hero}, "Heroの幻影を生み出せなかった…"},
		{runhost.LoggedNarration{Kind: corebattle.NarratePhantomMade, Target: hero}, "Heroの幻影が立ち現れた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateVanished, Target: helper}, "援護者はその場から姿を消した！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateSnowfall, Target: hero}, "Heroの頭上へ雪の塊が崩れ落ちた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateSnowman, Target: hero}, "Heroは雪だるまに姿を変えられた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateGoddessDescends}, "女神像に光が宿り、氷の女神が舞い降りた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateIceVanished, Target: foe}, "@スライムは冷気とともに姿を消した… "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateJoinedSpaced, Target: foe}, "@スライムが加勢に駆けつけた！ "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateNetScattered, Actor: foe}, "@スライムはあたり一面に粘つく糸を張り巡らせた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateMelted, Target: hero, Status: string(corebattle.TemporaryDefense)}, "Heroの防御がじわじわと溶け落ちていく… "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateDreadStance, Actor: foe}, "@スライムは背筋の凍る構えをとった！ "},
		{runhost.LoggedNarration{Kind: corebattle.NarrateShield, Target: foe}, "光の障壁が@スライムを包み込んだ！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateBanished, Target: hero}, "Heroは次元の狭間へ引きずり込まれた！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateGoldBlessed, Actor: hero}, "Heroはゴールドを少し余分に得た！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateEXPBlessed, Actor: hero}, "Heroは経験値を少し余分に得た！"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateEarned, Actor: hero, Reward: &corebattle.Reward{Experience: 25, Currency: 21}}, "\nHeroたちはそれぞれ経験値25・21 Gを得た。"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateEarned, Actor: hero, Amount: 1, Reward: &corebattle.Reward{Experience: 25, Currency: 21}}, "\nHeroたちはそれぞれ経験値25・21 G・刻印晶0を得た。"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateTryEarned, Actor: hero, Reward: &corebattle.Reward{Experience: 25, Currency: 21}}, "\nHeroは経験値25・21 Gを得た。"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateTryEarned, Actor: hero, Reward: &corebattle.Reward{Experience: 25, Currency: 21, Crystals: 3}}, "\nHeroは経験値25・21 G・刻印晶3を得た。"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateMonsterTurnedAway, Actor: hero, Name: "スライム"}, "だが、Heroのモンスター預かり所には空きがなかった。スライムは名残惜しそうに姿を消した。"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateChallengeStarted, Actor: &runhost.LoggedName{Name: "朝の一行"}, Name: "初級", Amount: 2}, "朝の一行が初級 Lv.2に挑む！\n"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateRecordRaised, Name: "初級", Amount: 1}, "初級の最高記録を塗り替えた！【Lv.1突破】\n"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateResealed, Actor: &runhost.LoggedName{Name: "@全てを憎む者@"}}, "@全てを憎む者@を再び封じ込めた！勝利を祝う宴がイベント広場で始まる！\n"},
		{runhost.LoggedNarration{Kind: corebattle.NarratePathAhead}, "　…？　さらに奥へ続く通路が伸びているようだ。"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateWorldDarkened, Actor: hero}, "\nHeroたちの周囲に不穏な冷気が満ちた…。次の瞬間、空から光が失われ、世界は深い闇に包まれた！"},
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
	if got != "@ファラオに溜まっていた呪いが弾けた！Heroに360のダメージ！\n＠あふれるのろい @ファラオの周囲に不吉な呪いが渦巻き始めた！" {
		t.Fatal(got)
	}
}

func TestRunNarrationRedirectionAndCloneSequences(t *testing.T) {
	hero := &runhost.LoggedName{Name: "Hero"}
	mage := &runhost.LoggedName{Name: "Mage"}
	clone := &runhost.LoggedName{Name: "分身"}
	foe := &runhost.LoggedName{Name: "スライム", NPC: true}

	rows := []runhost.LogRow{
		{
			Entry:     placelog.Entry{SpeakerKind: placelog.SpeakerNPC, Name: "スライム"},
			Operation: &runhost.LoggedOperation{First: runhost.LoggedStep{Name: "こうげき", Target: mage}},
			Narration: []runhost.LoggedNarration{
				{Kind: corebattle.NarrateCover, Actor: hero, Target: mage},
				{Kind: corebattle.NarrateDamage, Target: hero, Amount: 42},
			},
		},
		{
			Entry:     placelog.Entry{SpeakerKind: placelog.SpeakerCharacter, Name: "Hero"},
			Operation: &runhost.LoggedOperation{First: runhost.LoggedStep{Name: "ファイア", Target: foe}},
			Narration: []runhost.LoggedNarration{
				{Kind: corebattle.NarrateReflect, Target: foe, Category: corebattle.CategoryMagic},
				{Kind: corebattle.NarrateDamage, Target: hero, Amount: 28},
			},
		},
		{
			Entry:     placelog.Entry{SpeakerKind: placelog.SpeakerCharacter, Name: "Hero"},
			Operation: &runhost.LoggedOperation{First: runhost.LoggedStep{Name: "うつせみのじゅつ"}},
			Narration: []runhost.LoggedNarration{
				{Kind: corebattle.NarrateCovering, Actor: clone, Target: hero},
				{Kind: corebattle.NarrateCloneDamage, Actor: hero},
			},
		},
		{
			Entry:     placelog.Entry{SpeakerKind: placelog.SpeakerCharacter, Name: "Hero"},
			Operation: &runhost.LoggedOperation{First: runhost.LoggedStep{Name: "うつせみのじゅつ"}},
			Narration: []runhost.LoggedNarration{
				{Kind: corebattle.NarrateCloneMade, Actor: hero},
				{Kind: corebattle.NarrateCloneStatus, Actor: hero, Status: corebattle.StatusPoison},
			},
		},
	}

	got := runLogEntries(rows)
	wants := []string{
		"＠こうげき>Mage HeroがMageの前に出てかばった！Heroに42のダメージ！",
		"＠ファイア>@スライム @スライムは魔法をそのまま跳ね返した！Heroに28のダメージ！",
		"＠うつせみのじゅつ 分身がHeroを庇っている。 Heroの負ったダメージを分身が肩代わりした！",
		"＠うつせみのじゅつ Heroは自らの分身を呼び出した！Heroの毒を分身が肩代わりした！",
	}
	for i, want := range wants {
		if got[i].Text != want {
			t.Errorf("row %d: got %q, want %q", i, got[i].Text, want)
		}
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
	if got[0].Name != "スライム" || got[0].Text != "倒れたスライムが身を起こし、こちらへ歩み寄ってきた。スライムは仲間になりたそうに、Heroのモンスター預かり所へと駆けていった。スキルの宝珠が光を放った。HeroはLv.2に上がった！"+total+"\nHeroはためるを習得した！" {
		t.Errorf("tame and level-up row: %q %q", got[0].Name, got[0].Text)
	}
	if got[1].Text != "スキルの宝珠が光を放った。\nHeroはLv.4に上がった！"+total {
		t.Errorf("stock row: %q", got[1].Text)
	}
}

// Map lines render original Japanese narration for vs_dungeon.cgi and map/*/*.cgi events.
func TestRunMapNarration(t *testing.T) {
	hero, quest := &runhost.LoggedName{Name: "Hero"}, &runhost.LoggedName{Name: "探検隊"}
	for _, tc := range []struct {
		fact runhost.LoggedNarration
		want string
	}{
		{runhost.LoggedNarration{Kind: dungeon.NarrateStep, Actor: quest, Name: "north"}, "探検隊は北へ歩を進めた…"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateStep, Actor: quest, Name: "south"}, "探検隊は南へ歩を進めた…"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateStep, Actor: quest, Name: "east"}, "探検隊は東へ歩を進めた…"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateStep, Actor: quest, Name: "west"}, "探検隊は西へ歩を進めた…"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateEnemyListed, Target: &runhost.LoggedName{Name: "スライムA", NPC: true}}, "@スライムA,"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateTreasureFound, Actor: hero, Name: "探検隊"}, "探検隊が宝箱を見つけた！"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateBossPresence, Actor: hero, Name: "探検隊"}, "重苦しい威圧感が迫ってくる…。このダンジョンを統べるボスのようだ！\n"},
		{runhost.LoggedNarration{Kind: dungeon.NarratePitfall, Actor: hero}, "足元の床が抜けた！Heroたちは深い穴へ落ちてしまった！"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateNextFloor, Actor: hero, Name: "探検隊"}, "探検隊は次のフロアへ足を踏み入れた…"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateFloorLeft, Actor: quest, Name: "沈没船"}, "探検隊は沈没船から引き返した！"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateLoginMessage, Name: "やあ"}, "\nやあ"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateSign, Amount: 0}, "\n←はい【大きいほうが好みだ】いいえ→"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateSign, Amount: 1}, "\n←はい【命よりも金を選ぶ】いいえ→"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateSign, Amount: 2}, "\n←はい【わなだけは勘弁してほしい】いいえ→"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateSign, Amount: 3}, "\n←はい【宝箱には目がない】いいえ→"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateSign, Amount: 4}, "\n←はい【手強い相手と戦いたい】いいえ→"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateSign, Amount: 5}, "\n←はい【犬のほうが猫より好きだ】いいえ→"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateSign, Amount: 6}, "\n←ボス《道しるべ》お宝→"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateSign, Amount: 7}, "\n←壁《道しるべ》行き止まり→"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateSign, Amount: 8}, "\n←腕前《道しるべ》運試し→"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateSign, Amount: 9}, "\n←小さめ《道しるべ》大きめ→"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateSign, Amount: 10}, "\n←みんな《道しるべ》ひとり→"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateSign, Amount: 11}, "\n←宝箱《道しるべ》ゴールド→"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateGoldFound, Actor: hero, Amount: 120}, "Heroは足元から120 Gを手に入れた！"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateGoldLost, Actor: hero, Amount: 80}, "Heroは所持金から80 Gを失ってしまった！"},
		// Review case (map/13/1.cgi:51–56): show observed color without revealing the solution or implying activation.
		{runhost.LoggedNarration{Kind: dungeon.NarrateFadedCircle, Amount: 1}, "白の魔法陣が描かれているが、あちこちかすれて途切れている…。"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateFadedCircle, Amount: 7}, "山吹色の魔法陣が描かれているが、あちこちかすれて途切れている…。"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateFadedCircle, Amount: 15}, "白金の魔法陣が描かれているが、あちこちかすれて途切れている…。"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateChannelLit, Name: "blue"}, "青の魔法陣が輝きを放った！"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateChannelLit, Name: "yellow"}, "黄色の魔法陣が輝きを放った！"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateChannelLit, Name: "red"}, "赤の魔法陣が輝きを放った！"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateChannelLit, Name: "white"}, "白の魔法陣が輝きを放った！"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateChannelDimmed, Name: "blue"}, "青の魔法陣から輝きが消えた。"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateChannelDimmed, Name: "yellow"}, "黄色の魔法陣から輝きが消えた。"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateChannelDimmed, Name: "red"}, "赤の魔法陣から輝きが消えた。"},
		{runhost.LoggedNarration{Kind: dungeon.NarrateChannelDimmed, Name: "white"}, "白の魔法陣から輝きが消えた。"},
		{runhost.LoggedNarration{Kind: corebattle.NarrateResetRevival, Target: hero}, "Heroが戦線に戻った。"},
	} {
		if got := runNarrationFact(tc.fact); got != tc.want {
			t.Errorf("%s = %q, want %q", tc.fact.Kind, got, tc.want)
		}
	}

	// Compound event sequences read smoothly across actor and outcome lines.
	for _, seq := range []struct {
		facts []runhost.LoggedNarration
		want  string
	}{
		{
			[]runhost.LoggedNarration{
				{Kind: dungeon.NarrateRockfall, Actor: hero},
				{Kind: dungeon.NarrateRockfallForeseen, Actor: hero},
			},
			"天井が崩れ、大岩が落ちてきた！しかし、Heroたちは先読みして難なく避けた！",
		},
		{
			[]runhost.LoggedNarration{
				{Kind: dungeon.NarrateHollowPushed, Actor: hero},
				{Kind: dungeon.NarrateWallsLowered, Actor: hero},
			},
			"壁に不自然なへこみがある。Heroはそこを押し込んでみた！地響きとともに、通路をふさいでいた壁が床へ沈んでいく！",
		},
		{
			[]runhost.LoggedNarration{
				{Kind: dungeon.NarrateRemedyTable, Actor: hero},
				{Kind: dungeon.NarrateRemedyBrewed, Actor: hero},
			},
			"机の上に見慣れない薬瓶と分厚い医書が広げられている…Heroは書物を読み解いて薬を調合した！味方全員のHPとMPが回復した！",
		},
		{
			[]runhost.LoggedNarration{
				{Kind: dungeon.NarrateAmbush, Actor: hero},
				{Kind: dungeon.NarrateAmbushDodged, Actor: hero},
			},
			"張り詰めた空気が走った直後、物陰から魔物が飛び出してきた！Heroたちは素早く身を引いてかわした！",
		},
	} {
		if got := runNarrationText(seq.facts); got != seq.want {
			t.Errorf("sequence = %q, want %q", got, seq.want)
		}
	}

	// Every template renders a non-empty string with all placeholders substituted.
	target := &runhost.LoggedName{Name: "スライムA", NPC: true}
	for kind := range dungeonNarrationTemplates {
		got := runNarrationFact(runhost.LoggedNarration{Kind: kind, Actor: hero, Target: target, Name: "探検隊", Amount: 50})
		if got == "" || strings.ContainsAny(got, "{}") {
			t.Errorf("template %s rendered %q", kind, got)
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
	if got[1].Text != "＠こうげき>@人形K @人形Kに12のダメージ！" {
		t.Errorf("puppet target Text = %q, want %q", got[1].Text, "＠こうげき>@人形K @人形Kに12のダメージ！")
	}
	if got[2].Name != "@スライム" || got[2].Text != "＠こうげき>@人形K" {
		t.Errorf("slime speaker row = (%q, %q), want (%q, %q)", got[2].Name, got[2].Text, "@スライム", "＠こうげき>@人形K")
	}
}
