package tavern

import (
	"context"
	"errors"
	"strings"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/economy"
)

// TransactionProvider executes a callback within a database transaction.
type TransactionProvider interface {
	RunInTx(ctx context.Context, fn func(ctx context.Context) error) error
}

var (
	ErrInvalidCharacterID     = errors.New("invalid character ID")
	ErrCharacterNotFound      = errors.New("character not found")
	ErrMenuItemNotFound       = errors.New("menu item not found")
	ErrInsufficientFunds      = errors.New("insufficient gold to purchase tavern item")
	ErrAlreadyFull            = errors.New("character is already full; go on an adventure to digest your meal")
	ErrNoActiveDelivery       = errors.New("no active delivery reservation found")
	ErrDeliveryAlreadyExists  = errors.New("delivery reservation already exists")
	ErrNilRepository          = errors.New("tavern repository is required")
	ErrNilCatalog             = errors.New("tavern catalog is required")
	ErrNilCharacterRepository = errors.New("character repository is required")
	ErrNilTxProvider          = errors.New("transaction provider is required")
	ErrNilTxRunner            = errors.New("transaction runner is required")
	ErrNilLotteryRepository   = errors.New("lottery repository is required")
	ErrNilGuildPointAwarder   = errors.New("guild point awarder is required")
)

// CharacterRepository defines required character persistence operations.
type CharacterRepository interface {
	FindByID(ctx context.Context, id string) (corecharacter.Character, error)
	FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error)
}

// LotteryRepository defines lottery ticket award operations.
type LotteryRepository interface {
	AddRaffleTickets(ctx context.Context, characterID string, count int) (int, error)
	GetRaffleTickets(ctx context.Context, characterID string) (int, error)
}

// GuildPointAwarder defines guild point award operations (bar.cgi:118).
type GuildPointAwarder interface {
	AddGuildPoints(ctx context.Context, characterID string, points int) error
}

// TavernCharacterStatus represents the character's eating/fullness state in the tavern.
type TavernCharacterStatus struct {
	CharacterID     string     `json:"character_id"`
	IsFull          bool       `json:"is_full"`
	LastEatenAt     *time.Time `json:"last_eaten_at,omitempty"`
	TotalMealsEaten int        `json:"total_meals_eaten"`
	TotalGoldSpent  int64      `json:"total_gold_spent"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

// TavernStatus is the character's tavern state.
type TavernStatus struct {
	CharacterID         string               `json:"character_id"`
	IsFull              bool                 `json:"is_full"`
	DeliveryReservation *DeliveryReservation `json:"delivery_reservation,omitempty"`
}

// OrderResult represents the result of eating a meal or claiming a delivery.
type OrderResult struct {
	CharacterID    string   `json:"character_id"`
	Item           MenuItem `json:"item"`
	HPHealed       int      `json:"hp_healed"`
	MPHealed       int      `json:"mp_healed"`
	CurrentHP      int      `json:"current_hp"`
	CurrentMP      int      `json:"current_mp"`
	RemainingGold  int      `json:"remaining_gold"`
	TicketsAwarded int      `json:"tickets_awarded"`
	TotalTickets   int      `json:"total_tickets"`
}

// NPCName is the tavern's barkeep, a clean-room replacement for the legacy name.
const NPCName = "@エレナ"

// Repository defines storage operations for tavern deliveries and character statuses.
type Repository interface {
	GetCharacterStatus(ctx context.Context, characterID string) (TavernCharacterStatus, error)
	UpsertCharacterStatus(ctx context.Context, status TavernCharacterStatus) error
	ResetFullness(ctx context.Context, characterID string) error
	GetDelivery(ctx context.Context, characterID string) (DeliveryReservation, error)
	SaveDelivery(ctx context.Context, delivery DeliveryReservation) error
	DeleteDelivery(ctx context.Context, characterID string) error
}

// Service provides tavern business logic.
type Service struct {
	catalog     *Catalog
	repo        Repository
	charRepo    CharacterRepository
	lotteryRepo LotteryRepository
	guildPoints GuildPointAwarder
	txProvider  TransactionProvider
	txRunner    economy.TransactionRunner
}

// Option configures the tavern Service.
type Option func(*Service)

// WithTransactionRunner configures the economy transaction runner for single-character wallet writes.
func WithTransactionRunner(runner economy.TransactionRunner) Option {
	return func(s *Service) {
		s.txRunner = runner
	}
}

// WithLotteryRepository sets the lottery repository for ticket rewards.
func WithLotteryRepository(lr LotteryRepository) Option {
	return func(s *Service) {
		s.lotteryRepo = lr
	}
}

// WithGuildPointAwarder sets the guild point awarder (bar.cgi:118).
func WithGuildPointAwarder(gpa GuildPointAwarder) Option {
	return func(s *Service) {
		s.guildPoints = gpa
	}
}

// NewService creates a new Tavern service.
func NewService(
	catalog *Catalog,
	repo Repository,
	charRepo CharacterRepository,
	txProvider TransactionProvider,
	opts ...Option,
) (*Service, error) {
	if catalog == nil {
		return nil, ErrNilCatalog
	}
	if repo == nil {
		return nil, ErrNilRepository
	}
	if charRepo == nil {
		return nil, ErrNilCharacterRepository
	}
	if txProvider == nil {
		return nil, ErrNilTxProvider
	}

	s := &Service{
		catalog:    catalog,
		repo:       repo,
		charRepo:   charRepo,
		txProvider: txProvider,
	}
	for _, opt := range opts {
		opt(s)
	}
	if s.txRunner == nil {
		return nil, ErrNilTxRunner
	}
	if s.lotteryRepo == nil {
		return nil, ErrNilLotteryRepository
	}
	if s.guildPoints == nil {
		return nil, ErrNilGuildPointAwarder
	}
	return s, nil
}

func mapEconomyError(err error) error {
	if errors.Is(err, economy.ErrCharacterNotFound) {
		return ErrCharacterNotFound
	}
	if errors.Is(err, economy.ErrInvalidCharacterID) {
		return ErrInvalidCharacterID
	}
	if errors.Is(err, economy.ErrInsufficientGold) {
		return ErrInsufficientFunds
	}
	return err
}

// GetMenu returns all available menu items in the catalog.
func (s *Service) GetMenu() []MenuItem {
	return s.catalog.Items()
}

// GetStatus returns the tavern status for a character.
func (s *Service) GetStatus(ctx context.Context, characterID string) (TavernStatus, error) {
	charID := strings.TrimSpace(characterID)
	if charID == "" {
		return TavernStatus{}, ErrInvalidCharacterID
	}

	char, err := s.charRepo.FindByID(ctx, charID)
	if err != nil {
		if errors.Is(err, corecharacter.ErrNotFound) {
			return TavernStatus{}, ErrCharacterNotFound
		}
		return TavernStatus{}, err
	}

	status, err := s.repo.GetCharacterStatus(ctx, charID)
	if err != nil {
		return TavernStatus{}, err
	}

	var deliveryPtr *DeliveryReservation
	delivery, err := s.repo.GetDelivery(ctx, charID)
	if err != nil && !errors.Is(err, ErrNoActiveDelivery) {
		return TavernStatus{}, err
	}
	if err == nil && delivery.ItemID != "" {
		deliveryPtr = &delivery
	}

	return TavernStatus{CharacterID: char.ID, IsFull: status.IsFull, DeliveryReservation: deliveryPtr}, nil
}

// ResetFullness clears the fullness state for a character (e.g. after adventure or sleep).
func (s *Service) ResetFullness(ctx context.Context, characterID string) error {
	charID := strings.TrimSpace(characterID)
	if charID == "" {
		return ErrInvalidCharacterID
	}

	return s.repo.ResetFullness(ctx, charID)
}
