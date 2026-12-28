package casino_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/casino"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/testutil/casinotest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

func TestRoomProjections(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, game := range []casino.GameType{casino.GameTypeIndian, casino.GameTypeHighLow, casino.GameTypeDoppel} {
		for _, phaseCase := range []struct {
			name  string
			round int
		}{{"waiting", 0}, {"started", 1}, {"round", 2}, {"finished", 0}} {
			phase := phaseCase.round
			for _, viewer := range []string{"self", "other", "spectator", "outsider", ""} {
				t.Run(string(game)+"/"+phaseCase.name+"/"+viewer, func(t *testing.T) {
					repo := casinotest.NewMemoryRoomRepository()
					room := casino.Room{ID: "room", Name: "room", GameType: game, Round: phase, Status: casino.RoomStatusWaiting, UpdatedAt: time.Now(), PasswordHash: "secret", HasPassword: true}
					if phase > 0 {
						room.Status = casino.RoomStatusInProgress
					}
					members := []casino.RoomMember{{RoomID: "room", CharacterID: "self", Card: 3, Action: "high"}, {RoomID: "room", CharacterID: "other", Card: 4, Action: "high"}, {RoomID: "room", CharacterID: "spectator", IsSpectator: true, Card: -1}}
					if game == casino.GameTypeDoppel {
						members[0].Action = "♪"
						members[1].Action = "■"
					}
					if err := repo.CreateRoom(ctx, room, members[0]); err != nil {
						t.Fatal(err)
					}
					for _, m := range members[1:] {
						if err := repo.AddMember(ctx, m); err != nil {
							t.Fatal(err)
						}
					}
					chars := &inMemoryCharRepo{chars: map[string]corecharacter.Character{}}
					for _, v := range []string{"self", "other", "spectator", "outsider"} {
						chars.chars[v] = corecharacter.Character{ID: v, PlayerID: "owner"}
					}
					svc, err := casino.NewService(newMockPrizeCasinoRepo(), casinotest.WithStubs(), casino.WithTransactionProvider(txtest.Passthrough{}), casino.WithRoomRepository(repo), casino.WithCharacterRepository(chars))
					if err != nil {
						t.Fatal(err)
					}
					before, err := repo.ListMembers(ctx, "room")
					if err != nil {
						t.Fatal(err)
					}
					view, err := svc.GetRoomView(ctx, "room", "owner", viewer)
					if viewer == "outsider" || viewer == "" {
						if !errors.Is(err, casino.ErrRoomViewForbidden) {
							t.Fatalf("outsider: %v", err)
						}
						return
					}
					if err != nil {
						t.Fatal(err)
					}
					for _, m := range view.Members {
						if m.IsSpectator {
							continue
						}
						hidden := phase > 0 && ((game == casino.GameTypeIndian && m.CharacterID == viewer) || (game != casino.GameTypeIndian && m.CharacterID != viewer))
						if hidden && (m.Card != -1 || m.CardDisplay != "？") {
							t.Errorf("hidden card leaked: %+v", m)
						}
						if !hidden && m.Card != map[string]int{"self": 3, "other": 4}[m.CharacterID] {
							t.Errorf("visible card missing: %+v", m)
						}
						if hidden && game != casino.GameTypeIndian && m.Action != casino.MemberHidden {
							t.Errorf("hidden action leaked: %+v", m)
						}
					}
					after, err := repo.ListMembers(ctx, "room")
					if err != nil {
						t.Fatal(err)
					}
					gotRoom, err := repo.GetRoom(ctx, "room")
					if err != nil {
						t.Fatal(err)
					}
					sort.Slice(before, func(i, j int) bool { return before[i].CharacterID < before[j].CharacterID })
					sort.Slice(after, func(i, j int) bool { return after[i].CharacterID < after[j].CharacterID })
					if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(room, *gotRoom) {
						t.Fatal("read mutated live state")
					}
					if _, err := svc.GetRoomView(ctx, "room", "attacker", viewer); !errors.Is(err, casino.ErrRoomViewForbidden) {
						t.Fatalf("spoof allowed: %v", err)
					}
					lobby, err := svc.ListRooms(ctx)
					if err != nil {
						t.Fatal(err)
					}
					data, err := json.Marshal(lobby)
					if err != nil {
						t.Fatal(err)
					}
					for _, field := range []string{"card", "mark", "action", "members", "secret", "joined_at", "pot"} {
						if strings.Contains(string(data), field) {
							t.Errorf("lobby leaked %s: %s", field, data)
						}
					}
				})
			}
		}
	}
}

type failingProjectionRepo struct {
	casino.RoomRepository
	failure error
}

func (r failingProjectionRepo) ListIdleRoomIDs(context.Context, time.Time, int) ([]string, error) {
	return nil, r.failure
}

func TestRoomProjectionExpiryFailure(t *testing.T) {
	t.Parallel()
	failure := errors.New("expiry unavailable")
	svc, err := casino.NewService(newMockPrizeCasinoRepo(), casinotest.WithStubs(), casino.WithTransactionProvider(txtest.Passthrough{}), casino.WithRoomRepository(failingProjectionRepo{casinotest.NewMemoryRoomRepository(), failure}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ListRooms(context.Background()); err != nil {
		t.Fatalf("lobby called the expiry sweep: %v", err)
	}
	if err := svc.PurgeIdleRooms(context.Background()); !errors.Is(err, failure) {
		t.Fatalf("expiry error lost: %v", err)
	}
}

func TestGameVisibilityExceptions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, tc := range []struct {
		game        casino.GameType
		viewer      string
		action      casino.MemberAction
		stored      int
		card        int
		wantAction  casino.MemberAction
		wantDisplay string
	}{
		{casino.GameTypeIndian, "self", "fold", 3, 3, "fold", "４"},
		{casino.GameTypeIndian, "self", casino.MemberWaiting, 3, 3, casino.MemberWaiting, "４"},
		{casino.GameTypeHighLow, "other", casino.MemberWaiting, 3, 3, casino.MemberWaiting, "４"},
		{casino.GameTypeHighLow, "other", "call", 3, -1, "call", "？"},
		{casino.GameTypeHighLow, "other", "fold", 3, -1, casino.MemberHidden, "？"},
		{casino.GameTypeDoppel, "self", "♪", 3, 3, "♪", "♪"},
		{casino.GameTypeDoppel, "other", "♪", 3, -1, casino.MemberHidden, "？"},
		// No mark exists yet, so none is shown as hidden (casino_doppel.cgi member_html).
		{casino.GameTypeDoppel, "other", casino.MemberUndecided, -1, -1, casino.MemberUndecided, ""},
		{casino.GameTypeDoppel, "other", casino.MemberWaiting, -1, -1, casino.MemberWaiting, ""},
	} {
		t.Run(string(tc.game)+"/"+tc.viewer+"/"+string(tc.action), func(t *testing.T) {
			repo := casinotest.NewMemoryRoomRepository()
			if err := repo.CreateRoom(ctx, casino.Room{ID: "room", GameType: tc.game, Round: 1}, casino.RoomMember{RoomID: "room", CharacterID: "self", Card: tc.stored, Action: tc.action}); err != nil {
				t.Fatal(err)
			}
			if err := repo.AddMember(ctx, casino.RoomMember{RoomID: "room", CharacterID: "other", Card: -1}); err != nil {
				t.Fatal(err)
			}
			svc, err := casino.NewService(newMockPrizeCasinoRepo(), casinotest.WithStubs(), casino.WithTransactionProvider(txtest.Passthrough{}), casino.WithRoomRepository(repo))
			if err != nil {
				t.Fatal(err)
			}
			detail, err := casino.RoomSnapshotForTest(svc, ctx, "room", tc.viewer)
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range detail.Members {
				if m.CharacterID == "self" && (m.Card != tc.card || m.Action != tc.wantAction || m.CardDisplay != tc.wantDisplay) {
					t.Fatalf("incorrect visibility: %+v", m)
				}
			}
		})
	}
}

func TestRoomViewExpiredAndEmptyLobby(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo := casinotest.NewMemoryRoomRepository()
	chars := &inMemoryCharRepo{chars: map[string]corecharacter.Character{"self": {ID: "self", PlayerID: "owner"}}}
	svc, err := casino.NewService(newMockPrizeCasinoRepo(), casinotest.WithStubs(), casino.WithTransactionProvider(txtest.Passthrough{}), casino.WithRoomRepository(repo), casino.WithCharacterRepository(chars))
	if err != nil {
		t.Fatal(err)
	}
	list, err := svc.ListRooms(ctx)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "[]" {
		t.Fatalf("empty lobby must be an array: %s", data)
	}
	if err := repo.CreateRoom(ctx, casino.Room{ID: "expired", UpdatedAt: time.Now().Add(-time.Hour)}, casino.RoomMember{RoomID: "expired", CharacterID: "self"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GetRoomView(ctx, "expired", "owner", "self"); !errors.Is(err, casino.ErrRoomNotFound) {
		t.Fatalf("expired detail: %v", err)
	}
}

type countingBatchCharRepo struct {
	chars       map[string]corecharacter.Character
	batchReads  int
	singleReads int
	lastIDs     []string
	err         error
}

func (r *countingBatchCharRepo) FindByID(_ context.Context, id string) (corecharacter.Character, error) {
	r.singleReads++
	if r.err != nil {
		return corecharacter.Character{}, r.err
	}
	ch, ok := r.chars[id]
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return ch, nil
}

func (r *countingBatchCharRepo) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	return r.FindByID(ctx, id)
}

func (r *countingBatchCharRepo) Update(_ context.Context, ch corecharacter.Character) error {
	r.chars[ch.ID] = ch
	return nil
}

func (r *countingBatchCharRepo) FindNamesByIDs(_ context.Context, ids []string) (map[string]string, error) {
	r.batchReads++
	r.lastIDs = append([]string(nil), ids...)
	if r.err != nil {
		return nil, r.err
	}
	out := make(map[string]string, len(ids))
	for _, id := range ids {
		if ch, ok := r.chars[id]; ok {
			out[id] = ch.Name
		}
	}
	return out, nil
}

func TestListRoomPageAndSummaryResolveNamesInOneRead(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo := casinotest.NewMemoryRoomRepository()
	now := time.Now().UTC()

	// Room 1: leader is not first in member slice, plus another participant and a spectator.
	if err := repo.CreateRoom(ctx, casino.Room{
		ID: "r1", Name: "Alpha", GameType: casino.GameTypeIndian, Speed: casino.SpeedNormal,
		MaxPlayers: 4, Rate: 10, Status: casino.RoomStatusWaiting, LeaderCharacterID: "cid-leader-1",
		PasswordHash: "secret", HasPassword: true, AllowSpectators: true, UpdatedAt: now,
	}, casino.RoomMember{RoomID: "r1", CharacterID: "cid-peer-1", Card: 3, Action: "call", JoinedAt: now.Add(time.Second)}); err != nil {
		t.Fatal(err)
	}
	for _, m := range []casino.RoomMember{
		{RoomID: "r1", CharacterID: "cid-leader-1", Card: 5, Action: "showdown", JoinedAt: now},
		{RoomID: "r1", CharacterID: "cid-spec-1", IsSpectator: true, Card: -1},
		{RoomID: "r1", CharacterID: "cid-peer-2", Card: 7, Action: "fold", JoinedAt: now.Add(2 * time.Second)},
		{RoomID: "r1", CharacterID: "cid-deleted", Card: -1},
	} {
		if err := repo.AddMember(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	// Room 2 and Room 3 so page size 2 leaves Room 3 off the first page.
	if err := repo.CreateRoom(ctx, casino.Room{
		ID: "r2", Name: "Beta", GameType: casino.GameTypeHighLow, Speed: casino.SpeedFast,
		MaxPlayers: 4, Rate: 20, Status: casino.RoomStatusWaiting, LeaderCharacterID: "cid-leader-2",
		UpdatedAt: now,
	}, casino.RoomMember{RoomID: "r2", CharacterID: "cid-leader-2", Card: 1}); err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateRoom(ctx, casino.Room{
		ID: "r3", Name: "Gamma", GameType: casino.GameTypeDoppel, Speed: casino.SpeedSlow,
		MaxPlayers: 4, Rate: 30, Status: casino.RoomStatusWaiting, LeaderCharacterID: "cid-leader-3",
		UpdatedAt: now,
	}, casino.RoomMember{RoomID: "r3", CharacterID: "cid-leader-3", Card: 2}); err != nil {
		t.Fatal(err)
	}

	chars := &countingBatchCharRepo{chars: map[string]corecharacter.Character{
		"cid-leader-1": {ID: "cid-leader-1", Name: "Alice"},
		"cid-peer-1":   {ID: "cid-peer-1", Name: "Bob"},
		"cid-peer-2":   {ID: "cid-peer-2", Name: "Carol"},
		"cid-spec-1":   {ID: "cid-spec-1", Name: "SpectatorDave"},
		"cid-leader-2": {ID: "cid-leader-2", Name: "Eve"},
		"cid-leader-3": {ID: "cid-leader-3", Name: "Frank"},
	}}
	svc, err := casino.NewService(newMockPrizeCasinoRepo(), casinotest.WithStubs(), casino.WithTransactionProvider(txtest.Passthrough{}), casino.WithRoomRepository(repo), casino.WithCharacterRepository(chars))
	if err != nil {
		t.Fatal(err)
	}

	// Selection check (ListRooms) does not query character names.
	if _, err := svc.ListRooms(ctx); err != nil {
		t.Fatal(err)
	}
	if chars.batchReads != 0 || chars.singleReads != 0 {
		t.Fatalf("ListRooms queried character repo: batch=%d single=%d", chars.batchReads, chars.singleReads)
	}

	// Page 1 (2 rooms): resolves all participants on the page in exactly 1 batch read.
	page, hasNext, err := svc.ListRoomPage(ctx, 0, 2)
	if err != nil {
		t.Fatal(err)
	}
	if !hasNext || len(page) != 2 {
		t.Fatalf("page = (%d, hasNext=%t), want (2, true)", len(page), hasNext)
	}
	if chars.batchReads != 1 || chars.singleReads != 0 {
		t.Fatalf("page 1 reads: batch=%d single=%d, want 1/0", chars.batchReads, chars.singleReads)
	}
	for _, id := range chars.lastIDs {
		if id == "cid-spec-1" || id == "cid-leader-3" {
			t.Fatalf("page 1 resolved out-of-page or spectator ID %q: %v", id, chars.lastIDs)
		}
	}
	if page[0].LeaderName != "Alice" || !reflect.DeepEqual(page[0].MemberNames, []string{"Alice", "Bob", "Carol"}) {
		t.Fatalf("r1 summary names = (%q, %v), want (Alice, [Alice Bob Carol])", page[0].LeaderName, page[0].MemberNames)
	}
	if page[1].LeaderName != "Eve" || !reflect.DeepEqual(page[1].MemberNames, []string{"Eve"}) {
		t.Fatalf("r2 summary names = (%q, %v), want (Eve, [Eve])", page[1].LeaderName, page[1].MemberNames)
	}
	data, err := json.Marshal(page)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"cid-", "SpectatorDave", "card", "action", "secret", "pot", `"members"`} {
		if strings.Contains(string(data), forbidden) {
			t.Fatalf("page JSON leaked %s: %s", forbidden, data)
		}
	}

	// Empty page makes 0 DB reads.
	chars.batchReads = 0
	empty, hasNext, err := svc.ListRoomPage(ctx, 10, 2)
	if err != nil || hasNext || len(empty) != 0 || chars.batchReads != 0 {
		t.Fatalf("empty page = (%v, %t, %v, reads=%d)", empty, hasNext, err, chars.batchReads)
	}

	// Selected room resolves only that room in 1 batch read.
	chars.batchReads = 0
	selected, err := svc.GetRoomSummary(ctx, "r1")
	if err != nil {
		t.Fatal(err)
	}
	if chars.batchReads != 1 || chars.singleReads != 0 {
		t.Fatalf("selected reads: batch=%d single=%d, want 1/0", chars.batchReads, chars.singleReads)
	}
	if selected.LeaderName != "Alice" || !reflect.DeepEqual(selected.MemberNames, []string{"Alice", "Bob", "Carol"}) {
		t.Fatalf("selected summary = %+v", selected)
	}
	if _, err := svc.GetRoomSummary(ctx, "missing"); !errors.Is(err, casino.ErrRoomNotFound) {
		t.Fatalf("missing summary err = %v, want ErrRoomNotFound", err)
	}

	// Name-read failure propagates.
	chars.err = errors.New("db unavailable")
	if _, _, err := svc.ListRoomPage(ctx, 0, 2); !errors.Is(err, chars.err) {
		t.Fatalf("ListRoomPage error = %v, want %v", err, chars.err)
	}
	if _, err := svc.GetRoomSummary(ctx, "r1"); !errors.Is(err, chars.err) {
		t.Fatalf("GetRoomSummary error = %v, want %v", err, chars.err)
	}
}

type failingRoomListRepo struct {
	casino.RoomRepository
	err error
}

func (r failingRoomListRepo) ListActiveRooms(ctx context.Context) ([]casino.RoomDetail, error) {
	if r.err != nil {
		return nil, r.err
	}
	return r.RoomRepository.ListActiveRooms(ctx)
}

func TestService_HasRoom(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	base := casinotest.NewMemoryRoomRepository()
	if err := base.CreateRoom(ctx, casino.Room{ID: "open", Name: "Open", Status: casino.RoomStatusWaiting, UpdatedAt: time.Now()}, casino.RoomMember{RoomID: "open", CharacterID: "c1"}); err != nil {
		t.Fatal(err)
	}
	if err := base.CreateRoom(ctx, casino.Room{ID: "closed", Name: "Closed", Status: casino.RoomStatusDisbanded, UpdatedAt: time.Now()}, casino.RoomMember{RoomID: "closed", CharacterID: "c2"}); err != nil {
		t.Fatal(err)
	}
	repo := &failingRoomListRepo{RoomRepository: base}
	svc, err := casino.NewService(newMockPrizeCasinoRepo(), casinotest.WithStubs(), casino.WithTransactionProvider(txtest.Passthrough{}), casino.WithRoomRepository(repo))
	if err != nil {
		t.Fatal(err)
	}

	if ok, err := svc.HasRoom(ctx, "actor", "open"); err != nil || !ok {
		t.Fatalf("active room = (%t, %v), want (true, nil)", ok, err)
	}
	if ok, err := svc.HasRoom(ctx, "actor", "closed"); err != nil || ok {
		t.Fatalf("disbanded room = (%t, %v), want (false, nil)", ok, err)
	}
	if ok, err := svc.HasRoom(ctx, "actor", "missing"); err != nil || ok {
		t.Fatalf("missing room = (%t, %v), want (false, nil)", ok, err)
	}
	repo.err = errors.New("room store down")
	if ok, err := svc.HasRoom(ctx, "actor", "open"); ok || !errors.Is(err, repo.err) {
		t.Fatalf("read failure = (%t, %v), want (false, %v)", ok, err, repo.err)
	}
}
