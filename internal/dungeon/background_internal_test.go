package dungeon

import "testing"

func TestFloorBackgrounds(t *testing.T) {
	for _, tc := range []struct {
		dungeon Dungeon
		variant int
		state   string
		want    string
	}{
		{nativeMap0(), 1, "", "bg_map0"},
		{nativeMap16(), 1, `{"kinds":["k"]}`, "bg_map16"},
		{nativeMap16(), 2, "", "bg_map16"},
		{nativeMap16(), 2, `{"kinds":["n","k"]}`, "bg_map16_sapphire"},
		{nativeMap16(), 3, `{"kinds":["i"]}`, "bg_map16_gibeon"},
		{nativeMap16(), 4, `{"kinds":["i"]}`, "bg_map16"},
		{nativeMap17(), 1, "", "bg_map17"},
		{nativeMap17(), 3, "", "bg_map17_under"},
		{nativeMap17(), 5, "", "bg_map17"},
	} {
		r := &Run{MapState: []byte(tc.state), MapVariant: tc.variant}
		r.Admission.StageID = tc.dungeon.ID
		room := mapRoom{s: &RunService{dungeons: map[string]Dungeon{tc.dungeon.ID: tc.dungeon}}}
		if got := room.observe(r, "").(RoomObservation).Background; got != tc.want {
			t.Errorf("%s floor %d with %s: %q, want %q", tc.dungeon.ID, tc.variant, tc.state, got, tc.want)
		}
	}
}
