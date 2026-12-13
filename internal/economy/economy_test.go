package economy_test

import (
	"context"
	"errors"
	"math"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/economy"
)

type mockCharRepo struct {
	chars      map[string]corecharacter.Character
	err        error
	readErr    error
	updateHits int
}

func newMockCharRepo() *mockCharRepo {
	return &mockCharRepo{chars: make(map[string]corecharacter.Character)}
}

func (m *mockCharRepo) FindByID(ctx context.Context, id string) (corecharacter.Character, error) {
	if m.readErr != nil {
		return corecharacter.Character{}, m.readErr
	}
	if m.err != nil {
		return corecharacter.Character{}, m.err
	}
	c, ok := m.chars[id]
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return c, nil
}

func (m *mockCharRepo) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	return m.FindByID(ctx, id)
}

func (m *mockCharRepo) Update(ctx context.Context, c corecharacter.Character) error {
	m.updateHits++
	if m.err != nil {
		return m.err
	}
	m.chars[c.ID] = c
	return nil
}

type mockInvRepo struct {
	invs map[string]coreinventory.Inventory
	err  error
}

func newMockInvRepo() *mockInvRepo {
	return &mockInvRepo{invs: make(map[string]coreinventory.Inventory)}
}

func (m *mockInvRepo) FindByCharacterID(ctx context.Context, characterID string) (coreinventory.Inventory, error) {
	if m.err != nil {
		return coreinventory.Inventory{}, m.err
	}
	inv, ok := m.invs[characterID]
	if !ok {
		return coreinventory.New(characterID)
	}
	itemsCopy := make([]coreitem.Instance, len(inv.Items))
	copy(itemsCopy, inv.Items)
	inv.Items = itemsCopy
	return inv, nil
}

func (m *mockInvRepo) FindByCharacterIDForUpdate(ctx context.Context, characterID string) (coreinventory.Inventory, error) {
	return m.FindByCharacterID(ctx, characterID)
}

func (m *mockInvRepo) Save(ctx context.Context, inv coreinventory.Inventory) error {
	if m.err != nil {
		return m.err
	}
	itemsCopy := make([]coreitem.Instance, len(inv.Items))
	copy(itemsCopy, inv.Items)
	inv.Items = itemsCopy
	m.invs[inv.CharacterID] = inv
	return nil
}

type mockTxProvider struct {
	executed bool
}

func (m *mockTxProvider) RunInTx(ctx context.Context, fn func(ctx context.Context) error) error {
	m.executed = true
	return fn(ctx)
}

func TestSafeMultiply(t *testing.T) {
	t.Parallel()

	tests := []struct {
		a, b    int
		want    int
		wantErr bool
	}{
		{a: 10, b: 20, want: 200, wantErr: false},
		{a: 0, b: 100, want: 0, wantErr: false},
		{a: 100, b: 0, want: 0, wantErr: false},
		{a: -5, b: 10, want: 0, wantErr: false},
		{a: math.MaxInt, b: 2, want: 0, wantErr: true},
		{a: math.MaxInt/2 + 1, b: 2, want: 0, wantErr: true},
	}

	for _, tt := range tests {
		got, err := economy.SafeMultiply(tt.a, tt.b)
		if (err != nil) != tt.wantErr {
			t.Errorf("SafeMultiply(%d, %d) err = %v, wantErr = %v", tt.a, tt.b, err, tt.wantErr)
		}
		if !tt.wantErr && got != tt.want {
			t.Errorf("SafeMultiply(%d, %d) = %d, want %d", tt.a, tt.b, got, tt.want)
		}
	}
}

func TestSafeAdd(t *testing.T) {
	t.Parallel()

	tests := []struct {
		a, b    int
		want    int
		wantErr bool
	}{
		{a: 10, b: 20, want: 30, wantErr: false},
		{a: 0, b: 100, want: 100, wantErr: false},
		{a: 100, b: 0, want: 100, wantErr: false},
		{a: -5, b: 10, want: 0, wantErr: true},
		{a: 10, b: -5, want: 0, wantErr: true},
		{a: math.MaxInt, b: 1, want: 0, wantErr: true},
		{a: math.MaxInt - 10, b: 20, want: 0, wantErr: true},
		{a: math.MaxInt - 10, b: 10, want: math.MaxInt, wantErr: false},
	}

	for _, tt := range tests {
		got, err := economy.SafeAdd(tt.a, tt.b)
		if (err != nil) != tt.wantErr {
			t.Errorf("SafeAdd(%d, %d) err = %v, wantErr = %v", tt.a, tt.b, err, tt.wantErr)
		}
		if !tt.wantErr && got != tt.want {
			t.Errorf("SafeAdd(%d, %d) = %d, want %d", tt.a, tt.b, got, tt.want)
		}
	}
}

func TestNewService_NilDependencies(t *testing.T) {
	t.Parallel()

	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()

	if _, err := economy.NewService(nil, invRepo); !errors.Is(err, economy.ErrNilDependency) {
		t.Fatalf("expected ErrNilDependency for nil charRepo, got %v", err)
	}
	if _, err := economy.NewService(charRepo, nil); !errors.Is(err, economy.ErrNilDependency) {
		t.Fatalf("expected ErrNilDependency for nil invRepo, got %v", err)
	}

	svc, err := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(&mockTxProvider{}))
	if err != nil {
		t.Fatalf("unexpected error creating service: %v", err)
	}
	if svc == nil {
		t.Fatal("expected non-nil service")
	}
}

func TestDeductGold(t *testing.T) {
	t.Parallel()

	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()
	txProv := &mockTxProvider{}
	svc, _ := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(txProv))

	char := corecharacter.Character{ID: "char-1", Money: 500}
	_ = charRepo.Update(context.Background(), char)

	// Success
	res, err := svc.DeductGold(context.Background(), "char-1", 200)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Money != 300 {
		t.Errorf("expected 300 gold remaining, got %d", res.Money)
	}
	if !txProv.executed {
		t.Error("expected transaction provider to be executed")
	}

	// Zero amount
	res, err = svc.DeductGold(context.Background(), "char-1", 0)
	if err != nil {
		t.Fatalf("unexpected error on 0 amount: %v", err)
	}
	if res.Money != 300 {
		t.Errorf("expected 300 gold, got %d", res.Money)
	}

	// Insufficient gold
	_, err = svc.DeductGold(context.Background(), "char-1", 400)
	if !errors.Is(err, economy.ErrInsufficientGold) {
		t.Errorf("expected ErrInsufficientGold, got %v", err)
	}

	// Negative amount
	_, err = svc.DeductGold(context.Background(), "char-1", -10)
	if !errors.Is(err, economy.ErrInvalidAmount) {
		t.Errorf("expected ErrInvalidAmount, got %v", err)
	}

	// Missing character ID
	_, err = svc.DeductGold(context.Background(), "", 10)
	if !errors.Is(err, economy.ErrInvalidCharacterID) {
		t.Errorf("expected ErrInvalidCharacterID, got %v", err)
	}
}

func TestAddGold(t *testing.T) {
	t.Parallel()

	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()
	svc, _ := economy.NewService(charRepo, invRepo)

	char := corecharacter.Character{ID: "char-1", Money: 100}
	_ = charRepo.Update(context.Background(), char)

	res, err := svc.AddGold(context.Background(), "char-1", 250)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Money != 350 {
		t.Errorf("expected 350 gold, got %d", res.Money)
	}

	// Cap at MaxMoney (999,999)
	res, err = svc.AddGold(context.Background(), "char-1", corecharacter.MaxMoney)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Money != corecharacter.MaxMoney {
		t.Errorf("expected MaxMoney (%d), got %d", corecharacter.MaxMoney, res.Money)
	}
	if corecharacter.MaxMoney != 999_999 {
		t.Errorf("expected corecharacter.MaxMoney to be 999999, got %d", corecharacter.MaxMoney)
	}

	// Add more gold when already at MaxMoney
	res, err = svc.AddGold(context.Background(), "char-1", 50000)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Money != corecharacter.MaxMoney {
		t.Errorf("expected MaxMoney (%d), got %d", corecharacter.MaxMoney, res.Money)
	}

	// Negative amount
	_, err = svc.AddGold(context.Background(), "char-1", -5)
	if !errors.Is(err, economy.ErrInvalidAmount) {
		t.Errorf("expected ErrInvalidAmount, got %v", err)
	}
}

func TestTransferGold(t *testing.T) {
	t.Parallel()

	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()
	txProv := &mockTxProvider{}
	svc, _ := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(txProv))

	charA := corecharacter.Character{ID: "char-a", Money: 1000}
	charB := corecharacter.Character{ID: "char-b", Money: 200}
	_ = charRepo.Update(context.Background(), charA)
	_ = charRepo.Update(context.Background(), charB)

	// Success transfer A -> B
	from, to, err := svc.TransferGold(context.Background(), "char-a", "char-b", 300)
	if err != nil {
		t.Fatalf("unexpected error on transfer: %v", err)
	}
	if from.Money != 700 || to.Money != 500 {
		t.Errorf("expected A:700, B:500, got A:%d, B:%d", from.Money, to.Money)
	}

	// Success transfer B -> A (inverted order test)
	from, to, err = svc.TransferGold(context.Background(), "char-b", "char-a", 100)
	if err != nil {
		t.Fatalf("unexpected error on transfer B -> A: %v", err)
	}
	if from.Money != 400 || to.Money != 800 {
		t.Errorf("expected B:400, A:800, got B:%d, A:%d", from.Money, to.Money)
	}

	// Self transfer
	_, _, err = svc.TransferGold(context.Background(), "char-a", "char-a", 50)
	if !errors.Is(err, economy.ErrSelfTransferNotAllowed) {
		t.Errorf("expected ErrSelfTransferNotAllowed, got %v", err)
	}

	// Insufficient funds
	_, _, err = svc.TransferGold(context.Background(), "char-b", "char-a", 9999)
	if !errors.Is(err, economy.ErrInsufficientGold) {
		t.Errorf("expected ErrInsufficientGold, got %v", err)
	}

	// Invalid amount
	_, _, err = svc.TransferGold(context.Background(), "char-a", "char-b", 0)
	if !errors.Is(err, economy.ErrInvalidAmount) {
		t.Errorf("expected ErrInvalidAmount, got %v", err)
	}
}

func TestSmallMedals(t *testing.T) {
	t.Parallel()

	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()
	svc, _ := economy.NewService(charRepo, invRepo)

	char := corecharacter.Character{ID: "char-1", SmallMedals: 10}
	_ = charRepo.Update(context.Background(), char)

	// Deduct medals
	res, err := svc.DeductSmallMedals(context.Background(), "char-1", 4)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.SmallMedals != 6 {
		t.Errorf("expected 6 medals, got %d", res.SmallMedals)
	}

	// Insufficient medals
	_, err = svc.DeductSmallMedals(context.Background(), "char-1", 10)
	if !errors.Is(err, economy.ErrInsufficientMedals) {
		t.Errorf("expected ErrInsufficientMedals, got %v", err)
	}

	// Add medals
	res, err = svc.AddSmallMedals(context.Background(), "char-1", 5)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.SmallMedals != 11 {
		t.Errorf("expected 11 medals, got %d", res.SmallMedals)
	}
}

func TestExecuteTransaction_VacatesHandSlotForGrant(t *testing.T) {
	t.Parallel()

	charRepo := newMockCharRepo()
	invRepo := newMockInvRepo()
	txProv := &mockTxProvider{}
	svc, _ := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(txProv))

	t.Run("Succeeds when full consumption vacates hand slot", func(t *testing.T) {
		char := corecharacter.Character{ID: "char-2", Money: 1000, SmallMedals: 5}
		_ = charRepo.Update(context.Background(), char)
		inv, _ := coreinventory.New(char.ID)
		inst, _ := coreitem.NewInstance("item-001", 1)
		if err := inv.Add(inst); err != nil {
			t.Fatal(err)
		}
		if err := invRepo.Save(context.Background(), inv); err != nil {
			t.Fatal(err)
		}

		req := economy.TransactionRequest{
			CharacterID: "char-2",
			Cost: economy.ResourceCost{
				Gold:            300,
				SmallMedals:     2,
				ItemInstanceID:  inst.ID,
				ItemInstanceQty: 1,
			},
			Grant: economy.ResourceGrant{
				ItemDefinitionID: "item-002",
				ItemQuantity:     1,
			},
		}

		res, err := svc.ExecuteTransaction(context.Background(), req, nil)
		if err != nil {
			t.Fatalf("unexpected transaction error: %v", err)
		}

		if res.Character.Money != 700 {
			t.Errorf("expected 700 gold, got %d", res.Character.Money)
		}
		if res.Character.SmallMedals != 3 {
			t.Errorf("expected 3 small medals, got %d", res.Character.SmallMedals)
		}
		if res.GrantedItem == nil || res.GrantedItem.DefinitionID != "item-002" {
			t.Errorf("expected granted item-002, got %v", res.GrantedItem)
		}
		if res.Inventory.Quantity("item-001") != 0 {
			t.Errorf("expected 0 item-001 remaining, got %d", res.Inventory.Quantity("item-001"))
		}
	})
}

func TestCurrencyAndTransfer_CharacterReadErrorPropagation(t *testing.T) {
	t.Parallel()

	dbErr := errors.New("simulated database lock failure")
	ctx := context.Background()

	tests := []struct {
		name string
		call func(svc *economy.Service) error
	}{
		{
			name: "DeductGold",
			call: func(svc *economy.Service) error {
				_, err := svc.DeductGold(ctx, "char-1", 10)
				return err
			},
		},
		{
			name: "AddGold",
			call: func(svc *economy.Service) error {
				_, err := svc.AddGold(ctx, "char-1", 10)
				return err
			},
		},
		{
			name: "DeductSmallMedals",
			call: func(svc *economy.Service) error {
				_, err := svc.DeductSmallMedals(ctx, "char-1", 1)
				return err
			},
		},
		{
			name: "AddSmallMedals",
			call: func(svc *economy.Service) error {
				_, err := svc.AddSmallMedals(ctx, "char-1", 1)
				return err
			},
		},
		{
			name: "TransferGold",
			call: func(svc *economy.Service) error {
				_, _, err := svc.TransferGold(ctx, "char-1", "char-2", 10)
				return err
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name+" missing character returns ErrCharacterNotFound", func(t *testing.T) {
			t.Parallel()
			charRepo := newMockCharRepo()
			charRepo.chars["char-2"] = corecharacter.Character{ID: "char-2", Money: 100}
			svc, _ := economy.NewService(charRepo, newMockInvRepo(), economy.WithTransactionProvider(&mockTxProvider{}))

			err := tt.call(svc)
			if !errors.Is(err, economy.ErrCharacterNotFound) {
				t.Fatalf("expected ErrCharacterNotFound, got %v", err)
			}
			if charRepo.updateHits != 0 {
				t.Fatalf("expected 0 Update calls, got %d", charRepo.updateHits)
			}
		})

		t.Run(tt.name+" propagates non-not-found read error", func(t *testing.T) {
			t.Parallel()
			charRepo := newMockCharRepo()
			charRepo.chars["char-1"] = corecharacter.Character{ID: "char-1", Money: 100, SmallMedals: 5}
			charRepo.chars["char-2"] = corecharacter.Character{ID: "char-2", Money: 100}
			charRepo.readErr = dbErr
			svc, _ := economy.NewService(charRepo, newMockInvRepo(), economy.WithTransactionProvider(&mockTxProvider{}))

			err := tt.call(svc)
			if !errors.Is(err, dbErr) {
				t.Fatalf("expected error %v, got %v", dbErr, err)
			}
			if errors.Is(err, economy.ErrCharacterNotFound) {
				t.Fatalf("expected read error not to be masked as ErrCharacterNotFound, got %v", err)
			}
			if charRepo.updateHits != 0 {
				t.Fatalf("expected 0 Update calls, got %d", charRepo.updateHits)
			}
		})
	}
}
