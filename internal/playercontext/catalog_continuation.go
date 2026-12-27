package playercontext

// Role/phase eligibility comes from public feature reads, not town gates.
var continuationCatalog = []ActionDefinition{
	{ID: "party_start", LegacyVerb: "すすむ", Label: "冒険を始める", Category: "adventure", OperationID: "executeCharacterAction", RequiredParams: []string{"party_id"}, ActivityKind: "party", WaitExempt: WaitActivityPacing},
	{ID: "challenge_party_start", LegacyVerb: "すすむ", Label: "チャレンジを始める", Category: "adventure", OperationID: "executeCharacterAction", RequiredParams: []string{"party_id"}, ActivityKind: "party", WaitExempt: WaitActivityPacing},
	{ID: "dungeon_party_start", LegacyVerb: "すすむ", Label: "ダンジョンへ向かう", Category: "adventure", OperationID: "executeCharacterAction", RequiredParams: []string{"party_id"}, ActivityKind: "party", WaitExempt: WaitActivityPacing},
	{ID: "party_leave", Label: "パーティーを離れる", Category: "adventure", OperationID: "executeCharacterAction", RequiredParams: []string{"party_id"}, ActivityKind: "party", WaitExempt: WaitActivityPacing, Recovery: true, LegacyVerb: "にげる"},
	// Every room member may invite before round 1 (_skill.cgi:161-162, 769-779).
	{ID: "party_invite", Label: "冒険者をさそう", Category: "adventure", OperationID: "executeCharacterAction", RequiredParams: []string{"party_id"}, ActivityKind: "party", WaitExempt: WaitWhisper, LegacyVerb: "さそう"},
	{ID: "party_kick", Label: "パーティーのメンバーを外す", Category: "adventure", OperationID: "executeCharacterAction", RequiredParams: []string{"party_id", "target_character_id"}, ActivityKind: "party", WaitExempt: WaitActivityPacing, LegacyVerb: "きっく"},
	{ID: "pvp_team", Label: "チームを選ぶ", Category: "adventure", OperationID: "executeCharacterAction", RequiredParams: []string{"room_id", "team_color"}, ActivityKind: "pvp", WaitExempt: WaitActivityPacing, LegacyVerb: "ぱーてぃー"},
	{ID: "pvp_start", LegacyVerb: "かいし", Label: "対戦を始める", Category: "adventure", OperationID: "executeCharacterAction", RequiredParams: []string{"room_id"}, ActivityKind: "pvp", WaitExempt: WaitActivityPacing},
	{ID: "pvp_kick", Label: "部屋のメンバーを外す", Category: "adventure", OperationID: "executeCharacterAction", RequiredParams: []string{"room_id", "target_character_id"}, ActivityKind: "pvp", WaitExempt: WaitActivityPacing, LegacyVerb: "きっく"},
	// ＠さそう whispers into the quest place log with act_time = 0 (_skill.cgi:769-779).
	{ID: "pvp_invite", Label: "冒険者をさそう", Category: "adventure", OperationID: "executeCharacterAction", RequiredParams: []string{"room_id"}, ActivityKind: "pvp", WaitExempt: WaitWhisper, LegacyVerb: "さそう"},
	{ID: "pvp_leave", Label: "対戦部屋を離れる", Category: "adventure", OperationID: "executeCharacterAction", RequiredParams: []string{"room_id"}, ActivityKind: "pvp", WaitExempt: WaitActivityPacing, Recovery: true, LegacyVerb: "にげる"},
	{ID: "gvg_start", LegacyVerb: "かいし", Label: "ギルド戦を始める", Category: "adventure", OperationID: "executeCharacterAction", RequiredParams: []string{"room_id"}, ActivityKind: "gvg", WaitExempt: WaitActivityPacing},
	{ID: "gvg_kick", Label: "部屋のメンバーを外す", Category: "adventure", OperationID: "executeCharacterAction", RequiredParams: []string{"room_id", "target_character_id"}, ActivityKind: "gvg", WaitExempt: WaitActivityPacing, LegacyVerb: "きっく"},
	{ID: "gvg_invite", Label: "冒険者をさそう", Category: "adventure", OperationID: "executeCharacterAction", RequiredParams: []string{"room_id"}, ActivityKind: "gvg", WaitExempt: WaitWhisper, LegacyVerb: "さそう"},
	{ID: "gvg_leave", Label: "ギルド戦部屋を離れる", Category: "adventure", OperationID: "executeCharacterAction", RequiredParams: []string{"room_id"}, ActivityKind: "gvg", WaitExempt: WaitActivityPacing, Recovery: true, LegacyVerb: "にげる"},
	// Run commands are mode-neutral; their eligibility comes from the run's owned observation.
	{ID: "run_operation", LegacyVerb: "{operation}", Label: "行動する", Category: "adventure", OperationID: "executeCharacterAction", RequiredParams: []string{"run_id", "version", "command_id", "operation"}, ActivityKind: "adventure", WaitExempt: WaitActivityPacing},
	{ID: "run_chest", LegacyVerb: "しらべる", Label: "宝箱をしらべる", Category: "adventure", OperationID: "executeCharacterAction", RequiredParams: []string{"run_id", "version", "command_id", "box_id"}, ActivityKind: "adventure", WaitExempt: WaitActivityPacing},
	{ID: "run_exit", LegacyVerb: "にげる", Label: "にげる", Category: "adventure", OperationID: "executeCharacterAction", RequiredParams: []string{"run_id", "version", "command_id"}, ActivityKind: "adventure", WaitExempt: WaitActivityPacing, Recovery: true},
	{ID: "run_invite", Label: "冒険者をさそう", Category: "adventure", OperationID: "executeCharacterAction", RequiredParams: []string{"run_id"}, ActivityKind: "adventure", WaitExempt: WaitWhisper, LegacyVerb: "さそう"},
	{ID: "run_recover", Label: "放置された冒険を片付ける", Category: "adventure", OperationID: "executeCharacterAction", RequiredParams: []string{"run_id", "version", "command_id"}, ActivityKind: "adventure", WaitExempt: WaitActivityPacing, Recovery: true},
	{ID: "casino_room_start", LegacyVerb: "かいし", Label: "ゲームを始める", Category: "social", OperationID: "executeCharacterAction", RequiredParams: []string{"room_id"}, ActivityKind: "casino", WaitExempt: WaitActivityPacing},
	{ID: "casino_room_leave", LegacyVerb: "にげる", Label: "カジノ部屋を離れる", Category: "social", OperationID: "executeCharacterAction", RequiredParams: []string{"room_id"}, ActivityKind: "casino", WaitExempt: WaitActivityPacing, Recovery: true},
	{ID: "casino_room_action", LegacyVerb: "{action}", Label: "ゲームの行動を選ぶ", Category: "social", OperationID: "executeCharacterAction", RequiredParams: []string{"room_id", "action"}, ActivityKind: "casino", WaitExempt: WaitActivityPacing},
	// ＠さそう whispers into the casino lobby log with act_time = 0 (_casino.cgi:122-133).
	{ID: "casino_room_invite", Label: "ロビーの人をさそう", Category: "social", OperationID: "executeCharacterAction", RequiredParams: []string{"room_id"}, ActivityKind: "casino", WaitExempt: WaitWhisper, LegacyVerb: "さそう"},
	{ID: "casino_room_kick", LegacyVerb: "きっく", Label: "部屋のメンバーを外す", Category: "social", OperationID: "executeCharacterAction", RequiredParams: []string{"room_id", "target_character_id"}, ActivityKind: "casino", WaitExempt: WaitActivityPacing},
}
