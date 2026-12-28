package monster

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/stagedata"
	"github.com/witchcraze/party2re/internal/validation"
)

var (
	ErrMonsterNotFound        = errors.New("monster not found")
	ErrBoxFull                = errors.New("monster box capacity reached")
	ErrHomeFull               = errors.New("home pet capacity reached")
	ErrDuplicatePetNameAtHome = errors.New("a pet with the same name already exists in home")
	ErrInvalidName            = errors.New("monster name contains invalid characters or whitespace")
	ErrNameTooLong            = errors.New("monster name exceeds maximum length of 8 characters")
	ErrCharacterNotFound      = errors.New("character not found")
	ErrInvalidLocation        = errors.New("invalid monster location")
	ErrForbidden              = errors.New("forbidden: monster belongs to another character")
)

// RecipientBoxFullError names the recipient of a refused gift, as legacy's reply does.
type RecipientBoxFullError struct{ Name string }

func (e RecipientBoxFullError) Error() string { return "recipient monster box is full: " + e.Name }

const (
	LocationBox            = "box"
	LocationHome           = "home"
	BaseBoxCapacity        = 50
	OverBoxCapacityPerTier = 50
	MaxMonsterNameLength   = 8
)

// MonsterInstance represents a captured/tamed monster stored in Monster Grandpa or living as a home pet.
type MonsterInstance struct {
	ID          string    `json:"id"`
	CharacterID string    `json:"character_id"`
	MonsterID   string    `json:"monster_id"`
	CustomName  string    `json:"custom_name"`
	Location    string    `json:"location"` // "box" or "home"
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// MonsterBoxSummary holds counts and monsters for UI/API consumption.
type MonsterBoxSummary struct {
	BoxCount     int `json:"box_count"`
	BoxCapacity  int `json:"box_capacity"`
	HomeCount    int `json:"home_count"`
	HomeCapacity int `json:"home_capacity"`
	// BoxMonsters can be brought home, renamed, sent or released; HomeMonsters,
	// companions included, can be deposited.
	BoxMonsters  []MonsterInstance `json:"box_monsters"`
	HomeMonsters []MonsterInstance `json:"home_monsters"`
}

// CharacterRepository defines character data access for Monster service.
type CharacterRepository interface {
	FindByID(ctx context.Context, id string) (corecharacter.Character, error)
	FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error)
}

// MonsterRepository defines storage operations for monster instances.
type MonsterRepository interface {
	ListByCharacterID(ctx context.Context, characterID string) ([]MonsterInstance, error)
	ListByCharacterIDAndLocation(ctx context.Context, characterID, location string) ([]MonsterInstance, error)
	FindByID(ctx context.Context, id string) (MonsterInstance, error)
	FindByIDForUpdate(ctx context.Context, id string) (MonsterInstance, error)
	Save(ctx context.Context, monster MonsterInstance) error
	SaveAtEnd(ctx context.Context, monster MonsterInstance) error
	Delete(ctx context.Context, id string) error
	CountByLocation(ctx context.Context, characterID, location string) (int, error)
}

// TransactionProvider executes functions within atomic database transactions.
type TransactionProvider interface {
	RunInTx(ctx context.Context, fn func(txCtx context.Context) error) error
}

type Service struct {
	mutationCheck func(context.Context, string) error
	characters    CharacterRepository
	names         placelog.CharacterNameLookup
	monsters      MonsterRepository
	companions    HomeCompanionStore
	species       stagedata.SpeciesCatalog
	txProvider    TransactionProvider
}

type Option func(*Service)

func WithTransactionProvider(tp TransactionProvider) Option {
	return func(s *Service) {
		s.txProvider = tp
	}
}

// WithCharacterNames supplies the lookup of characters addressed by gifts.
func WithCharacterNames(names placelog.CharacterNameLookup) Option {
	return func(s *Service) {
		s.names = names
	}
}

func WithHomeCompanionStore(store HomeCompanionStore) Option {
	return func(s *Service) {
		s.companions = store
	}
}

func WithSpeciesCatalog(catalog stagedata.SpeciesCatalog) Option {
	return func(s *Service) {
		s.species = catalog
	}
}

// ErrMissingDependency rejects a service built without one of its dependencies.
var ErrMissingDependency = errors.New("monster dependency is missing")

func NewService(characters CharacterRepository, monsters MonsterRepository, opts ...Option) (*Service, error) {
	s := &Service{
		characters: characters,
		monsters:   monsters,
	}
	for _, opt := range opts {
		opt(s)
	}
	if s.characters == nil || s.monsters == nil || s.txProvider == nil || s.names == nil || s.companions == nil {
		return nil, ErrMissingDependency
	}
	return s, nil
}

// BoxCapacityForCharacter computes the monster box capacity from the JobLevel threshold and the OverMonster tier.
func BoxCapacityForCharacter(char corecharacter.Character) int {
	base := BaseBoxCapacity
	if char.JobLevel >= 100 {
		base = 100
	}
	tier := char.OverMonster
	if tier < 0 {
		tier = 0
	}
	if tier > corecharacter.MaxLimitBreakTier {
		tier = corecharacter.MaxLimitBreakTier
	}
	return base + (tier * OverBoxCapacityPerTier)
}

// ValidateMonsterName ensures the custom pet name conforms to legacy restrictions (farm.cgi:273-286)
// with shared legacy text stripping, Unicode whitespace, and safety checks.
func ValidateMonsterName(name string) error {
	name = validation.StripLegacyText(name)
	if name == "" {
		return ErrInvalidName
	}
	if validation.ContainsWhitespace(name) || validation.CheckText(name) != nil ||
		strings.ContainsAny(name, validation.MarkupChars+validation.FullwidthAt) {
		return ErrInvalidName
	}
	if utf8.RuneCountInString(name) > MaxMonsterNameLength {
		return ErrNameTooLong
	}
	return nil
}

// ListBoxMonsters returns boxed monsters with historical capture IDs resolved
// through the configured species catalog.
func (s *Service) ListBoxMonsters(ctx context.Context, characterID string) ([]MonsterInstance, error) {
	monsters, err := s.monsters.ListByCharacterIDAndLocation(ctx, characterID, LocationBox)
	if err != nil {
		return nil, err
	}
	for i := range monsters {
		monsters[i].MonsterID = s.species.CanonicalID(monsters[i].MonsterID)
	}
	return monsters, nil
}

// GetSummary retrieves the box and home monsters with their counts.
func (s *Service) GetSummary(ctx context.Context, characterID string) (MonsterBoxSummary, error) {
	char, err := s.characters.FindByID(ctx, characterID)
	if err != nil {
		if errors.Is(err, corecharacter.ErrNotFound) {
			return MonsterBoxSummary{}, ErrCharacterNotFound
		}
		return MonsterBoxSummary{}, err
	}

	boxCount, err := s.monsters.CountByLocation(ctx, characterID, LocationBox)
	if err != nil {
		return MonsterBoxSummary{}, err
	}

	homeCount, err := s.monsters.CountByLocation(ctx, characterID, LocationHome)
	if err != nil {
		return MonsterBoxSummary{}, err
	}

	companions, err := s.companions.ListHomeCompanions(ctx, characterID)
	if err != nil {
		return MonsterBoxSummary{}, err
	}
	homeCount += len(companions)

	instances, err := s.monsters.ListByCharacterID(ctx, characterID)
	if err != nil {
		return MonsterBoxSummary{}, err
	}
	box, home := []MonsterInstance{}, []MonsterInstance{}
	for _, m := range instances {
		if m.Location == LocationBox {
			box = append(box, m)
		} else {
			home = append(home, m)
		}
	}
	for _, c := range companions {
		home = append(home, MonsterInstance{
			ID:          c.ID,
			CharacterID: c.CharacterID,
			MonsterID:   c.MonsterID,
			CustomName:  c.CustomName,
			Location:    LocationHome,
			CreatedAt:   c.CreatedAt,
			UpdatedAt:   c.CreatedAt,
		})
	}

	return MonsterBoxSummary{
		BoxCount:     boxCount,
		BoxCapacity:  BoxCapacityForCharacter(char),
		HomeCount:    homeCount,
		HomeCapacity: BoxCapacityForCharacter(char),
		BoxMonsters:  box,
		HomeMonsters: home,
	}, nil
}

// TameMonster delivers a combat capture reward into the character's box.
// It permits passive recipients; actor-owned box mutations check admission.
func (s *Service) TameMonster(ctx context.Context, characterID, monsterID, customName string) (MonsterInstance, error) {
	monsterID = strings.TrimSpace(monsterID)
	if monsterID == "" {
		return MonsterInstance{}, errors.New("monster_id cannot be empty")
	}

	customName = strings.Trim(customName, " ")
	if customName == "" {
		customName = monsterID
	}
	if utf8.RuneCountInString(customName) > 32 {
		return MonsterInstance{}, ErrNameTooLong
	}
	for _, r := range customName {
		// Server-owned encounter names can contain ordinary spaces.
		if r != ' ' && validation.IsWhitespace(r) {
			return MonsterInstance{}, ErrInvalidName
		}
	}

	var created MonsterInstance
	err := s.txProvider.RunInTx(ctx, func(txCtx context.Context) error {
		char, err := s.characters.FindByIDForUpdate(txCtx, characterID)
		if err != nil {
			if errors.Is(err, corecharacter.ErrNotFound) {
				return ErrCharacterNotFound
			}
			return err
		}

		boxCount, err := s.monsters.CountByLocation(txCtx, characterID, LocationBox)
		if err != nil {
			return err
		}

		if boxCount >= BoxCapacityForCharacter(char) {
			return ErrBoxFull
		}

		now := time.Now().UTC()
		created = MonsterInstance{
			ID:          id.New(),
			CharacterID: characterID,
			MonsterID:   monsterID,
			CustomName:  customName,
			Location:    LocationBox,
			CreatedAt:   now,
			UpdatedAt:   now,
		}

		return s.monsters.Save(txCtx, created)
	})

	if err != nil {
		return MonsterInstance{}, err
	}
	return created, nil
}

// Rename updates a boxed monster's custom nickname and returns its former name.
func (s *Service) Rename(ctx context.Context, characterID, instanceID, newName string) (MonsterInstance, string, error) {
	newName = validation.StripLegacyText(newName)
	if err := ValidateMonsterName(newName); err != nil {
		return MonsterInstance{}, "", err
	}

	var updated MonsterInstance
	var former string
	err := s.txProvider.RunInTx(ctx, func(txCtx context.Context) error {
		_, err := s.characters.FindByIDForUpdate(txCtx, characterID)
		if err != nil {
			if errors.Is(err, corecharacter.ErrNotFound) {
				return ErrCharacterNotFound
			}
			return err
		}
		if err := s.checkMutation(txCtx, characterID); err != nil {
			return err
		}

		inst, err := s.monsters.FindByIDForUpdate(txCtx, instanceID)
		if err != nil {
			return err
		}
		if inst.CharacterID != characterID {
			return ErrForbidden
		}
		if inst.Location != LocationBox {
			return ErrInvalidLocation
		}

		former = inst.CustomName
		inst.CustomName = newName
		inst.UpdatedAt = time.Now().UTC()
		if err := s.monsters.Save(txCtx, inst); err != nil {
			return err
		}
		updated = inst
		return nil
	})

	if err != nil {
		return MonsterInstance{}, "", err
	}
	return updated, former, nil
}

// SendMonster gifts a boxed monster and appends it to the named recipient's box
// order, including self gifts. It also returns the recipient's name.
func (s *Service) SendMonster(ctx context.Context, senderCharID, recipientName, instanceID string) (MonsterInstance, string, error) {
	senderCharID = strings.TrimSpace(senderCharID)
	if senderCharID == "" {
		return MonsterInstance{}, "", errors.New("sender ID cannot be empty")
	}
	recipient, err := placelog.ResolveRecipient(ctx, s.names, recipientName)
	if err != nil {
		return MonsterInstance{}, "", err
	}
	recipientCharID := recipient.ID
	var sent MonsterInstance
	err = s.txProvider.RunInTx(ctx, func(txCtx context.Context) error {
		// Acquire character locks in deterministic order
		firstID, secondID := id.Sort2(senderCharID, recipientCharID)

		senderChar, err := s.characters.FindByIDForUpdate(txCtx, firstID)
		if err != nil {
			if errors.Is(err, corecharacter.ErrNotFound) {
				if firstID != senderCharID {
					return placelog.RecipientNotFoundError{Name: recipient.Name}
				}
				return ErrCharacterNotFound
			}
			return err
		}

		if firstID != secondID {
			secondChar, err := s.characters.FindByIDForUpdate(txCtx, secondID)
			if err != nil {
				if errors.Is(err, corecharacter.ErrNotFound) {
					if secondID == recipientCharID {
						return placelog.RecipientNotFoundError{Name: recipient.Name}
					}
					return ErrCharacterNotFound
				}
				return err
			}
			// The locked rows hold the current names.
			if secondID == senderCharID {
				senderChar, recipient = secondChar, senderChar
			} else {
				recipient = secondChar
			}
		} else {
			recipient = senderChar
		}

		if err := s.checkMutation(txCtx, senderCharID); err != nil {
			return err
		}

		inst, err := s.monsters.FindByIDForUpdate(txCtx, instanceID)
		if err != nil {
			return err
		}
		if inst.CharacterID != senderCharID {
			return ErrForbidden
		}
		if inst.Location != LocationBox {
			return ErrInvalidLocation
		}

		recipientBoxCount, err := s.monsters.CountByLocation(txCtx, recipientCharID, LocationBox)
		if err != nil {
			return err
		}
		// The recipient's box is measured against the sender's limit, as in the original game.
		if recipientBoxCount >= BoxCapacityForCharacter(senderChar) {
			return RecipientBoxFullError{Name: recipient.Name}
		}

		// Self gifts also move the entry to the end of box order, matching legacy okuru.
		inst.CharacterID = recipientCharID
		inst.UpdatedAt = time.Now().UTC()
		if err := s.monsters.SaveAtEnd(txCtx, inst); err != nil {
			return err
		}
		sent = inst
		return nil
	})
	if err != nil {
		return MonsterInstance{}, "", err
	}
	return sent, recipient.Name, nil
}

// ReleaseMonster releases a boxed monster back into the wild and returns it.
func (s *Service) ReleaseMonster(ctx context.Context, characterID, instanceID string) (MonsterInstance, error) {
	var released MonsterInstance
	err := s.txProvider.RunInTx(ctx, func(txCtx context.Context) error {
		_, err := s.characters.FindByIDForUpdate(txCtx, characterID)
		if err != nil {
			if errors.Is(err, corecharacter.ErrNotFound) {
				return ErrCharacterNotFound
			}
			return err
		}
		if err := s.checkMutation(txCtx, characterID); err != nil {
			return err
		}

		inst, err := s.monsters.FindByIDForUpdate(txCtx, instanceID)
		if err != nil {
			return err
		}
		if inst.CharacterID != characterID {
			return ErrForbidden
		}
		if inst.Location != LocationBox {
			return ErrInvalidLocation
		}

		released = inst
		return s.monsters.Delete(txCtx, instanceID)
	})
	if err != nil {
		return MonsterInstance{}, err
	}
	return released, nil
}
