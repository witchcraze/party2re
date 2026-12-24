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
	calls int
}

func (m *mockTxProvider) RunInTx(ctx context.Context, fn func(ctx context.Context) error) error {
	m.calls++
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

	if _, err := economy.NewService(nil, invRepo, economy.WithTransactionProvider(&mockTxProvider{})); !errors.Is(err, economy.ErrNilDependency) {
		t.Fatalf("expected ErrNilDependency for nil charRepo, got %v", err)
	}
	if _, err := economy.NewService(charRepo, nil, economy.WithTransactionProvider(&mockTxProvider{})); !errors.Is(err, economy.ErrNilDependency) {
		t.Fatalf("expected ErrNilDependency for nil invRepo, got %v", err)
	}

	if svc, err := economy.NewService(charRepo, invRepo); svc != nil || !errors.Is(err, economy.ErrNilDependency) {
		t.Fatalf("missing transaction provider: svc=%v err=%v", svc, err)
	}
	svc, err := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(&mockTxProvider{}))
	if err != nil {
		t.Fatalf("unexpected error creating service: %v", err)
	}
	if svc == nil {
		t.Fatal("expected non-nil service")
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
