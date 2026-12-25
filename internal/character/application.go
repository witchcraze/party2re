package character

import (
	"context"
	"errors"
	"fmt"
	"strings"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	corejob "github.com/witchcraze/party2re/internal/core/job"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/notification"
	"github.com/witchcraze/party2re/internal/validation"
)

var (
	ErrNotFound      = corecharacter.ErrNotFound
	ErrInvalidPlayer = errors.New("player ID is required")
)

type Repository interface {
	Save(ctx context.Context, value corecharacter.Character) error
	RecordFirstSave(ctx context.Context, characterID string) error
	FindByID(ctx context.Context, id string) (corecharacter.Character, error)
	FindByPlayerID(ctx context.Context, playerID string) (corecharacter.Character, error)
	Update(ctx context.Context, value corecharacter.Character) error
	DeleteIf(ctx context.Context, id string, confirm func(context.Context) error) error
	// DeleteSharedRows removes the character's Rank 0 rows (listings, sales, unneeded admissions).
	DeleteSharedRows(ctx context.Context, id string) error
	// LockDeletionLetters locks the complete deletion mailbox set after cleanup hooks.
	LockDeletionLetters(ctx context.Context, characterIDs ...string) error
}

// CleanupHook releases feature-owned associations of characters being deleted. It runs
// inside the deletion transaction after Rank 0 cleanup and before the repository deletes
// the rows, so it must lock the characters (ascending) before feature rows. An error
// aborts the whole deletion.
type CleanupHook interface {
	CleanupCharacters(ctx context.Context, characterIDs ...string) error
}

type CleanupHookFunc func(ctx context.Context, characterIDs ...string) error

func (f CleanupHookFunc) CleanupCharacters(ctx context.Context, characterIDs ...string) error {
	return f(ctx, characterIDs...)
}

// passiveRecipientLocker is implemented by repositories that lock an existing referral
// recipient without the actor-mutation guards applied to the primary repository.
type passiveRecipientLocker interface {
	LockCharacterRecipientByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error)
}

type Option func(*Service)

// WithTransactionProvider sets the transaction provider.
func WithTransactionProvider(txProvider TransactionProvider) Option {
	return func(s *Service) {
		s.txProvider = txProvider
	}
}

// WithTransactionRunner configures the economy transaction runner for single-character wallet writes.
func WithTransactionRunner(txRunner economy.TransactionRunner) Option {
	return func(s *Service) {
		s.txRunner = txRunner
	}
}

// CostumeResetter clears an active rented Oracle costume on gender change (name_change.cgi:61,79).
type CostumeResetter interface {
	ResetCostume(ctx context.Context, characterID string) error
}

// SetCostumeResetter configures the Oracle costume resetter after service construction.
func (s *Service) SetCostumeResetter(resetter CostumeResetter) {
	s.costume = resetter
}

// WithNewsPublisher sets the news announcement publisher.
func WithNewsPublisher(news notification.Publisher) Option {
	return func(s *Service) {
		s.news = news
	}
}

// WithGuildChecker sets the guild membership checker.
func WithGuildChecker(checker GuildMembershipChecker) Option {
	return func(s *Service) {
		s.guildChecker = checker
	}
}

// WithFleaMarketChecker sets the flea market active listing checker.
func WithFleaMarketChecker(checker FleaMarketChecker) Option {
	return func(s *Service) {
		s.fleaChecker = checker
	}
}

// WithExileChecker refuses renames while involved in an exile vote.
func WithExileChecker(checker ExileChecker) Option {
	return func(s *Service) {
		s.exileChecker = checker
	}
}

// WithProfileRepository sets the profile repository.
func WithProfileRepository(repo ProfileRepository) Option { //lint:ignore production-deadcode profile repository injection seam for cross-package tests (internal/api/http, internal/database)
	return func(s *Service) {
		s.profileRepo = repo
		s.customProfileRepo = true
	}
}

// WithCleanupHook registers a cleanup hook run within character deletion.
func WithCleanupHook(hook CleanupHook) Option {
	return func(s *Service) {
		if hook != nil {
			s.cleanupHooks = append(s.cleanupHooks, hook)
		}
	}
}

// WithJobDefinitionProvider sets the job definition provider.
func WithJobDefinitionProvider(provider corejob.DefinitionProvider) Option {
	return func(s *Service) {
		s.jobProvider = provider
	}
}

// PlayerReader reads the owning player to check account status (for example soft-ban).
type PlayerReader interface {
	FindByID(ctx context.Context, id string) (coreplayer.Player, error)
}

// WithPlayerReader configures the owning-player lookup used to hide soft-banned accounts.
func WithPlayerReader(players PlayerReader) Option {
	return func(s *Service) {
		s.players = players
	}
}

func requireActivePlayer(ctx context.Context, players PlayerReader, playerID string) error {
	if players == nil {
		return nil
	}
	player, err := players.FindByID(ctx, playerID)
	if errors.Is(err, coreplayer.ErrPlayerNotFound) || (err == nil && player.IsBanned()) {
		return corecharacter.ErrNotFound
	}
	return err
}

type Service struct {
	repository        Repository
	txProvider        TransactionProvider
	txRunner          economy.TransactionRunner
	costume           CostumeResetter
	news              notification.Publisher
	guildChecker      GuildMembershipChecker
	fleaChecker       FleaMarketChecker
	exileChecker      ExileChecker
	profileRepo       ProfileRepository
	customProfileRepo bool
	cleanupHooks      []CleanupHook
	jobProvider       corejob.DefinitionProvider
	referralDelivery  ReferralDelivery
	memories          MemoryRepository
	imageUnlocks      ImageUnlockReader
	players           PlayerReader
}

type CreationOptions = corecharacter.CreationOptions

func NewService(repository Repository, opts ...Option) (*Service, error) {
	if repository == nil {
		return nil, errors.New("character repository is nil")
	}
	s := &Service{repository: repository}
	// Default profile repo if repository implements ProfileRepository
	if pRepo, ok := repository.(ProfileRepository); ok {
		s.profileRepo = pRepo
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	if s.txProvider == nil {
		return nil, errors.New("transaction provider is nil")
	}
	if s.jobProvider == nil {
		if cat, err := corejob.InitialCatalog(); err == nil {
			s.jobProvider = cat
		}
	}
	return s, nil
}

func (s *Service) Create(ctx context.Context, playerID, name string) (corecharacter.Character, error) {
	return s.CreateWithOptions(ctx, playerID, name, CreationOptions{
		JobID:  "job-01",
		Gender: "m",
	})
}

// CreateWithOptions saves the character, initial depot, referral delivery and joining news atomically.
// An ambient transaction controls their final commit or rollback.
// Lock order: existing referrer character(2), then referral depot/items(5).
func (s *Service) CreateWithOptions(ctx context.Context, playerID, name string, options CreationOptions) (corecharacter.Character, error) {
	playerID = strings.TrimSpace(playerID)
	if playerID == "" {
		return corecharacter.Character{}, ErrInvalidPlayer
	}
	validName, err := validation.ValidateCharacterName(name)
	if err != nil {
		return corecharacter.Character{}, ErrInvalidName
	}
	value, err := corecharacter.NewWithOptions(validName, options.JobID, options.Gender, nil)
	if err != nil {
		return corecharacter.Character{}, err
	}
	value.PlayerID = playerID
	referrerID := strings.TrimSpace(options.ReferrerCharacterID)
	if referrerID != "" && s.referralDelivery == nil {
		return corecharacter.Character{}, errors.New("transactional referral delivery is not configured")
	}
	if err := s.txProvider.RunInTx(ctx, func(txCtx context.Context) error {
		if referrerID != "" {
			// Lock the existing recipient before creating any dependent records.
			if _, err := s.lockReferrer(txCtx, referrerID); errors.Is(err, ErrNotFound) {
				referrerID = ""
			} else if err != nil {
				return err
			}
		}
		if err := s.repository.Save(txCtx, value); err != nil {
			return err
		}
		if referrerID != "" {
			if err := s.referralDelivery(txCtx, referrerID, value); err != nil {
				return err
			}
		}
		if err := s.recordMemory(txCtx, value.ID, corecharacter.MemoryBirth, value.Name+"の冒険が始まった。"); err != nil {
			return err
		}
		if err := s.news.PublishNews(txCtx, "character", fmt.Sprintf("新しい冒険者「%s」さんが旅立ちました。", value.Name)); err != nil {
			return err
		}
		// Registration is a save even inside the account transaction (new_entry.cgi:204).
		return s.repository.RecordFirstSave(txCtx, value.ID)
	}); err != nil {
		return corecharacter.Character{}, err
	}

	return value, nil
}

func (s *Service) Get(ctx context.Context, id string) (corecharacter.Character, error) {
	return s.repository.FindByID(ctx, id)
}

func (s *Service) GetForPlayer(ctx context.Context, playerID string) (corecharacter.Character, error) {
	playerID = strings.TrimSpace(playerID)
	if playerID == "" {
		return corecharacter.Character{}, ErrInvalidPlayer
	}
	char, err := s.repository.FindByPlayerID(ctx, playerID)
	if err != nil {
		return corecharacter.Character{}, err
	}
	if char.PlayerID != playerID {
		return corecharacter.Character{}, ErrForbidden
	}
	return char, nil
}

// lockReferrer locks a passive referral recipient. The repository decides whether
// its actor-mutation guard applies; the referrer is never the initiating actor.
func (s *Service) lockReferrer(ctx context.Context, id string) (corecharacter.Character, error) {
	var (
		char corecharacter.Character
		err  error
	)
	if locker, ok := s.repository.(passiveRecipientLocker); ok {
		char, err = locker.LockCharacterRecipientByIDForUpdate(ctx, id)
	} else {
		char, err = s.findForUpdate(ctx, id)
	}
	if err != nil {
		return corecharacter.Character{}, err
	}
	if err := requireActivePlayer(ctx, s.players, char.PlayerID); err != nil {
		return corecharacter.Character{}, err
	}
	return char, nil
}

func (s *Service) findForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	if ext, ok := s.repository.(ExtendedRepository); ok {
		return ext.FindByIDForUpdate(ctx, id)
	}
	return s.repository.FindByID(ctx, id)
}

func mapEconomyError(err error) error {
	if errors.Is(err, economy.ErrCharacterNotFound) {
		return ErrNotFound
	}
	if errors.Is(err, economy.ErrInsufficientGold) {
		return ErrInsufficientGold
	}
	return err
}

// ChangeName renames a character at the Naming Hall for 500,000 G.
// Transaction: ExecuteTransaction
// Lock Order: characters(2) -> character_memories(8) -> news(8)
func (s *Service) ChangeName(ctx context.Context, characterID, newName string) (corecharacter.Character, error) {
	if s.txRunner == nil {
		return corecharacter.Character{}, economy.ErrNilDependency
	}
	validName, err := validation.ValidateCharacterRename(newName)
	if err != nil {
		return corecharacter.Character{}, ErrInvalidName
	}
	newName = validName

	txRes, err := s.txRunner.ExecuteTransaction(ctx, economy.TransactionRequest{
		CharacterID: characterID,
	}, func(tc *economy.TxContext) error {
		if tc.Character.Name == newName {
			return ErrSameName
		}

		// 1. Check funds (500,000 G)
		if tc.Character.Money < NameChangeCost {
			return ErrInsufficientGold
		}

		// 2. Check guild membership
		if s.guildChecker != nil {
			inGuild, err := s.guildChecker.IsInGuild(tc, characterID)
			if err != nil {
				return fmt.Errorf("check guild membership: %w", err)
			}
			if inGuild {
				return ErrInGuildDisallowed
			}
		}

		// Legacy lib/name_change.cgi checks exile involvement between guild and flea market.
		if s.exileChecker != nil {
			involved, err := s.exileChecker.IsInvolved(tc, characterID)
			if err != nil {
				return fmt.Errorf("check exile involvement: %w", err)
			}
			if involved {
				return ErrExileInvolvedDisallowed
			}
		}

		// 3. Check active flea market listings
		if s.fleaChecker != nil {
			hasListings, err := s.fleaChecker.HasActiveListings(tc, characterID)
			if err != nil {
				return fmt.Errorf("check flea market listings: %w", err)
			}
			if hasListings {
				return ErrActiveMarketDisallowed
			}
		}

		// 4. Check if new name is taken
		if ext, ok := s.repository.(ExtendedRepository); ok {
			existing, err := ext.FindByName(tc, newName)
			if err != nil && !errors.Is(err, ErrNotFound) {
				return err
			}
			if err == nil && existing.ID != "" && existing.ID != characterID {
				return ErrNameAlreadyTaken
			}
		}

		// 5. Deduct fee and update name
		oldName := tc.Character.Name
		if err := tc.Character.DeductMoney(NameChangeCost); err != nil {
			return ErrInsufficientGold
		}
		tc.Character.Name = newName

		if err := s.recordMemory(tc, characterID, corecharacter.MemoryNameChange, newName+"と名乗ることにした。"); err != nil {
			return err
		}
		if err := s.news.PublishNews(tc, "character", fmt.Sprintf("冒険者 %s が新しい名『%s』を授かりました", oldName, newName)); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return corecharacter.Character{}, mapEconomyError(err)
	}
	return txRes.Character, nil
}

// ChangeGender changes a character's gender/appearance at the Naming Hall for 10,000 G.
// Transaction: ExecuteTransaction
// Lock Order: characters(2) -> character_memories(8)
func (s *Service) ChangeGender(ctx context.Context, characterID string, newGender corecharacter.Gender) (corecharacter.Character, error) {
	if !newGender.Valid() {
		return corecharacter.Character{}, ErrInvalidGender
	}
	if s.txRunner == nil {
		return corecharacter.Character{}, economy.ErrNilDependency
	}

	txRes, err := s.txRunner.ExecuteTransaction(ctx, economy.TransactionRequest{
		CharacterID: characterID,
	}, func(tc *economy.TxContext) error {
		if tc.Character.Gender == newGender {
			return ErrSameGender
		}

		if tc.Character.Money < GenderChangeCost {
			return ErrInsufficientGold
		}

		if s.jobProvider != nil && tc.Character.JobID != "" {
			jobDef, err := s.jobProvider.FindByID(tc.Character.JobID)
			if err != nil && !errors.Is(err, corejob.ErrDefinitionNotFound) {
				return err
			}
			if err == nil && jobDef.RequiredGender != "" && jobDef.RequiredGender != newGender {
				return ErrGenderIncompatibleWithJob
			}
		}

		if err := tc.Character.DeductMoney(GenderChangeCost); err != nil {
			return ErrInsufficientGold
		}
		tc.Character.Gender = newGender

		if s.costume != nil {
			if err := s.costume.ResetCostume(tc, characterID); err != nil {
				return err
			}
		}

		content := "性別を男から女に変えた。"
		if newGender == corecharacter.GenderMale {
			content = "性別を女から男に変えた。"
		}
		return s.recordMemory(tc, characterID, corecharacter.MemoryGenderChange, content)
	})
	if err != nil {
		return corecharacter.Character{}, mapEconomyError(err)
	}
	return txRes.Character, nil
}
