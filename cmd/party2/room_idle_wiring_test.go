package main

import (
	"context"
	"errors"
	"testing"
	"time"

	valkeygo "github.com/valkey-io/valkey-go"
	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/casino"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil/runhosttest"
)

type idleRooms struct {
	hookWiringFixture
	// members maps each room kind to its only member, keys to the Valkey keys that hold the room.
	members map[string]string
	keys    map[string][]string
	names   map[string]string
	arena   string
	client  valkeygo.Client
}

// openIdleRooms opens one waiting room of each kind through the composed services.
func openIdleRooms(t *testing.T, idle timer.RoomIdle) idleRooms {
	t.Helper()
	client := newIsolatedValkeyClient(t)
	f := idleRooms{client: client, hookWiringFixture: newHookWiringFixture(t, client, func(soc *socServices) { soc.roomIdle = idle }),
		members: map[string]string{}, keys: map[string][]string{},
		names: map[string]string{"party": questName("Idle"), "pvp": questName("Idle"), "gvg": questName("Idle")}}
	ctx := t.Context()
	member := func(kind string) string {
		t.Helper()
		c := createAdditionalTestCharacter(t, f.hookWiringFixture)
		if _, err := f.db.ExecContext(ctx, `UPDATE characters SET money = 10000 WHERE id = ?`, c.ID); err != nil {
			t.Fatal(err)
		}
		f.members[kind] = c.ID
		return c.ID
	}

	actor := member("casino")
	if _, _, err := f.misc.casino.ExchangeGoldToCoins(ctx, actor, 100); err != nil {
		t.Fatal(err)
	}
	table, err := f.misc.casino.CreateRoom(ctx, actor, casino.CreateRoomRequest{Name: "Idle", GameType: casino.GameTypeHighLow, Speed: casino.SpeedNormal, MaxPlayers: 4, Rate: 10})
	if err != nil {
		t.Fatal(err)
	}
	f.keys["casino"] = []string{casino.DefaultRoomKeyPrefix + table.Room.ID, casino.DefaultCharacterKeyPrefix + actor}

	actor = member("party")
	lobby, err := f.cmbt.party.CreateParty(ctx, actor, party.CreatePartyRequest{Name: f.names["party"], StageID: "stage-00", Speed: 18, MaxMembers: 4})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.cmbt.replay.StageLobbyScene(ctx, lobby.Party.ID, runhost.SceneFacts{CommandID: "c", ActorID: actor}); err != nil {
		t.Fatal(err)
	}
	f.keys["party"] = []string{party.DefaultLobbyKeyPrefix + lobby.Party.ID, party.DefaultCharacterKeyPrefix + actor, "party2:party:replay:{" + lobby.Party.ID + "}:scenes"}

	actor = member("pvp")
	arena, err := f.cmbt.pvp.CreateRoom(ctx, actor, pvp.CreateRoomRequest{Name: f.names["pvp"], Bet: 10})
	if err != nil {
		t.Fatal(err)
	}
	f.arena = arena.Room.ID
	f.keys["pvp"] = []string{pvp.DefaultRoomKeyPrefix + f.arena, pvp.DefaultCharacterKeyPrefix + actor}

	actor = member("gvg")
	now := time.Now().UTC()
	g, _, _, err := f.soc.guildRepo.CreateGuild(ctx, guild.Guild{ID: id.New(), Name: "g" + id.New()[:7], LeaderCharacterID: actor, Color: "#33CCFF", CreatedAt: now, UpdatedAt: now},
		guild.Member{CharacterID: actor, Role: guild.RoleLeader, Title: guild.DefaultTitleLeader, JoinedAt: now}, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := f.db.ExecContext(context.Background(), `DELETE FROM guilds WHERE id = ?`, g.ID); err != nil {
			t.Error(err)
		}
	})
	battle, err := f.cmbt.gvg.CreateRoom(ctx, actor, gvg.CreateRoomRequest{Name: f.names["gvg"]})
	if err != nil {
		t.Fatal(err)
	}
	f.keys["gvg"] = []string{gvg.DefaultRoomKeyPrefix + battle.Room.ID, gvg.DefaultCharacterKeyPrefix + actor}
	return f
}

// No stored part of a room expires before a timeout longer than the default safety expiry.
func TestLongRoomIdleOutlivesDefaultExpiry(t *testing.T) {
	const timeout = 5 * time.Hour
	f := openIdleRooms(t, timer.RoomIdle{Timeout: timeout})
	for kind, keys := range f.keys {
		for _, key := range keys {
			ms, err := f.client.Do(t.Context(), f.client.B().Pttl().Key(key).Build()).AsInt64()
			if ttl := time.Duration(ms) * time.Millisecond; err != nil || ttl < timeout-time.Minute {
				t.Errorf("%s: %s lives %v, %v; want at least the timeout", kind, key, ttl, err)
			}
		}
	}
}

// Every kind of room is cleaned up after a short timeout, and its member then
// sleeps for the configured period from the last save.
func TestShortRoomIdleProductionWiring(t *testing.T) {
	const sleep = 5 * time.Hour
	f := openIdleRooms(t, timer.RoomIdle{Timeout: time.Second, Sleep: sleep})
	ctx := t.Context()
	time.Sleep(2100 * time.Millisecond) // Casino and GvG index whole seconds.

	if err := errors.Join(f.misc.casino.PurgeIdleRooms(ctx), f.cmbt.party.SweepIdle(ctx), f.cmbt.gvg.SweepIdle(ctx)); err != nil {
		t.Fatal(err)
	}
	// The PvP sweep reads the shared database, so time out only this test's room.
	if err := f.cmbt.pvp.RenewRoom(ctx, f.arena, f.members["pvp"], runhosttest.Idle{}.PublishRow); !errors.Is(err, pvp.ErrRoomNotFound) {
		t.Fatalf("renewed an idle arena: %v", err)
	}
	for kind, actor := range f.members {
		left, err := f.soc.timer.GetRemainingLock(ctx, timer.CategorySleep, actor)
		if err != nil || left <= sleep-time.Minute || left > sleep {
			t.Errorf("%s member sleeps %v, %v; want about %v", kind, left, err, sleep)
		}
	}
	for kind, name := range f.names {
		c := createAdditionalTestCharacter(t, f.hookWiringFixture)
		if _, err := f.cmbt.party.CreateParty(ctx, c.ID, party.CreatePartyRequest{Name: name, StageID: "stage-00", Speed: 18, MaxMembers: 4}); err != nil {
			t.Errorf("%s name after its idle cleanup: %v", kind, err)
		}
	}
}

func TestRunIdleAndSpeedProductionWiring(t *testing.T) {
	const pace, timeout = 40 * time.Second, 3 * time.Hour
	f := newHookWiringFixture(t, newIsolatedValkeyClient(t), func(soc *socServices) {
		soc.roomIdle.Timeout, soc.battleSpeeds = timeout, map[int]time.Duration{3: pace}
	})
	ctx := t.Context()
	run, err := f.cmbt.normal.Enroll(ctx, f.char.PlayerID, "start", runhost.Admission{ActorID: f.char.ID, Name: questName("Pace"), StageID: adventure.StarterAdventure, Mode: "normal", Speed: 3})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := f.db.ExecContext(context.Background(), `DELETE FROM runs WHERE run_id = ?`, run.Command.RunID); err != nil {
			t.Error(err)
		}
	})
	if _, err := f.cmbt.normal.Command(ctx, runhost.Command{PlayerID: f.char.PlayerID, ActorID: f.char.ID, RunID: run.Command.RunID, ID: "advance", Version: run.Version, Action: "advance"}); err != nil {
		t.Fatal(err)
	}
	obs, err := f.cmbt.normal.ObserveRun(ctx, f.char.PlayerID, f.char.ID)
	if err != nil {
		t.Fatal(err)
	}
	if obs.IdleAt.Sub(obs.LastActivity) != timeout || obs.ReadyAt.Sub(obs.LastActivity) != pace {
		t.Fatalf("idle at %v, ready at %v after activity at %v", obs.IdleAt, obs.ReadyAt, obs.LastActivity)
	}
}
