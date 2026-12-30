package gvg_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil/battletest"
	"github.com/witchcraze/party2re/internal/testutil/runhosttest"
)

type recordedWaits map[string]time.Time

func (w recordedWaits) ImposeActionWaitUntil(_ context.Context, id string, until time.Time) error {
	if until.After(w[id]) {
		w[id] = until
	}
	return nil
}

func TestKickMember(t *testing.T) {
	ctx := context.Background()
	waits := recordedWaits{}
	settler := &battletest.Settler{}
	svc, rooms, _, roomID := setupTwoGuildRoom(t, gvg.WithActionWait(waits), gvg.WithPostBattleSettler(settler))
	before, err := rooms.GetRoom(ctx, roomID)
	if err != nil {
		t.Fatal(err)
	}

	// The last failing legacy check wins: a non-leader's self-kick is a non-leader's.
	for _, tc := range []struct{ actor, target string }{{"c1", "c1"}, {"c2", "c3"}, {"c2", "c2"}, {"c1", "nobody"}} {
		_, err := svc.KickMember(ctx, roomID, tc.actor, tc.target)
		want := map[string]error{"c1c1": gvg.ErrCannotKickSelf, "c2c3": gvg.ErrNotRoomLeader, "c2c2": gvg.ErrNotRoomLeader, "c1nobody": gvg.ErrCharacterNotInRoom}[tc.actor+tc.target]
		if !errors.Is(err, want) {
			t.Fatalf("%s kicks %s: %v, want %v", tc.actor, tc.target, err, want)
		}
	}
	if after, _ := rooms.GetRoom(ctx, roomID); !reflect.DeepEqual(after, before) || len(waits) != 0 {
		t.Fatal("a rejected kick changed the room or imposed a wait", after, waits)
	}

	start := time.Now()
	res, err := svc.KickMember(ctx, roomID, "c1", "c3")
	if err != nil {
		t.Fatal(err)
	}
	if res != (gvg.KickResult{RoomName: "TestWar", LeaderName: "Leader", TargetName: "Enemy"}) {
		t.Fatal(res)
	}
	after, err := rooms.GetRoom(ctx, roomID)
	if err != nil {
		t.Fatal(err)
	}
	// 2 + 1 + 1: unlike ＠にげる, the kicked member's join GP stays.
	if len(after.Members) != 2 || after.Room.PrizePool != before.Room.PrizePool || after.Room.LeaderCharacterID != "c1" {
		t.Fatal("kick roster", after.Members, after.Room.PrizePool)
	}
	if _, err := rooms.GetCharacterRoom(ctx, "c3"); !errors.Is(err, gvg.ErrRoomNotFound) {
		t.Fatal("kicked member still mapped", err)
	}
	if wait := waits["c3"].Sub(start); wait < timer.DefaultKickWait || wait > timer.DefaultKickWait+time.Minute {
		t.Fatal("kick wait", wait)
	}
	if reqs := settler.Requests(); len(reqs) != 0 {
		t.Fatal("a kick settled an exit", reqs)
	}
}

// Talk renews a waiting room for its members, and for visitors only where
// the room allows spectators.
func TestRenewRoom(t *testing.T) {
	ctx := context.Background()
	svc, rooms, _, roomID := setupTwoGuildRoom(t)
	if err := svc.RenewRoom(ctx, roomID, "outsider", runhosttest.Idle{}.PublishRow); !errors.Is(err, gvg.ErrCharacterNotInRoom) {
		t.Fatalf("outsider renewed a closed room: %v", err)
	}
	d, err := rooms.GetRoom(ctx, roomID)
	if err != nil {
		t.Fatal(err)
	}
	d.Room.AllowSpectators, d.Room.UpdatedAt = true, time.Now().UTC().Add(-time.Hour)
	if err := rooms.SaveRoom(ctx, d.Room, d.Members); err != nil {
		t.Fatal(err)
	}
	for _, actor := range []string{"c2", "outsider"} {
		before := time.Now().UTC().Add(-time.Second)
		if err := svc.RenewRoom(ctx, roomID, actor, runhosttest.Idle{}.PublishRow); err != nil {
			t.Fatalf("renew by %s: %v", actor, err)
		}
		if after, err := rooms.GetRoom(ctx, roomID); err != nil || after.Room.UpdatedAt.Before(before) || len(after.Members) != len(d.Members) {
			t.Fatalf("renew by %s saved %+v (err=%v)", actor, after, err)
		}
	}
}

// けんがく checks only the visitor flag and password and changes nothing
// (quest.cgi:1109–1156).
func TestGvGWaitingRoomSpectating(t *testing.T) {
	ctx := context.Background()
	svc, rooms, _, roomID := setupTwoGuildRoom(t)
	waiting := runhost.WaitingRooms(svc.WaitingRoom)
	if err := waiting.AdmitSpectator(ctx, roomID, ""); !errors.Is(err, runhost.ErrSpectatorsNotAllowed) {
		t.Fatalf("closed room: %v", err)
	}
	d, err := rooms.GetRoom(ctx, roomID)
	if err != nil {
		t.Fatal(err)
	}
	d.Room.AllowSpectators, d.Room.MaxMembers = true, len(d.Members)
	if d.Room.PasswordHash, err = runhost.HashPassword("pw"); err != nil {
		t.Fatal(err)
	}
	if err := rooms.SaveRoom(ctx, d.Room, d.Members); err != nil {
		t.Fatal(err)
	}
	before, err := rooms.GetRoom(ctx, roomID)
	if err != nil {
		t.Fatal(err)
	}
	if err := waiting.AdmitSpectator(ctx, roomID, "bad"); !errors.Is(err, runhost.ErrInvalidPassword) {
		t.Fatalf("wrong password: %v", err)
	}
	if err := waiting.AdmitSpectator(ctx, roomID, "pw"); err != nil {
		t.Fatal(err)
	}
	view, err := waiting.SpectateRoom(ctx, "viewer", roomID)
	if err != nil || view == nil || !reflect.DeepEqual(view.Actors, before.Actors()) || !view.Actors[0].Leader || view.Actors[0].TeamID == "" {
		t.Fatalf("spectation: %+v %v", view, err)
	}
	if after, err := rooms.GetRoom(ctx, roomID); err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("spectating changed the room:\n%+v\n%+v %v", before, after, err)
	}
	if err := waiting.AdmitSpectator(ctx, "gone", "pw"); !errors.Is(err, runhost.ErrNotFound) {
		t.Fatalf("missing room: %v", err)
	}
}

type failingGvGSaveRepo struct {
	gvg.RoomRepository
	failSaveRemaining int
	saveCalls         int
	saveErr           error
}

func (f *failingGvGSaveRepo) Unwrap() gvg.RoomRepository { return f.RoomRepository }

func (f *failingGvGSaveRepo) SaveRoom(ctx context.Context, room gvg.GvGRoom, members []gvg.GvGMember) error {
	f.saveCalls++
	if f.failSaveRemaining > 0 {
		f.failSaveRemaining--
		return f.saveErr
	}
	return f.RoomRepository.SaveRoom(ctx, room, members)
}

func TestRenewRoomSpeechPublishAndBoundedRecovery(t *testing.T) {
	ctx := context.Background()
	t0 := time.Now().UTC().Truncate(time.Second)
	now := t0
	baseRooms := gvg.NewMemoryRoomRepository()
	rooms := &failingGvGSaveRepo{RoomRepository: baseRooms}
	svc, _, _, roomID := setupTwoGuildRoomWithRepo(t, rooms, gvg.WithClock(func() time.Time { return now }))

	d, err := baseRooms.GetRoom(ctx, roomID)
	if err != nil {
		t.Fatal(err)
	}
	d.Room.UpdatedAt = t0
	if err := baseRooms.SaveRoom(ctx, d.Room, d.Members); err != nil {
		t.Fatal(err)
	}

	// 1. Outsider is rejected without calling publish or advancing UpdatedAt.
	now = t0.Add(10 * time.Minute)
	pubCalls := 0
	if err := svc.RenewRoom(ctx, roomID, "outsider", func(context.Context) error { pubCalls++; return nil }); !errors.Is(err, gvg.ErrCharacterNotInRoom) {
		t.Fatalf("outsider renew = %v, want ErrCharacterNotInRoom", err)
	}
	if pubCalls != 0 {
		t.Fatalf("outsider called publish %d times", pubCalls)
	}

	// 2. Known publish failure leaves UpdatedAt unchanged.
	appendErr := errors.New("placelog append failed")
	if err := svc.RenewRoom(ctx, roomID, "c1", func(context.Context) error { pubCalls++; return appendErr }); !errors.Is(err, appendErr) {
		t.Fatalf("publish failure = %v, want %v", err, appendErr)
	}
	afterFail, err := baseRooms.GetRoom(ctx, roomID)
	if err != nil {
		t.Fatal(err)
	}
	if pubCalls != 1 || !afterFail.Room.UpdatedAt.Equal(t0) {
		t.Fatalf("publish failure changed UpdatedAt: got %s want %s", afterFail.Room.UpdatedAt, t0)
	}

	// 3. Transient SaveRoom failure after committed publish retries once and succeeds.
	rooms.saveCalls = 0
	rooms.failSaveRemaining = 1
	rooms.saveErr = errors.New("valkey save transient")
	if err := svc.RenewRoom(ctx, roomID, "c1", func(context.Context) error { pubCalls++; return nil }); err != nil {
		t.Fatalf("transient save failure = %v, want nil", err)
	}
	afterRetry, err := baseRooms.GetRoom(ctx, roomID)
	if err != nil {
		t.Fatal(err)
	}
	if rooms.saveCalls != 2 || !afterRetry.Room.UpdatedAt.Equal(now) {
		t.Fatalf("transient retry: saveCalls=%d updated=%s want %s", rooms.saveCalls, afterRetry.Room.UpdatedAt, now)
	}

	// 4. Persistent SaveRoom failure after committed publish returns bounded nil (1 retry max).
	now = t0.Add(20 * time.Minute)
	rooms.saveCalls = 0
	rooms.failSaveRemaining = 5
	if err := svc.RenewRoom(ctx, roomID, "c1", func(context.Context) error { pubCalls++; return nil }); err != nil {
		t.Fatalf("persistent save failure = %v, want bounded nil", err)
	}
	if rooms.saveCalls != 2 {
		t.Fatalf("persistent save retry count = %d, want 2", rooms.saveCalls)
	}

	// 5. Started room rejects without calling publish.
	rooms.failSaveRemaining = 0
	started, err := baseRooms.GetRoom(ctx, roomID)
	if err != nil {
		t.Fatal(err)
	}
	started.Room.Round = 1
	if err := baseRooms.SaveRoom(ctx, started.Room, started.Members); err != nil {
		t.Fatal(err)
	}
	if err := svc.RenewRoom(ctx, roomID, "c1", func(context.Context) error { pubCalls++; return nil }); !errors.Is(err, gvg.ErrMatchAlreadyStarted) {
		t.Fatalf("started room renew = %v, want ErrMatchAlreadyStarted", err)
	}
	if pubCalls != 3 {
		t.Fatalf("started room called publish: pub=%d", pubCalls)
	}
}

type lockGuardGvGRoomRepo struct {
	gvg.RoomRepository
	lockCalls int
	readCalls int
}

func (r *lockGuardGvGRoomRepo) WithRoomLock(ctx context.Context, roomID string, fn func(context.Context) error) error {
	r.lockCalls++
	if lr, ok := r.RoomRepository.(gvg.RoomLockRepository); ok {
		return lr.WithRoomLock(ctx, roomID, fn)
	}
	return fn(ctx)
}

func (r *lockGuardGvGRoomRepo) GetRoom(ctx context.Context, roomID string) (gvg.RoomDetail, error) {
	r.readCalls++
	return r.RoomRepository.GetRoom(ctx, roomID)
}

func TestRenewRoomRejectsNilPublishBeforeLock(t *testing.T) {
	ctx := context.Background()
	rooms := &lockGuardGvGRoomRepo{RoomRepository: gvg.NewMemoryRoomRepository()}
	svc, _, _, roomID := setupTwoGuildRoomWithRepo(t, rooms)
	rooms.lockCalls = 0
	rooms.readCalls = 0

	if err := svc.RenewRoom(ctx, roomID, "c1", nil); err == nil {
		t.Fatal("RenewRoom(nil publish) = nil, want error")
	}
	if rooms.lockCalls != 0 || rooms.readCalls != 0 {
		t.Fatalf("nil publish entered lock/recovery path: locks=%d reads=%d", rooms.lockCalls, rooms.readCalls)
	}
}
