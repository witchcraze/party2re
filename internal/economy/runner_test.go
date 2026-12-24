package economy_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/event"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/economy"
)

type runnerTestEvent struct {
	name        string
	characterID string
}

func (e runnerTestEvent) EventName() string {
	return e.name
}

func TestExecuteTransaction_InvalidInputs(t *testing.T) {
	t.Parallel()

	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()
	svc, _ := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(&mockTxProvider{}))

	// Empty CharacterID
	_, err := svc.ExecuteTransaction(context.Background(), economy.TransactionRequest{
		CharacterID: "",
	}, nil)
	if !errors.Is(err, economy.ErrInvalidCharacterID) {
		t.Errorf("expected ErrInvalidCharacterID, got %v", err)
	}

	// Character not found
	_, err = svc.ExecuteTransaction(context.Background(), economy.TransactionRequest{
		CharacterID: "non-existent",
	}, nil)
	if !errors.Is(err, economy.ErrCharacterNotFound) {
		t.Errorf("expected ErrCharacterNotFound, got %v", err)
	}

	// Negative cost
	char := corecharacter.Character{ID: "char-1", Money: 100, SmallMedals: 5}
	_ = charRepo.Update(context.Background(), char)

	_, err = svc.ExecuteTransaction(context.Background(), economy.TransactionRequest{
		CharacterID: "char-1",
		Cost:        economy.ResourceCost{Gold: -10},
	}, nil)
	if !errors.Is(err, economy.ErrInvalidAmount) {
		t.Errorf("expected ErrInvalidAmount for negative gold, got %v", err)
	}

	_, err = svc.ExecuteTransaction(context.Background(), economy.TransactionRequest{
		CharacterID: "char-1",
		Cost:        economy.ResourceCost{SmallMedals: -5},
	}, nil)
	if !errors.Is(err, economy.ErrInvalidAmount) {
		t.Errorf("expected ErrInvalidAmount for negative medals, got %v", err)
	}
}

func TestExecuteTransaction_StaticCost_CurrencyDeduction(t *testing.T) {
	t.Parallel()

	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()
	txProv := &mockTxProvider{}
	svc, _ := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(txProv))

	char := corecharacter.Character{ID: "char-1", Money: 500, SmallMedals: 20}
	_ = charRepo.Update(context.Background(), char)

	res, err := svc.ExecuteTransaction(context.Background(), economy.TransactionRequest{
		CharacterID: "char-1",
		Cost: economy.ResourceCost{
			Gold:        200,
			SmallMedals: 5,
		},
	}, nil)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Character.Money != 300 {
		t.Errorf("expected 300 money, got %d", res.Character.Money)
	}
	if res.Character.SmallMedals != 15 {
		t.Errorf("expected 15 medals, got %d", res.Character.SmallMedals)
	}
	if txProv.calls != 1 {
		t.Error("expected transaction provider to execute")
	}

	// Insufficient gold
	_, err = svc.ExecuteTransaction(context.Background(), economy.TransactionRequest{
		CharacterID: "char-1",
		Cost:        economy.ResourceCost{Gold: 500},
	}, nil)
	if !errors.Is(err, economy.ErrInsufficientGold) {
		t.Errorf("expected ErrInsufficientGold, got %v", err)
	}

	// Insufficient medals
	_, err = svc.ExecuteTransaction(context.Background(), economy.TransactionRequest{
		CharacterID: "char-1",
		Cost:        economy.ResourceCost{SmallMedals: 50},
	}, nil)
	if !errors.Is(err, economy.ErrInsufficientMedals) {
		t.Errorf("expected ErrInsufficientMedals, got %v", err)
	}
}

func TestExecuteTransaction_DynamicCostFunc(t *testing.T) {
	t.Parallel()

	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()
	svc, _ := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(&mockTxProvider{}))

	char := corecharacter.Character{ID: "char-level5", Level: 5, Money: 100}
	_ = charRepo.Update(context.Background(), char)

	// CostFunc computes fee based on level: level * 10 = 50
	res, err := svc.ExecuteTransaction(context.Background(), economy.TransactionRequest{
		CharacterID: "char-level5",
		CostFunc: func(c corecharacter.Character) (economy.ResourceCost, error) {
			return economy.ResourceCost{Gold: c.Level * 10}, nil
		},
	}, nil)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Character.Money != 50 {
		t.Errorf("expected 50 remaining gold, got %d", res.Character.Money)
	}

	// CostFunc returns custom error
	customErr := errors.New("cannot calculate fee")
	_, err = svc.ExecuteTransaction(context.Background(), economy.TransactionRequest{
		CharacterID: "char-level5",
		CostFunc: func(c corecharacter.Character) (economy.ResourceCost, error) {
			return economy.ResourceCost{}, customErr
		},
	}, nil)
	if !errors.Is(err, customErr) {
		t.Errorf("expected customErr, got %v", err)
	}
}

func TestExecuteTransaction_ItemCostAndGrants(t *testing.T) {
	t.Parallel()

	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()
	svc, _ := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(&mockTxProvider{}))

	char := corecharacter.Character{ID: "char-crafter", Money: 100}
	_ = charRepo.Update(context.Background(), char)

	inv, _ := coreinventory.New("char-crafter")
	wood, _ := coreitem.NewInstance("wood", 1)
	_ = inv.Add(wood)
	_ = invRepo.Save(context.Background(), inv)

	// Consume 1 wood by definition, grant sword
	res, err := svc.ExecuteTransaction(context.Background(), economy.TransactionRequest{
		CharacterID: "char-crafter",
		Cost: economy.ResourceCost{
			Gold:              30,
			ItemDefinitionID:  "wood",
			ItemDefinitionQty: 1,
		},
		Grant: economy.ResourceGrant{
			ItemDefinitionID: "sword_bronze",
			ItemQuantity:     1,
		},
	}, func(tc *economy.TxContext) error {
		// Verify in-context inventory state: wood is consumed
		if tc.Inventory.Quantity("wood") != 0 {
			t.Errorf("expected 0 wood remaining in txCtx, got %d", tc.Inventory.Quantity("wood"))
		}
		// Add additional gold grant inside callback
		tc.AddGrant(economy.ResourceGrant{Gold: 10})
		return nil
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Initial 100 - 30 + 10 = 80
	if res.Character.Money != 80 {
		t.Errorf("expected 80 gold, got %d", res.Character.Money)
	}
	if res.Inventory.Quantity("wood") != 0 {
		t.Errorf("expected 0 wood remaining, got %d", res.Inventory.Quantity("wood"))
	}
	if res.Inventory.Quantity("sword_bronze") != 1 {
		t.Errorf("expected 1 sword_bronze granted, got %d", res.Inventory.Quantity("sword_bronze"))
	}
	if res.GrantedItem == nil || res.GrantedItem.DefinitionID != "sword_bronze" {
		t.Errorf("expected GrantedItem sword_bronze, got %v", res.GrantedItem)
	}
}

func TestExecuteTransaction_GrantItem_InventoryFull(t *testing.T) {
	t.Parallel()

	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()
	svc, _ := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(&mockTxProvider{}))

	char := corecharacter.Character{ID: "char-full", Money: 100}
	_ = charRepo.Update(context.Background(), char)

	inv, _ := coreinventory.New("char-full")
	herb, _ := coreitem.NewInstance("herb", 1)
	_ = inv.Add(herb)
	_ = invRepo.Save(context.Background(), inv)

	req := economy.TransactionRequest{
		CharacterID: "char-full",
		Grant: economy.ResourceGrant{
			ItemDefinitionID: "potion",
			ItemQuantity:     1,
		},
	}

	_, err := svc.ExecuteTransaction(context.Background(), req, func(tc *economy.TxContext) error {
		return nil
	})
	if !errors.Is(err, economy.ErrInventoryFull) {
		t.Fatalf("expected ErrInventoryFull, got %v", err)
	}
}

func TestExecuteTransaction_CallbackMutationAndRollback(t *testing.T) {
	t.Parallel()

	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()
	svc, _ := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(&mockTxProvider{}))

	char := corecharacter.Character{
		ID:    "char-sleepy",
		Money: 50,
		Stats: corecharacter.Stats{
			MaxHP: 100,
			MaxMP: 50,
			HP:    10,
			MP:    5,
		},
	}
	_ = charRepo.Update(context.Background(), char)

	// Successful callback mutation (Inn pattern)
	res, err := svc.ExecuteTransaction(context.Background(), economy.TransactionRequest{
		CharacterID: "char-sleepy",
		Cost:        economy.ResourceCost{Gold: 20},
	}, func(tc *economy.TxContext) error {
		tc.Character.Stats.HP = tc.Character.Stats.MaxHP
		tc.Character.Stats.MP = tc.Character.Stats.MaxMP
		return nil
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Character.Stats.HP != 100 || res.Character.Stats.MP != 50 {
		t.Errorf("expected HP=100 MP=50, got HP=%d MP=%d", res.Character.Stats.HP, res.Character.Stats.MP)
	}
	if res.Character.Money != 30 {
		t.Errorf("expected 30 gold, got %d", res.Character.Money)
	}

	// Callback error triggers rollback
	errCallback := errors.New("something went wrong inside business logic")
	_, err = svc.ExecuteTransaction(context.Background(), economy.TransactionRequest{
		CharacterID: "char-sleepy",
		Cost:        economy.ResourceCost{Gold: 10},
	}, func(tc *economy.TxContext) error {
		tc.Character.Money = 0 // Attempted mutation
		return errCallback
	})

	if !errors.Is(err, errCallback) {
		t.Errorf("expected errCallback, got %v", err)
	}

	// Verify character in repo was not modified by the failed transaction
	savedChar, _ := charRepo.FindByID(context.Background(), "char-sleepy")
	if savedChar.Money != 30 {
		t.Errorf("expected money to remain 30 after rollback, got %d", savedChar.Money)
	}
}

func TestExecuteTransaction_TwoPhaseEventDispatching(t *testing.T) {
	t.Parallel()

	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()
	dispatcher := &event.Dispatcher{}
	svc, _ := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(&mockTxProvider{}), economy.WithEventDispatcher(dispatcher))

	char := corecharacter.Character{ID: "char-event", Money: 100}
	_ = charRepo.Update(context.Background(), char)

	var syncHandled int64
	var asyncHandled int64

	dispatcher.SubscribeSync("test.action", func(ctx context.Context, evt event.Event) error {
		atomic.AddInt64(&syncHandled, 1)
		return nil
	})
	dispatcher.SubscribeAsync("test.action", func(ctx context.Context, evt event.Event) error {
		atomic.AddInt64(&asyncHandled, 1)
		return nil
	})

	res, err := svc.ExecuteTransaction(context.Background(), economy.TransactionRequest{
		CharacterID: "char-event",
		Cost:        economy.ResourceCost{Gold: 25},
	}, func(tc *economy.TxContext) error {
		tc.EmitEvent(runnerTestEvent{name: "test.action", characterID: tc.Character.ID})
		if len(tc.Events()) != 1 {
			t.Errorf("expected 1 event in tc.Events(), got %d", len(tc.Events()))
		}
		return nil
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Character.Money != 75 {
		t.Errorf("expected 75 money, got %d", res.Character.Money)
	}

	dispatcher.WaitAsync()

	if atomic.LoadInt64(&syncHandled) != 1 {
		t.Errorf("expected syncHandled 1, got %d", atomic.LoadInt64(&syncHandled))
	}
	if atomic.LoadInt64(&asyncHandled) != 1 {
		t.Errorf("expected asyncHandled 1, got %d", atomic.LoadInt64(&asyncHandled))
	}
}

func TestExecuteTransaction_NegativeStaticGrantRejected(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		grant   economy.ResourceGrant
		wantErr error
	}{
		{
			name:    "negative gold only",
			grant:   economy.ResourceGrant{Gold: -1},
			wantErr: economy.ErrInvalidAmount,
		},
		{
			name:    "negative small medals only",
			grant:   economy.ResourceGrant{SmallMedals: -1},
			wantErr: economy.ErrInvalidAmount,
		},
		{
			name:    "negative item quantity only",
			grant:   economy.ResourceGrant{ItemQuantity: -1},
			wantErr: economy.ErrInvalidQuantity,
		},
		{
			name:    "negative item quantity with definition ID",
			grant:   economy.ResourceGrant{ItemDefinitionID: "item-001", ItemQuantity: -1},
			wantErr: economy.ErrInvalidQuantity,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			charRepo := newMockCharRepo()
			invRepo := newTrackingInvRepo()
			svc, _ := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(&mockTxProvider{}))

			charRepo.chars["char-1"] = corecharacter.Character{ID: "char-1", Money: 10, SmallMedals: 3}
			inv, _ := coreinventory.New("char-1")
			existing, _ := coreitem.NewInstance("item-001", 1)
			_ = inv.Add(existing)
			invRepo.invs["char-1"] = inv

			_, err := svc.ExecuteTransaction(context.Background(), economy.TransactionRequest{
				CharacterID: "char-1",
				Cost:        economy.ResourceCost{Gold: 1},
				Grant:       tt.grant,
			}, nil)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("expected %v, got %v", tt.wantErr, err)
			}

			savedChar, _ := charRepo.FindByID(context.Background(), "char-1")
			if savedChar.Money != 10 || savedChar.SmallMedals != 3 {
				t.Fatalf("expected balance unchanged (10 gold, 3 medals), got %d gold, %d medals", savedChar.Money, savedChar.SmallMedals)
			}
			if charRepo.updateHits != 0 || invRepo.saveHits != 0 {
				t.Fatalf("expected 0 writes on invalid grant, got updateHits=%d saveHits=%d", charRepo.updateHits, invRepo.saveHits)
			}
		})
	}

	t.Run("zero-value static grant retains existing behavior", func(t *testing.T) {
		t.Parallel()

		charRepo := newMockCharRepo()
		invRepo := newTrackingInvRepo()
		svc, _ := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(&mockTxProvider{}))
		charRepo.chars["char-1"] = corecharacter.Character{ID: "char-1", Money: 10}

		res, err := svc.ExecuteTransaction(context.Background(), economy.TransactionRequest{
			CharacterID: "char-1",
			Cost:        economy.ResourceCost{Gold: 1},
		}, nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.Character.Money != 9 {
			t.Fatalf("expected 9 gold, got %d", res.Character.Money)
		}
	})

	t.Run("negative callback grant still rejected", func(t *testing.T) {
		t.Parallel()

		charRepo := newMockCharRepo()
		invRepo := newTrackingInvRepo()
		svc, _ := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(&mockTxProvider{}))
		charRepo.chars["char-1"] = corecharacter.Character{ID: "char-1", Money: 10}

		_, err := svc.ExecuteTransaction(context.Background(), economy.TransactionRequest{
			CharacterID: "char-1",
			Cost:        economy.ResourceCost{Gold: 1},
		}, func(tc *economy.TxContext) error {
			tc.AddGrant(economy.ResourceGrant{ItemQuantity: -1})
			return nil
		})
		if !errors.Is(err, economy.ErrInvalidQuantity) {
			t.Fatalf("expected ErrInvalidQuantity, got %v", err)
		}
		if charRepo.updateHits != 0 {
			t.Fatalf("expected 0 Update calls, got %d", charRepo.updateHits)
		}
	})
}

func TestExecuteTransaction_DefinitionCostAcrossMultipleRows(t *testing.T) {
	t.Parallel()

	t.Run("debits full quantity across multiple rows and preserves unrelated items", func(t *testing.T) {
		t.Parallel()

		charRepo := newMockCharRepo()
		invRepo := newTrackingInvRepo()
		svc, _ := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(&mockTxProvider{}))

		charRepo.chars["char-1"] = corecharacter.Character{ID: "char-1", Money: 100}
		inv, _ := coreinventory.New("char-1")
		first, _ := coreitem.NewInstance("item-001", 1)
		second, _ := coreitem.NewInstance("item-001", 1)
		other, _ := coreitem.NewInstance("item-002", 1)
		inv.Items = []coreitem.Instance{first, second, other}
		invRepo.invs["char-1"] = inv

		res, err := svc.ExecuteTransaction(context.Background(), economy.TransactionRequest{
			CharacterID: "char-1",
			Cost: economy.ResourceCost{
				ItemDefinitionID:  "item-001",
				ItemDefinitionQty: 2,
			},
		}, nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.Inventory.Quantity("item-001") != 0 {
			t.Fatalf("expected 0 item-001 in result, got %d", res.Inventory.Quantity("item-001"))
		}
		if res.Inventory.Quantity("item-002") != 1 {
			t.Fatalf("expected 1 item-002 in result, got %d", res.Inventory.Quantity("item-002"))
		}

		savedInv := invRepo.invs["char-1"]
		if savedInv.Quantity("item-001") != 0 {
			t.Fatalf("expected 0 item-001 saved, got %d", savedInv.Quantity("item-001"))
		}
		if savedInv.Quantity("item-002") != 1 {
			t.Fatalf("expected 1 item-002 saved, got %d", savedInv.Quantity("item-002"))
		}
	})

	t.Run("insufficient definition quantity leaves inventory unchanged", func(t *testing.T) {
		t.Parallel()

		charRepo := newMockCharRepo()
		invRepo := newTrackingInvRepo()
		svc, _ := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(&mockTxProvider{}))

		charRepo.chars["char-1"] = corecharacter.Character{ID: "char-1", Money: 100}
		inv, _ := coreinventory.New("char-1")
		first, _ := coreitem.NewInstance("item-001", 1)
		other, _ := coreitem.NewInstance("item-002", 1)
		_ = inv.Add(first)
		_ = inv.Add(other)
		invRepo.invs["char-1"] = inv

		_, err := svc.ExecuteTransaction(context.Background(), economy.TransactionRequest{
			CharacterID: "char-1",
			Cost: economy.ResourceCost{
				ItemDefinitionID:  "item-001",
				ItemDefinitionQty: 2,
			},
		}, nil)
		if !errors.Is(err, economy.ErrInsufficientItemQuantity) {
			t.Fatalf("expected ErrInsufficientItemQuantity, got %v", err)
		}
		if charRepo.updateHits != 0 || invRepo.saveHits != 0 {
			t.Fatalf("expected 0 writes on insufficient items, got updateHits=%d saveHits=%d", charRepo.updateHits, invRepo.saveHits)
		}
	})
}

func TestNestedTransactionPromotesRollback(t *testing.T) {
	chars := newMockCharRepo()
	chars.chars["outer"] = corecharacter.Character{ID: "outer"}
	chars.chars["inner"] = corecharacter.Character{ID: "inner"}
	tx := &mockTxProvider{}
	svc, err := economy.NewService(chars, newMockInvRepo(), economy.WithTransactionProvider(tx))
	if err != nil {
		t.Fatal(err)
	}
	abort := errors.New("abort outer")
	var hooks string
	_, err = svc.ExecuteTransaction(t.Context(), economy.TransactionRequest{CharacterID: "outer"}, func(outer *economy.TxContext) error {
		economy.OnRollback(outer.Context, func(context.Context) error { hooks += "outer"; return nil })
		_, err := svc.ExecuteTransaction(outer.Context, economy.TransactionRequest{CharacterID: "inner"}, func(inner *economy.TxContext) error {
			economy.OnRollback(inner.Context, func(context.Context) error { hooks += "inner"; return nil })
			return nil
		})
		if err != nil {
			return err
		}
		return abort
	})
	if !errors.Is(err, abort) || tx.calls != 1 || hooks != "innerouter" {
		t.Fatalf("err=%v transactions=%d hooks=%q", err, tx.calls, hooks)
	}
}
