package depot

import (
	"context"
	"errors"
	"fmt"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/placelog"
)

var errTestBoom = errors.New("database connection failed")

type stubDepotRepo struct {
	findFn          func(ctx context.Context, characterID string) (Depot, error)
	findForUpdateFn func(ctx context.Context, characterID string) (Depot, error)
	saveFn          func(ctx context.Context, value Depot) error
}

func (s *stubDepotRepo) FindByCharacterID(ctx context.Context, characterID string) (Depot, error) {
	if s.findFn != nil {
		return s.findFn(ctx, characterID)
	}
	return Depot{}, ErrNotFound
}

func (s *stubDepotRepo) FindByCharacterIDForUpdate(ctx context.Context, characterID string) (Depot, error) {
	if s.findForUpdateFn != nil {
		return s.findForUpdateFn(ctx, characterID)
	}
	return s.FindByCharacterID(ctx, characterID)
}

func (s *stubDepotRepo) Save(ctx context.Context, value Depot) error {
	if s.saveFn != nil {
		return s.saveFn(ctx, value)
	}
	return nil
}

type stubCharRepo struct {
	findFn          func(ctx context.Context, id string) (corecharacter.Character, error)
	findForUpdateFn func(ctx context.Context, id string) (corecharacter.Character, error)
	updateFn        func(ctx context.Context, character corecharacter.Character) error
}

func (s *stubCharRepo) FindByID(ctx context.Context, id string) (corecharacter.Character, error) {
	if s.findFn != nil {
		return s.findFn(ctx, id)
	}
	return corecharacter.Character{ID: id, Money: 1000}, nil
}

func (s *stubCharRepo) FindByName(_ context.Context, name string) (corecharacter.Character, error) {
	return corecharacter.Character{ID: name, Name: name}, nil
}

func (s *stubCharRepo) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	if s.findForUpdateFn != nil {
		return s.findForUpdateFn(ctx, id)
	}
	return s.FindByID(ctx, id)
}

func (s *stubCharRepo) Update(ctx context.Context, character corecharacter.Character) error {
	if s.updateFn != nil {
		return s.updateFn(ctx, character)
	}
	return nil
}

type stubInvRepo struct {
	findFn          func(ctx context.Context, characterID string) (coreinventory.Inventory, error)
	findForUpdateFn func(ctx context.Context, characterID string) (coreinventory.Inventory, error)
	saveFn          func(ctx context.Context, inventory coreinventory.Inventory) error
}

func (s *stubInvRepo) FindByCharacterID(ctx context.Context, characterID string) (coreinventory.Inventory, error) {
	if s.findFn != nil {
		return s.findFn(ctx, characterID)
	}
	return coreinventory.New(characterID)
}

func (s *stubInvRepo) FindByCharacterIDForUpdate(ctx context.Context, characterID string) (coreinventory.Inventory, error) {
	if s.findForUpdateFn != nil {
		return s.findForUpdateFn(ctx, characterID)
	}
	return s.FindByCharacterID(ctx, characterID)
}

func (s *stubInvRepo) Save(ctx context.Context, inventory coreinventory.Inventory) error {
	if s.saveFn != nil {
		return s.saveFn(ctx, inventory)
	}
	return nil
}

type stubTxProvider struct {
	runInTxFn func(ctx context.Context, fn func(ctx context.Context) error) error
}

func (s *stubTxProvider) RunInTx(ctx context.Context, fn func(ctx context.Context) error) error {
	if s.runInTxFn != nil {
		return s.runInTxFn(ctx, fn)
	}
	return fn(ctx)
}

type stubTransactionRunner struct {
	executeFn func(ctx context.Context, req economy.TransactionRequest, fn economy.TransactionCallback) (*economy.TransactionResult, error)
}

func (s *stubTransactionRunner) ExecuteTransaction(ctx context.Context, req economy.TransactionRequest, fn economy.TransactionCallback) (*economy.TransactionResult, error) {
	if s.executeFn != nil {
		return s.executeFn(ctx, req, fn)
	}
	return nil, nil
}

func TestService_Constructors(t *testing.T) {
	depotRepo := &stubDepotRepo{}
	charRepo := &stubCharRepo{}
	invRepo := &stubInvRepo{}
	txProvider := &stubTxProvider{}

	deps := []Option{WithTransactionProvider(txProvider), WithTransactionRunner(&stubTransactionRunner{})}
	if _, err := NewService(nil, charRepo, invRepo, deps...); err == nil {
		t.Fatal("expected error when depotRepo is nil")
	}
	if _, err := NewService(depotRepo, nil, invRepo, deps...); err == nil {
		t.Fatal("expected error when charRepo is nil")
	}
	if _, err := NewService(depotRepo, charRepo, nil, deps...); err == nil {
		t.Fatal("expected error when invRepo is nil")
	}
	if _, err := NewService(depotRepo, charRepo, invRepo, WithTransactionRunner(&stubTransactionRunner{})); err == nil {
		t.Fatal("accepted missing provider")
	}
	if _, err := NewService(depotRepo, charRepo, invRepo, WithTransactionProvider(txProvider), WithEconomy(nil)); err == nil {
		t.Fatal("accepted missing runner")
	}
	eco, err := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(txProvider))
	if err != nil {
		t.Fatal(err)
	}
	svcWithEco, err := NewService(depotRepo, charRepo, invRepo, WithTransactionProvider(txProvider), WithEconomy(eco))
	if err != nil || svcWithEco == nil {
		t.Fatalf("unexpected error with economy option: %v", err)
	}
}

func TestGetDepot_Extended(t *testing.T) {
	ctx := context.Background()

	// 1. Invalid CharacterID
	svc, _ := newDepotTestService(&stubDepotRepo{}, &stubCharRepo{}, &stubInvRepo{}, &memoryTxProvider{})
	if _, err := svc.GetDepot(ctx, ""); !errors.Is(err, ErrInvalidCharacterID) {
		t.Fatalf("expected ErrInvalidCharacterID, got %v", err)
	}

	// 2. Depot not found -> returns empty depot
	depotRepoNotFound := &stubDepotRepo{
		findFn: func(ctx context.Context, characterID string) (Depot, error) {
			return Depot{}, ErrNotFound
		},
	}
	svcNotFound, _ := newDepotTestService(depotRepoNotFound, &stubCharRepo{}, &stubInvRepo{}, &memoryTxProvider{})
	dep, err := svcNotFound.GetDepot(ctx, "char-1")
	if err != nil {
		t.Fatalf("unexpected error on not found: %v", err)
	}
	if dep.CharacterID != "char-1" || dep.Capacity != DefaultDepotCapacity || dep.ExDepot != 0 {
		t.Fatalf("unexpected depot: %#v", dep)
	}

	// 3. Depot found -> returns existing depot
	existingDepot, _ := NewDepotWithCapacity("char-1", 0, 0, 0)
	existingDepot.ExDepot = 3
	depotRepoFound := &stubDepotRepo{
		findFn: func(ctx context.Context, characterID string) (Depot, error) {
			return existingDepot, nil
		},
	}
	svcFound, _ := newDepotTestService(depotRepoFound, &stubCharRepo{}, &stubInvRepo{}, &memoryTxProvider{})
	dep, err = svcFound.GetDepot(ctx, "char-1")
	if err != nil {
		t.Fatalf("unexpected error on found: %v", err)
	}
	if dep.ExDepot != 3 {
		t.Fatalf("expected ex_depot 3, got %d", dep.ExDepot)
	}

	// 4. Depot repository error
	repoErr := &stubDepotRepo{
		findFn: func(ctx context.Context, characterID string) (Depot, error) {
			return Depot{}, errTestBoom
		},
	}
	svcErr, _ := newDepotTestService(repoErr, &stubCharRepo{}, &stubInvRepo{}, &memoryTxProvider{})
	_, err = svcErr.GetDepot(ctx, "char-1")
	if !errors.Is(err, errTestBoom) {
		t.Fatalf("expected errTestBoom, got %v", err)
	}
}

func TestSellItem_ValidationAndExecutionErrors(t *testing.T) {
	ctx := context.Background()

	baseService := func(depotRepo Repository, charRepo CharacterRepository) *Service {
		svc, _ := newDepotTestService(depotRepo, charRepo, &stubInvRepo{}, &memoryTxProvider{})
		return svc
	}

	// Invalid character ID
	svc := baseService(&stubDepotRepo{}, &stubCharRepo{})
	if _, _, err := svc.SellItem(ctx, "", "item-1"); !errors.Is(err, ErrInvalidCharacterID) {
		t.Fatalf("expected ErrInvalidCharacterID, got %v", err)
	}

	// Invalid item instance ID
	if _, _, err := svc.SellItem(ctx, "char-1", ""); !errors.Is(err, ErrInvalidItemInstanceID) {
		t.Fatalf("expected ErrInvalidItemInstanceID, got %v", err)
	}

	// Item not found in depot
	depotEmpty, _ := NewDepotWithCapacity("char-1", 0, 0, 0)
	depotRepoEmpty := &stubDepotRepo{
		findForUpdateFn: func(ctx context.Context, characterID string) (Depot, error) {
			return depotEmpty, nil
		},
	}
	svc = baseService(depotRepoEmpty, &stubCharRepo{})
	if _, _, err := svc.SellItem(ctx, "char-1", "nonexistent"); !errors.Is(err, ErrItemNotFound) {
		t.Fatalf("expected ErrItemNotFound, got %v", err)
	}
}

func TestExpand_ValidationAndExecutionErrors(t *testing.T) {
	ctx := context.Background()

	// Invalid character ID
	svc, _ := newDepotTestService(&stubDepotRepo{}, &stubCharRepo{}, &stubInvRepo{}, &memoryTxProvider{})
	if _, err := svc.Expand(ctx, ""); !errors.Is(err, ErrInvalidCharacterID) {
		t.Fatalf("expected ErrInvalidCharacterID, got %v", err)
	}

	// Max expansions reached
	depMax, _ := NewDepotWithCapacity("char-1", 0, 0, 0)
	depMax.ExDepot = MaxExDepot
	depotRepoMax := &stubDepotRepo{
		findForUpdateFn: func(ctx context.Context, characterID string) (Depot, error) {
			return depMax, nil
		},
	}
	svc, _ = newDepotTestService(depotRepoMax, &stubCharRepo{}, &stubInvRepo{}, &memoryTxProvider{})
	if _, err := svc.Expand(ctx, "char-1"); !errors.Is(err, ErrDepotMaxExpanded) {
		t.Fatalf("expected ErrDepotMaxExpanded, got %v", err)
	}

	// Insufficient funds
	charPoor, _ := corecharacter.NewWithOptions("PoorHero", "job-01", "m", nil)
	charPoor.Money = 100 // Need 200,000
	charRepoPoor := &stubCharRepo{
		findFn: func(ctx context.Context, id string) (corecharacter.Character, error) {
			return charPoor, nil
		},
	}
	depNormal, _ := NewDepotWithCapacity("char-1", 0, 0, 0)
	depotRepoNormal := &stubDepotRepo{
		findForUpdateFn: func(ctx context.Context, characterID string) (Depot, error) {
			return depNormal, nil
		},
	}
	svc, _ = newDepotTestService(depotRepoNormal, charRepoPoor, &stubInvRepo{}, &memoryTxProvider{})
	if _, err := svc.Expand(ctx, "char-1"); !errors.Is(err, ErrInsufficientFunds) {
		t.Fatalf("expected ErrInsufficientFunds, got %v", err)
	}
}

func TestSortItems_ValidationAndExecutionErrors(t *testing.T) {
	ctx := context.Background()

	svc, _ := newDepotTestService(&stubDepotRepo{}, &stubCharRepo{}, &stubInvRepo{}, &memoryTxProvider{})
	if _, err := svc.SortItems(ctx, ""); !errors.Is(err, ErrInvalidCharacterID) {
		t.Fatalf("expected ErrInvalidCharacterID, got %v", err)
	}
}

func TestSendMoney_ValidationAndExecutionErrors(t *testing.T) {
	ctx := context.Background()
	txProv := &stubTxProvider{}

	svc, _ := newDepotTestService(&stubDepotRepo{}, &stubCharRepo{}, &stubInvRepo{}, txProv)

	// Invalid character IDs
	if _, err := svc.SendMoney(ctx, "", "char-2", 100); !errors.Is(err, ErrInvalidCharacterID) {
		t.Fatalf("expected ErrInvalidCharacterID, got %v", err)
	}
	if _, err := svc.SendMoney(ctx, "char-1", "", 100); err != (placelog.RecipientNotFoundError{}) {
		t.Fatalf("expected RecipientNotFoundError, got %v", err)
	}

	// Invalid amount
	if _, err := svc.SendMoney(ctx, "char-1", "char-2", 0); !errors.Is(err, ErrInvalidAmount) {
		t.Fatalf("expected ErrInvalidAmount, got %v", err)
	}
	if _, err := svc.SendMoney(ctx, "char-1", "char-2", -50); !errors.Is(err, ErrInvalidAmount) {
		t.Fatalf("expected ErrInvalidAmount, got %v", err)
	}
}

func TestSendItem_ValidationAndExecutionErrors(t *testing.T) {
	ctx := context.Background()
	txProv := &stubTxProvider{}

	svc, _ := newDepotTestService(&stubDepotRepo{}, &stubCharRepo{}, &stubInvRepo{}, txProv)

	// Invalid character IDs
	if _, err := svc.SendItem(ctx, "", "char-2", "item-1"); !errors.Is(err, ErrInvalidCharacterID) {
		t.Fatalf("expected ErrInvalidCharacterID, got %v", err)
	}
	if _, err := svc.SendItem(ctx, "char-1", "", "item-1"); err != (placelog.RecipientNotFoundError{}) {
		t.Fatalf("expected RecipientNotFoundError, got %v", err)
	}

	// Invalid item instance ID
	if _, err := svc.SendItem(ctx, "char-1", "char-2", ""); !errors.Is(err, ErrInvalidItemInstanceID) {
		t.Fatalf("expected ErrInvalidItemInstanceID, got %v", err)
	}
}

func TestDepositItem_ValidationAndExecutionErrors(t *testing.T) {
	ctx := context.Background()

	potion, _ := item.NewInstance("potion", 1)
	inv, _ := coreinventory.New("char-1")
	_ = inv.Add(potion)

	baseService := func(depotRepo Repository, invRepo InventoryRepository) *Service {
		svc, _ := newDepotTestService(depotRepo, &stubCharRepo{}, invRepo, &memoryTxProvider{})
		return svc
	}

	// Invalid character ID
	svc := baseService(&stubDepotRepo{}, &stubInvRepo{})
	if _, err := svc.DepositItem(ctx, "", potion.ID); !errors.Is(err, ErrInvalidCharacterID) {
		t.Fatalf("expected ErrInvalidCharacterID, got %v", err)
	}

	// Invalid itemInstanceID
	if _, err := svc.DepositItem(ctx, "char-1", ""); !errors.Is(err, ErrInvalidItemInstanceID) {
		t.Fatalf("expected ErrInvalidItemInstanceID, got %v", err)
	}

	// Transaction runner error
	runnerErr := &stubTransactionRunner{
		executeFn: func(ctx context.Context, req economy.TransactionRequest, fn economy.TransactionCallback) (*economy.TransactionResult, error) {
			return nil, errTestBoom
		},
	}
	svcWithRunner, _ := NewService(&stubDepotRepo{}, &stubCharRepo{}, &stubInvRepo{}, WithTransactionProvider(&memoryTxProvider{}), WithTransactionRunner(runnerErr))
	if _, err := svcWithRunner.DepositItem(ctx, "char-1", potion.ID); !errors.Is(err, errTestBoom) {
		t.Fatalf("expected errTestBoom, got %v", err)
	}

	// DepotRepo.FindByCharacterID returns generic error
	depotRepoErr := &stubDepotRepo{
		findFn: func(ctx context.Context, characterID string) (Depot, error) {
			return Depot{}, errTestBoom
		},
	}
	invRepoOK := &stubInvRepo{
		findFn: func(ctx context.Context, characterID string) (coreinventory.Inventory, error) {
			return inv, nil
		},
	}
	svc = baseService(depotRepoErr, invRepoOK)
	if _, err := svc.DepositItem(ctx, "char-1", potion.ID); !errors.Is(err, errTestBoom) {
		t.Fatalf("expected errTestBoom, got %v", err)
	}

	// Depot is full
	fullDepot, _ := NewDepotWithCapacity("char-1", 0, 0, 0)
	for i := 0; i < 5; i++ {
		dummyItem, _ := item.NewInstance(fmt.Sprintf("dummy-%d", i), 1)
		_ = fullDepot.AddItem(dummyItem)
	}
	depotRepoFull := &stubDepotRepo{
		findFn: func(ctx context.Context, characterID string) (Depot, error) {
			return fullDepot, nil
		},
	}
	svc = baseService(depotRepoFull, invRepoOK)
	if _, err := svc.DepositItem(ctx, "char-1", potion.ID); !errors.Is(err, ErrDepotFull) {
		t.Fatalf("expected ErrDepotFull, got %v", err)
	}

	// Item not found in inventory
	emptyInv, _ := coreinventory.New("char-1")
	invRepoEmpty := &stubInvRepo{
		findFn: func(ctx context.Context, characterID string) (coreinventory.Inventory, error) {
			return emptyInv, nil
		},
	}
	svc = baseService(&stubDepotRepo{}, invRepoEmpty)
	if _, err := svc.DepositItem(ctx, "char-1", "non-existent-id"); !errors.Is(err, ErrItemNotFound) {
		t.Fatalf("expected ErrItemNotFound, got %v", err)
	}

	// InvRepo.Save error
	invRepoSaveErr := &stubInvRepo{
		findFn: func(ctx context.Context, characterID string) (coreinventory.Inventory, error) {
			testInv, _ := coreinventory.New("char-1")
			p, _ := item.NewInstance("potion", 1)
			p.ID = potion.ID
			_ = testInv.Add(p)
			return testInv, nil
		},
		saveFn: func(ctx context.Context, inventory coreinventory.Inventory) error {
			return errTestBoom
		},
	}
	svc = baseService(&stubDepotRepo{}, invRepoSaveErr)
	if _, err := svc.DepositItem(ctx, "char-1", potion.ID); !errors.Is(err, errTestBoom) {
		t.Fatalf("expected errTestBoom on inv save, got %v", err)
	}

	// DepotRepo.Save error
	invRepoWithPotion := &stubInvRepo{
		findFn: func(ctx context.Context, characterID string) (coreinventory.Inventory, error) {
			testInv, _ := coreinventory.New("char-1")
			p, _ := item.NewInstance("potion", 1)
			p.ID = potion.ID
			_ = testInv.Add(p)
			return testInv, nil
		},
	}
	depotRepoSaveErr := &stubDepotRepo{
		saveFn: func(ctx context.Context, value Depot) error {
			return errTestBoom
		},
	}
	svc = baseService(depotRepoSaveErr, invRepoWithPotion)
	if _, err := svc.DepositItem(ctx, "char-1", potion.ID); !errors.Is(err, errTestBoom) {
		t.Fatalf("expected errTestBoom on depot save, got %v", err)
	}
}

func TestWithdrawItem_ValidationAndExecutionErrors(t *testing.T) {
	ctx := context.Background()

	potion, _ := item.NewInstance("item-001", 2)
	depotWithItem, _ := NewDepotWithCapacity("char-1", 0, 0, 0)
	_ = depotWithItem.AddItem(potion)

	baseService := func(depotRepo Repository, invRepo InventoryRepository) *Service {
		svc, _ := newDepotTestService(depotRepo, &stubCharRepo{}, invRepo, &memoryTxProvider{}, WithItemDefinitionProvider(newMemoryItemCatalog()))
		return svc
	}

	// Invalid character ID
	svc := baseService(&stubDepotRepo{}, &stubInvRepo{})
	if _, _, err := svc.WithdrawItem(ctx, "", potion.ID); !errors.Is(err, ErrInvalidCharacterID) {
		t.Fatalf("expected ErrInvalidCharacterID, got %v", err)
	}

	// Invalid itemInstanceID
	if _, _, err := svc.WithdrawItem(ctx, "char-1", ""); !errors.Is(err, ErrInvalidItemInstanceID) {
		t.Fatalf("expected ErrInvalidItemInstanceID, got %v", err)
	}

	// DepotRepo.FindByCharacterID error
	depotRepoErr := &stubDepotRepo{
		findFn: func(ctx context.Context, characterID string) (Depot, error) {
			return Depot{}, errTestBoom
		},
	}
	svc = baseService(depotRepoErr, &stubInvRepo{})
	if _, _, err := svc.WithdrawItem(ctx, "char-1", potion.ID); !errors.Is(err, errTestBoom) {
		t.Fatalf("expected errTestBoom, got %v", err)
	}

	// Transaction runner error
	depotRepoOK := &stubDepotRepo{
		findFn: func(ctx context.Context, characterID string) (Depot, error) {
			return depotWithItem, nil
		},
	}
	runnerErr := &stubTransactionRunner{
		executeFn: func(ctx context.Context, req economy.TransactionRequest, fn economy.TransactionCallback) (*economy.TransactionResult, error) {
			return nil, errTestBoom
		},
	}
	svcWithRunner, _ := NewService(depotRepoOK, &stubCharRepo{}, &stubInvRepo{}, WithTransactionProvider(&memoryTxProvider{}), WithTransactionRunner(runnerErr), WithItemDefinitionProvider(newMemoryItemCatalog()))
	if _, _, err := svcWithRunner.WithdrawItem(ctx, "char-1", potion.ID); !errors.Is(err, errTestBoom) {
		t.Fatalf("expected errTestBoom on runner error, got %v", err)
	}

	// Item not found in depot
	svc = baseService(depotRepoOK, &stubInvRepo{})
	if _, _, err := svc.WithdrawItem(ctx, "char-1", "non-existent-item"); !errors.Is(err, ErrItemNotFound) {
		t.Fatalf("expected ErrItemNotFound, got %v", err)
	}

	// Ambiguous held hand (two held-item rows) is rejected
	invWithSameItem, _ := coreinventory.New("char-1")
	invWithSameItem.Items = []item.Instance{{ID: "h1", DefinitionID: "item-001", Quantity: 1}, {ID: "h2", DefinitionID: "item-002", Quantity: 1}}
	invRepoWithSameItem := &stubInvRepo{
		findFn: func(ctx context.Context, characterID string) (coreinventory.Inventory, error) {
			return invWithSameItem, nil
		},
	}
	svc = baseService(depotRepoOK, invRepoWithSameItem)
	if _, _, err := svc.WithdrawItem(ctx, "char-1", potion.ID); !errors.Is(err, ErrInventoryFull) {
		t.Fatalf("expected ErrInventoryFull, got %v", err)
	}

	// DepotRepo.Save error
	depotRepoSaveErr := &stubDepotRepo{
		findFn: func(ctx context.Context, characterID string) (Depot, error) {
			d, _ := NewDepotWithCapacity("char-1", 0, 0, 0)
			p, _ := item.NewInstance("item-001", 2)
			p.ID = potion.ID
			_ = d.AddItem(p)
			return d, nil
		},
		saveFn: func(ctx context.Context, value Depot) error {
			return errTestBoom
		},
	}
	svc = baseService(depotRepoSaveErr, &stubInvRepo{})
	if _, _, err := svc.WithdrawItem(ctx, "char-1", potion.ID); !errors.Is(err, errTestBoom) {
		t.Fatalf("expected errTestBoom on depot save, got %v", err)
	}

	// InvRepo.Save error
	invRepoSaveErr := &stubInvRepo{
		findFn: func(ctx context.Context, characterID string) (coreinventory.Inventory, error) {
			return coreinventory.New("char-1")
		},
		saveFn: func(ctx context.Context, inventory coreinventory.Inventory) error {
			return errTestBoom
		},
	}
	svc = baseService(depotRepoOK, invRepoSaveErr)
	if _, _, err := svc.WithdrawItem(ctx, "char-1", potion.ID); !errors.Is(err, errTestBoom) {
		t.Fatalf("expected errTestBoom on inv save, got %v", err)
	}
}

func TestTransactionPaths_SellItem(t *testing.T) {
	ctx := context.Background()

	potion, _ := item.NewInstance("potion", 2)
	depotVal, _ := NewDepotWithCapacity("char-1", 0, 0, 0)
	_ = depotVal.AddItem(potion)

	// 1. Transaction runner error
	runnerErr := &stubTransactionRunner{
		executeFn: func(ctx context.Context, req economy.TransactionRequest, fn economy.TransactionCallback) (*economy.TransactionResult, error) {
			return nil, errTestBoom
		},
	}
	svc, _ := NewService(&stubDepotRepo{}, &stubCharRepo{}, &stubInvRepo{}, WithTransactionProvider(&memoryTxProvider{}), WithTransactionRunner(runnerErr))
	if _, _, err := svc.SellItem(ctx, "char-1", potion.ID); !errors.Is(err, errTestBoom) {
		t.Fatalf("expected errTestBoom, got %v", err)
	}

	// 2. Character not found error
	charRepoNotFound := &stubCharRepo{
		findFn: func(ctx context.Context, id string) (corecharacter.Character, error) {
			return corecharacter.Character{}, corecharacter.ErrNotFound
		},
	}
	svc, _ = newDepotTestService(&stubDepotRepo{}, charRepoNotFound, &stubInvRepo{}, &memoryTxProvider{})
	if _, _, err := svc.SellItem(ctx, "char-1", potion.ID); !errors.Is(err, corecharacter.ErrNotFound) {
		t.Fatalf("expected corecharacter.ErrNotFound, got %v", err)
	}

	// 3. Item not found in depot
	depotRepoOK := &stubDepotRepo{
		findFn: func(ctx context.Context, characterID string) (Depot, error) {
			return depotVal, nil
		},
	}
	svc, _ = newDepotTestService(depotRepoOK, &stubCharRepo{}, &stubInvRepo{}, &memoryTxProvider{})
	if _, _, err := svc.SellItem(ctx, "char-1", "nonexistent"); !errors.Is(err, ErrItemNotFound) {
		t.Fatalf("expected ErrItemNotFound, got %v", err)
	}
}

func TestTransactionPaths_Expand(t *testing.T) {
	ctx := context.Background()

	depotVal, _ := NewDepotWithCapacity("char-1", 0, 0, 0)

	// 1. Transaction runner error
	runnerErr := &stubTransactionRunner{
		executeFn: func(ctx context.Context, req economy.TransactionRequest, fn economy.TransactionCallback) (*economy.TransactionResult, error) {
			return nil, errTestBoom
		},
	}
	svc, _ := NewService(&stubDepotRepo{}, &stubCharRepo{}, &stubInvRepo{}, WithTransactionProvider(&memoryTxProvider{}), WithTransactionRunner(runnerErr))
	if _, err := svc.Expand(ctx, "char-1"); !errors.Is(err, errTestBoom) {
		t.Fatalf("expected errTestBoom, got %v", err)
	}

	// 2. Max expansion reached
	depMax, _ := NewDepotWithCapacity("char-1", 0, 0, 0)
	depMax.ExDepot = MaxExDepot
	depotRepoMax := &stubDepotRepo{
		findFn: func(ctx context.Context, characterID string) (Depot, error) {
			return depMax, nil
		},
	}
	svc, _ = newDepotTestService(depotRepoMax, &stubCharRepo{}, &stubInvRepo{}, &memoryTxProvider{})
	if _, err := svc.Expand(ctx, "char-1"); !errors.Is(err, ErrDepotMaxExpanded) {
		t.Fatalf("expected ErrDepotMaxExpanded, got %v", err)
	}

	// 3. Insufficient funds
	charPoor, _ := corecharacter.NewWithOptions("Hero", "job-01", "m", nil)
	charPoor.Money = 50
	charRepoPoor := &stubCharRepo{
		findFn: func(ctx context.Context, id string) (corecharacter.Character, error) {
			return charPoor, nil
		},
	}
	depotRepoOK := &stubDepotRepo{
		findFn: func(ctx context.Context, characterID string) (Depot, error) {
			return depotVal, nil
		},
	}
	svc, _ = newDepotTestService(depotRepoOK, charRepoPoor, &stubInvRepo{}, &memoryTxProvider{})
	if _, err := svc.Expand(ctx, "char-1"); !errors.Is(err, ErrInsufficientFunds) {
	}
}

func TestTransactionPaths_DepositItem(t *testing.T) {
	ctx := context.Background()

	potion, _ := item.NewInstance("potion", 1)
	inv, _ := coreinventory.New("char-1")
	_ = inv.Add(potion)

	char, _ := corecharacter.NewWithOptions("Hero", "job-01", "m", nil)
	depotVal, _ := NewDepotWithCapacity("char-1", 0, 0, 0)

	charRepoOK := &stubCharRepo{
		findFn: func(ctx context.Context, id string) (corecharacter.Character, error) {
			return char, nil
		},
	}
	invRepoOK := &stubInvRepo{
		findFn: func(ctx context.Context, characterID string) (coreinventory.Inventory, error) {
			return inv, nil
		},
	}
	depotRepoOK := &stubDepotRepo{
		findFn: func(ctx context.Context, characterID string) (Depot, error) {
			return depotVal, nil
		},
	}

	// 1. Transaction runner error
	runnerErr := &stubTransactionRunner{
		executeFn: func(ctx context.Context, req economy.TransactionRequest, fn economy.TransactionCallback) (*economy.TransactionResult, error) {
			return nil, errTestBoom
		},
	}
	svc, _ := NewService(depotRepoOK, charRepoOK, invRepoOK, WithTransactionProvider(&memoryTxProvider{}), WithTransactionRunner(runnerErr))
	if _, err := svc.DepositItem(ctx, "char-1", potion.ID); !errors.Is(err, errTestBoom) {
		t.Fatalf("expected errTestBoom, got %v", err)
	}

	// 2. Character not found error
	charRepoNotFound := &stubCharRepo{
		findFn: func(ctx context.Context, id string) (corecharacter.Character, error) {
			return corecharacter.Character{}, corecharacter.ErrNotFound
		},
	}
	svc, _ = newDepotTestService(depotRepoOK, charRepoNotFound, invRepoOK, &memoryTxProvider{})
	if _, err := svc.DepositItem(ctx, "char-1", potion.ID); !errors.Is(err, corecharacter.ErrNotFound) {
		t.Fatalf("expected corecharacter.ErrNotFound, got %v", err)
	}

	// 3. CharacterRepo Update error
	charRepoUpdateErr := &stubCharRepo{
		findFn: func(ctx context.Context, id string) (corecharacter.Character, error) {
			return char, nil
		},
		updateFn: func(ctx context.Context, character corecharacter.Character) error {
			return errTestBoom
		},
	}
	svc, _ = newDepotTestService(depotRepoOK, charRepoUpdateErr, invRepoOK, &memoryTxProvider{})
	if _, err := svc.DepositItem(ctx, "char-1", potion.ID); !errors.Is(err, errTestBoom) {
		t.Fatalf("expected errTestBoom on char update, got %v", err)
	}

	// 4. Depot full
	fullDepot, _ := NewDepotWithCapacity("char-1", 0, 0, 0)
	for i := 0; i < 5; i++ {
		dummy, _ := item.NewInstance(fmt.Sprintf("dummy-%d", i), 1)
		_ = fullDepot.AddItem(dummy)
	}
	depotRepoFull := &stubDepotRepo{
		findFn: func(ctx context.Context, characterID string) (Depot, error) {
			return fullDepot, nil
		},
	}
	svc, _ = newDepotTestService(depotRepoFull, charRepoOK, invRepoOK, &memoryTxProvider{})
	if _, err := svc.DepositItem(ctx, "char-1", potion.ID); !errors.Is(err, ErrDepotFull) {
		t.Fatalf("expected ErrDepotFull, got %v", err)
	}

	// 5. Item not in inventory
	svc, _ = newDepotTestService(depotRepoOK, charRepoOK, invRepoOK, &memoryTxProvider{})
	if _, err := svc.DepositItem(ctx, "char-1", "nonexistent-id"); !errors.Is(err, ErrItemNotFound) {
		t.Fatalf("expected ErrItemNotFound, got %v", err)
	}

	// 6. DepotRepo Find generic error
	depotRepoErr := &stubDepotRepo{
		findFn: func(ctx context.Context, characterID string) (Depot, error) {
			return Depot{}, errTestBoom
		},
	}
	svc, _ = newDepotTestService(depotRepoErr, charRepoOK, invRepoOK, &memoryTxProvider{})
	if _, err := svc.DepositItem(ctx, "char-1", potion.ID); !errors.Is(err, errTestBoom) {
		t.Fatalf("expected errTestBoom, got %v", err)
	}

	// 7. DepotRepo Find ErrNotFound -> creates depot and succeeds
	var savedDepotCount int
	depotRepoNotFound := &stubDepotRepo{
		findFn: func(ctx context.Context, characterID string) (Depot, error) {
			return Depot{}, ErrNotFound
		},
		saveFn: func(ctx context.Context, value Depot) error {
			savedDepotCount = len(value.Items)
			return nil
		},
	}
	svc, _ = newDepotTestService(depotRepoNotFound, charRepoOK, invRepoOK, &memoryTxProvider{})
	res, err := svc.DepositItem(ctx, "char-1", potion.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(res.Items) != 1 || savedDepotCount != 1 {
		t.Fatalf("expected 1 item in depot, got res=%d, saved=%d", len(res.Items), savedDepotCount)
	}

	// 8. DepotRepo Save error
	depotRepoSaveErr := &stubDepotRepo{
		findFn: func(ctx context.Context, characterID string) (Depot, error) {
			return depotVal, nil
		},
		saveFn: func(ctx context.Context, value Depot) error {
			return errTestBoom
		},
	}
	svc, _ = newDepotTestService(depotRepoSaveErr, charRepoOK, invRepoOK, &memoryTxProvider{})
	if _, err := svc.DepositItem(ctx, "char-1", potion.ID); !errors.Is(err, errTestBoom) {
		t.Fatalf("expected errTestBoom on depot save, got %v", err)
	}

	// 9. InvRepo Save error
	invRepoSaveErr := &stubInvRepo{
		findFn: func(ctx context.Context, characterID string) (coreinventory.Inventory, error) {
			testInv, _ := coreinventory.New("char-1")
			p, _ := item.NewInstance("potion", 1)
			p.ID = potion.ID
			_ = testInv.Add(p)
			return testInv, nil
		},
		saveFn: func(ctx context.Context, inventory coreinventory.Inventory) error {
			return errTestBoom
		},
	}
	svc, _ = newDepotTestService(depotRepoOK, charRepoOK, invRepoSaveErr, &memoryTxProvider{})
	if _, err := svc.DepositItem(ctx, "char-1", potion.ID); !errors.Is(err, errTestBoom) {
		t.Fatalf("expected errTestBoom on inv save, got %v", err)
	}

	// 10. WithTransactionProvider error
	txProviderErr := &stubTxProvider{
		runInTxFn: func(ctx context.Context, fn func(ctx context.Context) error) error {
			return errTestBoom
		},
	}
	svc, _ = newDepotTestService(depotRepoOK, charRepoOK, invRepoOK, txProviderErr)
	if _, err := svc.DepositItem(ctx, "char-1", potion.ID); !errors.Is(err, errTestBoom) {
		t.Fatalf("expected errTestBoom with txProvider, got %v", err)
	}
}

func TestTransactionPaths_WithdrawItem(t *testing.T) {
	ctx := context.Background()

	potion, _ := item.NewInstance("item-001", 2)
	depotWithItem, _ := NewDepotWithCapacity("char-1", 0, 0, 0)
	_ = depotWithItem.AddItem(potion)

	char, _ := corecharacter.NewWithOptions("Hero", "job-01", "m", nil)
	emptyInv, _ := coreinventory.New("char-1")

	charRepoOK := &stubCharRepo{
		findFn: func(ctx context.Context, id string) (corecharacter.Character, error) {
			return char, nil
		},
	}
	invRepoOK := &stubInvRepo{
		findFn: func(ctx context.Context, characterID string) (coreinventory.Inventory, error) {
			return emptyInv, nil
		},
	}
	depotRepoOK := &stubDepotRepo{
		findFn: func(ctx context.Context, characterID string) (Depot, error) {
			return depotWithItem, nil
		},
	}

	// 1. Transaction runner error
	runnerErr := &stubTransactionRunner{
		executeFn: func(ctx context.Context, req economy.TransactionRequest, fn economy.TransactionCallback) (*economy.TransactionResult, error) {
			return nil, errTestBoom
		},
	}
	svc, _ := NewService(depotRepoOK, charRepoOK, invRepoOK, WithTransactionProvider(&memoryTxProvider{}), WithTransactionRunner(runnerErr), WithItemDefinitionProvider(newMemoryItemCatalog()))
	if _, _, err := svc.WithdrawItem(ctx, "char-1", potion.ID); !errors.Is(err, errTestBoom) {
		t.Fatalf("expected errTestBoom, got %v", err)
	}

	// 2. Character not found error
	charRepoNotFound := &stubCharRepo{
		findFn: func(ctx context.Context, id string) (corecharacter.Character, error) {
			return corecharacter.Character{}, corecharacter.ErrNotFound
		},
	}
	svc, _ = newDepotTestService(depotRepoOK, charRepoNotFound, invRepoOK, &memoryTxProvider{}, WithItemDefinitionProvider(newMemoryItemCatalog()))
	if _, _, err := svc.WithdrawItem(ctx, "char-1", potion.ID); !errors.Is(err, corecharacter.ErrNotFound) {
		t.Fatalf("expected corecharacter.ErrNotFound, got %v", err)
	}

	// 3. CharacterRepo Update error
	charRepoUpdateErr := &stubCharRepo{
		findFn: func(ctx context.Context, id string) (corecharacter.Character, error) {
			return char, nil
		},
		updateFn: func(ctx context.Context, character corecharacter.Character) error {
			return errTestBoom
		},
	}
	svc, _ = newDepotTestService(depotRepoOK, charRepoUpdateErr, invRepoOK, &memoryTxProvider{}, WithItemDefinitionProvider(newMemoryItemCatalog()))
	if _, _, err := svc.WithdrawItem(ctx, "char-1", potion.ID); !errors.Is(err, errTestBoom) {
		t.Fatalf("expected errTestBoom on char update, got %v", err)
	}

	// 4. DepotRepo Find generic error
	depotRepoErr := &stubDepotRepo{
		findFn: func(ctx context.Context, characterID string) (Depot, error) {
			return Depot{}, errTestBoom
		},
	}
	svc, _ = newDepotTestService(depotRepoErr, charRepoOK, invRepoOK, &memoryTxProvider{}, WithItemDefinitionProvider(newMemoryItemCatalog()))
	if _, _, err := svc.WithdrawItem(ctx, "char-1", potion.ID); !errors.Is(err, errTestBoom) {
		t.Fatalf("expected errTestBoom, got %v", err)
	}

	// 5. DepotRepo Find ErrNotFound -> returns ErrNotFound
	depotRepoNotFound := &stubDepotRepo{
		findFn: func(ctx context.Context, characterID string) (Depot, error) {
			return Depot{}, ErrNotFound
		},
	}
	svc, _ = newDepotTestService(depotRepoNotFound, charRepoOK, invRepoOK, &memoryTxProvider{}, WithItemDefinitionProvider(newMemoryItemCatalog()))
	if _, _, err := svc.WithdrawItem(ctx, "char-1", potion.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}

	// 6. Item not found in depot
	svc, _ = newDepotTestService(depotRepoOK, charRepoOK, invRepoOK, &memoryTxProvider{}, WithItemDefinitionProvider(newMemoryItemCatalog()))
	if _, _, err := svc.WithdrawItem(ctx, "char-1", "nonexistent-item"); !errors.Is(err, ErrItemNotFound) {
		t.Fatalf("expected ErrItemNotFound, got %v", err)
	}

	// 7. Ambiguous held hand (two held-item rows) is rejected
	invWithSameItem, _ := coreinventory.New("char-1")
	invWithSameItem.Items = []item.Instance{{ID: "h1", DefinitionID: "item-001", Quantity: 1}, {ID: "h2", DefinitionID: "item-002", Quantity: 1}}
	invRepoWithSameItem := &stubInvRepo{
		findFn: func(ctx context.Context, characterID string) (coreinventory.Inventory, error) {
			return invWithSameItem, nil
		},
	}
	svc, _ = newDepotTestService(depotRepoOK, charRepoOK, invRepoWithSameItem, &memoryTxProvider{}, WithItemDefinitionProvider(newMemoryItemCatalog()))
	if _, _, err := svc.WithdrawItem(ctx, "char-1", potion.ID); !errors.Is(err, ErrInventoryFull) {
		t.Fatalf("expected ErrInventoryFull, got %v", err)
	}

	// 8. DepotRepo Save error
	depotRepoSaveErr := &stubDepotRepo{
		findFn: func(ctx context.Context, characterID string) (Depot, error) {
			d, _ := NewDepotWithCapacity("char-1", 0, 0, 0)
			p, _ := item.NewInstance("item-001", 2)
			p.ID = potion.ID
			_ = d.AddItem(p)
			return d, nil
		},
		saveFn: func(ctx context.Context, value Depot) error {
			return errTestBoom
		},
	}
	svc, _ = newDepotTestService(depotRepoSaveErr, charRepoOK, invRepoOK, &memoryTxProvider{}, WithItemDefinitionProvider(newMemoryItemCatalog()))
	if _, _, err := svc.WithdrawItem(ctx, "char-1", potion.ID); !errors.Is(err, errTestBoom) {
		t.Fatalf("expected errTestBoom on depot save, got %v", err)
	}

	// 9. InvRepo Save error
	invRepoSaveErr := &stubInvRepo{
		findFn: func(ctx context.Context, characterID string) (coreinventory.Inventory, error) {
			return coreinventory.New("char-1")
		},
		saveFn: func(ctx context.Context, inventory coreinventory.Inventory) error {
			return errTestBoom
		},
	}
	svc, _ = newDepotTestService(depotRepoOK, charRepoOK, invRepoSaveErr, &memoryTxProvider{}, WithItemDefinitionProvider(newMemoryItemCatalog()))
	if _, _, err := svc.WithdrawItem(ctx, "char-1", potion.ID); !errors.Is(err, errTestBoom) {
		t.Fatalf("expected errTestBoom on inv save, got %v", err)
	}

	// 10. WithTransactionProvider error
	txProviderErr := &stubTxProvider{
		runInTxFn: func(ctx context.Context, fn func(ctx context.Context) error) error {
			return errTestBoom
		},
	}
	svc, _ = newDepotTestService(depotRepoOK, charRepoOK, invRepoOK, txProviderErr, WithItemDefinitionProvider(newMemoryItemCatalog()))
	if _, _, err := svc.WithdrawItem(ctx, "char-1", potion.ID); !errors.Is(err, errTestBoom) {
		t.Fatalf("expected errTestBoom with txProvider, got %v", err)
	}

	// 11. Happy path
	freshDepot, _ := NewDepotWithCapacity("char-1", 0, 0, 0)
	freshPotion, _ := item.NewInstance("item-001", 2)
	freshPotion.ID = potion.ID
	_ = freshDepot.AddItem(freshPotion)

	depotRepoFresh := &stubDepotRepo{
		findFn: func(ctx context.Context, characterID string) (Depot, error) {
			return freshDepot, nil
		},
	}
	svc, _ = newDepotTestService(depotRepoFresh, charRepoOK, invRepoOK, &memoryTxProvider{}, WithItemDefinitionProvider(newMemoryItemCatalog()))
	res, _, err := svc.WithdrawItem(ctx, "char-1", potion.ID)
	if err != nil {
		t.Fatalf("unexpected error on happy path: %v", err)
	}
	if len(res.Items) != 1 || res.Items[0].ID != potion.ID || res.Items[0].Quantity != 1 {
		t.Fatalf("expected 1 remaining item with Quantity=1 in depot, got %#v", res.Items)
	}
}

func TestExpand_PersistsCharacterOnceAndSkipsOnSaveError(t *testing.T) {
	ctx := context.Background()

	t.Run("success persists character once via ExecuteTransaction", func(t *testing.T) {
		char, _ := corecharacter.NewWithOptions("Hero", "job-01", "m", nil)
		char.Money = 500000
		depotVal, _ := NewDepotWithCapacity(char.ID, 0, 0, 0)

		var updateCalls int
		var persistedMoney int
		charRepo := &stubCharRepo{
			findFn: func(ctx context.Context, id string) (corecharacter.Character, error) {
				return char, nil
			},
			updateFn: func(ctx context.Context, updated corecharacter.Character) error {
				updateCalls++
				persistedMoney = updated.Money
				return nil
			},
		}
		depotRepo := &stubDepotRepo{
			findFn: func(ctx context.Context, characterID string) (Depot, error) {
				return depotVal, nil
			},
		}

		svc, err := newDepotTestService(depotRepo, charRepo, &stubInvRepo{}, &memoryTxProvider{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Expand(ctx, char.ID); err != nil {
			t.Fatalf("Expand error: %v", err)
		}
		if updateCalls != 1 {
			t.Errorf("charRepo.Update calls = %d, want 1", updateCalls)
		}
		if persistedMoney != 300000 {
			t.Errorf("persisted Money = %d, want 300000", persistedMoney)
		}
	})

	t.Run("saveDepot error skips charRepo.Update and leaves character gold unchanged", func(t *testing.T) {
		char, _ := corecharacter.NewWithOptions("Hero", "job-01", "m", nil)
		char.Money = 500000
		depotVal, _ := NewDepotWithCapacity(char.ID, 0, 0, 0)

		var updateCalls int
		charRepo := &stubCharRepo{
			findFn: func(ctx context.Context, id string) (corecharacter.Character, error) {
				return char, nil
			},
			updateFn: func(ctx context.Context, updated corecharacter.Character) error {
				updateCalls++
				char = updated
				return nil
			},
		}
		depotRepo := &stubDepotRepo{
			findFn: func(ctx context.Context, characterID string) (Depot, error) {
				return depotVal, nil
			},
			saveFn: func(ctx context.Context, value Depot) error {
				return errTestBoom
			},
		}

		svc, err := newDepotTestService(depotRepo, charRepo, &stubInvRepo{}, &memoryTxProvider{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Expand(ctx, char.ID); !errors.Is(err, errTestBoom) {
			t.Fatalf("Expand error = %v, want %v", err, errTestBoom)
		}
		if updateCalls != 0 {
			t.Errorf("charRepo.Update calls = %d, want 0", updateCalls)
		}
		if char.Money != 500000 {
			t.Errorf("character Money = %d, want 500000", char.Money)
		}
	})
}
