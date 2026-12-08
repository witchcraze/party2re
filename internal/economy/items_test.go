package economy_test

import (
	"context"
	"errors"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/economy"
)

type trackingInvRepo struct {
	invs     map[string]coreinventory.Inventory
	readErr  error
	saveErr  error
	saveHits int
}

func newTrackingInvRepo() *trackingInvRepo {
	return &trackingInvRepo{
		invs: make(map[string]coreinventory.Inventory),
	}
}

func (r *trackingInvRepo) FindByCharacterID(_ context.Context, characterID string) (coreinventory.Inventory, error) {
	if r.readErr != nil {
		return coreinventory.Inventory{}, r.readErr
	}
	if inv, ok := r.invs[characterID]; ok {
		return inv, nil
	}
	return coreinventory.New(characterID)
}

func (r *trackingInvRepo) FindByCharacterIDForUpdate(ctx context.Context, characterID string) (coreinventory.Inventory, error) {
	return r.FindByCharacterID(ctx, characterID)
}

func (r *trackingInvRepo) Save(_ context.Context, inv coreinventory.Inventory) error {
	r.saveHits++
	if r.saveErr != nil {
		return r.saveErr
	}
	r.invs[inv.CharacterID] = inv
	return nil
}

func TestExchange_TrimsCharacterID(t *testing.T) {
	charRepo := newMockCharRepo()
	charRepo.chars["char-1"] = corecharacter.Character{ID: "char-1"}
	invRepo := newTrackingInvRepo()
	svc, err := economy.NewService(charRepo, invRepo)
	if err != nil {
		t.Fatal(err)
	}
	var checkedID string
	svc.SetMutationCheck(func(_ context.Context, id string) error {
		checkedID = id
		return nil
	})

	_, err = svc.Exchange(context.Background(), economy.ExchangeRequest{
		CharacterID:       " \tchar-1\n",
		GrantDefinitionID: "item-001",
		GrantQuantity:     1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if checkedID != "char-1" {
		t.Errorf("mutation check ID = %q, want char-1", checkedID)
	}
	if inv := invRepo.invs["char-1"]; inv.Quantity("item-001") != 1 {
		t.Errorf("inventory for char-1 = %+v, want one item-001", inv)
	}
}

func TestExchange_ZeroItemQuantitiesSkipInventory(t *testing.T) {
	charRepo := newMockCharRepo()
	charRepo.chars["char-1"] = corecharacter.Character{ID: "char-1", Money: 100}
	invRepo := newTrackingInvRepo()
	invRepo.readErr = errors.New("unexpected inventory read")
	svc, err := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(&mockTxProvider{}))
	if err != nil {
		t.Fatal(err)
	}

	_, err = svc.Exchange(context.Background(), economy.ExchangeRequest{
		CharacterID:       "char-1",
		DeductGold:        10,
		ConsumeInstanceID: "instance-1",
		GrantDefinitionID: "item-001",
	})
	if err != nil {
		t.Fatal(err)
	}
	if invRepo.saveHits != 0 {
		t.Errorf("inventory saves = %d, want 0", invRepo.saveHits)
	}
	if money := charRepo.chars["char-1"].Money; money != 90 {
		t.Errorf("saved money = %d, want 90", money)
	}
}

func TestFindInventory_DatabaseReadErrorPropagation(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharRepo()
	char := corecharacter.Character{
		ID:    "char-1",
		Name:  "Hero",
		Money: 500,
	}
	charRepo.chars[char.ID] = char

	dbErr := errors.New("simulated database query failure or connection drop")

	t.Run("Exchange aborts on read error without saving", func(t *testing.T) {
		invRepo := newTrackingInvRepo()
		invRepo.readErr = dbErr

		svc, err := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(&mockTxProvider{}))
		if err != nil {
			t.Fatalf("NewService failed: %v", err)
		}

		_, err = svc.Exchange(ctx, economy.ExchangeRequest{
			CharacterID:       char.ID,
			GrantDefinitionID: "item-001",
			GrantQuantity:     1,
		})
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		if !errors.Is(err, dbErr) {
			t.Fatalf("expected error to wrap %v, got %v", dbErr, err)
		}
		if invRepo.saveHits != 0 {
			t.Fatalf("expected 0 Save calls on read error, got %d", invRepo.saveHits)
		}
	})

	t.Run("ExecuteTransaction with inventory aborts on read error without saving", func(t *testing.T) {
		invRepo := newTrackingInvRepo()
		invRepo.readErr = dbErr

		svc, err := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(&mockTxProvider{}))
		if err != nil {
			t.Fatalf("NewService failed: %v", err)
		}

		_, err = svc.ExecuteTransaction(ctx, economy.TransactionRequest{
			CharacterID:   char.ID,
			LockInventory: true,
		}, func(_ *economy.TxContext) error {
			return nil
		})
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		if !errors.Is(err, dbErr) {
			t.Fatalf("expected error to wrap %v, got %v", dbErr, err)
		}
		if invRepo.saveHits != 0 {
			t.Fatalf("expected 0 Save calls on read error, got %d", invRepo.saveHits)
		}
	})
}

func TestExchange_CharacterReadErrorPropagation(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	dbErr := errors.New("simulated character lock read failure")

	t.Run("missing character returns ErrCharacterNotFound without writes", func(t *testing.T) {
		t.Parallel()
		charRepo := newMockCharRepo()
		invRepo := newTrackingInvRepo()
		svc, err := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(&mockTxProvider{}))
		if err != nil {
			t.Fatalf("NewService failed: %v", err)
		}

		_, err = svc.Exchange(ctx, economy.ExchangeRequest{
			CharacterID:       "missing-char",
			AddGold:           1,
			GrantDefinitionID: "item-001",
			GrantQuantity:     1,
		})
		if !errors.Is(err, economy.ErrCharacterNotFound) {
			t.Fatalf("expected ErrCharacterNotFound, got %v", err)
		}
		if charRepo.updateHits != 0 || invRepo.saveHits != 0 {
			t.Fatalf("expected 0 writes, got updateHits=%d saveHits=%d", charRepo.updateHits, invRepo.saveHits)
		}
	})

	t.Run("non-not-found read error propagates without writes", func(t *testing.T) {
		t.Parallel()
		charRepo := newMockCharRepo()
		charRepo.chars["char-1"] = corecharacter.Character{ID: "char-1", Money: 100}
		charRepo.readErr = dbErr
		invRepo := newTrackingInvRepo()
		svc, err := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(&mockTxProvider{}))
		if err != nil {
			t.Fatalf("NewService failed: %v", err)
		}

		_, err = svc.Exchange(ctx, economy.ExchangeRequest{
			CharacterID: "char-1",
			AddGold:     1,
		})
		if !errors.Is(err, dbErr) {
			t.Fatalf("expected error %v, got %v", dbErr, err)
		}
		if errors.Is(err, economy.ErrCharacterNotFound) {
			t.Fatalf("expected read error not to be masked as ErrCharacterNotFound, got %v", err)
		}
		if charRepo.updateHits != 0 || invRepo.saveHits != 0 {
			t.Fatalf("expected 0 writes, got updateHits=%d saveHits=%d", charRepo.updateHits, invRepo.saveHits)
		}
	})
}
