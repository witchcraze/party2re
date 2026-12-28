package casino_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/witchcraze/party2re/internal/casino"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/testutil/casinotest"
	"github.com/witchcraze/party2re/internal/testutil/randomtest"
)

var errDraw = errors.New("random source failure")

// txErrRecorder keeps the last callback error, which makes a real transaction roll back.
type txErrRecorder struct{ err error }

func (r *txErrRecorder) RunInTx(ctx context.Context, fn func(context.Context) error) error {
	r.err = fn(ctx)
	return r.err
}

func TestSpinSlot_DrawFailuresRollBack(t *testing.T) {
	// Three reels, then the blessing bonus drawn only after a win.
	for failing := range 4 {
		repo := newMockPrizeCasinoRepo()
		repo.accounts["c1"] = casino.Account{CharacterID: "c1", Coins: 100}
		chars := &inMemoryCharRepo{chars: map[string]corecharacter.Character{"c1": {ID: "c1"}}}
		tx := &txErrRecorder{}
		rng := &randomtest.Sequence{Draws: make([]int, failing), Err: errDraw}
		svc, err := casino.NewService(repo, casinotest.WithStubs(), casino.WithTransactionProvider(tx), casino.WithCharacterRepository(chars), casino.WithRandomSource(rng),
			casino.WithBlessingProvider(stubBlessingProvider(func(context.Context, string) (bool, error) { return true, nil })))
		if err != nil {
			t.Fatal(err)
		}
		_, _, err = svc.SpinSlot(t.Context(), "c1", 10)
		if !errors.Is(err, errDraw) || !errors.Is(tx.err, errDraw) {
			t.Errorf("draw %d: err=%v tx=%v, want %v", failing, err, tx.err, errDraw)
		}
		if want := []int{5, 5, 5, 4}[:failing+1]; !slices.Equal(rng.Bounds, want) {
			t.Errorf("draw %d: bounds=%v, want %v", failing, rng.Bounds, want)
		}
		if got := repo.accounts["c1"].Coins; got != 100 {
			t.Errorf("draw %d: coins=%d, want 100", failing, got)
		}
	}
}

func TestSpinSlotMachine_Endpoints(t *testing.T) {
	for draw, want := range map[int]casino.SlotSymbol{0: casino.SymbolCherry, 4: casino.SymbolSeven} {
		res, err := casino.SpinSlotMachine(10, &randomtest.Sequence{Draws: []int{draw, draw, draw}})
		if err != nil || res.Reels != [3]casino.SlotSymbol{want, want, want} {
			t.Errorf("draw %d: %+v, %v; want three %s", draw, res, err, want)
		}
	}
}

// newDrawRoom returns a waiting room led by p1 with p2 and p3 as members.
func newDrawRoom(t *testing.T, game casino.GameType, rng *randomtest.Sequence) (*casino.Service, *txErrRecorder, string) {
	t.Helper()
	repo, tx := newMockPrizeCasinoRepo(), &txErrRecorder{}
	chars := &inMemoryCharRepo{chars: map[string]corecharacter.Character{}}
	for _, id := range []string{"p1", "p2", "p3"} {
		chars.chars[id] = corecharacter.Character{ID: id}
		repo.accounts[id] = casino.Account{CharacterID: id, Coins: 500}
	}
	svc, err := casino.NewService(repo, casinotest.WithStubs(), casino.WithTransactionProvider(tx), casino.WithRoomRepository(newMockMemoryRoomRepo()),
		casino.WithCharacterRepository(chars), casino.WithRandomSource(rng))
	if err != nil {
		t.Fatal(err)
	}
	detail, err := svc.CreateRoom(t.Context(), "p1", casino.CreateRoomRequest{Name: "Draws", GameType: game, Speed: casino.SpeedFast, MaxPlayers: 4, Rate: 10})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"p2", "p3"} {
		if _, err := svc.JoinRoom(t.Context(), detail.Room.ID, id, ""); err != nil {
			t.Fatal(err)
		}
	}
	return svc, tx, detail.Room.ID
}

func TestStartIndianPoker_DealsFromInjectedSource(t *testing.T) {
	// Each deal removes its card, so the last endpoints of the shrinking deck are 12, 11 and 10.
	for _, tc := range []struct{ draws, cards []int }{{[]int{0, 0, 0}, []int{0, 1, 2}}, {[]int{12, 11, 10}, []int{12, 11, 10}}} {
		rng := &randomtest.Sequence{Draws: tc.draws}
		svc, _, roomID := newDrawRoom(t, casino.GameTypeIndian, rng)
		if _, err := svc.StartIndianPoker(t.Context(), roomID, "p1"); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(rng.Bounds, []int{13, 12, 11}) {
			t.Errorf("bounds=%v, want [13 12 11]", rng.Bounds)
		}
		// A player sees every card but their own.
		cards := map[string]int{}
		for _, viewer := range []string{"p1", "p2"} {
			detail, err := casino.RoomSnapshotForTest(svc, t.Context(), roomID, viewer)
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range detail.Members {
				if m.CharacterID != viewer {
					cards[m.CharacterID] = m.Card
				}
			}
		}
		if got := []int{cards["p1"], cards["p2"], cards["p3"]}; !slices.Equal(got, tc.cards) {
			t.Errorf("draws %v dealt %v, want %v", tc.draws, got, tc.cards)
		}
	}
	for failing := range 3 {
		svc, tx, roomID := newDrawRoom(t, casino.GameTypeIndian, &randomtest.Sequence{Draws: make([]int, failing), Err: errDraw})
		if _, err := svc.StartIndianPoker(t.Context(), roomID, "p1"); !errors.Is(err, errDraw) || !errors.Is(tx.err, errDraw) {
			t.Errorf("draw %d: err=%v tx=%v, want %v", failing, err, tx.err, errDraw)
		}
		detail, err := casino.RoomSnapshotForTest(svc, t.Context(), roomID, "p1")
		if err != nil || detail.Room.Round != 0 {
			t.Errorf("draw %d: room=%+v err=%v, want a waiting room", failing, detail, err)
		}
	}
}

func TestDoppel_DrawsNextLeaderFromInjectedSource(t *testing.T) {
	for _, tc := range []struct {
		draws []int
		err   error
		want  string
	}{{[]int{0}, nil, "p2"}, {[]int{1}, nil, "p3"}, {nil, errDraw, "p1"}} {
		rng := &randomtest.Sequence{Draws: tc.draws, Err: tc.err}
		svc, tx, roomID := newDrawRoom(t, casino.GameTypeDoppel, rng)
		if _, err := svc.StartDoppel(t.Context(), roomID, "p1"); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"p1", "p2"} {
			if _, err := svc.PlayDoppelAction(t.Context(), roomID, id, 0); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := svc.PlayDoppelAction(t.Context(), roomID, "p3", 0); !errors.Is(err, tc.err) || !errors.Is(tx.err, tc.err) {
			t.Fatalf("draws %v: err=%v tx=%v, want %v", tc.draws, err, tx.err, tc.err)
		}
		detail, err := casino.RoomSnapshotForTest(svc, t.Context(), roomID, "p1")
		if err != nil || detail.Room.LeaderCharacterID != tc.want || !slices.Equal(rng.Bounds, []int{2}) {
			t.Errorf("draws %v: leader=%s bounds=%v err=%v, want %s", tc.draws, detail.Room.LeaderCharacterID, rng.Bounds, err, tc.want)
		}
	}
}
