package runhost

import (
	"strings"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// ObserveActor identifies non-player members even when a summon inherits a player's combat flag.
func ObserveActor(a corebattle.LifetimeActor) ObservedActor {
	return ObservedActor{ID: a.ID, Name: a.Name, TeamID: a.TeamID, Face: a.Face, HP: a.HP, MaxHP: a.MaxHP,
		MP: new(a.MP), MaxMP: new(a.MaxMP), NPC: a.NPC || a.RosterIdentity != "" || strings.HasPrefix(a.Name, "@")}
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
