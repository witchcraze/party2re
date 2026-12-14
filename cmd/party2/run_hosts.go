package main

import "github.com/witchcraze/party2re/internal/runhost"

// runHosts routes the mode-neutral run commands and observations to every
// run kind connected to the Gateway.
func (c *cmbtServices) runHosts() runhost.Hosts {
	var hosts runhost.Hosts
	if c.normal != nil {
		hosts = append(hosts, c.normal)
	}
	if c.pvpRuns != nil {
		hosts = append(hosts, c.pvpRuns)
	}
	if c.gvgRuns != nil {
		hosts = append(hosts, c.gvgRuns)
	}
	if c.challenge != nil {
		hosts = append(hosts, c.challenge)
	}
	if c.boss != nil {
		hosts = append(hosts, c.boss)
	}
	if c.dungeon != nil {
		hosts = append(hosts, c.dungeon)
	}
	return hosts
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
