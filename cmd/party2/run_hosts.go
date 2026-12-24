package main

import "github.com/witchcraze/party2re/internal/runhost"

// runHosts routes the mode-neutral run commands and observations to every
// run kind connected to the Gateway.
func (c *cmbtServices) runHosts() runhost.Hosts {
	return runhost.Hosts{c.normal, c.pvpRuns, c.gvgRuns, c.challenge, c.boss, c.dungeon}
}

// spectatedRooms lists ＠けんがく's rooms. A started room's run supersedes its
// waiting room, so the runs come first.
func (c *cmbtServices) spectatedRooms() runhost.SpectatedRooms {
	var rooms runhost.SpectatedRooms
	for _, host := range c.runHosts() {
		rooms = append(rooms, host)
	}
	return append(rooms, runhost.WaitingRooms(c.party.WaitingRoom), runhost.WaitingRooms(c.pvp.WaitingRoom), runhost.WaitingRooms(c.gvg.WaitingRoom))
}
