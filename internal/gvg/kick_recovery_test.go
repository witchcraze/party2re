package gvg_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/battle"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/battletest"
	"github.com/witchcraze/party2re/internal/testutil/gvgtest"
	"github.com/witchcraze/party2re/internal/testutil/runhosttest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

var errKickStore = errors.New("kick store interrupted")

type kickFaultRooms struct {
	gvg.RoomRepository
	save, clear func() bool
	lostAck     bool
}

func (r *kickFaultRooms) Unwrap() gvg.RoomRepository { return r.RoomRepository }

func (r *kickFaultRooms) SaveRoom(ctx context.Context, room gvg.GvGRoom, members []gvg.GvGMember) error {
	if r.save == nil || !r.save() {
		return r.RoomRepository.SaveRoom(ctx, room, members)
	}
	if r.lostAck {
		if err := r.RoomRepository.SaveRoom(ctx, room, members); err != nil {
			return err
		}
	}
	return errKickStore
}

func (r *kickFaultRooms) DeleteCharacterRoom(ctx context.Context, characterID, roomID string) error {
	if r.clear == nil || !r.clear() {
		return r.RoomRepository.DeleteCharacterRoom(ctx, characterID, roomID)
	}
	if r.lostAck {
		if err := r.RoomRepository.DeleteCharacterRoom(ctx, characterID, roomID); err != nil {
			return err
		}
	}
	return errKickStore
}

func TestGvGLeaveAfterKick(t *testing.T) {
	for _, interrupted := range []bool{false, true} {
		name := "kick already completed"
		if interrupted {
			name = "leave completes interrupted kick"
		}
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			rooms := &kickFaultRooms{RoomRepository: gvg.NewMemoryRoomRepository()}
			settler := &battletest.Settler{}
			svc, _, _, roomID := setupTwoGuildRoomWithRepo(t, rooms, gvg.WithPostBattleSettler(settler))
			if interrupted {
				rooms.clear = func() bool { return true }
			}
			_, err := svc.KickMember(ctx, roomID, "c1", "c3")
			if interrupted && !errors.Is(err, errKickStore) || !interrupted && err != nil {
				t.Fatalf("kick: %v", err)
			}
			rooms.clear = nil
			want := gvg.ErrCharacterNotInRoom
			if interrupted {
				want = nil
			}
			if _, err := svc.LeaveRoom(ctx, "c3", roomID); !errors.Is(err, want) {
				t.Errorf("leave: %v, want %v", err, want)
			}
			if _, err := svc.LeaveRoom(ctx, "c3", roomID); !errors.Is(err, gvg.ErrCharacterNotInRoom) {
				t.Errorf("repeated leave: %v, want %v", err, gvg.ErrCharacterNotInRoom)
			}
			if _, err := rooms.GetCharacterRoom(ctx, "c3"); !errors.Is(err, gvg.ErrRoomNotFound) || len(settler.Requests()) != 0 {
				t.Fatalf("leave did not just complete kick cleanup: mapping error %v, settlements %+v", err, settler.Requests())
			}
		})
	}
}

// kickRecorder collects published kicks.
type kickRecorder struct {
	mu    sync.Mutex
	kicks []placelog.Kick
}

func (r *kickRecorder) publish(_ context.Context, k placelog.Kick) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.kicks = append(r.kicks, k)
}

func (r *kickRecorder) all() []placelog.Kick {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.kicks)
}

func TestGvGKickRejoinedMember(t *testing.T) {
	ctx := t.Context()
	client := testutil.OpenValkey(t)
	kicks := &kickRecorder{}
	rooms, err := gvg.NewValkeyRoomRepository(client)
	if err != nil {
		t.Fatal(err)
	}
	f := newMatchFixture(t, 1, 0, 0, 1)
	leader, ally, target := f.actors[0].ID, f.actors[1].ID, f.actors[2].ID
	svc, err := gvg.NewService(rooms, f.guilds, f.chars, gvgtest.WithStubs(database.NewTransactionProvider(f.db)), gvg.WithKickLog(kicks.publish))
	if err != nil {
		t.Fatal(err)
	}
	roomID := createAdmissionRoom(t, svc, rooms, leader, leader, ally, target)
	for _, member := range []string{ally, target} {
		if _, err := svc.JoinRoom(ctx, member, roomID, ""); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := client.Do(ctx, client.B().Del().Key("party2:gvg:kick:"+roomID+":"+target).Build()).Error(); err != nil {
			t.Error(err)
		}
	})
	if _, err := svc.KickMember(ctx, roomID, leader, target); err != nil {
		t.Fatal(err)
	}
	// The receipt is the claim on the kick's rows, so it must outlive the room
	// that still names the kick: the idle sweep reads both after 30 minutes.
	expiry := func(key string) int64 {
		at, err := client.Do(ctx, client.B().Pexpiretime().Key(key).Build()).AsInt64()
		if err != nil {
			t.Fatal(err)
		}
		return at
	}
	if receipt, room := expiry("party2:gvg:kick:"+roomID+":"+target), expiry(gvg.DefaultRoomKeyPrefix+roomID); receipt < room {
		t.Fatalf("receipt expires at %d, before its room at %d", receipt, room)
	}
	rejoined, err := svc.JoinRoom(ctx, target, roomID, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.KickMember(ctx, roomID, leader, target); err != nil {
		t.Fatal(err)
	}
	after, err := rooms.GetRoom(ctx, roomID)
	if err != nil || len(after.Members) != len(rejoined.Members)-1 || after.Room.PrizePool != rejoined.Room.PrizePool {
		t.Fatalf("second kick did not remove the new membership: %+v %v", after, err)
	}
	if _, err := rooms.GetCharacterRoom(ctx, target); !errors.Is(err, gvg.ErrRoomNotFound) {
		t.Fatalf("new membership is still mapped: %v", err)
	}
	if got := kicks.all(); len(got) != 2 {
		t.Fatalf("published %+v, want both kicks", got)
	}
}

func TestGvGKickPublicationRecovers(t *testing.T) {
	for _, tc := range []struct {
		name                         string
		save, lostAck, leave, rejoin bool
	}{
		{name: "room write refused", save: true},
		{name: "room write response lost", save: true, lostAck: true},
		{name: "mapping deletion refused; another member leaves", leave: true},
		{name: "mapping deletion response lost; target rejoins", lostAck: true, rejoin: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			base := gvg.NewMemoryRoomRepository()
			rooms := &kickFaultRooms{RoomRepository: base, lostAck: tc.lostAck}
			waitBefore := time.Now().Add(15 * time.Second)
			waits := recordedWaits{"c3": waitBefore}
			settler := &battletest.Settler{}
			kicks := &kickRecorder{}
			svc, _, _, roomID := setupTwoGuildRoomWithRepo(t, rooms, gvg.WithActionWait(waits), gvg.WithPostBattleSettler(settler), gvg.WithKickLog(kicks.publish))
			before, err := base.GetRoom(ctx, roomID)
			if err != nil {
				t.Fatal(err)
			}
			interrupted := func() bool { return true }
			if tc.save {
				rooms.save = interrupted
			} else {
				rooms.clear = interrupted
			}
			start := time.Now()
			if _, err := svc.KickMember(ctx, roomID, "c1", "c3"); !errors.Is(err, errKickStore) {
				t.Fatalf("first kick: %v", err)
			}
			last := time.Now()
			if got := kicks.all(); len(got) != 0 {
				t.Fatalf("interrupted kick published %+v", got)
			}
			mid, err := base.GetRoom(ctx, roomID)
			if err != nil {
				t.Fatal(err)
			}
			mapping, mapErr := base.GetCharacterRoom(ctx, "c3")
			if tc.save && !waits["c3"].Equal(waitBefore) {
				t.Fatalf("save failure changed prior wait: %v", waits)
			}
			if tc.save && !tc.lostAck {
				if !reflect.DeepEqual(mid, before) || mapping != roomID || mapErr != nil {
					t.Fatalf("rejected publication changed room or mapping: %+v %q %v", mid, mapping, mapErr)
				}
			} else if len(mid.Members) != 2 || mid.Room.PrizePool != before.Room.PrizePool {
				t.Fatalf("committed publication roster or pool: %+v", mid)
			}
			if !tc.save && !tc.lostAck && (mapping != roomID || mapErr != nil) {
				t.Fatalf("interrupted mapping: %q %v", mapping, mapErr)
			}
			if tc.rejoin && !errors.Is(mapErr, gvg.ErrRoomNotFound) {
				t.Fatalf("mapping deletion was not committed: %v", mapErr)
			}
			rooms.save, rooms.clear = nil, nil
			// A committed kick keeps its deadline and time under a new setting.
			const newWait = 5 * time.Minute
			gvg.WithKickWait(newWait)(svc)
			pool := before.Room.PrizePool
			if tc.leave {
				if _, err := svc.LeaveRoom(ctx, "c2", roomID); err != nil {
					t.Fatal(err)
				}
				pool -= gvg.LeavePrizeGP
			}
			var independentWait time.Time
			if tc.rejoin {
				// An independent wait wins, and recovery must keep the new join and its GP.
				independentWait = time.Now().Add(2 * time.Minute)
				waits["c3"] = independentWait
				if _, err := svc.JoinRoom(ctx, "c3", roomID, ""); err != nil {
					t.Fatal(err)
				}
				if !waits["c3"].Equal(independentWait) {
					t.Fatalf("rejoin recovery changed the independent wait: %v", waits)
				}
			}
			// Whoever completes the kick publishes it, without waiting for the leader.
			if got := kicks.all(); (tc.leave || tc.rejoin) && len(got) != 1 {
				t.Fatalf("recovery published %+v, want the kick", got)
			}
			wantWait := waits["c3"]
			res, err := svc.KickMember(ctx, roomID, "c1", "c3")
			if err != nil || res.TargetName != "Enemy" {
				t.Fatalf("retry: %+v %v", res, err)
			}
			published := kicks.all()
			if len(published) != 1 {
				t.Fatalf("published %+v, want the kick once", published)
			}
			if at := published[0].OccurredAt; at.Before(start) || !(tc.save && !tc.lostAck) && at.After(last) {
				t.Fatalf("published at %v, want the time of the kick", at)
			}
			published[0].OccurredAt = time.Time{}
			if want := (placelog.Kick{Lobby: placelog.QuestLobbyPlace, Room: placelog.Place{Kind: placelog.KindQuestRoom, ID: roomID}, RoomName: "TestWar",
				LeaderID: "c1", LeaderName: "Leader", TargetID: "c3", TargetName: "Enemy"}); published[0] != want {
				t.Fatalf("published %+v, want %+v", published[0], want)
			}
			gotWait := waits["c3"]
			switch {
			case tc.save && tc.lostAck:
				if gotWait.Before(start.Add(timer.DefaultKickWait)) || gotWait.After(last.Add(timer.DefaultKickWait)) {
					t.Fatalf("recovery used a new deadline: %v", gotWait)
				}
			case tc.save:
				if gotWait.Before(last.Add(newWait)) {
					t.Fatalf("fresh kick did not set its own wait: %v", gotWait)
				}
			default:
				if !gotWait.Equal(wantWait) {
					t.Fatalf("retry changed wait from %v to %v", wantWait, gotWait)
				}
			}
			after, err := base.GetRoom(ctx, roomID)
			if err != nil {
				t.Fatal(err)
			}
			mapping, mapErr = base.GetCharacterRoom(ctx, "c3")
			found := slices.ContainsFunc(after.Members, func(m gvg.GvGMember) bool { return m.CharacterID == "c3" })
			if tc.rejoin {
				if !found || mapping != roomID || mapErr != nil || after.Room.PrizePool != before.Room.PrizePool+gvg.JoinPrizeGP {
					t.Fatalf("retry disturbed rejoin: %+v %q %v", after, mapping, mapErr)
				}
				res, err := svc.KickMember(ctx, roomID, "c1", "c3")
				if err != nil || len(kicks.all()) != 2 {
					t.Fatalf("fresh kick of the new membership: %+v %v, published %+v", res, err, kicks.all())
				}
				if _, err := base.GetCharacterRoom(ctx, "c3"); !errors.Is(err, gvg.ErrRoomNotFound) {
					t.Fatalf("fresh kick left the new mapping: %v", err)
				}
			} else if found || !errors.Is(mapErr, gvg.ErrRoomNotFound) || after.Room.PrizePool != pool {
				t.Fatalf("retry kicked incompletely: %+v %v", after, mapErr)
			}
			if tc.leave && len(after.Members) != 1 {
				t.Fatalf("retry restored the unrelated departure: %+v", after.Members)
			}
			if slices.ContainsFunc(settler.Requests(), func(r battle.ApplyPostBattleRequest) bool { return slices.Contains(r.CharacterIDs, "c3") }) {
				t.Fatal("kick settled a voluntary exit")
			}
			if !tc.rejoin {
				replay, err := svc.ReplayKick(ctx, roomID, "c1", "c3")
				if err != nil || replay == nil || len(kicks.all()) != 1 {
					t.Fatalf("repeated recovery: %+v %v", replay, err)
				}
			}
		})
	}
}

type valkeyKickWait struct{ timer.DeadlineLockService }

func (w valkeyKickWait) ImposeActionWaitUntil(ctx context.Context, characterID string, until time.Time) error {
	return w.ImposeLockUntil(ctx, timer.CategoryActionWait, characterID, until)
}

func TestGvGKickPublicationSurvivesRunHandoff(t *testing.T) {
	client := testutil.OpenValkey(t)
	ctx := context.Background()
	repo, err := gvg.NewValkeyRoomRepository(client)
	if err != nil {
		t.Fatal(err)
	}
	timers := timer.NewService(client)
	kicks := &kickRecorder{}
	f := newMatchFixtureWithOptions(t, 1, []gvg.Option{gvg.WithActionWait(valkeyKickWait{timers}), gvg.WithKickLog(kicks.publish)}, 0, 1, 1)
	target, leader := f.actors[2].ID, f.actors[0].ID
	t.Cleanup(func() {
		receipt := "party2:gvg:kick:" + f.roomID + ":" + target
		if err := client.Do(ctx, client.B().Del().Key(receipt).Build()).Error(); err != nil {
			t.Error(err)
		}
		if err := timers.ReleaseLock(ctx, timer.CategoryActionWait, target); err != nil {
			t.Error(err)
		}
		for _, actor := range f.actors {
			if err := repo.DeleteCharacterRoom(ctx, actor.ID, f.roomID); err != nil {
				t.Error(err)
			}
		}
		if err := repo.DeleteRoom(ctx, f.roomID); err != nil {
			t.Error(err)
		}
	})
	detail, err := f.rooms.GetRoom(ctx, f.roomID)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveRoom(ctx, detail.Room, detail.Members); err != nil {
		t.Fatal(err)
	}
	faults := &kickFaultRooms{RoomRepository: repo, clear: func() bool { return true }}
	f.hooks.RoomRepository = faults
	if _, err := f.lobby.KickMember(ctx, f.roomID, leader, target); !errors.Is(err, errKickStore) {
		t.Fatalf("kick before handoff: %v", err)
	}
	if rem, err := timers.GetRemainingLock(ctx, timer.CategoryActionWait, target); err != nil || rem <= 0 {
		t.Fatalf("committed kick wait: %v %v", rem, err)
	}
	longer := time.Now().Add(2 * time.Minute)
	if err := timers.SetLockUntil(ctx, timer.CategoryActionWait, target, longer); err != nil {
		t.Fatal(err)
	}
	faults.clear = nil
	entry, err := f.start(0)
	if err != nil {
		t.Fatal(err)
	}
	run := f.run(t, entry.Command.RunID)
	if len(run.Roster) != 2 || run.Actor(target) != nil || run.Pool != detail.Room.PrizePool {
		t.Fatalf("handoff roster=%+v pool=%d", run.Roster, run.Pool)
	}
	if got := kicks.all(); len(got) != 1 || got[0].TargetName != f.actors[2].Name || got[0].Room.ID != f.roomID {
		t.Fatalf("handoff published %+v, want the recovered kick", got)
	}
	if _, err := repo.GetRoom(ctx, f.roomID); !errors.Is(err, gvg.ErrRoomNotFound) {
		t.Fatalf("handoff left lobby body: %v", err)
	}
	if _, err := repo.GetCharacterRoom(ctx, target); !errors.Is(err, gvg.ErrRoomNotFound) {
		t.Fatalf("handoff left old target mapping: %v", err)
	}
	if res, err := f.lobby.ReplayKick(ctx, f.roomID, target, target); err != nil || res != nil {
		t.Fatalf("unowned result: %+v %v", res, err)
	}
	stress := testutil.RunConcurrentStressTest(t, testutil.GetStressConfig(), func(_, _ int) error {
		res, err := f.lobby.ReplayKick(ctx, f.roomID, leader, target)
		if err != nil || res == nil || res.TargetName != f.actors[2].Name {
			return fmt.Errorf("kick replay after handoff: %+v %v", res, err)
		}
		return nil
	})
	if stress.Failures != 0 || stress.Deadlocks != 0 || len(kicks.all()) != 1 {
		t.Fatalf("concurrent retries: %+v, published %+v", stress, kicks.all())
	}
	timerKey := "party2:timer:action_wait:" + target
	deadline, err := client.Do(ctx, client.B().Pexpiretime().Key(timerKey).Build()).AsInt64()
	if err != nil || deadline != longer.UnixMilli() {
		t.Fatalf("recovery changed independent wait: %d %v", deadline, err)
	}
}

func TestGvGKickRecoversAfterRenewAndRoomDeletion(t *testing.T) {
	ctx := context.Background()
	base := gvg.NewMemoryRoomRepository()
	rooms := &kickFaultRooms{RoomRepository: base, clear: func() bool { return true }}
	room := gvg.GvGRoom{ID: "g1", Name: "clanwar", Status: gvg.StatusRecruiting, LeaderCharacterID: "hero", LeaderName: "Hero"}
	members := []gvg.GvGMember{{CharacterID: "hero", JoinID: "hero-join", CharacterName: "Hero"}, {CharacterID: "ally", JoinID: "ally-join", CharacterName: "Ally"}}
	if err := base.SaveRoom(ctx, room, members); err != nil {
		t.Fatal(err)
	}
	kicks := &kickRecorder{}
	svc, err := gvg.NewService(rooms, newMockGuildRepo(), newMockCharRepo(), gvgtest.WithStubs(txtest.Passthrough{}), gvg.WithKickLog(kicks.publish))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.KickMember(ctx, room.ID, "hero", "ally"); !errors.Is(err, errKickStore) {
		t.Fatalf("interrupted kick err = %v, want %v", err, errKickStore)
	}
	rooms.clear = nil
	if err := svc.RenewRoom(ctx, room.ID, "hero", runhosttest.Idle{}.PublishRow); err != nil {
		t.Fatalf("RenewRoom: %v", err)
	}
	if err := base.DeleteRoom(ctx, room.ID); err != nil {
		t.Fatalf("DeleteRoom: %v", err)
	}
	for range 2 {
		if res, err := svc.ReplayKick(ctx, room.ID, "hero", "ally"); err != nil || res == nil || res.TargetName != "Ally" {
			t.Fatalf("ReplayKick = %+v, %v", res, err)
		}
	}
	if got := kicks.all(); len(got) != 1 {
		t.Fatalf("published %+v, want the kick once", got)
	}
}
