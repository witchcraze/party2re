package god

import (
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
)

// buildHeavenWishes constructs the list of heaven wishes based on character state and guild membership.
func buildHeavenWishes(char corecharacter.Character, inGuild bool) []Wish {
	wishes := []Wish{
		{
			ID:          WishStats,
			Name:        "力を授けてください",
			Realm:       RealmHeaven,
			Description: "全ステータス＋40",
			Available:   !char.OverLevel,
		},
		{
			ID:          WishSP,
			Name:        "技を学ぶためのSPを",
			Realm:       RealmHeaven,
			Description: "SP＋50",
			Available:   true,
		},
		{
			ID:          WishMoney,
			Name:        "旅の資金をください",
			Realm:       RealmHeaven,
			Description: "10 万G",
			Available:   true,
		},
		{
			ID:          WishCasinoCoins,
			Name:        "カジノで遊ぶコインを",
			Realm:       RealmHeaven,
			Description: "50,000枚",
			Available:   true,
		},
		{
			ID:          WishSmallMedals,
			Name:        "小さなメダルを集めたい",
			Realm:       RealmHeaven,
			Description: "20 枚",
			Available:   true,
		},
		{
			ID:          WishLotteryTickets,
			Name:        "福引券を山ほどください",
			Realm:       RealmHeaven,
			Description: "1000 枚",
			Available:   true,
		},
		{
			ID:          WishGuildRank,
			Name:        "ギルドに功績を",
			Realm:       RealmHeaven,
			Description: "1000 ポイント",
			Available:   inGuild,
		},
		{
			ID:          WishGuildGorgeous,
			Name:        "ギルドを華やかに",
			Realm:       RealmHeaven,
			Description: "ギルドの装いに変化が…",
			Available:   inGuild,
		},
		{
			ID:          WishRefresh,
			Name:        "旅の疲れを取りたい",
			Realm:       RealmHeaven,
			Description: "疲労度 -150 %",
			Available:   true,
		},
		{
			ID:          WishAllOrbs,
			Name:        "六つのオーブをこの手に",
			Realm:       RealmHeaven,
			Description: "全オーブ",
			Available:   true,
		},
		{
			ID:          WishCelestialDragon,
			Name:        "天竜人に転職させてください",
			Realm:       RealmHeaven,
			Description: "転職 (空竜の民)",
			Available:   char.JobID != "job-70" && char.OldJobID != "job-70" && char.JobID != "70" && char.OldJobID != "70",
		},
		{
			ID:          WishGodOfNewWorld,
			Name:        "新世界の神の座をこの手に",
			Realm:       RealmHeaven,
			Description: "わが家に変化が…",
			Available:   true,
		},
		{
			ID:          WishOrtega,
			Name:        "オルテガにもう一度命を",
			Realm:       RealmHeaven,
			Description: "わが家に新しい仲間が…",
			Available:   true,
		},
		{
			ID:          WishCat,
			Name:        "家に猫を迎えたい",
			Realm:       RealmHeaven,
			Description: "わが家に新しい仲間が…",
			Available:   true,
		},
		{
			ID:          WishEroticBook,
			Name:        "エッチな本を一冊",
			Realm:       RealmHeaven,
			Description: "アイテム (預かり所へ送致)",
			Available:   true,
		},
		{
			ID:          WishAlchemyRecipe,
			Name:        "錬金レシピを授けてください",
			Realm:       RealmHeaven,
			Description: "アイテム (預かり所へ送致)",
			Available:   true,
		},
		{
			ID:          WishLover,
			Name:        "恋人と巡り会いたい",
			Realm:       RealmHeaven,
			Description: "恋の行方は…？",
			Available:   true,
		},
	}

	if char.Level >= 99 && !char.OverLevel && !char.JobMemory.IsTemporary() {
		wishes = append(wishes, Wish{
			ID:          WishLimitBreakLevel,
			Name:        "レベルの限界を超えたい",
			Realm:       RealmHeaven,
			Description: "レベル上限の引き上げ",
			Available:   true,
		})
	} else if char.OverLevel {
		wishes = append(wishes, Wish{
			ID:          WishRestoreLevelLimit,
			Name:        "レベルの限界を元どおりに",
			Realm:       RealmHeaven,
			Description: "通常のレベル上限に復帰",
			Available:   true,
		})
	}

	return wishes
}

func heavenCatalogWish(char corecharacter.Character, id string) Wish {
	// The god's inspection offers this wish outside the list.
	if id == WishSecretMaid {
		return Wish{
			ID:          WishSecretMaid,
			Name:        "家にメイドを迎えたい",
			Realm:       RealmHeaven,
			Description: "お世話係",
			Available:   true,
		}
	}
	return catalogWish(buildHeavenWishes(char, false), id)
}

// buildUnderworldWishes constructs the list of underworld wishes.
func buildUnderworldWishes(char corecharacter.Character) []Wish {
	return []Wish{
		{
			ID:          WishExpandDepot,
			Name:        "預かり所に空きを増やして",
			Realm:       RealmUnderworld,
			Description: "預かり所の上限アップ (+50枠)",
			Available:   char.OverDepot < MaxLimitBreakTier,
			CurrentTier: char.OverDepot,
			MaxTier:     MaxLimitBreakTier,
		},
		{
			ID:          WishExpandMonster,
			Name:        "魔物を預ける枠を広げて",
			Realm:       RealmUnderworld,
			Description: "モンスター預入上限アップ (+50枠)",
			Available:   char.OverMonster < MaxLimitBreakTier,
			CurrentTier: char.OverMonster,
			MaxTier:     MaxLimitBreakTier,
		},
		{
			ID:          WishExpandJobMemory,
			Name:        "未来の職を記憶する枠を増やして",
			Realm:       RealmUnderworld,
			Description: "未来のカケラの記憶上限アップ (+1枠)",
			Available:   char.OverFuture < MaxLimitBreakTier,
			CurrentTier: char.OverFuture,
			MaxTier:     MaxLimitBreakTier,
		},
		{
			ID:          WishExpandFleaMarket,
			Name:        "フリーマーケットの出品枠を増やして",
			Realm:       RealmUnderworld,
			Description: "フリーマーケット出品数上限アップ (+1枠)",
			Available:   char.OverFlea < MaxLimitBreakTier,
			CurrentTier: char.OverFlea,
			MaxTier:     MaxLimitBreakTier,
		},
		{
			ID:          WishExpandShopStore,
			Name:        "店の出品枠を増やして",
			Realm:       RealmUnderworld,
			Description: "お店の出品数上限アップ (+1枠)",
			Available:   char.OverStore < MaxLimitBreakTier,
			CurrentTier: char.OverStore,
			MaxTier:     MaxLimitBreakTier,
		},
	}
}
