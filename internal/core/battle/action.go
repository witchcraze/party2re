package battle

// Target scopes for battle actions and skills.
const (
	TargetScopeSingleEnemy = "single_enemy"
	TargetScopeAllEnemies  = "all_enemies"
	TargetScopeSingleAlly  = "single_ally"
	TargetScopeAllAllies   = "all_allies"
	TargetScopeSelf        = "self"
)

// Action kinds supported by the battle engine.
const (
	ActionKindAttack = "attack"
	ActionKindHeal   = "heal"
)

// StatusEffect represents a status ailment affliction during combat resolution.
type StatusEffect string

// Active statuses, including seals in target.go, also serve as string symbols
// in CallbackPayload and Narration, so their constants stay untyped.
const (
	StatusParalyze       = "paralyze"        // 麻痺: 行動不能
	StatusSleep          = "sleep"           // 眠り: 行動不能
	StatusPoison         = "poison"          // 毒: ポストアクションDOT
	StatusDofuu          = "dofuu"           // 動封: 行動不能 (100% action skip, 即座に解除)
	StatusKinju          = "kinju"           // 禁呪: 25%確率で自傷10%＆行動不能
	StatusSabaku         = "sabaku"          // 鎖縛: 25%確率で行動不能, 50%確率で自然治癒, テンション/バフ無効
	StatusConfusion      = "confusion"       // 混乱: 行動対象が全参加者からランダム, 20%自然治癒
	StatusDeadlyPoison   = "deadly_poison"   // 猛毒: 10%最大HPダメージ, 自然治癒なし
	StatusVirulentPoison = "virulent_poison" // 劇毒: 味方行動時および行動直後に10%最大HPダメージ, 自然治癒なし
)

// These labels occupy the status slot without a dedicated handler.
const (
	StatusExplosion StatusEffect = "大爆発"
	StatusFullSeal  StatusEffect = "全封"
)

func (s StatusEffect) Valid() bool {
	switch s {
	case "", StatusParalyze, StatusSleep, StatusPoison, StatusDofuu, StatusKinju, StatusSabaku,
		StatusConfusion, StatusDeadlyPoison, StatusVirulentPoison, StatusPhysicalSeal,
		StatusMagicSeal, StatusDanceSeal, StatusCapture, StatusExplosion, StatusFullSeal:
		return true
	}
	return false
}

func (s *StatusEffect) UnmarshalText(text []byte) error {
	e := StatusEffect(text)
	if !e.Valid() {
		return ErrUnsupportedEffect
	}
	*s = e
	return nil
}
