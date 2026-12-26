package gvg_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/valkey-io/valkey-go"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/gvgtest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
	"github.com/witchcraze/party2re/internal/testutil/valkeytest"
)

type admissionFaultClient struct {
	valkey.Client
	mappingKey    string
	rejectRoomKey string
	rejectMulti   bool
	loseAck       bool
	fired         bool
}

func (c *admissionFaultClient) Dedicated(fn func(valkey.DedicatedClient) error) error {
	return c.Client.Dedicated(func(client valkey.DedicatedClient) error {
		return fn(admissionFaultConnection{DedicatedClient: client, fault: c})
	})
}

type admissionFaultConnection struct {
	valkey.DedicatedClient
	fault *admissionFaultClient
}

func (c admissionFaultConnection) Do(ctx context.Context, cmd valkey.Completed) valkey.ValkeyResult {
	if cmd.Commands()[0] == "MULTI" && c.fault.rejectMulti && !c.fault.fired {
		c.fault.fired = true
		return valkeytest.MakeErrorResult(errors.New("MULTI rejected"))
	}
	return c.DedicatedClient.Do(ctx, cmd)
}

func (c admissionFaultConnection) DoMulti(ctx context.Context, commands ...valkey.Completed) []valkey.ValkeyResult {
	for i, cmd := range commands {
		args := cmd.Commands()
		if args[0] == "SET" && args[1] == c.fault.rejectRoomKey {
			// The command queues successfully and Valkey rejects the invalid expiry at EXEC.
			commands[i] = c.B().Set().Key(args[1]).Value(args[2]).Xx().PxMilliseconds(0).Build()
			break
		}
		if args[0] != "EVAL" || !slices.Contains(args, c.fault.mappingKey) || c.fault.fired {
			continue
		}
		c.fault.fired = true
		if !c.fault.loseAck {
			// Reject the publication while queueing so Valkey must abort EXEC.
			commands[i] = c.B().Arbitrary("EVAL").Build()
		}
		results := c.DedicatedClient.DoMulti(ctx, commands...)
		if c.fault.loseAck && results[len(results)-1].Error() == nil {
			results[len(results)-1] = valkeytest.MakeErrorResult(io.ErrUnexpectedEOF)
		}
		return results
	}
	return c.DedicatedClient.DoMulti(ctx, commands...)
}

func TestGvGAdmissionPublicationFailure(t *testing.T) {
	for _, tc := range []struct {
		name        string
		rejectMulti bool
		loseAck     bool
		tryOther    bool
	}{
		{name: "rejected_then_same_room"},
		{name: "rejected_then_other_room", tryOther: true},
		{name: "transaction_rejected", rejectMulti: true},
		{name: "committed_with_lost_ack", loseAck: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := testutil.OpenValkey(t)
			ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
			defer cancel()
			// The joiner is the first opposing guild member in the tested lobby.
			f := newMatchFixture(t, 1, 0, 1, 2)
			first, second, joiner := f.actors[0], f.actors[1], f.actors[2]
			fault := &admissionFaultClient{Client: base, mappingKey: gvg.DefaultCharacterKeyPrefix + joiner.ID, loseAck: tc.loseAck}
			rooms, err := gvg.NewValkeyRoomRepository(fault)
			if err != nil {
				t.Fatal(err)
			}
			lobby, err := gvg.NewService(rooms, f.guilds, f.chars, gvgtest.WithStubs(), gvg.WithTransactionProvider(database.NewTransactionProvider(f.db)))
			if err != nil {
				t.Fatal(err)
			}
			a := createAdmissionRoom(t, lobby, rooms, first.ID, first.ID, second.ID, joiner.ID)
			b := createAdmissionRoom(t, lobby, rooms, second.ID, first.ID, second.ID, joiner.ID)
			cfg := f.cfg
			cfg.Lobby = lobby
			runs, err := gvg.NewRunService(cfg)
			if err != nil {
				t.Fatal(err)
			}
			database.RegisterRunCleanup(t, f.db, runs.ID("party:"+a), runs.ID("party:"+b))

			fault.rejectMulti = tc.rejectMulti
			joined, joinErr := lobby.JoinRoom(ctx, joiner.ID, a, "")
			if !fault.fired {
				t.Fatal("admission fault did not fire")
			}
			winner := a
			if tc.tryOther {
				winner = b
			}
			if tc.loseAck {
				if joinErr != nil || len(joined.Members) != 2 {
					t.Fatalf("committed join after losing its reply: %v, %v", joined.Members, joinErr)
				}
			} else {
				if joinErr == nil {
					t.Fatal("join succeeded after Valkey rejected publication")
				}
				checkAdmissionRoom(t, rooms, a, joiner.ID, false)
				if _, err := rooms.GetCharacterRoom(ctx, joiner.ID); !errors.Is(err, gvg.ErrRoomNotFound) {
					t.Fatalf("failed admission left a mapping: %v", err)
				}
				if _, err := runs.EnterParty(ctx, first.PlayerID, first.ID, a); !errors.Is(err, gvg.ErrNeedAtLeastTwoGuilds) {
					t.Fatalf("start consumed failed admission: %v", err)
				}
				if _, err := lobby.JoinRoom(ctx, joiner.ID, winner, ""); err != nil {
					t.Fatalf("join after failed publication: %v", err)
				}
			}
			for _, room := range []string{a, b} {
				if _, err := lobby.JoinRoom(ctx, joiner.ID, room, ""); !errors.Is(err, gvg.ErrAlreadyInRoom) {
					t.Fatalf("second join to %s: %v", room, err)
				}
			}
			checkAdmissionRoom(t, rooms, a, joiner.ID, a == winner)
			checkAdmissionRoom(t, rooms, b, joiner.ID, b == winner)
			if mapped, err := rooms.GetCharacterRoom(ctx, joiner.ID); err != nil || mapped != winner {
				t.Fatalf("mapping = %q, %v, want %s", mapped, err, winner)
			}
			for _, key := range []string{gvg.DefaultRoomKeyPrefix + winner, fault.mappingKey} {
				ttl, err := base.Do(ctx, base.B().Pttl().Key(key).Build()).ToInt64()
				if err != nil || ttl <= 0 || ttl > (timer.RoomIdle{}).SafetyTTL().Milliseconds() {
					t.Fatalf("%s expiry = %dms, %v", key, ttl, err)
				}
			}
		})
	}
}

func TestGvGRejectedJoinPublicationKeepsExpiry(t *testing.T) {
	ctx := t.Context()
	base := testutil.OpenValkey(t)
	fault := &admissionFaultClient{Client: base}
	rooms, err := gvg.NewValkeyRoomRepository(fault)
	if err != nil {
		t.Fatal(err)
	}
	chars, guilds := newMockCharRepo(), newMockGuildRepo()
	prefix := id.New()
	leader, applicant := prefix+"-leader", prefix+"-applicant"
	const reused = "#FF3333"
	chars.characters[leader] = createTestCharacter(leader, "SameName", 100, 0)
	chars.characters[applicant] = createTestCharacter(applicant, "SameName", 100, 0)
	guilds.guilds["old"] = guild.Guild{ID: "old", Color: reused}
	guilds.charGuilds[leader], guilds.charGuilds[applicant] = "old", "new"
	svc, err := gvg.NewService(rooms, guilds, chars, gvgtest.WithStubs(), gvg.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	roomID := createAdmissionRoom(t, svc, rooms, leader, leader, applicant)
	guilds.guilds["old"] = guild.Guild{ID: "old", Color: "#3333FF"}
	guilds.guilds["new"] = guild.Guild{ID: "new", Color: reused}
	key := gvg.DefaultRoomKeyPrefix + roomID
	expiry, err := base.Do(ctx, base.B().Pexpiretime().Key(key).Build()).ToInt64()
	if err != nil || expiry <= 0 {
		t.Fatalf("original room expiry = %d, %v", expiry, err)
	}

	fault.rejectRoomKey = key
	if _, err := svc.JoinRoom(ctx, applicant, roomID, ""); err == nil || !strings.Contains(err.Error(), "invalid expire time") {
		t.Fatalf("failed publication = %v", err)
	}
	if detail, err := rooms.GetRoom(ctx, roomID); err != nil || detail.Room.GuildColors[reused].ID != "old" {
		t.Fatalf("failed publication changed color record: %+v, %v", detail.Room.GuildColors, err)
	}
	fault.rejectRoomKey = ""
	if _, err := svc.JoinRoom(ctx, applicant, roomID, ""); !errors.Is(err, gvg.ErrAlreadyInRoom) {
		t.Fatalf("duplicate name = %v", err)
	}
	if detail, err := rooms.GetRoom(ctx, roomID); err != nil || detail.Room.GuildColors[reused].ID != "new" {
		t.Fatalf("rejected join did not update color record: %+v, %v", detail.Room.GuildColors, err)
	}
	if got, err := base.Do(ctx, base.B().Pexpiretime().Key(key).Build()).ToInt64(); err != nil || got != expiry {
		t.Fatalf("room expiry = %d, %v, want %d", got, err, expiry)
	}
	checkAdmissionRoom(t, rooms, roomID, applicant, false)
	if _, err := rooms.GetCharacterRoom(ctx, applicant); !errors.Is(err, gvg.ErrRoomNotFound) {
		t.Fatalf("rejected join published a character mapping: %v", err)
	}
}

func createAdmissionRoom(t *testing.T, svc *gvg.Service, rooms gvg.RoomRepository, owner string, charIDs ...string) string {
	t.Helper()
	room, err := svc.CreateRoom(t.Context(), owner, gvg.CreateRoomRequest{Name: "Admission-" + id.New()[:8]})
	if err != nil {
		t.Fatal(err)
	}
	registerAdmissionRoomCleanup(t, rooms, room.Room.ID, charIDs...)
	return room.Room.ID
}

func registerAdmissionRoomCleanup(t *testing.T, rooms gvg.RoomRepository, roomID string, charIDs ...string) {
	t.Helper()
	t.Cleanup(func() { cleanAdmissionRoom(t, rooms, roomID, charIDs) })
}

func cleanAdmissionRoom(t *testing.T, rooms gvg.RoomRepository, roomID string, charIDs []string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := rooms.DeleteRoom(ctx, roomID); err != nil {
		t.Error(err)
	}
	for _, charID := range charIDs {
		if err := rooms.DeleteCharacterRoom(ctx, charID, roomID); err != nil {
			t.Error(err)
		}
	}
}

func checkAdmissionRoom(t *testing.T, rooms gvg.RoomRepository, roomID, joiner string, admitted bool) {
	t.Helper()
	detail, err := rooms.GetRoom(t.Context(), roomID)
	if err != nil {
		t.Fatal(err)
	}
	wantSize, wantPrize := 1, gvg.InitialPrizeGP
	if admitted {
		wantSize++
		wantPrize += gvg.JoinPrizeGP
	}
	hasJoiner := slices.ContainsFunc(detail.Members, func(m gvg.GvGMember) bool { return m.CharacterID == joiner })
	if len(detail.Members) != wantSize || detail.Room.PrizePool != wantPrize || hasJoiner != admitted {
		t.Fatalf("room %s: roster size=%d, prize=%d, has joiner=%t; want %d, %d, %t", roomID,
			len(detail.Members), detail.Room.PrizePool, hasJoiner, wantSize, wantPrize, admitted)
	}
}

type admissionBarrier struct {
	arrived atomic.Int32
	ready   chan struct{}
}

func (b *admissionBarrier) BuildLifetimeActorFromCharacter(ctx context.Context, char corecharacter.Character, _ string) (corebattle.LifetimeActor, error) {
	if b.arrived.Add(1) == 2 {
		close(b.ready)
	}
	// The peer also passed its applicant check before either attempts publication.
	select {
	case <-b.ready:
		return corebattle.LifetimeActor{Participant: corebattle.Participant{ID: char.ID, MaxHP: 100}}, nil
	case <-ctx.Done():
		return corebattle.LifetimeActor{}, ctx.Err()
	}
}

func TestGvGCompetingAdmissionPublication(t *testing.T) {
	rooms, err := gvg.NewValkeyRoomRepository(testutil.OpenValkey(t))
	if err != nil {
		t.Fatal(err)
	}
	for i := range testutil.GetStressConfig().OpsPerWorker {
		create := i%2 == 0
		t.Run(fmt.Sprintf("create=%t/%d", create, i), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			chars, guilds := newMockCharRepo(), newMockGuildRepo()
			guilds.guilds["red"] = guild.Guild{ID: "red", Name: "Red", Color: "#CC0000"}
			owner, other, joiner := id.New(), id.New(), id.New()
			for _, charID := range []string{owner, other, joiner} {
				chars.characters[charID] = createTestCharacter(charID, charID, 100, 0)
				guilds.charGuilds[charID] = "red"
			}
			lobby, err := gvg.NewService(rooms, guilds, chars, gvgtest.WithStubs(), gvg.WithTransactionProvider(txtest.Passthrough{}))
			if err != nil {
				t.Fatal(err)
			}
			a := createAdmissionRoom(t, lobby, rooms, owner, owner, joiner)
			b := ""
			if !create {
				b = createAdmissionRoom(t, lobby, rooms, other, other, joiner)
			}
			barrier := &admissionBarrier{ready: make(chan struct{})}
			newName := "Competing-" + id.New()[:8]
			contender, err := gvg.NewService(rooms, guilds, chars, gvgtest.WithStubs(), gvg.WithParticipantBuilder(barrier), gvg.WithTransactionProvider(txtest.Passthrough{}))
			if err != nil {
				t.Fatal(err)
			}
			firstErr, secondErr := testutil.RunRace2(func() error {
				_, err := contender.JoinRoom(ctx, joiner, a, "")
				return err
			}, func() error {
				if !create {
					_, err := contender.JoinRoom(ctx, joiner, b, "")
					return err
				}
				room, err := contender.CreateRoom(ctx, joiner, gvg.CreateRoomRequest{Name: newName})
				b = room.Room.ID
				return err
			})
			if create && b != "" {
				registerAdmissionRoomCleanup(t, rooms, b, joiner)
			}
			if !(firstErr == nil && errors.Is(secondErr, gvg.ErrAlreadyInRoom) ||
				secondErr == nil && errors.Is(firstErr, gvg.ErrAlreadyInRoom)) {
				t.Fatalf("want one successful admission; got %v and %v", firstErr, secondErr)
			}
			checkAdmissionRoom(t, rooms, a, joiner, firstErr == nil)
			if !create {
				checkAdmissionRoom(t, rooms, b, joiner, secondErr == nil)
			} else {
				listed, err := rooms.ListRooms(ctx)
				if err != nil {
					t.Fatal(err)
				}
				idx := slices.IndexFunc(listed, func(room gvg.RoomSummary) bool { return room.Name == newName })
				found := idx >= 0
				if (secondErr == nil) != found {
					t.Fatalf("competing room listed: %t, create error: %v", found, secondErr)
				}
				if found && (listed[idx].ID != b || listed[idx].PrizePool != gvg.InitialPrizeGP) {
					t.Fatalf("created lobby summary: %+v", listed[idx])
				}
			}
			want := a
			if secondErr == nil {
				want = b
			}
			if mapped, err := rooms.GetCharacterRoom(ctx, joiner); err != nil || mapped != want {
				t.Fatalf("mapping = %q, %v, want %s", mapped, err, want)
			}
		})
	}
}
