package economy

import (
	"context"
	"errors"
	"fmt"
	"math"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/event"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
)

var (
	ErrNilDependency            = errors.New("economy dependency is nil")
	ErrInvalidCharacterID       = errors.New("invalid character ID")
	ErrInvalidAmount            = errors.New("invalid amount")
	ErrInvalidQuantity          = errors.New("invalid quantity")
	ErrInsufficientGold         = errors.New("insufficient gold")
	ErrGoldOverflow             = errors.New("gold calculation overflow")
	ErrInsufficientMedals       = errors.New("insufficient small medals")
	ErrInventoryFull            = errors.New("inventory is full")
	ErrItemNotFound             = errors.New("item instance not found in inventory")
	ErrInsufficientItemQuantity = errors.New("insufficient item quantity in inventory")
	ErrCharacterNotFound        = errors.New("character not found")
)

// SafeMultiply safely multiplies two non-negative integers guarding against integer overflow.
func SafeMultiply(a, b int) (int, error) {
	if a <= 0 || b <= 0 {
		return 0, nil
	}
	if a > math.MaxInt/b {
		return 0, ErrGoldOverflow
	}
	return a * b, nil
}

// SafeAdd safely adds two non-negative integers guarding against integer overflow.
func SafeAdd(a, b int) (int, error) {
	if a < 0 || b < 0 {
		return 0, ErrInvalidAmount
	}
	if a > math.MaxInt-b {
		return 0, ErrGoldOverflow
	}
	return a + b, nil
}

// CharacterRepository defines character persistence for economy transactions.
type CharacterRepository interface {
	FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error)
	Update(ctx context.Context, character corecharacter.Character) error
}

// InventoryRepository defines inventory persistence for economy transactions.
type InventoryRepository interface {
	FindByCharacterID(ctx context.Context, characterID string) (coreinventory.Inventory, error)
	FindByCharacterIDForUpdate(ctx context.Context, characterID string) (coreinventory.Inventory, error)
	Save(ctx context.Context, inventory coreinventory.Inventory) error
}

// TransactionProvider defines atomic transaction execution.
type TransactionProvider interface {
	RunInTx(ctx context.Context, fn func(ctx context.Context) error) error
}

// Option configures optional Service dependencies.
type Option func(*Service)

// WithTransactionProvider sets the TransactionProvider for the Service.
func WithTransactionProvider(txProvider TransactionProvider) Option {
	return func(s *Service) {
		s.txProvider = txProvider
	}
}

// Service provides standardized transactional operations for wallet currency and inventory items.
type Service struct {
	mutationCheck func(context.Context, string) error
	characters    CharacterRepository
	inventories   InventoryRepository
	txProvider    TransactionProvider
	dispatcher    *event.Dispatcher
}

// NewService creates a new transactional economy Service.
func NewService(characters CharacterRepository, inventories InventoryRepository, opts ...Option) (*Service, error) {
	if characters == nil {
		return nil, fmt.Errorf("%w: character repository", ErrNilDependency)
	}
	if inventories == nil {
		return nil, fmt.Errorf("%w: inventory repository", ErrNilDependency)
	}
	s := &Service{
		characters:  characters,
		inventories: inventories,
	}
	for _, opt := range opts {
		opt(s)
	}
	return s, nil
}

type txContextKey struct{}

func (s *Service) runInTx(ctx context.Context, fn func(ctx context.Context) error) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Value(txContextKey{}) != nil {
		return WithRollbackScope(ctx, fn)
	}
	if s.txProvider != nil {
		return s.txProvider.RunInTx(ctx, func(txCtx context.Context) error {
			return WithRollbackScope(txCtx, func(scopedCtx context.Context) error {
				if scopedCtx.Value(txContextKey{}) != nil {
					return fn(scopedCtx)
				}
				return fn(context.WithValue(scopedCtx, txContextKey{}, struct{}{}))
			})
		})
	}
	return WithRollbackScope(context.WithValue(ctx, txContextKey{}, struct{}{}), fn)
}

func characterLookupError(err error) error {
	if errors.Is(err, corecharacter.ErrNotFound) {
		return ErrCharacterNotFound
	}
	return err
}

func (s *Service) findInventory(ctx context.Context, characterID string) (coreinventory.Inventory, error) {
	if s.txProvider != nil {
		return s.inventories.FindByCharacterIDForUpdate(ctx, characterID)
	}
	return s.inventories.FindByCharacterID(ctx, characterID)
}
