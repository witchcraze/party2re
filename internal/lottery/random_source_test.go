package lottery_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/lottery"
	"github.com/witchcraze/party2re/internal/testutil/lotterytest"
	"github.com/witchcraze/party2re/internal/testutil/randomtest"
)

var errDraw = errors.New("random source failure")

func TestPlayRaffle_DrawEndpointsAndFailures(t *testing.T) {
	for _, tc := range []struct {
		tickets int
		draws   []int
		err     error
		roll    int
	}{{3, []int{0, 0}, nil, 0}, {3, []int{999, 11}, nil, 999}, {300, []int{99, 11}, nil, 99}, {3, nil, errDraw, 0}, {3, []int{999}, errDraw, 0}} {
		used := false
		repo := &mockLotteryRepo{
			getRaffleTicketsFn: func(context.Context, string) (int, error) { return tc.tickets, nil },
			useRaffleTicketsFn: func(context.Context, string, int) (int, error) { used = true; return 0, nil },
		}
		rng, tx := &randomtest.Sequence{Draws: tc.draws, Err: tc.err}, &mockTxProvider{}
		svc, err := lottery.NewService(repo, lotterytest.WithStubs(), lottery.WithRandomSource(rng), lottery.WithInventoryRepository(&mockInventoryRepo{}), lottery.WithTransactionProvider(tx))
		if err != nil {
			t.Fatal(err)
		}
		res, _, _, err := svc.PlayRaffle(t.Context(), "char-1")
		if !errors.Is(err, tc.err) || res.Roll != tc.roll {
			t.Errorf("%+v: roll=%d err=%v", tc, res.Roll, err)
		}
		if failed := tc.err != nil; tx.rolledBack != failed || used == failed {
			t.Errorf("%+v: rolledBack=%t used=%t", tc, tx.rolledBack, used)
		}
		bounds := []int{1000, 12}
		if tc.tickets == 300 {
			bounds[0] = 100
		}
		if want := bounds[:min(len(tc.draws)+1, 2)]; !slices.Equal(rng.Bounds, want) {
			t.Errorf("%+v: bounds=%v, want %v", tc, rng.Bounds, want)
		}
	}
}

func TestDrawTakarakuji_EveryDrawFailureRollsBack(t *testing.T) {
	now := time.Date(2026, 10, 11, 0, 0, 0, 0, time.UTC)
	// Seven winners from the shrinking pool, then the next round's three prizes and two quotas.
	bounds := []int{20, 19, 18, 17, 16, 15, 14, 5, 9, 2, 9, 3}
	for failing := range bounds {
		created := false
		repo := &mockLotteryRepo{
			getActiveTakarakujiRoundFn: func(context.Context) (lottery.TakarakujiRound, error) {
				return lottery.TakarakujiRound{RoundID: 1, DrawDate: now, Prize1Amount: 1, Prize2Amount: 2, Prize3Amount: 4}, nil
			},
			createTakarakujiRoundFn: func(_ context.Context, r lottery.TakarakujiRound) (lottery.TakarakujiRound, error) {
				created = true
				return r, nil
			},
		}
		rng, tx := &randomtest.Sequence{Draws: make([]int, failing), Err: errDraw}, &mockTxProvider{}
		svc, err := lottery.NewService(repo, lotterytest.WithStubs(), lottery.WithRandomSource(rng), lottery.WithTransactionProvider(tx))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.DrawTakarakuji(t.Context(), now); !errors.Is(err, errDraw) || !tx.rolledBack || created {
			t.Errorf("draw %d: err=%v rolledBack=%t created=%t", failing, err, tx.rolledBack, created)
		}
		if !slices.Equal(rng.Bounds, bounds[:failing+1]) {
			t.Errorf("draw %d: bounds=%v, want %v", failing, rng.Bounds, bounds[:failing+1])
		}
	}
}

func TestGetTakarakujiStatus_DrawFailureCreatesNoRound(t *testing.T) {
	repo := &mockLotteryRepo{
		getActiveTakarakujiRoundFn: func(context.Context) (lottery.TakarakujiRound, error) {
			return lottery.TakarakujiRound{}, lottery.ErrRoundNotFound
		},
		createTakarakujiRoundFn: func(context.Context, lottery.TakarakujiRound) (lottery.TakarakujiRound, error) {
			t.Error("created a round after a failed draw")
			return lottery.TakarakujiRound{}, nil
		},
	}
	svc, err := lottery.NewService(repo, lotterytest.WithStubs(), lottery.WithRandomSource(&randomtest.Sequence{Err: errDraw}), lottery.WithTransactionProvider(&mockTxProvider{}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GetTakarakujiStatus(t.Context()); !errors.Is(err, errDraw) {
		t.Fatalf("err = %v, want %v", err, errDraw)
	}
}
