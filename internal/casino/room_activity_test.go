package casino_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/casino"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/casinotest"
)

func TestCharacterRoomObservationUsesActualAdmission(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo := casinotest.NewMemoryRoomRepository()
	chars := &inMemoryCharRepo{chars: map[string]corecharacter.Character{"actor": {ID: "actor", PlayerID: "owner"}, "spectator": {ID: "spectator", PlayerID: "owner"}, "other": {ID: "other", PlayerID: "another"}}}
	svc, err := casino.NewService(newMockPrizeCasinoRepo(), casino.WithRoomRepository(repo), casino.WithCharacterRepository(chars))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := svc.GetCharacterRoomView(ctx, "owner", "actor"); err != nil || got != nil {
		t.Fatalf("absent: %+v %v", got, err)
	}
	room := casino.Room{ID: "room", Status: casino.RoomStatusInProgress, GameType: casino.GameTypeIndian, Round: 1, UpdatedAt: time.Now(), PasswordHash: "secret"}
	if err := repo.CreateRoom(ctx, room, casino.RoomMember{RoomID: "room", CharacterID: "actor", Card: 3}); err != nil {
		t.Fatal(err)
	}
	if err := repo.AddMember(ctx, casino.RoomMember{RoomID: "room", CharacterID: "spectator", IsSpectator: true, Card: -1}); err != nil {
		t.Fatal(err)
	}
	for _, actor := range []string{"actor", "spectator"} {
		if active, err := svc.HasCharacterRoom(ctx, actor); err != nil || !active {
			t.Fatalf("public admission: %v %v", active, err)
		}
		view, err := svc.GetCharacterRoomView(ctx, "owner", actor)
		if err != nil || view == nil || view.Room.ID != "room" {
			t.Fatalf("admitted: %+v %v", view, err)
		}
		for _, member := range view.Members {
			if actor == "actor" && member.CharacterID == actor && member.Card != -1 {
				t.Fatal("own indian card leaked")
			}
		}
	}
	if active, err := svc.HasCharacterRoom(ctx, "other"); err != nil || active {
		t.Fatalf("unadmitted: %v %v", active, err)
	}
	if got, err := svc.GetCharacterRoomView(ctx, "owner", "other"); got != nil || !errors.Is(err, casino.ErrRoomViewForbidden) {
		t.Fatalf("unowned: %+v %v", got, err)
	}
	if after, err := repo.GetRoom(ctx, "room"); err != nil || !reflect.DeepEqual(room, *after) {
		t.Fatalf("GET advanced/renewed room: %+v %v", after, err)
	}
	for _, state := range []string{"expired", "disbanded"} {
		room.UpdatedAt = time.Now()
		if state == "expired" {
			room.UpdatedAt = time.Now().Add(-casino.IdleRoomTimeout - time.Hour)
		} else {
			room.Status = casino.RoomStatusDisbanded
		}
		if err := repo.UpdateRoom(ctx, room); err != nil {
			t.Fatal(err)
		}
		if active, err := svc.HasCharacterRoom(ctx, "actor"); err != nil || active {
			t.Fatalf("%s admission: %v %v", state, active, err)
		}
	}
}

type failedActivityIndex struct {
	casino.RoomRepository
	err   error
	calls int
}

func (r *failedActivityIndex) GetCharacterRoom(context.Context, string) (string, error) {
	r.calls++
	return "", r.err
}

func TestCharacterRoomObservationPropagatesIndexFailure(t *testing.T) {
	t.Parallel()
	want := errors.New("activity index failed")
	repo := &failedActivityIndex{RoomRepository: casinotest.NewMemoryRoomRepository(), err: want}
	chars := &inMemoryCharRepo{chars: map[string]corecharacter.Character{"actor": {ID: "actor", PlayerID: "owner"}}}
	svc, err := casino.NewService(newMockPrizeCasinoRepo(), casino.WithRoomRepository(repo), casino.WithCharacterRepository(chars))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := svc.GetCharacterRoomView(context.Background(), "other", "actor"); got != nil || !errors.Is(err, casino.ErrRoomViewForbidden) || repo.calls != 0 {
		t.Fatalf("read index before ownership: %+v %v calls=%d", got, err, repo.calls)
	}
	if got, err := svc.GetCharacterRoomView(context.Background(), "owner", "actor"); got != nil || !errors.Is(err, want) || repo.calls != 1 {
		t.Fatalf("hidden index failure: %+v %v", got, err)
	}
	if active, err := svc.HasCharacterRoom(context.Background(), "actor"); active || !errors.Is(err, want) {
		t.Fatalf("public index failure: %v %v", active, err)
	}

	blankRepo := &failedActivityIndex{RoomRepository: casinotest.NewMemoryRoomRepository(), err: nil}
	blankSvc, err := casino.NewService(newMockPrizeCasinoRepo(), casino.WithRoomRepository(blankRepo), casino.WithCharacterRepository(chars))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := blankSvc.GetCharacterRoomView(context.Background(), "owner", "actor"); got != nil || !errors.Is(err, casino.ErrInvalidRoomMapping) {
		t.Fatalf("blank mapping treated as absence: %+v %v", got, err)
	}
	if active, err := blankSvc.HasCharacterRoom(context.Background(), "actor"); active || !errors.Is(err, casino.ErrInvalidRoomMapping) {
		t.Fatalf("public blank index: %v %v", active, err)
	}
}

// Room speech renews the room; it must reject non-members and ended rooms and,
// racing admissions under the room lock, never drop a member it did not read.
func TestRenewRoomRejectsOutsidersAndPreservesConcurrentAdmissions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo := casinotest.NewMemoryRoomRepository()
	cfg := testutil.GetStressConfig()
	chars := &inMemoryCharRepo{chars: map[string]corecharacter.Character{}}
	for worker := range cfg.Workers {
		id := fmt.Sprintf("joiner-%d", worker)
		chars.chars[id] = corecharacter.Character{ID: id, Name: id}
	}
	svc, err := casino.NewService(newMockPrizeCasinoRepo(), casino.WithRoomRepository(repo), casino.WithCharacterRepository(chars))
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().UTC().Add(-20 * time.Minute)
	room := casino.Room{ID: "room", Name: "room", Status: casino.RoomStatusWaiting, GameType: casino.GameTypeIndian, MaxPlayers: cfg.Workers + 1, UpdatedAt: old}
	if err := repo.CreateRoom(ctx, room, casino.RoomMember{RoomID: "room", CharacterID: "leader"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.RenewRoom(ctx, "room", "outsider", nil); !errors.Is(err, casino.ErrMemberNotFound) {
		t.Fatalf("outsider renewal: %v", err)
	}

	res := testutil.RunConcurrentStressTest(t, cfg, func(worker, op int) error {
		if op == 0 {
			_, err := svc.JoinRoom(ctx, "room", fmt.Sprintf("joiner-%d", worker), "")
			return err
		}
		return svc.RenewRoom(ctx, "room", "leader", nil)
	})
	if res.Failures != 0 {
		t.Fatalf("stress failures: %+v", res)
	}
	members, err := repo.ListMembers(ctx, "room")
	if err != nil || len(members) != cfg.Workers+1 {
		t.Fatalf("members after race: %d %v", len(members), err)
	}
	for _, member := range members {
		if (member.CharacterID == "leader") != member.LastActionAt.After(old) {
			t.Errorf("speech changed the wrong member's action time: %+v", member)
		}
	}
	if got, err := repo.GetRoom(ctx, "room"); err != nil || !got.UpdatedAt.After(old) {
		t.Fatalf("room not renewed: %+v %v", got, err)
	}

	got, _ := repo.GetRoom(ctx, "room")
	got.UpdatedAt = time.Now().UTC().Add(-casino.IdleRoomTimeout - time.Minute)
	if err := repo.UpdateRoom(ctx, *got); err != nil {
		t.Fatal(err)
	}
	if err := svc.RenewRoom(ctx, "room", "leader", nil); !errors.Is(err, casino.ErrRoomNotFound) {
		t.Fatalf("expired renewal: %v", err)
	}
}

type failingRenewRoomRepo struct {
	casino.RoomRepository
	updateCalls         int
	failUpdateRemaining int
	updateErr           error
}

func (r *failingRenewRoomRepo) UpdateRoomDetail(ctx context.Context, detail casino.RoomDetail) error {
	r.updateCalls++
	if r.failUpdateRemaining > 0 {
		r.failUpdateRemaining--
		return r.updateErr
	}
	return r.RoomRepository.UpdateRoomDetail(ctx, detail)
}

func TestRenewRoomSpeechPublishAndBoundedRecovery(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	base := casinotest.NewMemoryRoomRepository()
	repo := &failingRenewRoomRepo{RoomRepository: base}
	chars := &inMemoryCharRepo{chars: map[string]corecharacter.Character{}}
	svc, err := casino.NewService(newMockPrizeCasinoRepo(), casino.WithRoomRepository(repo), casino.WithCharacterRepository(chars))
	if err != nil {
		t.Fatal(err)
	}

	old := time.Now().UTC().Add(-20 * time.Minute).Truncate(time.Second)
	room := casino.Room{ID: "room", Name: "room", Status: casino.RoomStatusWaiting, GameType: casino.GameTypeIndian, MaxPlayers: 4, UpdatedAt: old}
	if err := base.CreateRoom(ctx, room, casino.RoomMember{RoomID: "room", CharacterID: "leader", LastActionAt: old}); err != nil {
		t.Fatal(err)
	}
	memberActionAt := func() time.Time {
		t.Helper()
		members, err := base.ListMembers(ctx, "room")
		if err != nil || len(members) != 1 {
			t.Fatalf("list members: %+v %v", members, err)
		}
		return members[0].LastActionAt
	}

	// 1. Outsider is rejected without calling publish or advancing timestamps.
	pubCalls := 0
	if err := svc.RenewRoom(ctx, "room", "outsider", func(context.Context) error { pubCalls++; return nil }); !errors.Is(err, casino.ErrMemberNotFound) {
		t.Fatalf("outsider renew = %v, want ErrMemberNotFound", err)
	}
	if pubCalls != 0 {
		t.Fatalf("outsider called publish %d times", pubCalls)
	}

	// 2. Known publish failure leaves UpdatedAt and LastActionAt unchanged.
	appendErr := errors.New("placelog append failed")
	if err := svc.RenewRoom(ctx, "room", "leader", func(context.Context) error { pubCalls++; return appendErr }); !errors.Is(err, appendErr) {
		t.Fatalf("publish failure = %v, want %v", err, appendErr)
	}
	got, err := base.GetRoom(ctx, "room")
	if err != nil {
		t.Fatal(err)
	}
	if pubCalls != 1 || repo.updateCalls != 0 || !got.UpdatedAt.Equal(old) || !memberActionAt().Equal(old) {
		t.Fatalf("publish failure mutated room: pub=%d updates=%d updated=%s lastAction=%s want %s", pubCalls, repo.updateCalls, got.UpdatedAt, memberActionAt(), old)
	}

	// 3. Transient UpdateRoomDetail failure after committed publish retries once and succeeds.
	repo.updateCalls = 0
	repo.failUpdateRemaining = 1
	repo.updateErr = errors.New("valkey save transient")
	if err := svc.RenewRoom(ctx, "room", "leader", func(context.Context) error { pubCalls++; return nil }); err != nil {
		t.Fatalf("transient update failure = %v, want nil", err)
	}
	got, err = base.GetRoom(ctx, "room")
	if err != nil {
		t.Fatal(err)
	}
	if repo.updateCalls != 2 || !got.UpdatedAt.After(old) || !memberActionAt().After(old) {
		t.Fatalf("transient retry: updates=%d updated=%s lastAction=%s old=%s", repo.updateCalls, got.UpdatedAt, memberActionAt(), old)
	}

	// 4. Persistent UpdateRoomDetail failure after committed publish returns bounded nil (1 retry max).
	repo.updateCalls = 0
	repo.failUpdateRemaining = 5
	if err := svc.RenewRoom(ctx, "room", "leader", func(context.Context) error { pubCalls++; return nil }); err != nil {
		t.Fatalf("persistent update failure = %v, want bounded nil", err)
	}
	if repo.updateCalls != 2 {
		t.Fatalf("persistent update retry count = %d, want 2", repo.updateCalls)
	}

	// 5. Direct renewal without publish propagates UpdateRoomDetail failure without swallowing.
	repo.updateCalls = 0
	repo.failUpdateRemaining = 1
	if err := svc.RenewRoom(ctx, "room", "leader", nil); !errors.Is(err, repo.updateErr) {
		t.Fatalf("nil-publish update failure = %v, want %v", err, repo.updateErr)
	}
	if repo.updateCalls != 1 {
		t.Fatalf("nil-publish update calls = %d, want 1", repo.updateCalls)
	}

	// 6. Expired and disbanded rooms reject without calling publish.
	repo.failUpdateRemaining = 0
	snapshot, err := base.GetRoom(ctx, "room")
	if err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{"expired", "disbanded"} {
		cur := *snapshot
		if state == "expired" {
			cur.UpdatedAt = time.Now().UTC().Add(-casino.IdleRoomTimeout - time.Minute)
		} else {
			cur.UpdatedAt = time.Now().UTC()
			cur.Status = casino.RoomStatusDisbanded
		}
		if err := base.UpdateRoom(ctx, cur); err != nil {
			t.Fatal(err)
		}
		beforePub := pubCalls
		if err := svc.RenewRoom(ctx, "room", "leader", func(context.Context) error { pubCalls++; return nil }); !errors.Is(err, casino.ErrRoomNotFound) {
			t.Fatalf("%s renew = %v, want ErrRoomNotFound", state, err)
		}
		if pubCalls != beforePub {
			t.Fatalf("%s called publish: before=%d after=%d", state, beforePub, pubCalls)
		}
	}
}
