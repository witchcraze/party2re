package dungeon

// RoomObservation is the actor's view of a Dungeon room: the shared header and
// the actor's own ちず. It never exposes hidden traversability or private
// event state.
type RoomObservation struct {
	DungeonID  string `json:"dungeon_id"`
	Round      int    `json:"round"`
	RoundLimit int    `json:"round_limit"`
	Floor      int    `json:"floor"`
	FloorName  string `json:"floor_name"`
	// Map is nil when the saved layout cannot be projected.
	Map *MapView `json:"map"`
	// Chests counts the current treasure's unopened chests.
	Chests int `json:"chests,omitempty"`
	// ChannelTarget is shared by every member, as the legacy party log was.
	ChannelTarget *ChannelTarget `json:"channel_target,omitempty"`
}

// observe projects r for actor. The ちず radius uses the actor's own job and
// carried items (vs_dungeon.cgi:43,116); another member cannot lend it.
func (room mapRoom) observe(r *Run, actor string) any {
	obs := RoomObservation{DungeonID: r.Admission.StageID, Round: r.Round, RoundLimit: r.RoundLimit, Chests: r.Chests}
	d, floor, err := room.s.floor(r)
	if err != nil {
		return obs
	}
	obs.Floor, obs.FloorName = floor.floorNumber(), d.floorName(floor)
	exp := r.exploration()
	if a := r.Actor(actor); a != nil {
		b := mapBonus{scout: isScoutingJob(a.Jobs.JobID), goggles: hasScopeGoggles(a.ItemDefinitionIDs),
			scoutReason: "Scouting Job (" + a.Jobs.JobID + "): " + a.Name, goggleReason: "Item 197 (Scope Goggles): " + a.Name}
		if view, err := projectMap(exp, floor, b); err == nil {
			obs.Map = &view
		}
	}
	if d.disclosure != nil {
		//lint:ignore error-swallow an undecodable map state leaves the shared target undisclosed
		obs.ChannelTarget, _ = d.disclosure(exp)
	}
	return obs
}
