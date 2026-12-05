package gvg_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/valkey-io/valkey-go"
	"github.com/witchcraze/party2re/internal/gvg"
)

// mappingFault fails one character's reverse-mapping deletion once.
type mappingFault struct {
	gvg.RoomRepository
	failFor string
}

func (m *mappingFault) DeleteCharacterRoom(ctx context.Context, characterID, roomID string) error {
	if characterID == m.failFor {
		m.failFor = ""
		return errors.New("mapping store down")
	}
	return m.RoomRepository.DeleteCharacterRoom(ctx, characterID, roomID)
}

// A recruiting room saved before guild.cgi was kept has no guild_colors. Its
// first かいし starts with each color's guild taken from its listed members,
// and the handoff releases the room and every mapping.
func TestRunStartsALobbySavedWithoutGuildColors(t *testing.T) {
	addr := os.Getenv("PARTY2_VALKEY_ADDR")
	if addr == "" {
		t.Skip("PARTY2_VALKEY_ADDR is required")
	}
	f := newMatchFixture(t, 1, 0, 1, 1)
	ctx := context.Background()
	client, err := valkey.NewClient(valkey.ClientOption{InitAddress: []string{addr}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)
	rooms, err := gvg.NewValkeyRoomRepository(client)
	if err != nil {
		t.Fatal(err)
	}
	d, err := f.rooms.GetRoom(ctx, f.roomID)
	if err != nil {
		t.Fatal(err)
	}
	// RoomDetail's JSON is the stored format before guild_colors was added.
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Do(ctx, client.B().Set().Key(gvg.DefaultRoomKeyPrefix+f.roomID).Value(string(raw)).ExSeconds(60).Build()).Error(); err != nil {
		t.Fatal(err)
	}
	for _, m := range d.Members {
		if err := rooms.SetCharacterRoom(ctx, m.CharacterID, f.roomID); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		ctx := context.Background()
		if err := rooms.DeleteRoom(ctx, f.roomID); err != nil {
			t.Error(err)
		}
		for _, m := range d.Members {
			if err := rooms.DeleteCharacterRoom(ctx, m.CharacterID, f.roomID); err != nil {
				t.Error(err)
			}
		}
	})
	if stored, err := rooms.GetRoom(ctx, f.roomID); err != nil || stored.Room.GuildColors != nil {
		t.Fatal("seeded room is not in the old format", stored.Room.GuildColors, err)
	}
	lobby, err := gvg.NewService(rooms, f.gvgDB, f.guilds, f.chars, gvg.WithExitClaimRepository(f.gvgDB))
	if err != nil {
		t.Fatal(err)
	}
	cfg := f.cfg
	cfg.Lobby = lobby
	svc, err := gvg.NewRunService(cfg)
	if err != nil {
		t.Fatal(err)
	}
	a := f.actors[0]
	entry, err := svc.EnterParty(ctx, a.PlayerID, a.ID, f.roomID)
	if err != nil {
		t.Fatal(err)
	}
	r := f.run(t, entry.Command.RunID)
	for team, color := range f.colors {
		if got := r.Guilds[color].ID; got != f.guildIDs[team] {
			t.Fatalf("color %s pays guild %s, want %s", color, got, f.guildIDs[team])
		}
	}
	if len(r.Roster) != 3 {
		t.Fatal("handoff roster", r.Roster)
	}
	if _, err := rooms.GetRoom(ctx, f.roomID); !errors.Is(err, gvg.ErrRoomNotFound) {
		t.Fatal("handed-off room survived", err)
	}
	for _, m := range d.Members {
		if _, err := rooms.GetCharacterRoom(ctx, m.CharacterID); !errors.Is(err, gvg.ErrRoomNotFound) {
			t.Fatal("handed-off mapping survived", m.CharacterID, err)
		}
	}
}

// The handoff's publication deleted the room body but failed at a member's
// mapping, leaving later members' mappings too. That member's next lobby write
// finishes the publication from the committed admission, with no leader
// replay, and keeps a newer mapping.
func TestRunFinishesAHandoffInterruptedAtAMapping(t *testing.T) {
	f := newMatchFixture(t, 1, 0, 1, 1, 0)
	ctx := context.Background()
	b, c, d := f.actors[1].ID, f.actors[2].ID, f.actors[3].ID
	fault := &mappingFault{RoomRepository: f.rooms, failFor: b}
	f.hooks.RoomRepository = fault
	before, err := f.chars.FindByID(ctx, b)
	if err != nil {
		t.Fatal(err)
	}
	entry, err := f.start(0)
	if err == nil {
		t.Fatal("publication did not fail")
	}
	if _, err := f.rooms.GetRoom(ctx, f.roomID); !errors.Is(err, gvg.ErrRoomNotFound) {
		t.Fatal("room body survived", err)
	}
	// c's mapping now names another room, as a newer write would leave it.
	if err := f.rooms.SetCharacterRoom(ctx, c, "newer-room"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.lobby.LeaveRoom(ctx, b, f.roomID); !errors.Is(err, gvg.ErrRoomNotFound) {
		t.Fatal("recovery reported", err)
	}
	for _, id := range []string{b, d} {
		if _, err := f.rooms.GetCharacterRoom(ctx, id); !errors.Is(err, gvg.ErrRoomNotFound) {
			t.Fatal("stale mapping survived", id, err)
		}
	}
	if mapped, err := f.rooms.GetCharacterRoom(ctx, c); err != nil || mapped != "newer-room" {
		t.Fatal("newer mapping lost", mapped, err)
	}
	after, err := f.chars.FindByID(ctx, b)
	if err != nil || after.Tired != before.Tired {
		t.Fatal("recovery settled a lobby exit", after.Tired, err)
	}
	var admissions, receipts int
	if err := f.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM runs WHERE run_id = ?`, entry.Command.RunID).Scan(&admissions); err != nil {
		t.Fatal(err)
	}
	if err := f.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM run_receipts WHERE run_id = ?`, entry.Command.RunID).Scan(&receipts); err != nil {
		t.Fatal(err)
	}
	if admissions != 1 || receipts != 1 || len(f.run(t, entry.Command.RunID).Roster) != 4 {
		t.Fatal("admission or receipt duplicated", admissions, receipts)
	}
}
