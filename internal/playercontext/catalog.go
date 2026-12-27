package playercontext

// GateFlags represents bitmask flags for availability condition checks.
type GateFlags uint32

const (
	// GateDeadCheck requires the character to be alive (HP > 0).
	// In legacy Party2 (lib/quest.cgi:479, 902), dead characters are blocked from combat,
	// trials, dungeons, and PvP. Noncombat town and facility actions do not require living HP.
	GateDeadCheck GateFlags = 1 << iota

	// GateFatigueCheck requires the character to not be exhausted (Tired < 100).
	// Heavy physical actions such as combat and casino gambling are blocked at 100% fatigue.
	GateFatigueCheck

	// GateSleepCheck requires the character to be awake (not sleeping).
	// In legacy Party2 (party.cgi:14), characters with sleep > 0 are routed to sleep.cgi
	// and cannot execute town/facility actions until they wake up.
	GateSleepCheck

	// GateCooldownCheck requires the character to have no pending scheduled actions
	// (e.g. active adventure or timed training).
	GateCooldownCheck

	// GateLocationCheck requires the character to have access to the relevant facility/location.
	GateLocationCheck
)

// Has returns true if the specified flag is set on f.
func (f GateFlags) Has(flag GateFlags) bool {
	return (f & flag) == flag
}

// ActionDefinition represents the canonical static metadata for a top-level playable action.
type ActionDefinition struct {
	ID             string    `json:"id"`
	Label          string    `json:"label"`
	Category       string    `json:"category"`
	OperationID    string    `json:"operation_id"`
	RequiredParams []string  `json:"required_params"`
	RequiredGates  GateFlags `json:"required_gates"`
	ActivityKind   string    `json:"activity_kind,omitempty"`
	Recovery       bool      `json:"recovery,omitempty"`
	// ActivityExempt permits ordinary gates to run even during an activity.
	ActivityExempt bool `json:"-"`
	// GlobalSupport includes the action in every facility's support list.
	GlobalSupport bool `json:"-"`
	// RequiresWake admits only pending wake recovery after the sleep timer expires.
	RequiresWake bool `json:"-"`
	// WaitExempt explains why success does not start the legacy action wait;
	// empty means it does. WaitRecovery, WaitSpeech and WaitReload are also never blocked.
	WaitExempt WaitExemption `json:"-"`
	// LegacyVerb is the name a player types after ＠, published as the offer's verb
	// and shown by the place log for a command that writes the actor's row
	// (lib/system.cgi:639-676). {param} stands for the value chosen for that input.
	LegacyVerb string `json:"-"`
	// LeavesPlace marks a command outside navigation whose success calls legacy
	// leave_member: it moves the actor into a room or renames its member row.
	LeavesPlace bool `json:"-"`
}

// WaitExemption records the legacy reason an action does not start the wait.
type WaitExemption string

const (
	// WaitNavigation: list/prompt views and store entry set $mes or $act_time = 0 (lib/system.cgi:288-289,315-316; lib/_town.cgi:158-174; lib/alchemy.cgi:46-94).
	WaitNavigation WaitExemption = "navigation"
	// WaitRecovery: rescue.cgi and sleep.cgi run outside party.cgi's action path (party.cgi:14-18; rescue.cgi:53-65; lib/sleep.cgi:1-42).
	WaitRecovery WaitExemption = "recovery"
	// WaitActivityPacing: battle turns keep their own pacing (#948); Casino rooms wait their Pace (lib/_casino.cgi:56-57,114-115).
	WaitActivityPacing WaitExemption = "activity_pacing"
	// WaitPrivate: private $mes writes no log and starts no wait (lib/system.cgi:322-328,413,651).
	WaitPrivate WaitExemption = "private"
	// WaitWhisper: ＠ささやき and ＠さそう set $act_time = 0 (lib/system.cgi:261; lib/_skill.cgi:772; lib/_casino.cgi:127).
	WaitWhisper WaitExemption = "whisper"
	// WaitSpeech: plain input is not a ＠ action (party.cgi:20-26; lib/system.cgi:644).
	WaitSpeech WaitExemption = "speech"
	WaitReload WaitExemption = "reload" // a page reload carries no ＠ action (party.cgi:19-21)
)

// DefaultCatalog defines the canonical list of top-level game actions and their legacy preconditions.
// Granular item or skill selections are handled within individual endpoints/sub-commands.
var DefaultCatalog = append(append(append([]ActionDefinition{
	// Moves call auto_reload (lib/system.cgi:233,279,307,430,456-457; lib/home.cgi:149,158,167,176,594,600; lib/goods.cgi:55; lib/item.cgi:66); non-waiting entries release the claim.
	{ID: "scene_enter", LegacyVerb: "いどう", Label: "施設を選ぶ", Category: "navigation", OperationID: "executeCharacterAction", RequiredParams: []string{"destination"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "scene_home", LegacyVerb: "ほーむ", Label: "ほーむ", Category: "navigation", OperationID: "executeCharacterAction", RequiredParams: []string{"owner_name"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},                            // ＠ほーむ calls auto_reload (lib/system.cgi:418-432,456-457)
	{ID: "scene_select", Label: "対象を選ぶ", Category: "navigation", OperationID: "executeCharacterAction", RequiredParams: []string{"target_kind", "target_id"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck, WaitExempt: WaitNavigation}, // list selection or ＠はいる (lib/_town.cgi:158-174)
	{ID: "scene_page", Label: "ページを選ぶ", Category: "navigation", OperationID: "executeCharacterAction", RequiredParams: []string{"destination"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck, WaitExempt: WaitNavigation},               // paging/prompts (lib/system.cgi:288-289,315-316)
	// Leaving a place/spectate calls auto_reload/reload (lib/system.cgi:279,307,430,438-440,456-457; lib/_battle.cgi:1202-1205); Home child returns, Replay and UI deselects release the claim.
	{ID: "scene_back", Label: "戻る", Category: "navigation", OperationID: "executeCharacterAction", RequiredParams: []string{}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	// =========================================================================
	// Category: adventure (Combat & Expeditions)
	// =========================================================================
	{ID: "adventure_start", LegacyVerb: "パーティー", Label: "冒険に出る", Category: "adventure", OperationID: "executeCharacterAction", RequiredParams: []string{"name", "stage_id", "speed", "command_id"}, RequiredGates: GateDeadCheck | GateFatigueCheck | GateSleepCheck | GateCooldownCheck | GateLocationCheck, LeavesPlace: true},
	{
		ID:             "party_create",
		LegacyVerb:     "パーティー",
		Label:          "パーティーをつくる",
		Category:       "adventure",
		OperationID:    "executeCharacterAction",
		RequiredParams: []string{"name", "stage_id", "speed", "max_members"},
		RequiredGates:  GateDeadCheck | GateFatigueCheck | GateSleepCheck | GateCooldownCheck | GateLocationCheck,
		LeavesPlace:    true,
	},
	{
		ID:             "challenge_create",
		LegacyVerb:     "チャレンジ",
		Label:          "チャレンジをつくる",
		Category:       "adventure",
		OperationID:    "executeCharacterAction",
		RequiredParams: []string{"name", "stage_id", "speed"},
		RequiredGates:  GateDeadCheck | GateFatigueCheck | GateSleepCheck | GateCooldownCheck | GateLocationCheck,
		LeavesPlace:    true,
	},
	{
		ID:             "party_join",
		LegacyVerb:     "さんか",
		Label:          "パーティーにさんかする",
		Category:       "adventure",
		OperationID:    "executeCharacterAction",
		RequiredParams: []string{"party_id"},
		RequiredGates:  GateDeadCheck | GateFatigueCheck | GateSleepCheck | GateCooldownCheck | GateLocationCheck,
		LeavesPlace:    true,
	},
	// ＠さんか into a sealing room's running battle (quest.cgi add_member, type 6).
	{ID: "sealing_join", Label: "封印戦にさんかする", Category: "adventure", OperationID: "executeCharacterAction", RequiredParams: []string{"run_id", "command_id"}, RequiredGates: GateDeadCheck | GateFatigueCheck | GateSleepCheck | GateCooldownCheck | GateLocationCheck, LegacyVerb: "さんか", LeavesPlace: true},
	// ＠けんがく (quest.cgi:1109–1156): watch a room without joining it.
	{ID: "run_spectate", LegacyVerb: "けんがく", Label: "けんがく", Category: "adventure", OperationID: "executeCharacterAction", RequiredParams: []string{"room_id"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{
		ID:             "challenge_start",
		LegacyVerb:     "チャレンジ",
		Label:          "チャレンジに挑戦する",
		Category:       "adventure",
		OperationID:    "executeCharacterAction",
		RequiredParams: []string{"name", "stage_id", "speed", "command_id"},
		RequiredGates:  GateDeadCheck | GateFatigueCheck | GateSleepCheck | GateCooldownCheck | GateLocationCheck,
		LeavesPlace:    true,
	},
	// ＠ダンジョン (quest.cgi dungeon, type 2): a room waiting for members, or one
	// entered alone.
	{ID: "dungeon_create", Label: "ダンジョンをつくる", Category: "adventure", OperationID: "executeCharacterAction", RequiredParams: []string{"name", "stage_id", "speed", "max_members"}, RequiredGates: GateDeadCheck | GateFatigueCheck | GateSleepCheck | GateCooldownCheck | GateLocationCheck, LegacyVerb: "ダンジョン", LeavesPlace: true},
	{ID: "dungeon_start", Label: "ダンジョンを探索する", Category: "adventure", OperationID: "executeCharacterAction", RequiredParams: []string{"name", "stage_id", "speed", "command_id"}, RequiredGates: GateDeadCheck | GateFatigueCheck | GateSleepCheck | GateCooldownCheck | GateLocationCheck, LegacyVerb: "ダンジョン", LeavesPlace: true},
	// ＠とうぎじょう / ＠ギルドバトル (quest.cgi tougijyou, girudobatoru) and
	// ＠さんか into their waiting rooms (add_member types 4 and 5).
	{ID: "pvp_create", Label: "闘技場をつくる", Category: "adventure", OperationID: "executeCharacterAction", RequiredParams: []string{"name", "bet"}, RequiredGates: GateDeadCheck | GateFatigueCheck | GateSleepCheck | GateCooldownCheck | GateLocationCheck, LegacyVerb: "闘技場", LeavesPlace: true},
	{ID: "pvp_join", Label: "闘技場にさんかする", Category: "adventure", OperationID: "executeCharacterAction", RequiredParams: []string{"room_id"}, RequiredGates: GateDeadCheck | GateFatigueCheck | GateSleepCheck | GateCooldownCheck | GateLocationCheck, LegacyVerb: "さんか", LeavesPlace: true},
	{ID: "gvg_create", Label: "ギルド戦をつくる", Category: "adventure", OperationID: "executeCharacterAction", RequiredParams: []string{"name"}, RequiredGates: GateDeadCheck | GateFatigueCheck | GateSleepCheck | GateCooldownCheck | GateLocationCheck, LegacyVerb: "ギルド戦", LeavesPlace: true},
	{ID: "gvg_join", Label: "ギルド戦にさんかする", Category: "adventure", OperationID: "executeCharacterAction", RequiredParams: []string{"room_id"}, RequiredGates: GateDeadCheck | GateFatigueCheck | GateSleepCheck | GateCooldownCheck | GateLocationCheck, LegacyVerb: "さんか", LeavesPlace: true},

	// =========================================================================
	// Category: home (Rest & Recovery)
	// =========================================================================
	{
		ID:             "home_sleep",
		LegacyVerb:     "ねる",
		Label:          "自宅で休む",
		Category:       "home",
		OperationID:    "executeCharacterAction",
		RequiredParams: []string{"target_home_id"},
		// Note: Sleeping is permitted when dead (sleep.cgi revives to full HP) and when fatigued.
		RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck,
	},
	{
		ID:             "home_wake",
		WaitExempt:     WaitRecovery,
		Recovery:       true,
		ActivityExempt: true,
		GlobalSupport:  true,
		RequiresWake:   true,
		Label:          "目を覚ます",
		Category:       "home",
		OperationID:    "executeCharacterAction",
		RequiredParams: []string{},
		// Note: Wake requires an expired sleep timer and pending recovery; rescue is also exempt.
		RequiredGates: GateLocationCheck,
	},
	// Own-home living actions (home.cgi:73-105); the Home scene admits them only in the actor's own home.
	{ID: "home_color", LegacyVerb: "からー", Label: "からー", Category: "home", OperationID: "executeCharacterAction", RequiredParams: []string{"color"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "home_item_use", LegacyVerb: "つかう", Label: "つかう", Category: "home", OperationID: "executeCharacterAction", RequiredParams: []string{"instance_id"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "home_phrase_teach", LegacyVerb: "ことばをおしえる", Label: "ことばをおしえる", Category: "home", OperationID: "executeCharacterAction", RequiredParams: []string{"phrase"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "home_phrase_forget", LegacyVerb: "ことばをわすれさせる", Label: "ことばをわすれさせる", Category: "home", OperationID: "executeCharacterAction", RequiredParams: []string{"phrase_id"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "home_image_update", LegacyVerb: "いめーじ", Label: "いめーじを変更する", Category: "home", OperationID: "executeCharacterAction", RequiredParams: []string{"aura_effect"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "home_profile_update", LegacyVerb: "ぷろふぃーる", Label: "ぷろふぃーるを変更する", Category: "home", OperationID: "executeCharacterAction", RequiredParams: []string{"bio_data"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	// Letters (home.cgi tegamiwokaku/tegamiwoyomu); read and delete act on rows of the owner's mailbox scenes.
	{ID: "home_letter_send", LegacyVerb: "てがみをかく", WaitExempt: WaitPrivate, Label: "てがみをかく", Category: "home", OperationID: "executeCharacterAction", RequiredParams: []string{"recipient_name", "content"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "home_letter_read", LegacyVerb: "てがみをよむ", WaitExempt: WaitPrivate, Label: "てがみをよむ", Category: "home", OperationID: "executeCharacterAction", RequiredParams: []string{"letter_id"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "home_letter_delete", WaitExempt: WaitPrivate, Label: "てがみをすてる", Category: "home", OperationID: "executeCharacterAction", RequiredParams: []string{"letter_id"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	// Legacy shows delivery notices while rendering the own home and clears them then (home.cgi:49-68).
	{ID: "home_notice_ack", Label: "おしらせを確認する", Category: "home", OperationID: "executeCharacterAction", RequiredParams: []string{"notice_ids"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck, WaitExempt: WaitReload},
	// Not in the original; its result holds a secret, so it never writes the place log.
	{ID: "home_token_issue", WaitExempt: WaitPrivate, Label: "とーくん", Category: "home", OperationID: "executeCharacterAction", RequiredParams: []string{}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	// Shared NPC interaction in the current facility (docs/architecture/place-log.md).
	{ID: "npc_talk", Label: "はなす", Category: "npc", OperationID: "executeCharacterAction", RequiredParams: []string{}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck, LegacyVerb: "はなす"},
	{ID: "npc_inspect", Label: "しらべる", Category: "npc", OperationID: "executeCharacterAction", RequiredParams: []string{}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck, WaitExempt: WaitPrivate, LegacyVerb: "しらべる"},
	{ID: "place_say", Label: "発言する", Category: "social", OperationID: "executeCharacterAction", RequiredParams: []string{"text"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck, WaitExempt: WaitSpeech},
	{ID: "place_whisper", Label: "ささやく", Category: "social", OperationID: "executeCharacterAction", RequiredParams: []string{"recipient_name", "text"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck, WaitExempt: WaitWhisper, LegacyVerb: "ささやき"},
	// すくしょ sets $mes without logging or starting the wait (lib/system.cgi:165-192,651).
	{ID: "place_screenshot", LegacyVerb: "すくしょ", Label: "すくしょ", Category: "social", OperationID: "executeCharacterAction", RequiredParams: []string{}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck, WaitExempt: WaitPrivate},
	{
		ID: "chapel_pray", LegacyVerb: "いのる",
		Label:          "礼拝堂で祈る（祈願）",
		Category:       "home",
		OperationID:    "executeCharacterAction",
		RequiredParams: []string{"blessing"},
		// Note: Daily blessing prayer is free and does not require wallet gold.
		RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck,
	},

	// =========================================================================
	// Category: economy (Banking, Storage & Market)
	// =========================================================================
	{
		ID:             "bank_deposit",
		Label:          "銀行に預金する",
		Category:       "economy",
		OperationID:    "executeCharacterAction",
		RequiredParams: []string{"amount"},
		RequiredGates:  GateSleepCheck | GateCooldownCheck | GateLocationCheck,
		LegacyVerb:     "あずける",
	},
	{
		ID:             "bank_withdraw",
		Label:          "銀行から引き出す",
		Category:       "economy",
		OperationID:    "executeCharacterAction",
		RequiredParams: []string{"amount"},
		RequiredGates:  GateSleepCheck | GateCooldownCheck | GateLocationCheck,
		LegacyVerb:     "ひきだす",
	},
	{
		ID:             "depot_expand",
		Label:          "預かり所を拡張する",
		Category:       "economy",
		OperationID:    "executeCharacterAction",
		RequiredParams: []string{},
		RequiredGates:  GateSleepCheck | GateCooldownCheck | GateLocationCheck,
		LegacyVerb:     "かくちょう",
	},
	{
		ID:             "depot_sell",
		Label:          "預かり所のアイテムを売る",
		Category:       "economy",
		OperationID:    "executeCharacterAction",
		RequiredParams: []string{"item_id"},
		RequiredGates:  GateSleepCheck | GateCooldownCheck | GateLocationCheck,
		LegacyVerb:     "うる",
	},
	{
		ID:             "depot_sell_batch",
		Label:          "預かり所のアイテムをまとめて売る",
		Category:       "economy",
		OperationID:    "executeCharacterAction",
		RequiredParams: []string{"item_ids"},
		RequiredGates:  GateSleepCheck | GateCooldownCheck | GateLocationCheck,
		LegacyVerb:     "まとめてうる",
	},
	{
		ID:             "depot_sort",
		Label:          "預かり所のアイテムを整頓する",
		Category:       "economy",
		OperationID:    "executeCharacterAction",
		RequiredParams: []string{},
		RequiredGates:  GateSleepCheck | GateCooldownCheck | GateLocationCheck,
		LegacyVerb:     "せいとん",
	},
	{
		ID:             "depot_deposit",
		Label:          "預かり所にアイテムを預ける",
		Category:       "economy",
		OperationID:    "executeCharacterAction",
		RequiredParams: []string{"item_id"},
		RequiredGates:  GateSleepCheck | GateCooldownCheck | GateLocationCheck,
		LegacyVerb:     "あずける",
	},
	{
		ID:             "depot_send_item",
		Label:          "相手の預かり所へアイテムを送る",
		Category:       "economy",
		OperationID:    "executeCharacterAction",
		RequiredParams: []string{"item_id", "recipient_name"},
		RequiredGates:  GateSleepCheck | GateCooldownCheck | GateLocationCheck,
		LegacyVerb:     "おくる",
	},
	{ID: "depot_send_money", Label: "相手へゴールドを送る", Category: "economy", OperationID: "executeCharacterAction", RequiredParams: []string{"amount", "recipient_name"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck, LegacyVerb: "おくる"},
	{
		ID:             "depot_withdraw",
		Label:          "預かり所からアイテムを引き出す",
		Category:       "economy",
		OperationID:    "executeCharacterAction",
		RequiredParams: []string{}, // item_id is optional while held gold is collected first.
		RequiredGates:  GateSleepCheck | GateCooldownCheck | GateLocationCheck,
		LegacyVerb:     "ひきだす",
	},
	{ID: "fleamarket_list", Label: "フリーマーケット出品", Category: "economy", OperationID: "executeCharacterAction", RequiredParams: []string{"item_id", "price"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck, LegacyVerb: "しゅっぴん"},
	{ID: "fleamarket_purchase", Label: "フリーマーケット購入", Category: "economy", OperationID: "executeCharacterAction", RequiredParams: []string{"listing_id"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck, LegacyVerb: "かう"},
	{ID: "fleamarket_cancel", Label: "フリーマーケット出品取消", Category: "economy", OperationID: "executeCharacterAction", RequiredParams: []string{"listing_id"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck, LegacyVerb: "もどす"},
	{ID: "house_build", LegacyVerb: "たてる", Label: "たてる", Category: "economy", OperationID: "executeCharacterAction", RequiredParams: []string{"town_id", "house_style"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "store_build", LegacyVerb: "みせ", Label: "みせ", Category: "economy", OperationID: "executeCharacterAction", RequiredParams: []string{"town_id", "house_style"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "store_list_gold", LegacyVerb: "しゅっぴん", Label: "しゅっぴん", Category: "economy", OperationID: "executeCharacterAction", RequiredParams: []string{"item_id", "price"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "store_list_barter", LegacyVerb: "こうかん", Label: "こうかん（出品）", Category: "economy", OperationID: "executeCharacterAction", RequiredParams: []string{"item_id", "wish_item_name"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "store_withdraw", LegacyVerb: "もどす", Label: "もどす", Category: "economy", OperationID: "executeCharacterAction", RequiredParams: []string{"sale_id"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "store_buy", LegacyVerb: "かう", Label: "かう", Category: "economy", OperationID: "executeCharacterAction", RequiredParams: []string{"store_id", "sale_id"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "store_trade", LegacyVerb: "こうかん", Label: "こうかん", Category: "economy", OperationID: "executeCharacterAction", RequiredParams: []string{"store_id", "sale_id"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "store_rename", LegacyVerb: "かんばん", Label: "かんばん", Category: "economy", OperationID: "executeCharacterAction", RequiredParams: []string{"store_name"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "store_wallpaper", LegacyVerb: "かべがみ", Label: "かべがみ", Category: "economy", OperationID: "executeCharacterAction", RequiredParams: []string{"wallpaper"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "store_interior_add", LegacyVerb: "いんてりあ", Label: "いんてりあ", Category: "economy", OperationID: "executeCharacterAction", RequiredParams: []string{"furniture_id"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "store_interior_rename", LegacyVerb: "なづける", Label: "なづける", Category: "economy", OperationID: "executeCharacterAction", RequiredParams: []string{"interior_id", "name"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "store_interior_clean", LegacyVerb: "かたづけ", Label: "かたづけ", Category: "economy", OperationID: "executeCharacterAction", RequiredParams: []string{}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},

	// =========================================================================
	// Category: shop (Commerce & Specialty Stores)
	// =========================================================================
	{ID: "shop_purchase", Label: "店でアイテム購入", Category: "shop", OperationID: "executeCharacterAction", RequiredParams: []string{"shop_type", "item_definition_id"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck, LegacyVerb: "かう"},
	{ID: "shop_sell", Label: "店にアイテム売却", Category: "shop", OperationID: "executeCharacterAction", RequiredParams: []string{"shop_type", "item_instance_id"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck, LegacyVerb: "うる"},
	{ID: "shop_batch_purchase", Label: "まとめてかう", Category: "shop", OperationID: "executeCharacterAction", RequiredParams: []string{"shop_type", "items"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck, LegacyVerb: "まとめてかう"},
	{ID: "shop_synthesize", Label: "装飾品合成", Category: "shop", OperationID: "executeCharacterAction", RequiredParams: []string{"recipe_target"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck, LegacyVerb: "ごうせい"},
	{
		ID:             "gemstore_sell",
		Label:          "宝珠箱の宝石を売る",
		Category:       "shop",
		OperationID:    "executeCharacterAction",
		RequiredParams: []string{"item_id"},
		RequiredGates:  GateSleepCheck | GateCooldownCheck | GateLocationCheck,
		LegacyVerb:     "うる",
	},
	{
		ID:             "gemstore_sort",
		Label:          "宝珠箱を整頓する",
		Category:       "shop",
		OperationID:    "executeCharacterAction",
		RequiredParams: []string{},
		RequiredGates:  GateSleepCheck | GateCooldownCheck | GateLocationCheck,
		LegacyVerb:     "せいとん",
	},
	{ID: "gemstore_buy", Label: "宝石購入", Category: "shop", OperationID: "executeCharacterAction", RequiredParams: []string{"gem_id"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck, LegacyVerb: "かう"},
	{ID: "gemstore_send", Label: "宝石を送る", Category: "shop", OperationID: "executeCharacterAction", RequiredParams: []string{"recipient_name", "item_id"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck, LegacyVerb: "おくる"},
	{ID: "gemstore_synthesize", Label: "宝石加工", Category: "shop", OperationID: "executeCharacterAction", RequiredParams: []string{"recipe_id"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck, LegacyVerb: "かこう"},
	{ID: "gemstore_appraise", Label: "宝珠鑑定", Category: "shop", OperationID: "executeCharacterAction", RequiredParams: []string{"item_id"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck, LegacyVerb: "かんてい"},
	// Event Plaza (event.cgi): the traveling merchant answers missing gold itself.
	{ID: "eventplaza_buy", Label: "かう", LegacyVerb: "かう", Category: "shop", OperationID: "executeCharacterAction", RequiredParams: []string{"item_id"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{
		ID:             "secretshop_purchase",
		Label:          "ヒミツの店で購入",
		Category:       "shop",
		OperationID:    "executeCharacterAction",
		RequiredParams: []string{"item_id"},
		RequiredGates:  GateSleepCheck | GateCooldownCheck | GateLocationCheck,
		LegacyVerb:     "かう",
	},
	{ID: "park_divinate", Label: "うらない", Category: "npc", OperationID: "executeCharacterAction", RequiredParams: []string{}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck, LegacyVerb: "うらない"},
	{ID: "secretshop_puffpuff", Label: "ぱふぱふ", Category: "npc", OperationID: "executeCharacterAction", RequiredParams: []string{}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck, LegacyVerb: "ぱふぱふ"},
	{ID: "blackmarket_sacrifice", Label: "闇市でレアアイテムをささげる", Category: "shop", OperationID: "executeCharacterAction", RequiredParams: []string{"item_instance_id"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck, LegacyVerb: "ささげる"},
	{ID: "blackmarket_trade", Label: "闇市景品交換", Category: "shop", OperationID: "executeCharacterAction", RequiredParams: []string{"prize_id"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck, LegacyVerb: "とりひき"},

	// =========================================================================
	// Category: crafting (Crafting, Synthesis & Cultivation)
	// =========================================================================
	{
		ID:             "blacksmith_seal",
		Label:          "鍛冶屋で刻印強化",
		Category:       "crafting",
		OperationID:    "executeCharacterAction",
		RequiredParams: []string{"seal_id"},
		RequiredGates:  GateSleepCheck | GateCooldownCheck | GateLocationCheck,
		LegacyVerb:     "こくいん",
	},
	{
		ID:             "blacksmith_name",
		Label:          "装備に名づける",
		Category:       "crafting",
		OperationID:    "executeCharacterAction",
		RequiredParams: []string{"target", "name"},
		RequiredGates:  GateSleepCheck | GateCooldownCheck | GateLocationCheck,
		LegacyVerb:     "なづける",
	},
	{
		ID:             "blacksmith_deposit",
		Label:          "鍛冶屋に武器を預ける",
		Category:       "crafting",
		OperationID:    "executeCharacterAction",
		RequiredParams: []string{},
		RequiredGates:  GateSleepCheck | GateCooldownCheck | GateLocationCheck,
		LegacyVerb:     "あずける",
	},
	{
		ID:             "blacksmith_withdraw",
		Label:          "鍛冶屋の武器を引き出す",
		Category:       "crafting",
		OperationID:    "executeCharacterAction",
		RequiredParams: []string{"slot"},
		RequiredGates:  GateSleepCheck | GateCooldownCheck | GateLocationCheck,
		LegacyVerb:     "ひきだす",
	},
	{ID: "alchemy_synthesize", Label: "錬金調合", Category: "crafting", OperationID: "executeCharacterAction", RequiredParams: []string{"recipe_id"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck, LegacyVerb: "れんきん"},
	// ＠れしぴ sets $mes and $act_time = 0 (lib/alchemy.cgi:46-94).
	{ID: "alchemy_recipes", LegacyVerb: "れしぴ", Label: "錬金レシピを見る", Category: "crafting", OperationID: "executeCharacterAction", RequiredParams: []string{}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck, WaitExempt: WaitNavigation},
	{
		ID:             "custom_skill_set",
		LegacyVerb:     "かすたむすきる",
		Label:          "カスタムスキル作成",
		Category:       "crafting",
		OperationID:    "executeCharacterAction",
		RequiredParams: []string{"name"},
		RequiredGates:  GateSleepCheck | GateCooldownCheck | GateLocationCheck,
	},
	{ID: "oracle_buy", LegacyVerb: "かう", Label: "衣装を買う", Category: "shop", OperationID: "executeCharacterAction", RequiredParams: []string{"item_no"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "oracle_wallpaper", LegacyVerb: "かべがみ", Label: "壁紙を張り替える", Category: "shop", OperationID: "executeCharacterAction", RequiredParams: []string{"wallpaper"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "oracle_blackmarket", LegacyVerb: "やみいちば", Label: "やみいちば", Category: "shop", OperationID: "executeCharacterAction", RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "shop_secretshop", LegacyVerb: "ひみつのみせ", Label: "ひみつのみせ", Category: "shop", OperationID: "executeCharacterAction", RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "plantation_sow", LegacyVerb: "たねをまく", Label: "種をまく", Category: "growth", OperationID: "executeCharacterAction", RequiredParams: []string{"seed_id"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "plantation_fertilize", LegacyVerb: "ひりょう", Label: "肥料をまく", Category: "growth", OperationID: "executeCharacterAction", RequiredParams: []string{"fertilizer_id"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "plantation_harvest", LegacyVerb: "しゅうかく", Label: "収穫する", Category: "growth", OperationID: "executeCharacterAction", RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	// Monster Grandpa (farm.cgi): instance IDs come from the farm scene.
	{ID: "farm_bring_home", LegacyVerb: "つれてく", Label: "つれてく", Category: "growth", OperationID: "executeCharacterAction", RequiredParams: []string{"instance_id"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "farm_rename", LegacyVerb: "なづける", Label: "なづける", Category: "growth", OperationID: "executeCharacterAction", RequiredParams: []string{"instance_id", "custom_name"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "farm_deposit", LegacyVerb: "あずける", Label: "あずける", Category: "growth", OperationID: "executeCharacterAction", RequiredParams: []string{"instance_id"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "farm_send", LegacyVerb: "おくる", Label: "おくる", Category: "growth", OperationID: "executeCharacterAction", RequiredParams: []string{"instance_id", "recipient_name"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "farm_release", LegacyVerb: "わかれる", Label: "わかれる", Category: "growth", OperationID: "executeCharacterAction", RequiredParams: []string{"instance_id"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},

	// =========================================================================
	// Category: entertainment (Casino, Lottery & Tavern)
	// =========================================================================
	// ＄すろっと answers with $mes and sets $m{wt} to a tenth of $act_time (casino.cgi:552-554), which the next
	// request truncates to no wait (lib/system.cgi:159); request frequency is the HTTP rate limit (#1106).
	{ID: "casino_slot", LegacyVerb: "＄{bet}すろっと", Label: "カジノスロット", Category: "entertainment", OperationID: "executeCharacterAction", RequiredParams: []string{"bet"}, RequiredGates: GateFatigueCheck | GateSleepCheck | GateCooldownCheck | GateLocationCheck, WaitExempt: WaitPrivate},
	{ID: "lottery_raffle", LegacyVerb: "ふくびき", Label: "福引を引く", Category: "entertainment", OperationID: "executeCharacterAction", RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	// No currency gate: takarakuzi.cgi kau answers sold-out and one-per-person before funds.
	{ID: "takarakuji_buy", LegacyVerb: "かう", Label: "宝くじ購入", Category: "entertainment", OperationID: "executeCharacterAction", RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	// No currency gate: bar.cgi chuumon answers fullness before funds, so OrderMeal owns both.
	{ID: "tavern_order", LegacyVerb: "ちゅうもん", Label: "酒場で食事注文", Category: "entertainment", OperationID: "executeCharacterAction", RequiredParams: []string{"item_id"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "tavern_delivery_reserve", LegacyVerb: "でりばりー", Label: "でりばりーを頼む", Category: "entertainment", OperationID: "executeCharacterAction", RequiredParams: []string{"item_id"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "tavern_delivery_cancel", LegacyVerb: "でりばりー", Label: "でりばりーをキャンセル", Category: "entertainment", OperationID: "executeCharacterAction", RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "contest_enter", LegacyVerb: "えんとりー", Label: "フォトコンテスト応募", Category: "entertainment", OperationID: "executeCharacterAction", RequiredParams: []string{"photo_id", "title"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "contest_vote", LegacyVerb: "とうひょう", Label: "フォトコンテストに投票", Category: "entertainment", OperationID: "executeCharacterAction", RequiredParams: []string{"entry_id"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "contest_photo_delete", LegacyVerb: "けす", Label: "スクリーンショットを消す", Category: "entertainment", OperationID: "executeCharacterAction", RequiredParams: []string{"photo_id"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},

	// =========================================================================
	// Category: growth (Sanctuary, Progression & Limit Break)
	// =========================================================================
	{ID: "wishingwell_exchange", LegacyVerb: "{stat}", Label: "願いの泉でSP交換", Category: "growth", OperationID: "executeCharacterAction", RequiredParams: []string{"stat", "sp"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "altar_pray", LegacyVerb: "いのる", Label: "復活の祭壇（祈り）", Category: "growth", OperationID: "executeCharacterAction", RequiredParams: []string{}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "altar_wish", LegacyVerb: "ねがう", Label: "復活の祭壇（願い）", Category: "growth", OperationID: "executeCharacterAction", RequiredParams: []string{"item_id"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "god_wish", LegacyVerb: "ねがう", Label: "神の願い・限界突破", Category: "growth", OperationID: "executeCharacterAction", RequiredParams: []string{"wish_id"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "job_change", LegacyVerb: "てんしょく", Label: "転職の神殿で転職", Category: "growth", OperationID: "executeCharacterAction", RequiredParams: []string{"job_id"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "job_recall", LegacyVerb: "おもいだす", Label: "転職の神殿で職業を思いだす", Category: "growth", OperationID: "executeCharacterAction", RequiredParams: []string{"job_id", "old_job_id"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "job_restore", LegacyVerb: "おもいだす", Label: "転職の神殿で元の職業に戻る", Category: "growth", OperationID: "executeCharacterAction", RequiredParams: []string{}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "job_future_recall", LegacyVerb: "よびおこす", Label: "転職の神殿で未来の記憶を呼び起こす", Category: "growth", OperationID: "executeCharacterAction", RequiredParams: []string{"memory_id"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "medal_claim", LegacyVerb: "こうかん", Label: "小さなメダル景品交換", Category: "growth", OperationID: "executeCharacterAction", RequiredParams: []string{"item_id"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	// Naming Hall (name_change.cgi).
	{ID: "name_change", Label: "なまえ", LegacyVerb: "なまえ", Category: "growth", OperationID: "executeCharacterAction", RequiredParams: []string{"name"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck, LeavesPlace: true},
	{ID: "password_change", Label: "ぱすわーど", LegacyVerb: "ぱすわーど", Category: "growth", OperationID: "executeCharacterAction", RequiredParams: []string{"current_password", "new_password"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "gender_change", Label: "せいてんかん", LegacyVerb: "せいてんかん", Category: "growth", OperationID: "executeCharacterAction", RequiredParams: []string{"gender"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	// Guild association (join_guild.cgi); ＠かいめい is disabled in legacy and omitted.
	{ID: "guild_create", LegacyVerb: "つくる", Label: "つくる", Category: "guild", OperationID: "executeCharacterAction", RequiredParams: []string{"name"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "guild_apply", LegacyVerb: "さんか", Label: "さんか", Category: "guild", OperationID: "executeCharacterAction", RequiredParams: []string{"guild_id"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "guild_mark", LegacyVerb: "まーく", Label: "まーく", Category: "guild", OperationID: "executeCharacterAction", RequiredParams: []string{"mark"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "guild_wallpaper", LegacyVerb: "かべがみ", Label: "かべがみ", Category: "guild", OperationID: "executeCharacterAction", RequiredParams: []string{"wallpaper"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "guild_leave", LegacyVerb: "だったい", Label: "だったい", Category: "guild", OperationID: "executeCharacterAction", RequiredParams: []string{}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "guild_disband", LegacyVerb: "かいさん", Label: "かいさん", Category: "guild", OperationID: "executeCharacterAction", RequiredParams: []string{}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	// Own guild room (guild.cgi); ＠めんばー is the room observation.
	{ID: "guild_callout", LegacyVerb: "よびかける", Label: "よびかける", Category: "guild", OperationID: "executeCharacterAction", RequiredParams: []string{"message"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "guild_color", LegacyVerb: "からー", Label: "からー", Category: "guild", OperationID: "executeCharacterAction", RequiredParams: []string{"color"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "guild_message", LegacyVerb: "めっせーじ", Label: "めっせーじ", Category: "guild", OperationID: "executeCharacterAction", RequiredParams: []string{"message"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "guild_assign", LegacyVerb: "あたえる", Label: "あたえる", Category: "guild", OperationID: "executeCharacterAction", RequiredParams: []string{"member_id", "title"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},

	// =========================================================================
	// Category: social (Companions, Quests & Public Facilities)
	// =========================================================================
	{ID: "helper_complete", LegacyVerb: "かいけつ", Label: "手助けクエストを解決する", Category: "social", OperationID: "executeCharacterAction", RequiredParams: []string{}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	// Common しらべる on a player (lib/system.cgi shiraberu): usable in every
	// scene, so it carries no location gate; the private $mes starts no wait.
	{ID: "player_inspect", LegacyVerb: "しらべる", Label: "しらべる", Category: "social", OperationID: "executeCharacterAction", RequiredParams: []string{}, RequiredGates: GateSleepCheck | GateCooldownCheck, WaitExempt: WaitPrivate, GlobalSupport: true},
	{
		ID:             "rescue_request",
		WaitExempt:     WaitRecovery,
		Recovery:       true,
		ActivityExempt: true,
		GlobalSupport:  true,
		Label:          "緊急救出要請",
		Category:       "social",
		OperationID:    "executeCharacterAction",
		RequiredParams: []string{"reason"},
		// Note: Emergency rescue can be invoked while dead or asleep to unstick state.
		RequiredGates: 0,
	},
	// Game entry (login.cgi) and the page reload run party.cgi without a ＠ action.
	{ID: "presence_enter", Label: "ログイン", Category: "social", OperationID: "executeCharacterAction", RequiredParams: []string{}, WaitExempt: WaitReload, ActivityExempt: true, GlobalSupport: true},
	{ID: "presence_refresh", Label: "更新", Category: "social", OperationID: "executeCharacterAction", RequiredParams: []string{}, WaitExempt: WaitReload, ActivityExempt: true, GlobalSupport: true},
}, casinoCatalog...), exileCatalog...), continuationCatalog...)

// GetAction retrieves an ActionDefinition by its unique ID.
func GetAction(id string) (ActionDefinition, bool) {
	for _, act := range DefaultCatalog {
		if act.ID == id {
			return act, true
		}
	}
	return ActionDefinition{}, false
}
