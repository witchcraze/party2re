package database

import (
	"context"
	"errors"
	"math/rand"
	"sync/atomic"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/casino"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/testutil/casinotest"
)

func TestConcurrencyStressCasinoExchanges(t *testing.T) {
	db := OpenTestDB(t)

	ctx := context.Background()
	casinoRepo, err := NewCasinoRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	charRepo, err := NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	invRepo, err := NewInventoryRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	txProvider := NewTransactionProvider(db)
	eco, err := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(txProvider))
	if err != nil {
		t.Fatal(err)
	}
	casinoSvc, err := casino.NewService(casinoRepo, casinotest.WithStubs(), casino.WithTransactionProvider(txProvider), casino.WithEconomy(eco))
	if err != nil {
		t.Fatal(err)
	}

	const numChars, initialGold, initialCoins = 3, 50000, 1
	charIDs := make([]string, numChars)
	for i := 0; i < numChars; i++ {
		c, err := CreateTestCharacterWithFunds(ctx, db, id.New()[:corecharacter.MaxNameLength], initialGold)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			for _, query := range []string{"DELETE FROM character_depots WHERE character_id = ?", "DELETE FROM characters WHERE id = ?"} {
				if _, err := db.ExecContext(ctx, query, c.ID); err != nil {
					t.Error(err)
					return
				}
			}
			if _, err := db.ExecContext(ctx, "DELETE FROM players WHERE id = ?", c.PlayerID); err != nil {
				t.Error(err)
			}
		})
		charIDs[i] = c.ID
		if _, err := casinoRepo.AdjustCoins(ctx, c.ID, initialCoins); err != nil {
			t.Fatal(err)
		}
	}

	var issuedCoins, spentGold atomic.Int64
	cfg := GetStressConfig()
	res := RunConcurrentStressTest(t, cfg, func(workerID int, op int) error {
		r := rand.New(rand.NewSource(time.Now().UnixNano() + int64(workerID*1000+op)))
		charID := charIDs[r.Intn(numChars)]
		action := r.Intn(4)

		switch action {
		case 0:
			// ExchangeGoldToCoins: buy 10 coins for 200 gold
			_, _, err := casinoSvc.ExchangeGoldToCoins(ctx, charID, 10)
			if err != nil && !errors.Is(err, casino.ErrInsufficientGold) {
				return err
			}
			if err == nil {
				issuedCoins.Add(10)
				spentGold.Add(10 * casino.GoldPerCoin)
			}
		case 1:
			// AdjustCoins: add 10 coins
			_, err := casinoRepo.AdjustCoins(ctx, charID, 10)
			if err != nil {
				return err
			}
			issuedCoins.Add(10)
		case 2:
			// DeductBetAndCreditPayout: bet 5 coins, payout 0 or 15 coins
			payout := int64(0)
			if r.Intn(2) == 1 {
				payout = 15
			}
			_, err := casinoRepo.DeductBetAndCreditPayout(ctx, charID, 5, payout)
			if err != nil && !errors.Is(err, casino.ErrInsufficientCoins) {
				return err
			}
			if err == nil {
				issuedCoins.Add(payout - 5)
			}
		case 3:
			if _, err := casinoRepo.DebitCardBet(ctx, charID, 5); err != nil {
				return err
			}
			issuedCoins.Add(-5)
		}
		return nil
	})

	if res.Failures != 0 || res.Deadlocks != 0 {
		t.Fatalf("casino exchange stress failed: %+v", res)
	}
	t.Logf("casino exchange stress: %+v", res)
	var coins, gold int64
	for _, charID := range charIDs {
		acc, err := casinoRepo.GetAccount(ctx, charID)
		if err != nil {
			t.Fatal(err)
		}
		ch, err := charRepo.FindByID(ctx, charID)
		if err != nil {
			t.Fatal(err)
		}
		coins += acc.Coins
		gold += int64(ch.Money)
	}
	if coins != numChars*initialCoins+issuedCoins.Load() || gold != numChars*initialGold-spentGold.Load() {
		t.Fatalf("casino assets diverged: coins=%d (net change %d), gold=%d (spent %d)", coins, issuedCoins.Load(), gold, spentGold.Load())
	}
}
