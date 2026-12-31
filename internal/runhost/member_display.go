package runhost

import (
	"slices"
	"strings"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// ObservedActor holds combat facts in member order for the viewer's projection.
type ObservedActor struct {
	ID, Name, TeamID, Face string
	HP, MaxHP, MP, MaxMP   int
	// Icon is the asset ID of the present form, or of the fallen at 0 HP (_battle.cgi:440).
	Icon                     string
	NPC, Enemy, Leader, Boss bool
	// Curse is what is left of a curse, 0 to 3 (_skill.cgi:8902–8917).
	Curse int
	ObservedState
	Header ObservedHeader
}

// ObservedState is what stands above a member's HP (_battle.cgi:428–435):
// states, or else a tension other than 1.
type ObservedState struct {
	Status        string
	Temporary     corebattle.TemporaryEffect
	Extended      corebattle.ExtendedEffect
	ExtendedTurns int
	Tension       float64
}

// ObservedHeader is what only the member's own battle header shows besides
// HP and MP (_battle.cgi:386–404).
type ObservedHeader struct {
	CMP, MaxCMP, Attack, Defense, Agility int
	// CMPTurns counts down to the next CMP recovery, shown with item238 only.
	CMPTurns *int
	GemIDs   []string
}

// ObservedField is the room's field as the header names it. A default field
// has no turns, and the anti-field is shown beside it.
type ObservedField struct {
	ID               string
	Turns, AntiTurns int
}

// ObserveActor identifies non-player members even when a summon inherits a player's combat flag.
func ObserveActor(a corebattle.LifetimeActor) ObservedActor {
	member := ObservedActor{ID: a.ID, Name: a.Name, TeamID: a.TeamID, Face: a.Face, HP: a.HP, MaxHP: a.MaxHP,
		MP: a.MP, MaxMP: a.MaxMP, NPC: a.NPC || a.RosterIdentity != "" || strings.HasPrefix(a.Name, "@"), Icon: a.Icon, Boss: a.Boss, Curse: a.Curse, Header: observeHeader(&a)}
	if a.HP <= 0 {
		member.Icon, member.Curse = corebattle.FallenAppearance, 0
	}
	if a.Status != "" || a.Temporary != "" || a.Extended != "" {
		member.ObservedState = ObservedState{Status: string(a.Status), Temporary: a.Temporary, Extended: a.Extended, ExtendedTurns: a.ExtendedTurns}
	} else if a.Tension != 1 {
		member.Tension = a.Tension
	}
	return member
}

// observeHeader reads a member's own header.
func observeHeader(a *corebattle.LifetimeActor) ObservedHeader {
	h := ObservedHeader{CMP: a.CMP, MaxCMP: a.MaxCMP, Attack: a.Attack, Defense: a.Defense, Agility: a.Agility}
	if slices.Contains(a.ItemDefinitionIDs, "item-238") {
		h.CMPTurns = new(a.CMPNeedCharge - a.CMPCharge + 1)
	}
	if a.Custom != nil {
		h.GemIDs = slices.DeleteFunc(slices.Clone(a.Custom.Gems[:]), func(id string) bool { return id == "" })
	}
	return h
}

// MemberHP is the roster display shared by live and recorded scenes (_battle.cgi:421–426).
// A false visibility result drops the row and leaves command targeting to the run.
func (a ObservedActor) MemberHP(allied bool) (hp, maxHP *int, percent int, visible bool) {
	if a.HP <= 0 && (!allied || a.NPC) {
		return nil, nil, 0, false
	}
	if a.HP <= 999 {
		hp = new(a.HP)
	}
	if a.MaxHP <= 999 {
		maxHP = new(a.MaxHP)
	}
	if a.MaxHP > 0 {
		percent = a.HP * 100 / a.MaxHP
	}
	return hp, maxHP, percent, true
}

func observedField(f corebattle.LifetimeFields) ObservedField {
	return ObservedField{ID: f.Current(), Turns: f.Turns, AntiTurns: f.AntiTurns}
}
