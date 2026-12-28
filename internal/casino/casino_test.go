package casino_test

import (
	"context"
	"errors"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/casino"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/testutil/casinotest"
	"github.com/witchcraze/party2re/internal/testutil/randomtest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

type mockCasinoRepo struct {
	getAccountFn      func(ctx context.Context, charID string) (casino.Account, error)
	adjustFn          func(ctx context.Context, charID string, delta int64) (casino.Account, error)
	deductAndCreditFn func(ctx context.Context, charID string, bet int64, payout int64) (casino.Account, error)
}

func (m *mockCasinoRepo) GetAccount(ctx context.Context, charID string) (casino.Account, error) {
	if m.getAccountFn != nil {
		return m.getAccountFn(ctx, charID)
	}
	return casino.Account{CharacterID: charID, Coins: 1000, UpdatedAt: time.Now().UTC()}, nil
}

func (m *mockCasinoRepo) GetAccountForUpdate(ctx context.Context, charID string) (casino.Account, error) {
	return m.GetAccount(ctx, charID)
}

func (m *mockCasinoRepo) DebitCardBet(ctx context.Context, charID string, bet int64) (casino.Account, error) {
	return m.AdjustCoins(ctx, charID, -bet)
}

func (m *mockCasinoRepo) AdjustCoins(ctx context.Context, charID string, delta int64) (casino.Account, error) {
	if m.adjustFn != nil {
		return m.adjustFn(ctx, charID, delta)
	}
	return casino.Account{CharacterID: charID, Coins: 1000 + delta}, nil
}

func (m *mockCasinoRepo) DeductBetAndCreditPayout(ctx context.Context, charID string, bet int64, payout int64) (casino.Account, error) {
	if m.deductAndCreditFn != nil {
		return m.deductAndCreditFn(ctx, charID, bet, payout)
	}
	return casino.Account{CharacterID: charID, Coins: 1000 - bet + payout}, nil
}

func TestCasinoService_Exchanges(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	var currentCoins int64 = 0
	repo := &mockCasinoRepo{
		adjustFn: func(_ context.Context, charID string, delta int64) (casino.Account, error) {
			currentCoins += delta
			return casino.Account{CharacterID: charID, Coins: currentCoins}, nil
		},
		deductAndCreditFn: func(_ context.Context, charID string, bet int64, payout int64) (casino.Account, error) {
			currentCoins = currentCoins - bet + payout
			return casino.Account{CharacterID: charID, Coins: currentCoins}, nil
		},
	}
	runner := &stubTransactionRunner{money: 10000}
	svc, err := casino.NewService(repo, casinotest.WithStubs(), casino.WithTransactionProvider(txtest.Passthrough{}), casino.WithEconomy(runner))
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	t.Run("Buy Coins: 100 coins -> 2000 gold cost", func(t *testing.T) {
		acc, char, err := svc.ExchangeGoldToCoins(ctx, "char1", 100)
		if err != nil {
			t.Fatalf("ExchangeGoldToCoins error: %v", err)
		}
		if acc.Coins != 100 || char.Money != 8000 {
			t.Errorf("acc.Coins = %d, char.Money = %d", acc.Coins, char.Money)
		}
	})

	t.Run("Invalid amount returns error", func(t *testing.T) {
		_, _, err := svc.ExchangeGoldToCoins(ctx, "char1", 0)
		if !errors.Is(err, casino.ErrInvalidAmount) {
			t.Errorf("got %v, want ErrInvalidAmount", err)
		}
		_, _, err = svc.ExchangeGoldToCoins(ctx, "char1", -1)
		if !errors.Is(err, casino.ErrInvalidAmount) {
			t.Errorf("got %v, want ErrInvalidAmount", err)
		}
		_, _, err = svc.ExchangeGoldToCoins(ctx, "char1", -100)
		if !errors.Is(err, casino.ErrInvalidAmount) {
			t.Errorf("got %v, want ErrInvalidAmount", err)
		}
	})

	t.Run("Overflow amount (2^62, MaxInt64, near MaxInt64) rejected without side-effects", func(t *testing.T) {
		// 2^62 = 4611686018427387904, where 2^62 * 20 wrapped to 0 in int64
		const overflow2To62 = int64(1) << 62
		runner.called = false
		currentCoins = 50
		runner.money = 0 // Zero gold balance: must not get free coins!

		_, _, err := svc.ExchangeGoldToCoins(ctx, "char1", overflow2To62)
		if !errors.Is(err, casino.ErrCoinOverflow) {
			t.Fatalf("expected ErrCoinOverflow for 2^62 coins, got %v", err)
		}
		if currentCoins != 50 {
			t.Errorf("coins modified on 2^62 overflow: got %d, want 50", currentCoins)
		}
		if runner.money != 0 {
			t.Errorf("runner money modified: got %d, want 0", runner.money)
		}

		// math.MaxInt64
		_, _, err = svc.ExchangeGoldToCoins(ctx, "char1", math.MaxInt64)
		if !errors.Is(err, casino.ErrCoinOverflow) {
			t.Fatalf("expected ErrCoinOverflow for MaxInt64, got %v", err)
		}
		if currentCoins != 50 {
			t.Errorf("coins modified on MaxInt64 overflow: got %d, want 50", currentCoins)
		}

		// math.MaxInt64 - 1
		_, _, err = svc.ExchangeGoldToCoins(ctx, "char1", math.MaxInt64-1)
		if !errors.Is(err, casino.ErrCoinOverflow) {
			t.Fatalf("expected ErrCoinOverflow for MaxInt64 - 1, got %v", err)
		}

		// MaxExchangeCoins + 1
		_, _, err = svc.ExchangeGoldToCoins(ctx, "char1", int64(casino.MaxExchangeCoins)+1)
		if !errors.Is(err, casino.ErrCoinOverflow) {
			t.Fatalf("expected ErrCoinOverflow for MaxExchangeCoins + 1, got %v", err)
		}
	})
}

func TestCasinoService_SpinSlot(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	var currentCoins int64 = 100

	repo := &mockCasinoRepo{
		getAccountFn: func(_ context.Context, charID string) (casino.Account, error) {
			return casino.Account{CharacterID: charID, Coins: currentCoins}, nil
		},
		adjustFn: func(_ context.Context, charID string, delta int64) (casino.Account, error) {
			currentCoins += delta
			return casino.Account{CharacterID: charID, Coins: currentCoins}, nil
		},
		deductAndCreditFn: func(_ context.Context, charID string, bet int64, payout int64) (casino.Account, error) {
			if currentCoins < bet {
				return casino.Account{CharacterID: charID, Coins: currentCoins}, casino.ErrInsufficientCoins
			}
			currentCoins = currentCoins - bet + payout
			return casino.Account{CharacterID: charID, Coins: currentCoins}, nil
		},
	}
	svc, _ := casino.NewService(repo, casinotest.WithStubs(), casino.WithTransactionProvider(txtest.Passthrough{}), casino.WithCharacterRepository(newInMemoryCharRepo("char1")))

	// Valid spin with 10 coins
	res, acc, err := svc.SpinSlot(ctx, "char1", 10)
	if err != nil {
		t.Fatalf("SpinSlot failed: %v", err)
	}
	if res.BetCoins != 10 {
		t.Errorf("bet coins = %d, want 10", res.BetCoins)
	}
	if acc.Coins != 100+res.NetCoins {
		t.Errorf("account coins = %d, want %d", acc.Coins, 100+res.NetCoins)
	}

	// Invalid rate
	if _, _, err := svc.SpinSlot(ctx, "char1", 25); err != casino.ErrInvalidBetRate {
		t.Errorf("err = %v, want ErrInvalidBetRate", err)
	}

	// Insufficient coins
	currentCoins = 5
	if _, _, err := svc.SpinSlot(ctx, "char1", 50); err != casino.ErrInsufficientCoins {
		t.Errorf("err = %v, want ErrInsufficientCoins", err)
	}
}

type stubTransactionRunner struct {
	called bool
	req    economy.TransactionRequest
	money  int
}

func (s *stubTransactionRunner) ExecuteTransaction(ctx context.Context, req economy.TransactionRequest, fn economy.TransactionCallback) (*economy.TransactionResult, error) {
	s.called = true
	s.req = req

	char, _ := corecharacter.NewWithOptions("CasGambl", "job-01", "m", nil)
	char.ID = req.CharacterID
	char.Money = s.money

	if req.Cost.Gold > 0 {
		if char.Money < req.Cost.Gold {
			return nil, economy.ErrInsufficientGold
		}
		_ = char.DeductMoney(req.Cost.Gold)
	}

	tc := &economy.TxContext{
		Context:   ctx,
		Character: char,
	}

	if fn != nil {
		if err := fn(tc); err != nil {
			return nil, err
		}
	}

	if req.Grant.Gold > 0 {
		_ = tc.Character.AddMoney(req.Grant.Gold)
	}

	return &economy.TransactionResult{
		Character: tc.Character,
	}, nil
}

func TestCasinoService_Exchanges_WithTransactionRunner(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	var currentCoins int64 = 100

	repo := &mockCasinoRepo{
		adjustFn: func(_ context.Context, charID string, delta int64) (casino.Account, error) {
			currentCoins += delta
			return casino.Account{CharacterID: charID, Coins: currentCoins}, nil
		},
		deductAndCreditFn: func(_ context.Context, charID string, bet int64, payout int64) (casino.Account, error) {
			if currentCoins < bet {
				return casino.Account{CharacterID: charID, Coins: currentCoins}, casino.ErrInsufficientCoins
			}
			currentCoins = currentCoins - bet + payout
			return casino.Account{CharacterID: charID, Coins: currentCoins}, nil
		},
	}

	runner := &stubTransactionRunner{money: 5000}
	svc, err := casino.NewService(repo, casinotest.WithStubs(), casino.WithTransactionProvider(txtest.Passthrough{}), casino.WithEconomy(runner))
	if err != nil {
		t.Fatal(err)
	}

	t.Run("Buy coins via TransactionRunner: 50 coins -> 1000 gold", func(t *testing.T) {
		acc, char, err := svc.ExchangeGoldToCoins(ctx, "char1", 50)
		if err != nil {
			t.Fatalf("ExchangeGoldToCoins error: %v", err)
		}
		if !runner.called {
			t.Error("expected TransactionRunner to be called")
		}
		if runner.req.Cost.Gold != 1000 {
			t.Errorf("req.Cost.Gold = %d, want 1000", runner.req.Cost.Gold)
		}
		if acc.Coins != 150 {
			t.Errorf("acc.Coins = %d, want 150", acc.Coins)
		}
		if char.Money != 4000 {
			t.Errorf("char.Money = %d, want 4000", char.Money)
		}
	})

	t.Run("Insufficient gold returns ErrInsufficientGold", func(t *testing.T) {
		runner.money = 100 // not enough for 100 coins (2000 gold)
		_, _, err := svc.ExchangeGoldToCoins(ctx, "char1", 100)
		if !errors.Is(err, casino.ErrInsufficientGold) {
			t.Errorf("expected ErrInsufficientGold, got %v", err)
		}
	})
}

type inMemoryCharRepo struct {
	mu    sync.RWMutex
	chars map[string]corecharacter.Character
}

func newInMemoryCharRepo(ids ...string) *inMemoryCharRepo {
	chars := make(map[string]corecharacter.Character, len(ids))
	for _, id := range ids {
		chars[id] = corecharacter.Character{ID: id, Name: id}
	}
	return &inMemoryCharRepo{chars: chars}
}

func (r *inMemoryCharRepo) FindByID(_ context.Context, id string) (corecharacter.Character, error) {
	r.mu.RLock()
	c, ok := r.chars[id]
	r.mu.RUnlock()
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return c, nil
}

func (r *inMemoryCharRepo) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	return r.FindByID(ctx, id)
}

func (r *inMemoryCharRepo) Update(_ context.Context, character corecharacter.Character) error {
	r.mu.Lock()
	r.chars[character.ID] = character
	r.mu.Unlock()
	return nil
}

type inMemoryInvRepo struct{}

func (r *inMemoryInvRepo) FindByCharacterID(_ context.Context, charID string) (coreinventory.Inventory, error) {
	return coreinventory.New(charID)
}

func (r *inMemoryInvRepo) FindByCharacterIDForUpdate(ctx context.Context, charID string) (coreinventory.Inventory, error) {
	return r.FindByCharacterID(ctx, charID)
}

func (r *inMemoryInvRepo) Save(_ context.Context, _ coreinventory.Inventory) error {
	return nil
}

func TestCasinoService_Exchanges_WithEconomyService(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	charRepo := &inMemoryCharRepo{
		chars: make(map[string]corecharacter.Character),
	}
	char, _ := corecharacter.NewWithOptions("EcoGambl", "job-01", "m", nil)
	char.ID = "char-eco-1"
	char.Money = 5000
	charRepo.chars[char.ID] = char

	invRepo := &inMemoryInvRepo{}
	eco, err := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}

	var currentCoins int64 = 50
	repo := &mockCasinoRepo{
		adjustFn: func(_ context.Context, charID string, delta int64) (casino.Account, error) {
			currentCoins += delta
			return casino.Account{CharacterID: charID, Coins: currentCoins}, nil
		},
		deductAndCreditFn: func(_ context.Context, charID string, bet int64, payout int64) (casino.Account, error) {
			if currentCoins < bet {
				return casino.Account{CharacterID: charID, Coins: currentCoins}, casino.ErrInsufficientCoins
			}
			currentCoins = currentCoins - bet + payout
			return casino.Account{CharacterID: charID, Coins: currentCoins}, nil
		},
	}

	svc, err := casino.NewService(repo, casinotest.WithStubs(), casino.WithTransactionProvider(txtest.Passthrough{}), casino.WithEconomy(eco))
	if err != nil {
		t.Fatal(err)
	}

	// 1. Buy 50 coins for 1000 gold
	acc, updatedChar, err := svc.ExchangeGoldToCoins(ctx, char.ID, 50)
	if err != nil {
		t.Fatalf("ExchangeGoldToCoins error: %v", err)
	}
	if acc.Coins != 100 {
		t.Errorf("acc.Coins = %d, want 100", acc.Coins)
	}
	if updatedChar.Money != 4000 {
		t.Errorf("updatedChar.Money = %d, want 4000", updatedChar.Money)
	}

	// 2. Buy another 20 coins for 400 gold
	acc, updatedChar, err = svc.ExchangeGoldToCoins(ctx, char.ID, 20)
	if err != nil {
		t.Fatalf("ExchangeGoldToCoins error: %v", err)
	}
	if acc.Coins != 120 {
		t.Errorf("acc.Coins = %d, want 120", acc.Coins)
	}
	if updatedChar.Money != 3600 {
		t.Errorf("updatedChar.Money = %d, want 3600", updatedChar.Money)
	}
}

func TestCasinoService_SpinSlot_AuthenticMechanics(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	setupService := func(char corecharacter.Character, coins int64, hasWish5 bool, isWin bool, wish5Win bool) (*casino.Service, *inMemoryCharRepo, *mockCasinoRepo) {
		charRepo := &inMemoryCharRepo{
			chars: map[string]corecharacter.Character{char.ID: char},
		}
		var currentCoins = coins
		casinoRepo := &mockCasinoRepo{
			getAccountFn: func(_ context.Context, charID string) (casino.Account, error) {
				return casino.Account{CharacterID: charID, Coins: currentCoins}, nil
			},
			deductAndCreditFn: func(_ context.Context, charID string, bet int64, payout int64) (casino.Account, error) {
				if currentCoins < bet {
					return casino.Account{CharacterID: charID, Coins: currentCoins}, casino.ErrInsufficientCoins
				}
				currentCoins = currentCoins - bet + payout
				return casino.Account{CharacterID: charID, Coins: currentCoins}, nil
			},
		}

		blessingProvider := stubBlessingProvider(func(_ context.Context, _ string) (bool, error) {
			return hasWish5, nil
		})

		draws := []int{0, 3, 0} // Cherry, Star, Cherry
		if isWin {
			draws = []int{0, 0, 3, 3} // Cherry, Cherry, Star; blessing upper endpoint misses
		}
		if wish5Win {
			draws[3] = 0
		}

		svc, _ := casino.NewService(
			casinoRepo, casinotest.WithStubs(),
			casino.WithTransactionProvider(txtest.Passthrough{}),
			casino.WithCharacterRepository(charRepo),
			casino.WithBlessingProvider(blessingProvider),
			casino.WithRandomSource(&randomtest.Sequence{Draws: draws}),
		)
		return svc, charRepo, casinoRepo
	}

	t.Run("Fatigue check: tired >= 100 blocks spin", func(t *testing.T) {
		char := corecharacter.Character{ID: "c1", Tired: 100, JobID: "job-01"}
		svc, _, _ := setupService(char, 100, false, true, false)

		_, _, err := svc.SpinSlot(ctx, "c1", 10)
		if !errors.Is(err, casino.ErrCharacterExhausted) {
			t.Errorf("got error %v, want ErrCharacterExhausted", err)
		}
	})

	t.Run("Bet 200 requires Gambler (job-46 or 46)", func(t *testing.T) {
		nonGambler := corecharacter.Character{ID: "c1", Tired: 0, JobID: "job-01"}
		svc, _, _ := setupService(nonGambler, 500, false, true, false)

		_, _, err := svc.SpinSlot(ctx, "c1", 200)
		if !errors.Is(err, casino.ErrJobNotEligibleForSlot200) {
			t.Errorf("got error %v, want ErrJobNotEligibleForSlot200", err)
		}

		gambler := corecharacter.Character{ID: "c2", Tired: 0, JobID: "job-46"}
		svc2, _, _ := setupService(gambler, 500, false, true, false)
		_, _, err = svc2.SpinSlot(ctx, "c2", 200)
		if err != nil {
			t.Fatalf("unexpected error for job-46: %v", err)
		}

		gamblerLegacy := corecharacter.Character{ID: "c3", Tired: 0, JobID: "46"}
		svc3, _, _ := setupService(gamblerLegacy, 500, false, true, false)
		_, _, err = svc3.SpinSlot(ctx, "c3", 200)
		if err != nil {
			t.Fatalf("unexpected error for job 46: %v", err)
		}
	})

	t.Run("Miss increases fatigue by +1", func(t *testing.T) {
		char := corecharacter.Character{ID: "c1", Tired: 10, JobID: "job-01"}
		svc, charRepo, _ := setupService(char, 100, false, false, false)

		res, _, err := svc.SpinSlot(ctx, "c1", 10)
		if err != nil {
			t.Fatalf("SpinSlot failed: %v", err)
		}
		if res.IsWin {
			t.Fatalf("expected miss")
		}

		updatedChar, _ := charRepo.FindByID(ctx, "c1")
		if updatedChar.Tired != 11 {
			t.Errorf("Tired = %d, want 11", updatedChar.Tired)
		}
	})

	t.Run("Win does not increase fatigue", func(t *testing.T) {
		char := corecharacter.Character{ID: "c1", Tired: 10, JobID: "job-01"}
		svc, charRepo, _ := setupService(char, 100, false, true, false)

		res, _, err := svc.SpinSlot(ctx, "c1", 10)
		if err != nil {
			t.Fatalf("SpinSlot failed: %v", err)
		}
		if !res.IsWin {
			t.Fatalf("expected win")
		}

		updatedChar, _ := charRepo.FindByID(ctx, "c1")
		if updatedChar.Tired != 10 {
			t.Errorf("Tired = %d, want 10", updatedChar.Tired)
		}
	})

	t.Run("Wish 5 bonus: +50% payout bonus when blessing active and roll succeeds", func(t *testing.T) {
		char := corecharacter.Character{ID: "c1", Tired: 10, JobID: "job-01"}
		// Bet 10 -> base payout 30 (multiplier 3) -> 50% bonus = 15 -> total payout 45 -> net 35
		svc, _, _ := setupService(char, 100, true, true, true)

		res, acc, err := svc.SpinSlot(ctx, "c1", 10)
		if err != nil {
			t.Fatalf("SpinSlot failed: %v", err)
		}
		if res.BonusCoins != 15 {
			t.Errorf("BonusCoins = %d, want 15", res.BonusCoins)
		}
		if res.PayoutCoins != 45 {
			t.Errorf("PayoutCoins = %d, want 45", res.PayoutCoins)
		}
		if acc.Coins != 135 {
			t.Errorf("Coins = %d, want 135 (100 - 10 + 45)", acc.Coins)
		}
	})
}

func TestCasinoService_PurgeIdleRooms(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	roomRepo := newMockMemoryRoomRepo()
	now := time.Now().UTC()
	active := casino.Room{ID: "active", Status: casino.RoomStatusWaiting, UpdatedAt: now.Add(-time.Minute)}
	if err := roomRepo.CreateRoom(ctx, active, casino.RoomMember{RoomID: active.ID, CharacterID: "active-leader", JoinedAt: now}); err != nil {
		t.Fatal(err)
	}
	idle := casino.Room{ID: "idle", Status: casino.RoomStatusInProgress, UpdatedAt: now.Add(-35 * time.Minute)}
	if err := roomRepo.CreateRoom(ctx, idle, casino.RoomMember{RoomID: idle.ID, CharacterID: "leader", JoinedAt: now.Add(-2 * time.Hour), LastActionAt: idle.UpdatedAt}); err != nil {
		t.Fatal(err)
	}
	for _, member := range []casino.RoomMember{
		{RoomID: idle.ID, CharacterID: "peer", JoinedAt: now.Add(-45 * time.Minute), UpdatedAt: idle.UpdatedAt},
		{RoomID: idle.ID, CharacterID: "past", LastActionAt: now.Add(-time.Hour)},
		{RoomID: idle.ID, CharacterID: "spectator", IsSpectator: true, LastActionAt: idle.UpdatedAt},
	} {
		if err := roomRepo.AddMember(ctx, member); err != nil {
			t.Fatal(err)
		}
	}

	charRepo := &inMemoryCharRepo{chars: map[string]corecharacter.Character{
		"leader":    {ID: "leader"},
		"peer":      {ID: "peer"},
		"past":      {ID: "past"},
		"spectator": {ID: "spectator"},
	}}
	txProvider := &rollbackCharTxProvider{repo: charRepo}
	reject := true
	failure := errors.New("sleep storage unavailable")
	deadlines := map[string]time.Time{}
	svc, err := casino.NewService(
		newMockPrizeCasinoRepo(), casinotest.WithStubs(),
		casino.WithRoomRepository(roomRepo),
		casino.WithCharacterRepository(charRepo),
		casino.WithTransactionProvider(txProvider),
		casino.WithIdleRoomSleep(sleepTimerFunc(func(_ context.Context, category, actor string, until time.Time) error {
			if category != "sleep" {
				t.Errorf("unexpected sleep category %q", category)
			}
			if reject && actor == "peer" {
				return failure
			}
			deadlines[actor] = until
			return nil
		})),
	)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	rooms, err := svc.ListRooms(ctx)
	if err != nil || len(rooms) != 1 || rooms[0].ID != active.ID {
		t.Fatalf("public rooms=%+v err=%v, want the active room", rooms, err)
	}
	if roomID, err := roomRepo.GetCharacterRoom(ctx, "leader"); err != nil || roomID != idle.ID || len(deadlines) != 0 {
		t.Fatalf("observation touched room/sleep: room=%s err=%v deadlines=%v", roomID, err, deadlines)
	}
	if err := casino.PurgeIdleRoomsAtForTest(svc, ctx, now); !errors.Is(err, failure) {
		t.Fatalf("sleep failure lost: %v", err)
	}
	if detail, err := roomRepo.GetRoomForPurge(ctx, idle.ID); err != nil || len(detail.Members) != 4 {
		t.Fatalf("failed sleep lost roster: %+v %v", detail, err)
	}
	for _, actor := range []string{"leader", "peer", "past", "spectator"} {
		if charRepo.chars[actor].PendingWake {
			t.Fatalf("%s had PendingWake committed after failed sweep", actor)
		}
	}
	reject = false
	if err := casino.PurgeIdleRoomsAtForTest(svc, ctx, now); err != nil {
		t.Fatal(err)
	}
	if len(deadlines) != 2 || !deadlines["leader"].Equal(now.Add(25*time.Minute)) || !deadlines["peer"].Equal(now.Add(15*time.Minute)) {
		t.Fatalf("wrong sleep deadlines: %v", deadlines)
	}
	for _, actor := range []string{"leader", "peer", "past"} {
		if !charRepo.chars[actor].PendingWake {
			t.Errorf("%s missing PendingWake after purge", actor)
		}
	}
	if charRepo.chars["spectator"].PendingWake {
		t.Errorf("spectator unexpectedly got PendingWake")
	}
	for _, actor := range []string{"leader", "peer", "past", "spectator"} {
		if _, err := roomRepo.GetCharacterRoom(ctx, actor); !errors.Is(err, casino.ErrRoomNotFound) {
			t.Errorf("%s retained room mapping: %v", actor, err)
		}
	}
	clear(deadlines)
	if err := casino.PurgeIdleRoomsAtForTest(svc, ctx, now); err != nil || len(deadlines) != 0 {
		t.Fatalf("completed purge was repeated: %v, deadlines=%v", err, deadlines)
	}
}

type rollbackCharTxProvider struct {
	repo *inMemoryCharRepo
}

func (p *rollbackCharTxProvider) RunInTx(ctx context.Context, fn func(context.Context) error) error {
	snapshot := make(map[string]corecharacter.Character, len(p.repo.chars))
	for k, v := range p.repo.chars {
		snapshot[k] = v
	}
	if err := fn(ctx); err != nil {
		p.repo.chars = snapshot
		return err
	}
	return nil
}

type stubCasinoActivityReader struct {
	saves map[string]time.Time
	err   error
	calls []string
}

func (r *stubCasinoActivityReader) LastSave(_ context.Context, characterID string) (time.Time, error) {
	r.calls = append(r.calls, characterID)
	if r.err != nil {
		return time.Time{}, r.err
	}
	return r.saves[characterID], nil
}

func TestCasinoService_PurgeIdleRooms_ActivityReader(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Second)
	jst := time.FixedZone("JST", 9*60*60)
	roomRepo := newMockMemoryRoomRepo()

	idle := casino.Room{ID: "idle-activity", Status: casino.RoomStatusWaiting, UpdatedAt: now.Add(-40 * time.Minute)}
	if err := roomRepo.CreateRoom(ctx, idle, casino.RoomMember{
		RoomID:       idle.ID,
		CharacterID:  "saved-newer",
		JoinedAt:     now.Add(-50 * time.Minute),
		LastActionAt: now.Add(-40 * time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	for _, member := range []casino.RoomMember{
		{RoomID: idle.ID, CharacterID: "saved-older-elapsed", JoinedAt: now.Add(-50 * time.Minute), LastActionAt: now.Add(-40 * time.Minute)},
		{RoomID: idle.ID, CharacterID: "zero-save-action", JoinedAt: now.Add(-55 * time.Minute), LastActionAt: now.Add(-45 * time.Minute)},
		{RoomID: idle.ID, CharacterID: "zero-save-joined", JoinedAt: now.Add(-42 * time.Minute)},
		{RoomID: idle.ID, CharacterID: "spectator", IsSpectator: true, JoinedAt: now.Add(-40 * time.Minute)},
	} {
		if err := roomRepo.AddMember(ctx, member); err != nil {
			t.Fatal(err)
		}
	}

	charRepo := &inMemoryCharRepo{chars: map[string]corecharacter.Character{
		"saved-newer":         {ID: "saved-newer"},
		"saved-older-elapsed": {ID: "saved-older-elapsed"},
		"zero-save-action":    {ID: "zero-save-action"},
		"zero-save-joined":    {ID: "zero-save-joined"},
		"spectator":           {ID: "spectator"},
	}}
	txProvider := &rollbackCharTxProvider{repo: charRepo}
	readErr := errors.New("activity read failed")
	activity := &stubCasinoActivityReader{
		saves: map[string]time.Time{
			"saved-newer":         now.Add(-20 * time.Minute).In(jst),
			"saved-older-elapsed": now.Add(-65 * time.Minute),
		},
		err: readErr,
	}
	deadlines := map[string]time.Time{}
	svc, err := casino.NewService(
		newMockPrizeCasinoRepo(), casinotest.WithStubs(),
		casino.WithRoomRepository(roomRepo),
		casino.WithCharacterRepository(charRepo),
		casino.WithTransactionProvider(txProvider),
		casino.WithActivityReader(activity),
		casino.WithIdleRoomSleep(sleepTimerFunc(func(_ context.Context, category, actor string, until time.Time) error {
			if category != "sleep" {
				t.Errorf("unexpected sleep category %q", category)
			}
			deadlines[actor] = until
			return nil
		})),
	)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	if err := casino.PurgeIdleRoomsAtForTest(svc, ctx, now); !errors.Is(err, readErr) {
		t.Fatalf("PurgeIdleRooms error = %v, want %v", err, readErr)
	}
	if len(deadlines) != 0 {
		t.Fatalf("sleep deadlines written despite LastSave error: %v", deadlines)
	}
	if detail, err := roomRepo.GetRoomForPurge(ctx, idle.ID); err != nil || len(detail.Members) != 5 {
		t.Fatalf("room not retained after LastSave error: %+v err=%v", detail, err)
	}
	for _, id := range []string{"saved-newer", "saved-older-elapsed", "zero-save-action", "zero-save-joined", "spectator"} {
		if charRepo.chars[id].PendingWake {
			t.Fatalf("%s unexpectedly marked PendingWake after LastSave error", id)
		}
	}

	activity.err = nil
	activity.calls = nil
	if err := casino.PurgeIdleRoomsAtForTest(svc, ctx, now); err != nil {
		t.Fatalf("PurgeIdleRooms retry error = %v", err)
	}
	want := map[string]time.Time{
		"saved-newer":      now.Add(40 * time.Minute),
		"zero-save-action": now.Add(15 * time.Minute),
		"zero-save-joined": now.Add(18 * time.Minute),
	}
	if len(deadlines) != len(want) {
		t.Fatalf("sleep deadlines = %v, want %v", deadlines, want)
	}
	for id, wantUntil := range want {
		gotUntil, ok := deadlines[id]
		if !ok || !gotUntil.Equal(wantUntil) {
			t.Errorf("deadline[%s] = %v (present=%v), want %v", id, gotUntil, ok, wantUntil)
		}
		if !charRepo.chars[id].PendingWake {
			t.Errorf("%s missing PendingWake after purge", id)
		}
	}
	if deadlines["saved-newer"].Location() != time.UTC {
		t.Errorf("deadline[saved-newer] location = %v, want UTC", deadlines["saved-newer"].Location())
	}
	if !charRepo.chars["saved-older-elapsed"].PendingWake {
		t.Errorf("saved-older-elapsed missing PendingWake after purge")
	}
	if charRepo.chars["spectator"].PendingWake {
		t.Errorf("spectator unexpectedly marked PendingWake")
	}
	for _, calledID := range activity.calls {
		if calledID == "spectator" {
			t.Errorf("LastSave unexpectedly called for spectator")
		}
	}
}

type stubBlessingProvider func(context.Context, string) (bool, error)

func (f stubBlessingProvider) HasCasinoBlessing(ctx context.Context, characterID string) (bool, error) {
	return f(ctx, characterID)
}

func TestNewService_RequiresDependencies(t *testing.T) {
	if _, err := casino.NewService(newMockPrizeCasinoRepo(), casinotest.WithStubs()); err != nil {
		t.Fatal(err)
	}
	for name, drop := range map[string]casino.Option{
		"transactions": casino.WithTransactionProvider(nil),
		"economy":      casino.WithEconomy(nil),
		"rooms":        casino.WithRoomRepository(nil),
		"departures":   casino.WithDepartureRepository(nil),
		"depot":        casino.WithDepotRepository(nil),
		"characters":   casino.WithCharacterRepository(nil),
		"blessing":     casino.WithBlessingProvider(nil),
		"fullness":     casino.WithFullnessResetter(nil),
		"action wait":  casino.WithActionWait(nil),
		"activity":     casino.WithActivityReader(nil),
		"kick log":     casino.WithKickLog(nil),
		"sleep":        casino.WithIdleRoomSleep(nil),
	} {
		if _, err := casino.NewService(newMockPrizeCasinoRepo(), casinotest.WithStubs(), drop); !errors.Is(err, casino.ErrMissingDependency) {
			t.Errorf("without %s: err = %v, want %v", name, err, casino.ErrMissingDependency)
		}
	}
	if _, err := casino.NewService(nil, casinotest.WithStubs()); !errors.Is(err, casino.ErrMissingDependency) {
		t.Errorf("without accounts: err = %v, want %v", err, casino.ErrMissingDependency)
	}
}
