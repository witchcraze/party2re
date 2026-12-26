package gvg_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/battletest"
	"github.com/witchcraze/party2re/internal/testutil/gvgtest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

type recordedSleeps map[string]time.Time

func (s recordedSleeps) ExtendLockUntil(_ context.Context, _, actor string, until time.Time) error {
	s[actor] = until
	return nil
}

// ageRoom moves a waiting room's last activity into the past.
func ageRoom(t *testing.T, rooms gvg.RoomRepository, roomID string, age time.Duration) gvg.RoomDetail {
	t.Helper()
	d, err := rooms.GetRoom(t.Context(), roomID)
	if err != nil {
		t.Fatal(err)
	}
	d.Room.UpdatedAt = time.Now().UTC().Add(-age)
	if err := rooms.SaveRoom(t.Context(), d.Room, d.Members); err != nil {
		t.Fatal(err)
	}
	return d
}

// Only a room idle for over 30 minutes times out (quest.cgi:86–91), and a join
// does not count as its activity (quest.cgi:1047–1077).
func TestSweepIdleBoundary(t *testing.T) {
	for _, tc := range []struct {
		name  string
		age   time.Duration
		act   func(context.Context, *gvg.Service, string) error
		swept bool
		idle  timer.RoomIdle
	}{
		{name: "within 30 minutes", age: 29 * time.Minute},
		{name: "within a configured timeout", age: 3*time.Hour - time.Minute, idle: timer.RoomIdle{Timeout: 3 * time.Hour}},
		{name: "over a configured timeout", age: 3*time.Hour + time.Minute, idle: timer.RoomIdle{Timeout: 3 * time.Hour, Sleep: 5 * time.Hour}, swept: true},
		{name: "over 30 minutes", age: 31 * time.Minute, swept: true},
		{name: "renewed", age: 31 * time.Minute, act: func(ctx context.Context, s *gvg.Service, id string) error { return s.RenewRoom(ctx, id, "c2", nil) }},
		{name: "joined", age: 31 * time.Minute, swept: true, act: func(ctx context.Context, s *gvg.Service, id string) error {
			_, err := s.JoinRoom(ctx, "c4", id, "")
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			sleeps := recordedSleeps{}
			settler := &battletest.Settler{}
			svc, rooms, chars, roomID := setupTwoGuildRoom(t, gvg.WithSleepTimer(sleeps), gvg.WithPostBattleSettler(settler), gvg.WithRoomIdle(tc.idle))
			c4 := createTestCharacter("c4", "Late", 100, 0)
			chars.characters["c4"] = c4
			ageRoom(t, rooms, roomID, tc.age)
			if tc.act != nil {
				// setupTwoGuildRoom's guild repository knows only c1–c3; c4 joins c3's guild.
				if tc.name == "joined" {
					guilds := newMockGuildRepo()
					guilds.guilds["g2"] = guild.Guild{ID: "g2", Name: "Azure", Color: "#33CCFF"}
					guilds.charGuilds["c4"] = "g2"
					var err error
					if svc, err = gvg.NewService(rooms, guilds, chars, gvgtest.WithStubs(), gvg.WithSleepTimer(sleeps), gvg.WithPostBattleSettler(settler), gvg.WithTransactionProvider(txtest.Passthrough{})); err != nil {
						t.Fatal(err)
					}
				}
				if err := tc.act(ctx, svc, roomID); err != nil {
					t.Fatal(err)
				}
			}
			before, err := rooms.GetRoom(ctx, roomID)
			if err != nil {
				t.Fatal(err)
			}
			start := time.Now()
			if err := svc.SweepIdle(ctx); err != nil {
				t.Fatal(err)
			}
			after, err := rooms.GetRoom(ctx, roomID)
			if !tc.swept {
				if err != nil || !reflect.DeepEqual(after, before) || len(sleeps) != 0 {
					t.Fatalf("active room was swept: %+v %v, sleeps %v", after, err, sleeps)
				}
				return
			}
			if !errors.Is(err, gvg.ErrRoomNotFound) || len(sleeps) != len(before.Members) {
				t.Fatalf("idle room: %v, sleeps %v", err, sleeps)
			}
			if reqs := settler.Requests(); len(reqs) != 0 {
				t.Fatalf("timeout settled an exit: %+v", reqs)
			}
			for _, m := range before.Members {
				if until := sleeps[m.CharacterID]; until.Before(start.Add(tc.idle.OrDefault().Sleep)) || until.After(time.Now().Add(tc.idle.OrDefault().Sleep)) {
					t.Fatalf("%s sleeps until %v", m.CharacterID, until)
				}
				if c := chars.characters[m.CharacterID]; !c.PendingWake {
					t.Fatalf("%s after timeout: %+v", m.CharacterID, c)
				}
				if _, err := rooms.GetCharacterRoom(ctx, m.CharacterID); !errors.Is(err, gvg.ErrRoomNotFound) {
					t.Fatalf("%s still mapped: %v", m.CharacterID, err)
				}
			}
		})
	}
}

// A committed first かいし whose publication failed leaves the room to the run
// host: the sweep finishes the publication without a penalty.
func TestSweepIdleSkipsAHandedOffRoom(t *testing.T) {
	f := newMatchFixture(t, 1, 0, 1)
	ctx := t.Context()
	d, err := f.rooms.GetRoom(ctx, f.roomID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.start(0); err != nil {
		t.Fatal(err)
	}
	d.Room.UpdatedAt = time.Now().UTC().Add(-31 * time.Minute)
	if err := f.rooms.SaveRoom(ctx, d.Room, d.Members); err != nil {
		t.Fatal(err)
	}
	svc, err := gvg.NewService(f.rooms, f.guilds, f.chars, gvgtest.WithStubs(), gvg.WithSleepTimer(recordedSleeps{}), gvg.WithTransactionProvider(database.NewTransactionProvider(f.db)))
	if err != nil {
		t.Fatal(err)
	}
	cfg := f.cfg
	cfg.Lobby = svc
	if _, err := gvg.NewRunService(cfg); err != nil {
		t.Fatal(err)
	}
	if err := svc.SweepIdle(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := f.rooms.GetRoom(ctx, f.roomID); !errors.Is(err, gvg.ErrRoomNotFound) {
		t.Fatalf("handed-off room survived: %v", err)
	}
	for _, a := range f.actors {
		if c, err := f.chars.FindByID(ctx, a.ID); err != nil || c.PendingWake {
			t.Fatalf("enrolled member was penalized: %+v %v", c, err)
		}
		if active, err := f.svc.HasActiveRun(ctx, a.ID); err != nil || !active {
			t.Fatalf("enrollment lost: %t %v", active, err)
		}
	}
}

// An idle room's roster can still list a departure whose exit committed but
// was never published. That member left; only the others time out.
func TestSweepIdleRecoversACommittedDeparture(t *testing.T) {
	f := newMatchFixture(t, 1, 0, 1)
	ctx := t.Context()
	sleeps := recordedSleeps{}
	svc, err := gvg.NewService(f.rooms, f.guilds, f.chars, gvgtest.WithStubs(), gvg.WithTransactionProvider(database.NewTransactionProvider(f.db)),
		gvg.WithExitClaimRepository(f.gvgDB), gvg.WithSleepTimer(sleeps))
	if err != nil {
		t.Fatal(err)
	}
	d := ageRoom(t, f.rooms, f.roomID, 31*time.Minute)
	gone := d.Members[1]
	if _, err := f.gvgDB.ClaimRoomExitForUpdate(ctx, f.roomID, gone.CharacterID, gone.JoinID); err != nil {
		t.Fatal(err)
	}
	if err := svc.SweepIdle(ctx); err != nil {
		t.Fatal(err)
	}
	after, err := f.rooms.GetRoom(ctx, f.roomID)
	if err != nil || len(after.Members) != 1 || after.Room.PrizePool != d.Room.PrizePool-gvg.LeavePrizeGP || len(sleeps) != 0 {
		t.Fatalf("recovered departure: %+v %v, sleeps %v", after, err, sleeps)
	}
	ageRoom(t, f.rooms, f.roomID, 31*time.Minute)
	if err := svc.SweepIdle(ctx); err != nil {
		t.Fatal(err)
	}
	if _, asleep := sleeps[f.actors[0].ID]; !asleep || len(sleeps) != 1 {
		t.Fatalf("sleeps after the next timeout = %v", sleeps)
	}
}

// With real Valkey, a room and its members' mappings always expire together:
// a join keeps the last activity's deadline and restores a lost mapping, and
// talk moves all of them.
func TestGvGRoomAndMappingsShareOneLifetime(t *testing.T) {
	client := testutil.OpenValkey(t)
	rooms, err := gvg.NewValkeyRoomRepository(client)
	if err != nil {
		t.Fatal(err)
	}
	svc, _, leader, joiner, _ := twoGuildLobby(t, rooms)
	roomID := createAdmissionRoom(t, svc, rooms, leader, leader, joiner)
	aged := ageRoom(t, rooms, roomID, 25*time.Minute)
	expiry := func() int64 {
		t.Helper()
		var shared int64
		for i, key := range []string{gvg.DefaultRoomKeyPrefix + roomID, gvg.DefaultCharacterKeyPrefix + leader, gvg.DefaultCharacterKeyPrefix + joiner} {
			ms, err := client.Do(t.Context(), client.B().Pexpiretime().Key(key).Build()).AsInt64()
			if err != nil || i > 0 && ms != shared {
				t.Fatalf("%s expires at %d, the room at %d: %v", key, ms, shared, err)
			}
			shared = ms
		}
		return shared
	}
	if err := rooms.DeleteCharacterRoom(t.Context(), leader, roomID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.JoinRoom(t.Context(), joiner, roomID, ""); err != nil {
		t.Fatal(err)
	}
	joined := expiry()
	if want := aged.Room.UpdatedAt.Add(timer.RoomIdle{}.SafetyTTL()).UnixMilli(); joined != want {
		t.Fatalf("join moved the deadline to %d, want %d", joined, want)
	}
	// Observation never renews.
	if _, err := svc.GetCharacterRoom(t.Context(), joiner); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ListRooms(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := expiry(); got != joined {
		t.Fatalf("reads moved the deadline from %d to %d", joined, got)
	}
	if err := svc.RenewRoom(t.Context(), roomID, joiner, nil); err != nil {
		t.Fatal(err)
	}
	if renewed := expiry(); renewed < joined+(24*time.Minute).Milliseconds() {
		t.Fatalf("talk moved the deadline from %d to %d", joined, renewed)
	}
}

// With real Valkey, a member who lost this room's mapping and joined another
// room belongs there: later writes here neither remap nor keep them.
func TestGvGRenewalKeepsANewerMembership(t *testing.T) {
	client := testutil.OpenValkey(t)
	rooms, err := gvg.NewValkeyRoomRepository(client)
	if err != nil {
		t.Fatal(err)
	}
	settler := &battletest.Settler{}
	svc, chars, leader, moved, other := twoGuildLobby(t, rooms, gvg.WithPostBattleSettler(settler))
	old := createAdmissionRoom(t, svc, rooms, leader, leader, moved)
	newer := createAdmissionRoom(t, svc, rooms, other, other, moved)
	ctx := t.Context()
	if _, err := svc.JoinRoom(ctx, moved, old, ""); err != nil {
		t.Fatal(err)
	}
	if err := rooms.DeleteCharacterRoom(ctx, moved, old); err != nil {
		t.Fatal(err)
	}
	joined, err := svc.JoinRoom(ctx, moved, newer, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.RenewRoom(ctx, old, leader, nil); err != nil {
		t.Fatal(err)
	}
	if mapped, err := rooms.GetCharacterRoom(ctx, moved); err != nil || mapped != newer {
		t.Fatalf("mapping = %q %v, want the newer room", mapped, err)
	}
	if d, err := rooms.GetRoom(ctx, old); err != nil || len(d.Members) != 1 || d.Members[0].CharacterID != leader || d.Room.PrizePool != gvg.InitialPrizeGP+gvg.JoinPrizeGP {
		t.Fatalf("old room = %+v %v", d, err)
	}
	if d, err := rooms.GetRoom(ctx, newer); err != nil || len(d.Members) != len(joined.Members) || d.Room.PrizePool != joined.Room.PrizePool {
		t.Fatalf("newer room = %+v %v", d, err)
	}
	if reqs := settler.Requests(); len(reqs) != 0 || chars.characters[moved].PendingWake {
		t.Fatalf("reconciliation settled an exit: %+v, %+v", reqs, chars.characters[moved])
	}
}

// With real Valkey, the last member to leave closes a room whose other listed
// member already belongs to a newer one.
func TestGvGLeaveDropsANewerMembership(t *testing.T) {
	rooms, err := gvg.NewValkeyRoomRepository(testutil.OpenValkey(t))
	if err != nil {
		t.Fatal(err)
	}
	settler := &battletest.Settler{}
	svc, _, leader, moved, other := twoGuildLobby(t, rooms, gvg.WithPostBattleSettler(settler))
	old := createAdmissionRoom(t, svc, rooms, leader, leader, moved)
	newer := createAdmissionRoom(t, svc, rooms, other, other, moved)
	ctx := t.Context()
	if _, err := svc.JoinRoom(ctx, moved, old, ""); err != nil {
		t.Fatal(err)
	}
	if err := rooms.DeleteCharacterRoom(ctx, moved, old); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.JoinRoom(ctx, moved, newer, ""); err != nil {
		t.Fatal(err)
	}
	before, err := rooms.GetRoom(ctx, newer)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.LeaveRoom(ctx, leader, old); err != nil {
		t.Fatal(err)
	}
	if d, err := rooms.GetRoom(ctx, old); !errors.Is(err, gvg.ErrRoomNotFound) {
		t.Fatalf("old room survived: %+v %v", d, err)
	}
	if mapped, err := rooms.GetCharacterRoom(ctx, leader); !errors.Is(err, gvg.ErrRoomNotFound) {
		t.Fatalf("leaver mapping = %q %v", mapped, err)
	}
	if mapped, err := rooms.GetCharacterRoom(ctx, moved); err != nil || mapped != newer {
		t.Fatalf("moved mapping = %q %v", mapped, err)
	}
	if after, err := rooms.GetRoom(ctx, newer); err != nil || !reflect.DeepEqual(after, before) {
		t.Fatalf("newer room = %+v %v, want %+v", after, err, before)
	}
	if reqs := settler.Requests(); len(reqs) != 1 || reqs[0].ExitFatigue != 1 || !reflect.DeepEqual(reqs[0].CharacterIDs, []string{leader}) {
		t.Fatalf("settlements = %+v, want only the leaver's", reqs)
	}
}

// twoGuildLobby returns a lobby service with two leaders of one guild around a member of another.
func twoGuildLobby(t *testing.T, rooms gvg.RoomRepository, opts ...gvg.Option) (svc *gvg.Service, chars *mockCharRepo, leader, member, otherLeader string) {
	t.Helper()
	chars, guilds := newMockCharRepo(), newMockGuildRepo()
	guilds.guilds["red"] = guild.Guild{ID: "red", Name: "Red", Color: "#CC0000"}
	guilds.guilds["blue"] = guild.Guild{ID: "blue", Name: "Blue", Color: "#0000CC"}
	leader, member, otherLeader = id.New(), id.New(), id.New()
	for charID, guildID := range map[string]string{leader: "red", member: "blue", otherLeader: "red"} {
		chars.characters[charID] = createTestCharacter(charID, charID, 100, 0)
		guilds.charGuilds[charID] = guildID
	}
	svc, err := gvg.NewService(rooms, guilds, chars, append([]gvg.Option{gvgtest.WithStubs(), gvg.WithTransactionProvider(txtest.Passthrough{})}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	return svc, chars, leader, member, otherLeader
}

type sleepTimerFunc func(ctx context.Context, category, actor string, until time.Time) error

func (f sleepTimerFunc) ExtendLockUntil(ctx context.Context, category, actor string, until time.Time) error {
	return f(ctx, category, actor, until)
}

func TestGvGSweepIdleDefersDeadlineExhaustedRoom(t *testing.T) {
	ctx := t.Context()
	rooms := gvg.NewMemoryRoomRepository()
	chars, guilds := newMockCharRepo(), newMockGuildRepo()
	guilds.guilds["red"] = guild.Guild{ID: "red", Name: "Red", Color: "#CC0000"}
	guilds.guilds["blue"] = guild.Guild{ID: "blue", Name: "Blue", Color: "#0000CC"}
	for _, cid := range []string{"leader-1", "leader-2"} {
		chars.characters[cid] = createTestCharacter(cid, cid, 100, 0)
	}
	guilds.charGuilds["leader-1"] = "red"
	guilds.charGuilds["leader-2"] = "blue"

	stallFirst := true
	var attempted []string
	swept := map[string]bool{}
	claims := gvgtest.NewMemoryExitClaims()
	svc, err := gvg.NewService(rooms, guilds, chars, gvgtest.WithStubs(), gvg.WithExitClaimRepository(claims), gvg.WithSleepTimer(sleepTimerFunc(func(callCtx context.Context, _, actor string, _ time.Time) error {
		attempted = append(attempted, actor)
		if stallFirst && actor == "leader-1" {
			<-callCtx.Done()
			return callCtx.Err()
		}
		swept[actor] = true
		return nil
	})), gvg.WithTransactionProvider(claims))
	if err != nil {
		t.Fatal(err)
	}

	r1, err := svc.CreateRoom(ctx, "leader-1", gvg.CreateRoomRequest{Name: "Room1"})
	if err != nil {
		t.Fatal(err)
	}
	r2, err := svc.CreateRoom(ctx, "leader-2", gvg.CreateRoomRequest{Name: "Room2"})
	if err != nil {
		t.Fatal(err)
	}
	ageRoom(t, rooms, r1.Room.ID, 40*time.Minute)
	ageRoom(t, rooms, r2.Room.ID, 35*time.Minute)

	// Tick 1: room-1 exhausts tick deadline; deferral must succeed with a bounded non-expired context.
	tick1Ctx, cancel1 := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel1()
	if err := svc.SweepIdle(tick1Ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("tick 1 error = %v, want context.DeadlineExceeded", err)
	}
	if swept["leader-2"] {
		t.Fatalf("tick 1 swept leader-2 after deadline exhaustion")
	}

	// Tick 2: room-2 is attempted first and swept even while room-1 still stalls.
	attempted = nil
	tick2Ctx, cancel2 := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel2()
	if err := svc.SweepIdle(tick2Ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("tick 2 error = %v, want context.DeadlineExceeded", err)
	}
	if !swept["leader-2"] {
		t.Fatalf("tick 2 did not sweep follower room-2; attempted = %v", attempted)
	}
	if len(attempted) < 1 || attempted[0] != "leader-2" {
		t.Fatalf("tick 2 attempted = %v, want leader-2 first", attempted)
	}
	if _, err := rooms.GetRoom(ctx, r2.Room.ID); !errors.Is(err, gvg.ErrRoomNotFound) {
		t.Fatalf("room-2 still present after tick 2: %v", err)
	}

	// Tick 3: once room-1 stops stalling, it is swept cleanly.
	stallFirst = false
	if err := svc.SweepIdle(ctx); err != nil {
		t.Fatalf("tick 3 error = %v", err)
	}
	if !swept["leader-1"] {
		t.Fatalf("tick 3 did not sweep recovered room-1")
	}
}

func TestGvGSweepIdleSkipsDeferralOnParentCancel(t *testing.T) {
	rooms := gvg.NewMemoryRoomRepository()
	chars, guilds := newMockCharRepo(), newMockGuildRepo()
	guilds.guilds["red"] = guild.Guild{ID: "red", Name: "Red", Color: "#CC0000"}
	guilds.guilds["blue"] = guild.Guild{ID: "blue", Name: "Blue", Color: "#0000CC"}
	for _, cid := range []string{"leader-1", "leader-2"} {
		chars.characters[cid] = createTestCharacter(cid, cid, 100, 0)
	}
	guilds.charGuilds["leader-1"] = "red"
	guilds.charGuilds["leader-2"] = "blue"

	parentCtx, cancelParent := context.WithCancel(t.Context())
	defer cancelParent()

	var attempted []string
	cancelOnFirst := true
	claims := gvgtest.NewMemoryExitClaims()
	svc, err := gvg.NewService(rooms, guilds, chars, gvgtest.WithStubs(), gvg.WithExitClaimRepository(claims), gvg.WithSleepTimer(sleepTimerFunc(func(callCtx context.Context, _, actor string, _ time.Time) error {
		attempted = append(attempted, actor)
		if cancelOnFirst && actor == "leader-1" {
			cancelParent()
			return callCtx.Err()
		}
		return nil
	})), gvg.WithTransactionProvider(claims))
	if err != nil {
		t.Fatal(err)
	}

	r1, err := svc.CreateRoom(t.Context(), "leader-1", gvg.CreateRoomRequest{Name: "Room1"})
	if err != nil {
		t.Fatal(err)
	}
	r2, err := svc.CreateRoom(t.Context(), "leader-2", gvg.CreateRoomRequest{Name: "Room2"})
	if err != nil {
		t.Fatal(err)
	}
	ageRoom(t, rooms, r1.Room.ID, 40*time.Minute)
	ageRoom(t, rooms, r2.Room.ID, 35*time.Minute)

	if err := svc.SweepIdle(parentCtx); !errors.Is(err, context.Canceled) {
		t.Fatalf("SweepIdle error = %v, want context.Canceled", err)
	}

	// Because deferral was skipped on parent cancellation, room-1 remains first on the next tick.
	cancelOnFirst = false
	attempted = nil
	if err := svc.SweepIdle(t.Context()); err != nil {
		t.Fatalf("follow-up SweepIdle error = %v", err)
	}
	if !reflect.DeepEqual(attempted, []string{"leader-1", "leader-2"}) {
		t.Fatalf("follow-up attempted = %v, want [leader-1 leader-2]", attempted)
	}
}
