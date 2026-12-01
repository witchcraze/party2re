package battle

import (
	"context"
	"errors"
	"fmt"
	"time"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreequipment "github.com/witchcraze/party2re/internal/core/equipment"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/core/random"
	"github.com/witchcraze/party2re/internal/core/skill"
	"github.com/witchcraze/party2re/internal/customskill"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/economy"
)

var (
	ErrCharacterNotFound         = errors.New("character not found")
	ErrInvalidRequest            = errors.New("battle request is invalid")
	ErrMonsterTamerNotConfigured = fmt.Errorf("%w: monster tamer is not configured", ErrInvalidRequest)
	ErrNilRequest                = errors.New("request is nil")
	ErrInventoryNotFound         = errors.New("inventory not found")
	ErrEquipmentNotFound         = errors.New("equipment not found")
	ErrInsufficientResources     = errors.New("insufficient character resources")
)

// CharacterRepository defines persistence operations on Character (Rank 2).
type CharacterRepository interface {
	FindByID(ctx context.Context, id string) (corecharacter.Character, error)
	FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error)
	Update(ctx context.Context, character corecharacter.Character) error
}

// InventoryRepository defines persistence operations on Inventory (Rank 3).
type InventoryRepository interface {
	FindByCharacterID(ctx context.Context, characterID string) (coreinventory.Inventory, error)
	FindByCharacterIDForUpdate(ctx context.Context, characterID string) (coreinventory.Inventory, error)
	Save(ctx context.Context, inventory coreinventory.Inventory) error
}

// EquipmentRepository defines persistence operations on Equipment (Rank 3).
type EquipmentRepository interface {
	FindByCharacterID(ctx context.Context, characterID string) (coreequipment.Equipment, error)
	Save(ctx context.Context, value coreequipment.Equipment) error
}

// DepotRepository defines persistence operations on Depot (Rank 5).
type DepotRepository interface {
	FindByCharacterID(ctx context.Context, characterID string) (depot.Depot, error)
	FindByCharacterIDForUpdate(ctx context.Context, characterID string) (depot.Depot, error)
	Save(ctx context.Context, value depot.Depot) error
}

// CustomSkillRepository defines access to custom skill definitions.
type CustomSkillRepository interface {
	FindCustomSkill(ctx context.Context, characterID string) (*customskill.CustomSkill, error)
}

// SkillProvider defines access to job skills.
type SkillProvider interface {
	SkillsForJob(jobID string) []skill.Definition
}

// TransactionProvider executes a callback within an ambient or new transaction.
type TransactionProvider interface {
	RunInTx(ctx context.Context, fn func(ctx context.Context) error) error
}

// ParticipantBuilder constructs combat participants from character state with equipment, items, and skills.
type ParticipantBuilder interface {
	BuildParticipant(ctx context.Context, characterID string) (corebattle.Participant, error)
	BuildParticipantWithCurrentHP(ctx context.Context, characterID string, currentHP int) (corebattle.Participant, error)
}

// BattleEngine defines the core party battle resolver.
type BattleEngine interface {
	ResolvePartyBattle(req corebattle.PartyBattleRequest) (corebattle.PartyBattleResult, error)
}

// Service orchestrates battle participation mapping and post-battle state application.
type Service struct {
	charRepo           CharacterRepository
	invRepo            InventoryRepository
	equipRepo          EquipmentRepository
	depotRepo          DepotRepository
	jobProvider        job.DefinitionProvider
	skillProvider      SkillProvider
	battleDefinitions  skill.BattleDefinitions
	customSkills       CustomSkillRepository
	jobHistory         JobHistoryRepository
	txRunner           economy.TransactionRunner
	txProvider         TransactionProvider
	engine             BattleEngine
	rng                corecharacter.RandomSource
	monsterTamer       MonsterTamer
	blessingProvider   BlessingProvider
	monsterRecorder    MonsterDefeatRecorder
	collectionRecorder CollectionRecorder
	unsealClock        UnsealClockWriter
	nowFunc            func() time.Time
}

// Option configures Service dependencies.
type Option func(*Service)

// WithCharacterRepository sets the CharacterRepository.
func WithCharacterRepository(repo CharacterRepository) Option {
	return func(s *Service) {
		s.charRepo = repo
	}
}

// WithInventoryRepository sets the InventoryRepository.
func WithInventoryRepository(repo InventoryRepository) Option {
	return func(s *Service) {
		s.invRepo = repo
	}
}

// WithEquipmentRepository sets the EquipmentRepository.
func WithEquipmentRepository(repo EquipmentRepository) Option {
	return func(s *Service) {
		s.equipRepo = repo
	}
}

// WithDepotRepository sets the DepotRepository.
func WithDepotRepository(repo DepotRepository) Option {
	return func(s *Service) {
		s.depotRepo = repo
	}
}

// WithJobDefinitionProvider sets the job definition provider.
func WithJobDefinitionProvider(provider job.DefinitionProvider) Option {
	return func(s *Service) {
		s.jobProvider = provider
	}
}

// WithSkillProvider sets the job skill provider.
func WithSkillProvider(provider SkillProvider) Option {
	return func(s *Service) {
		s.skillProvider = provider
	}
}

// WithBattleDefinitions supplies entries certified independently of catalog eligibility.
func WithBattleDefinitions(definitions skill.BattleDefinitions) Option {
	return func(s *Service) { s.battleDefinitions = definitions }
}

// WithCustomSkillRepository sets the custom skill repository.
func WithCustomSkillRepository(repo CustomSkillRepository) Option {
	return func(s *Service) {
		s.customSkills = repo
	}
}

// WithTransactionRunner sets the economy.TransactionRunner for single-character transactions.
func WithTransactionRunner(runner economy.TransactionRunner) Option {
	return func(s *Service) {
		s.txRunner = runner
	}
}

// WithTransactionProvider sets the TransactionProvider for multi-aggregate / party transactions.
func WithTransactionProvider(provider TransactionProvider) Option {
	return func(s *Service) {
		s.txProvider = provider
	}
}

// WithBattleEngine sets the underlying core BattleEngine.
func WithBattleEngine(engine BattleEngine) Option {
	return func(s *Service) {
		s.engine = engine
	}
}

// WithRandomSource sets the random number generator.
func WithRandomSource(rng corecharacter.RandomSource) Option {
	return func(s *Service) {
		s.rng = rng
	}
}

// WithMonsterTamer sets the MonsterTamer dependency.
func WithMonsterTamer(tamer MonsterTamer) Option {
	return func(s *Service) {
		s.monsterTamer = tamer
	}
}

// WithBlessingProvider sets the BlessingProvider dependency.
func WithBlessingProvider(provider BlessingProvider) Option {
	return func(s *Service) {
		s.blessingProvider = provider
	}
}

// WithMonsterDefeatRecorder sets the MonsterDefeatRecorder dependency.
func WithMonsterDefeatRecorder(recorder MonsterDefeatRecorder) Option {
	return func(s *Service) {
		s.monsterRecorder = recorder
	}
}

// WithUnsealClockWriter injects the persistence port for the demon king unseal clock.
func WithUnsealClockWriter(writer UnsealClockWriter) Option {
	return func(s *Service) {
		s.unsealClock = writer
	}
}

// WithNowFunc overrides the wall clock used during post-battle settlement.
func WithNowFunc(fn func() time.Time) Option {
	return func(s *Service) {
		s.nowFunc = fn
	}
}

func (s *Service) now() time.Time {
	if s.nowFunc != nil {
		return s.nowFunc().UTC()
	}
	return time.Now().UTC()
}

// SetMonsterTamer sets the MonsterTamer dependency.
func (s *Service) SetMonsterTamer(tamer MonsterTamer) {
	s.monsterTamer = tamer
}

// SetBlessingProvider sets the BlessingProvider dependency.
func (s *Service) SetBlessingProvider(provider BlessingProvider) {
	s.blessingProvider = provider
}

// CollectionRecorder registers held hand items in the item collection.
type CollectionRecorder interface {
	RecordItemDiscovered(ctx context.Context, characterID, itemID, itemName, category string) error
}

// SetCollectionRecorder sets the CollectionRecorder dependency.
func (s *Service) SetCollectionRecorder(recorder CollectionRecorder) {
	s.collectionRecorder = recorder
}

// SetMonsterDefeatRecorder sets the MonsterDefeatRecorder dependency.
func (s *Service) SetMonsterDefeatRecorder(recorder MonsterDefeatRecorder) {
	s.monsterRecorder = recorder
}

// NewService creates a new battle adapter Service.
func NewService(opts ...Option) *Service {
	s := &Service{
		engine: corebattle.Engine{},
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

func (s *Service) runInTx(ctx context.Context, fn func(txCtx context.Context) error) error {
	if s.txProvider != nil {
		return s.txProvider.RunInTx(ctx, fn)
	}
	return fn(ctx)
}

func (s *Service) rollIntn(n int) int {
	if s.rng != nil {
		if val, err := s.rng.Intn(n); err == nil {
			return val
		}
	}
	return random.Intn(n)
}

func (s *Service) rollFloat64() float64 {
	if f, ok := s.rng.(interface{ Float64() float64 }); ok {
		return f.Float64()
	}
	if s.rng != nil {
		if n, err := s.rng.Intn(1_000_000); err == nil && n >= 0 {
			return float64(n) / 1_000_000
		}
	}
	return random.Float64()
}
