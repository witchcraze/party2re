package dungeon

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestGridFloor_DerivesGeometryAndRejectsRaggedGrid(t *testing.T) {
	f := gridFloor(Floor{FloorNumber: 2}, []string{"010", "0S0"})
	if f.Width != 3 || f.Height != 2 || f.StartX != 1 || f.StartY != 1 || f.FloorNumber != 2 {
		t.Fatalf("floor %+v", f)
	}
	for _, rows := range [][]string{nil, {"000", "00"}} {
		func() {
			defer func() {
				if recover() == nil {
					t.Fatalf("grid %q accepted", rows)
				}
			}()
			gridFloor(Floor{}, rows)
		}()
	}
}

func TestFloor_FloorNumberDefaultAndOverride(t *testing.T) {
	for _, tc := range []struct {
		in   int
		want int
	}{
		{0, 1},
		{-1, 1},
		{1, 1},
		{2, 2},
		{4, 4},
	} {
		if got := (Floor{FloorNumber: tc.in}).floorNumber(); got != tc.want {
			t.Fatalf("Floor{FloorNumber: %d}.floorNumber() = %d, want %d", tc.in, got, tc.want)
		}
	}
}

func TestDungeon_FloorNameFallback(t *testing.T) {
	d := Dungeon{Name: "元の迷宮", RoundLimit: 25}
	if got := d.floorName(Floor{}); got != "元の迷宮" {
		t.Fatalf("default floor name = %q, want 元の迷宮", got)
	}
	if got := d.floorName(Floor{Name: "秘密の部屋"}); got != "秘密の部屋" {
		t.Fatalf("override floor name = %q, want 秘密の部屋", got)
	}
	if name, limit := d.InitialFloorHeader(); name != "元の迷宮" || limit != 25 {
		t.Fatalf("empty Variants header = (%q, %d), want (元の迷宮, 25)", name, limit)
	}
	for _, tc := range []struct {
		id    string
		name  string
		limit int
	}{
		{NativeMap0ID, "地下迷路", 20},
		{NativeMap2ID, "落穴の塔１階", 30},
		{NativeMap10ID, "封刃の魔塔１階", 30},
	} {
		var found *Dungeon
		for _, m := range DefaultDungeonCatalog() {
			if m.ID == tc.id {
				found = &m
				break
			}
		}
		if found == nil {
			t.Fatalf("missing %s in DefaultDungeonCatalog", tc.id)
		}
		if name, limit := found.InitialFloorHeader(); name != tc.name || limit != tc.limit {
			t.Fatalf("%s InitialFloorHeader() = (%q, %d), want (%q, %d)", tc.id, name, limit, tc.name, tc.limit)
		}
	}
}

func TestMapStateCodec(t *testing.T) {
	type sampleState struct {
		Count int    `json:"count,omitempty"`
		Flag  bool   `json:"flag,omitempty"`
		Name  string `json:"name,omitempty"`
	}

	got, err := decodeMapState[sampleState](nil, "map13")
	if err != nil || got != (sampleState{}) {
		t.Fatalf("empty decode = (%+v, %v), want zero value", got, err)
	}

	raw := encodeMapState(sampleState{Count: 2, Flag: true})
	if string(raw) != `{"count":2,"flag":true}` {
		t.Fatalf("encoded = %s, want omitempty JSON", raw)
	}

	got, err = decodeMapState[sampleState](raw, "map13")
	if err != nil || got != (sampleState{Count: 2, Flag: true}) {
		t.Fatalf("round-trip decode = (%+v, %v)", got, err)
	}

	got, err = decodeMapState[sampleState](json.RawMessage(`{"count":"bad"}`), "map14 route")
	if err == nil || !strings.HasPrefix(err.Error(), "dungeon: map14 route state: ") || got != (sampleState{}) {
		t.Fatalf("invalid decode = (%+v, %v), want prefixed error and zero value", got, err)
	}

	defer func() {
		if recover() == nil {
			t.Fatal("encodeMapState did not panic on unmarshalable value")
		}
	}()
	encodeMapState(func() {})
}
