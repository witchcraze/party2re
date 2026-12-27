package playercontext

var casinoCatalog = []ActionDefinition{
	{ID: "casino_exchange", LegacyVerb: "りょうがえ", Label: "コインに両替する", Category: "entertainment", OperationID: "executeCharacterAction", RequiredParams: []string{"coins"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	{ID: "casino_prize_exchange", LegacyVerb: "こうかん", Label: "賞品を交換する", Category: "entertainment", OperationID: "executeCharacterAction", RequiredParams: []string{"cost_coins", "count"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck},
	// The row names the game, which the form submits as its command (casino.cgi:221-262).
	{ID: "casino_room_create", LegacyVerb: "{game_type}", Label: "カジノ部屋を作る", Category: "social", OperationID: "executeCharacterAction", RequiredParams: []string{"name", "game_type", "speed", "max_players", "rate", "allow_spectators"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck, LeavesPlace: true},
	{ID: "casino_room_join", LegacyVerb: "さんか", Label: "部屋に参加する", Category: "social", OperationID: "executeCharacterAction", RequiredParams: []string{"room_id"}, RequiredGates: GateFatigueCheck | GateSleepCheck | GateCooldownCheck | GateLocationCheck, LeavesPlace: true},
	{ID: "casino_room_spectate", LegacyVerb: "けんがく", Label: "部屋を観戦する", Category: "social", OperationID: "executeCharacterAction", RequiredParams: []string{"room_id"}, RequiredGates: GateSleepCheck | GateCooldownCheck | GateLocationCheck, LeavesPlace: true},
}
