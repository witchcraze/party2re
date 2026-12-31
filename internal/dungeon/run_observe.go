package dungeon

// ChannelTarget is the channel combination the altar last disclosed (map13).
type ChannelTarget struct {
	Channels      []string `json:"channels"`
	RerolledSince bool     `json:"rerolled_since"`
}

// RoomObservation is the actor's view of a Dungeon room: the shared header and
// the actor's own ちず. It never exposes hidden traversability or private
// event state.
type RoomObservation struct {
	DungeonID  string `json:"dungeon_id"`
	Round      int    `json:"round"`
	RoundLimit int    `json:"round_limit"`
	Floor      int    `json:"floor"`
	FloorName  string `json:"floor_name"`
	// Background is an asset ID.
	Background string `json:"-"`
	// Map is nil when the saved layout cannot be projected.
	Map *MapView `json:"map"`
	// ChannelTarget is shared by every member, as the legacy party log was.
	ChannelTarget *ChannelTarget `json:"channel_target,omitempty"`
}

// observe projects r for actor. The ちず radius uses the actor's own job and
// carried items (vs_dungeon.cgi:43,116); another member cannot lend it. A
// spectator, who read each mover's ちず in the log, gets the unwidened one.
func (room mapRoom) observe(r *Run, actor string) any {
	obs := RoomObservation{DungeonID: r.Admission.StageID, Round: r.Round, RoundLimit: r.RoundLimit}
	d, floor, err := room.s.floor(r)
	obs.Background = d.Background()
	if err != nil {
		return obs
	}
	if floor.background != nil {
		if id, err := floor.background(r); err == nil && id != "" {
			obs.Background = id
		}
	}
	obs.Floor, obs.FloorName = floor.floorNumber(), d.floorName(floor)
	var b mapBonus
	if a := r.Actor(actor); a != nil {
		b = mapBonus{scout: isScoutingJob(a.Jobs.JobID), goggles: hasScopeGoggles(a.ItemDefinitionIDs),
			scoutReason: "Scouting Job (" + a.Jobs.JobID + "): " + a.Name, goggleReason: "Item 197 (Scope Goggles): " + a.Name}
	}
	if view, err := projectMap(r, floor, b); err == nil {
		obs.Map = &view
	}
	if d.disclosure != nil {
		//lint:ignore error-swallow an undecodable map state leaves the shared target undisclosed
		obs.ChannelTarget, _ = d.disclosure(r)
	}
	return obs
}
