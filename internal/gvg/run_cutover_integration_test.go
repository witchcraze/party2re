package gvg_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/valkey-io/valkey-go"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/testutil/valkeytest"
)

// mappingDeleteFault fails one mapping deletion, the Lua call on that
// character's key, once.
type mappingDeleteFault struct {
	valkey.Client
	key   atomic.Pointer[string]
	fired atomic.Bool
}

func (c *mappingDeleteFault) Do(ctx context.Context, cmd valkey.Completed) valkey.ValkeyResult {
	args := cmd.Commands()
	if key := c.key.Load(); key != nil && (args[0] == "EVALSHA" || args[0] == "EVAL") && slices.Contains(args, *key) && c.fired.CompareAndSwap(false, true) {
		return valkeytest.MakeErrorResult(errors.New("mapping store down"))
	}
	return c.Client.Do(ctx, cmd)
}

func mapCharacter(t *testing.T, client valkey.Client, characterID, roomID string) {
	t.Helper()
	if err := client.Do(t.Context(), client.B().Set().Key(gvg.DefaultCharacterKeyPrefix+characterID).Value(roomID).Ex(gvg.DefaultLobbyTTL).Build()).Error(); err != nil {
		t.Fatal(err)
	}
}

// A recruiting room saved without guild colors or battle rows still starts
// from the listed members and releases the room and every mapping.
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
		mapCharacter(t, client, m.CharacterID, f.roomID)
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
	lobby, err := gvg.NewService(rooms, f.guilds, f.chars, gvg.WithExitClaimRepository(f.gvgDB))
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
	changed := a
	changed.Level, changed.JobLevel = 23, 3
	if err := f.chars.Update(ctx, changed); err != nil {
		t.Fatal(err)
	}
	entry, err := svc.EnterParty(ctx, a.PlayerID, a.ID, f.roomID)
	if err != nil {
		t.Fatal(err)
	}
	r := f.run(t, entry.Command.RunID)
	if got := r.Actor(a.ID).ExperienceReward; got != 26 {
		t.Fatalf("legacy lobby row EXP = %d, want 26", got)
	}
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

// With real MariaDB and Valkey, the handoff's publication deleted the room
// body but failed at a member's mapping, leaving later members' mappings too.
// That member's next lobby write finishes the publication from the committed
// admission, with no leader replay, settles no exit and keeps a newer mapping.
func TestRunFinishesAHandoffInterruptedAtAMapping(t *testing.T) {
	addr := os.Getenv("PARTY2_VALKEY_ADDR")
	if addr == "" {
		t.Skip("PARTY2_VALKEY_ADDR is required")
	}
	f := newMatchFixture(t, 1, 0, 1, 1, 0)
	ctx := context.Background()
	base, err := valkey.NewClient(valkey.ClientOption{InitAddress: []string{addr}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(base.Close)
	client := &mappingDeleteFault{Client: base}
	rooms, err := gvg.NewValkeyRoomRepository(client)
	if err != nil {
		t.Fatal(err)
	}
	settler, ok := f.cfg.Settler.(gvg.PostBattleSettler)
	if !ok {
		t.Fatal("fixture settler settles no lobby exit")
	}
	builder, ok := f.cfg.Builder.(gvg.ParticipantBuilder)
	if !ok {
		t.Fatal("fixture builder cannot capture lobby rows")
	}
	lobby, err := gvg.NewService(rooms, f.guilds, f.chars,
		gvg.WithTransactionProvider(database.NewTransactionProvider(f.db)), gvg.WithExitClaimRepository(f.gvgDB),
		gvg.WithPostBattleSettler(settler), gvg.WithParticipantBuilder(builder))
	if err != nil {
		t.Fatal(err)
	}
	room, err := lobby.CreateRoom(ctx, f.actors[0].ID, gvg.CreateRoomRequest{Name: "clanwar", Speed: 3, TargetWins: 1})
	if err != nil {
		t.Fatal(err)
	}
	roomID := room.Room.ID
	database.RegisterRunCleanup(t, f.db, f.svc.ID("party:"+roomID))
	t.Cleanup(func() {
		ctx := context.Background()
		if err := rooms.DeleteRoom(ctx, roomID); err != nil {
			t.Error(err)
		}
		for _, c := range f.actors {
			for _, mapped := range []string{roomID, "newer-room"} {
				if err := rooms.DeleteCharacterRoom(ctx, c.ID, mapped); err != nil {
					t.Error(err)
				}
			}
		}
	})
	for _, c := range f.actors[1:] {
		if _, err := lobby.JoinRoom(ctx, c.ID, roomID, ""); err != nil {
			t.Fatal(err)
		}
	}
	cfg := f.cfg
	cfg.Lobby = lobby
	svc, err := gvg.NewRunService(cfg)
	if err != nil {
		t.Fatal(err)
	}
	b, c, d := f.actors[1].ID, f.actors[2].ID, f.actors[3].ID
	before, err := f.chars.FindByID(ctx, b)
	if err != nil {
		t.Fatal(err)
	}
	failed := gvg.DefaultCharacterKeyPrefix + b
	client.key.Store(&failed)
	a := f.actors[0]
	changed := a
	changed.Level += 5
	if err := f.chars.Update(ctx, changed); err != nil {
		t.Fatal(err)
	}
	entry, err := svc.EnterParty(ctx, a.PlayerID, a.ID, roomID)
	if err == nil || !client.fired.Load() {
		t.Fatal("publication did not fail at the mapping", err)
	}
	wantEXP, _ := a.BattleRowRewards()
	if got := f.run(t, entry.Command.RunID).Actor(a.ID).ExperienceReward; got != wantEXP {
		t.Fatalf("creator's frozen EXP = %d, want %d", got, wantEXP)
	}
	if _, err := rooms.GetRoom(ctx, roomID); !errors.Is(err, gvg.ErrRoomNotFound) {
		t.Fatal("room body survived", err)
	}
	for _, id := range []string{b, d} {
		if mapped, err := rooms.GetCharacterRoom(ctx, id); err != nil || mapped != roomID {
			t.Fatal("interrupted publication left no stale mapping", id, mapped, err)
		}
	}
	// c's mapping now names another room, as a newer write would leave it.
	mapCharacter(t, base, c, "newer-room")
	if _, err := lobby.LeaveRoom(ctx, b, roomID); !errors.Is(err, gvg.ErrRoomNotFound) {
		t.Fatal("recovery reported", err)
	}
	for _, id := range []string{b, d} {
		if _, err := rooms.GetCharacterRoom(ctx, id); !errors.Is(err, gvg.ErrRoomNotFound) {
			t.Fatal("stale mapping survived", id, err)
		}
	}
	if mapped, err := rooms.GetCharacterRoom(ctx, c); err != nil || mapped != "newer-room" {
		t.Fatal("newer mapping lost", mapped, err)
	}
	after, err := f.chars.FindByID(ctx, b)
	if err != nil || after.Tired != before.Tired {
		t.Fatal("recovery settled a lobby exit", after.Tired, err)
	}
	var admissions, receipts, claims int
	if err := f.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM runs WHERE run_id = ?`, entry.Command.RunID).Scan(&admissions); err != nil {
		t.Fatal(err)
	}
	if err := f.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM run_receipts WHERE run_id = ?`, entry.Command.RunID).Scan(&receipts); err != nil {
		t.Fatal(err)
	}
	if err := f.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM gvg_exit_claims WHERE room_id = ?`, roomID).Scan(&claims); err != nil {
		t.Fatal(err)
	}
	if admissions != 1 || receipts != 1 || claims != 0 || len(f.run(t, entry.Command.RunID).Roster) != 4 {
		t.Fatal("admission, receipt or exit claim count", admissions, receipts, claims)
	}
}
