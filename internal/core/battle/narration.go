package battle

// NarrationKind names one legacy narration fact ($com/$npc_com) that a shared
// effect produced. HTTP owns the wording.
type NarrationKind string

// Narration kinds, by the legacy routine that writes them.
const (
	// kougeki, tenshon (_skill.cgi:863–997).
	NarrateCritical       NarrationKind = "critical"
	NarrateFollowUp       NarrationKind = "follow_up"
	NarrateTension        NarrationKind = "tension" // Amount: the new tension percent.
	NarrateTensionMax     NarrationKind = "tension_max"
	NarrateTensionBound   NarrationKind = "tension_bound"
	NarrateDefenseStance  NarrationKind = "defense_stance"
	NarrateConfusionOnset NarrationKind = "confusion_onset"
	// %tmps reactions and the phantom field (_skill.cgi:9464–9573,9661–9714).
	NarrateCover        NarrationKind = "cover" // Actor covers Target.
	NarrateReflect      NarrationKind = "reflect"
	NarrateParry        NarrationKind = "parry"
	NarrateParryFailed  NarrationKind = "parry_failed"
	NarrateAbsorbMP     NarrationKind = "absorb_mp"
	NarrateNullify      NarrationKind = "nullify"
	NarratePhantom      NarrationKind = "phantom"
	NarratePhantomCatch NarrationKind = "phantom_catch"
	NarratePhantomSway  NarrationKind = "phantom_sway"
	// _damage, _item_damage (_skill.cgi:8826–9004,10588–10630).
	NarrateSelfAttack NarrationKind = "self_attack"
	NarrateGuard      NarrationKind = "guard"
	NarrateMiss       NarrationKind = "miss"
	NarrateDispel     NarrationKind = "dispel"
	NarrateDamage     NarrationKind = "damage"
	NarrateItemGlow   NarrationKind = "item_glow"
	NarrateDefeated   NarrationKind = "defeated"
	NarrateStatUp     NarrationKind = "stat_up"   // Amount of Stat, as legacy prints it.
	NarrateStatDown   NarrationKind = "stat_down" // Amount of Stat, as legacy prints it.
	NarrateCounter    NarrationKind = "counter"
	NarrateMeteor     NarrationKind = "meteor"
	NarrateStumble    NarrationKind = "stumble"
	// _death (_skill.cgi:9206–9232).
	NarrateDeathImmune NarrationKind = "death_immune"
	NarrateShieldRaise NarrationKind = "shield_raise"
	NarrateDied        NarrationKind = "died"
	NarrateDodged      NarrationKind = "dodged"
	// defeat up to its rewards (_battle.cgi:28–137).
	NarrateRevived      NarrationKind = "revived"
	NarrateUndying      NarrationKind = "undying"
	NarrateItemShine    NarrationKind = "item_shine"
	NarrateItemEerie    NarrationKind = "item_eerie"
	NarrateCursed       NarrationKind = "cursed"
	NarrateLastStrike   NarrationKind = "last_strike"
	NarrateInheritAnger NarrationKind = "inherit_anger" // Actor inherits Target's anger.
	// Inspection skills (_skill.cgi:1306–1323,1490–1499,6015–6114) and tool 151
	// (_data.cgi:1641–1669). An empty chest has no Item.
	NarrateInspectContent   NarrationKind = "inspect_content"
	NarrateInspectBox       NarrationKind = "inspect_box"       // Tool 151's content, naming Target.
	NarrateInspectScent     NarrationKind = "inspect_scent"     // Amount: wording index 0–7.
	NarrateInspectStats     NarrationKind = "inspect_stats"     // Stats of Target.
	NarrateInspectValue     NarrationKind = "inspect_value"     // Amount: price band 0–5.
	NarrateInspectCharacter NarrationKind = "inspect_character" // Amount: wording index 0–7.
	// The searched name: a member's as Target, else Item.
	NarrateSearchFound   NarrationKind = "search_found"
	NarrateSearchMissing NarrationKind = "search_missing"
)

// InspectedStats are current resources and equipment-free baselines.
type InspectedStats struct {
	HP, MaxHP, MP, MaxMP int
	Base                 BattleBaseStats
}

// Narration is one fact in execution order. Actor and Target are participant
// IDs; Item is an item definition ID; Category qualifies reflect and nullify.
type Narration struct {
	Kind     NarrationKind
	Actor    string
	Target   string
	Amount   int
	Item     string
	Stat     BattleStat
	Category CallbackCategory
	Stats    *InspectedStats
}

// narrate records a fact on this state. Copies may share the backing array,
// including spare capacity, and stay safe because every copy that narrates is
// either discarded before its source narrates again (admission and projection
// copies) or replaces its source (snapshot restore, NPC response work). Live
// headers therefore share one prefix, and an append writes only past the
// writer's length, never into facts a kept state still shows.
func (s *LifetimeState) narrate(n ...Narration) {
	s.narration = append(s.narration, n...)
}

// TakeNarration returns the facts recorded since the last take and clears them.
func (s *LifetimeState) TakeNarration() []Narration {
	n := s.narration
	s.narration = nil
	return n
}
