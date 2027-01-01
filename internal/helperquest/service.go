// Package helperquest implements the helper quest service and repository interfaces.
package helperquest

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/core/random"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/economy"
)

type QuestRepository interface {
	Save(ctx context.Context, q Quest) error
	FindByIDForUpdate(ctx context.Context, id string) (Quest, error)
	List(ctx context.Context) ([]Quest, error)
	// ListExpired reads requests whose deadline is before now, without locking.
	ListExpired(ctx context.Context, now time.Time) ([]Quest, error)
	// LockBoard serializes the creation of a first request until the transaction ends.
	LockBoard(ctx context.Context) error
	// Delete removes a request that is being exchanged for a replacement.
	Delete(ctx context.Context, id string) error
}

type CharacterRepository interface {
	FindByID(ctx context.Context, id string) (corecharacter.Character, error)
	FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error)
	Update(ctx context.Context, c corecharacter.Character) error
}

type DepotRepository interface {
	FindByCharacterIDForUpdate(ctx context.Context, characterID string) (depot.Depot, error)
	Save(ctx context.Context, d depot.Depot) error
}

type FarmMonster struct {
	ID        string `json:"id"`
	MonsterID string `json:"monster_id"`
}

type FarmRepository interface {
	ListRanchMonsters(ctx context.Context, characterID string) ([]FarmMonster, error)
	Delete(ctx context.Context, id string) error
}

type GuildRepository interface {
	FindGuildIDByCharacterID(ctx context.Context, characterID string) (string, error)
	AddGuildPoints(ctx context.Context, guildID string, points int) error
}

type TransactionProvider interface {
	RunInTx(ctx context.Context, fn func(ctx context.Context) error) error
}

type Option func(*Service)

// WithMonsterLookup supplies native monster definitions for target validation and fallback.
func WithMonsterLookup(lookup func(string) (string, bool)) Option {
	return func(s *Service) { s.lookupMonster = lookup }
}

// WithDepotRepository sets the DepotRepository for storage sourcing and reward delivery.
func WithDepotRepository(repo DepotRepository) Option {
	return func(s *Service) {
		s.depotRepo = repo
	}
}

// WithFarmRepository sets the FarmRepository for ranch companion monster turn-ins.
func WithFarmRepository(repo FarmRepository) Option {
	return func(s *Service) {
		s.farmRepo = repo
	}
}

type CompletionResult struct {
	Character      *corecharacter.Character `json:"character,omitempty"`
	Depot          *depot.Depot             `json:"depot,omitempty"`
	CompletedQuest *Quest                   `json:"completed_quest,omitempty"`
	NewQuest       *Quest                   `json:"new_quest,omitempty"`
	// Renewed lists the expired requests exchanged for replacements.
	Renewed []Quest `json:"renewed"`
}

type Service struct {
	quests        QuestRepository
	characters    CharacterRepository
	depotRepo     DepotRepository
	farmRepo      FarmRepository
	guilds        GuildRepository
	txProvider    TransactionProvider
	randomSource  random.Source
	lookupMonster func(string) (string, bool)
}

// ErrMissingDependency rejects a service built without one of its dependencies.
var ErrMissingDependency = errors.New("helper quest dependency is missing")

func NewService(
	quests QuestRepository,
	characters CharacterRepository,
	guilds GuildRepository,
	txProvider TransactionProvider,
	opts ...Option,
) (*Service, error) {
	s := &Service{
		quests:       quests,
		characters:   characters,
		guilds:       guilds,
		txProvider:   txProvider,
		randomSource: random.Crypto(),
	}
	for _, opt := range opts {
		opt(s)
	}
	if s.quests == nil || s.characters == nil || s.guilds == nil || s.txProvider == nil || s.depotRepo == nil || s.farmRepo == nil || s.lookupMonster == nil {
		return nil, ErrMissingDependency
	}
	return s, nil
}

func (s *Service) SetRandomSource(r random.Source) { //lint:ignore production-deadcode deterministic random source seam for cross-package integration and wiring tests (cmd/party2, internal/database)
	s.randomSource = r
}

// ListQuests reads the board, including expired requests that callers can still complete.
func (s *Service) ListQuests(ctx context.Context, _ time.Time) ([]Quest, error) {
	return s.quests.List(ctx)
}

// EnsureQuest puts one request on an empty board, which the one-for-one exchange
// then keeps going. The original needed a file that its administrator supplied and
// that is lost, so how many requests it began with is unknown.
// Transaction: RunInTx
// Lock Order: helper_board_lock(0)
func (s *Service) EnsureQuest(ctx context.Context, now time.Time) error {
	if quests, err := s.quests.List(ctx); err != nil || len(quests) > 0 {
		return err
	}
	return s.txProvider.RunInTx(ctx, func(txCtx context.Context) error {
		if err := s.quests.LockBoard(txCtx); err != nil {
			return err
		}
		if quests, err := s.quests.List(txCtx); err != nil || len(quests) > 0 {
			return err
		}
		first, err := GenerateQuest(s.randomSource, now, s.lookupMonster)
		if err != nil {
			return err
		}
		return s.quests.Save(txCtx, first)
	})
}

// GetActiveHelperItemIDs returns the targets of all open requests.
func (s *Service) GetActiveHelperItemIDs(ctx context.Context, _ time.Time) ([]string, error) {
	quests, err := s.quests.List(ctx)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, q := range quests {
		ids = append(ids, q.TargetID)
	}
	return ids, nil
}

// ActiveItemNumbers returns the legacy item numbers of open item requests
// (system.cgi:1424–1438, get_helper_item(3)) for scavenging exclusion.
func (s *Service) ActiveItemNumbers(ctx context.Context) ([]int, error) {
	quests, err := s.quests.List(ctx)
	if err != nil {
		return nil, err
	}
	numbers := []int{}
	for _, q := range quests {
		if q.Kind != KindItem {
			continue
		}
		n, err := strconv.Atoi(strings.TrimPrefix(q.TargetID, "item-"))
		if err != nil {
			return nil, err
		}
		numbers = append(numbers, n)
	}
	return numbers, nil
}

// CompleteQuest completes the target regardless of its deadline and exchanges expired
// non-target requests atomically. An empty questID only exchanges expired requests.
// Failed turn-ins leave both the board and character assets unchanged.
// Transaction: RunInTx
// Lock Order: helper_quests(0, ascending IDs) -> characters(2) -> depot(5) -> guilds(7, guild quests)
func (s *Service) CompleteQuest(ctx context.Context, characterID, questID string, now time.Time) (CompletionResult, error) {
	var res CompletionResult
	err := s.txProvider.RunInTx(ctx, func(txCtx context.Context) error {
		candidates, err := s.quests.ListExpired(txCtx, now)
		if err != nil {
			return err
		}
		var ids []string
		for _, candidate := range candidates {
			ids = append(ids, candidate.ID)
		}
		if questID != "" {
			ids = append(ids, questID)
		}
		var target Quest
		var expired []Quest
		// Acquire every shared row before character assets; recheck stale candidates under lock.
		if err := economy.LockInOrder(txCtx, ids, func(txCtx context.Context, id string) error {
			q, err := s.quests.FindByIDForUpdate(txCtx, id)
			if id == questID {
				if err != nil {
					return err
				}
				target = q
				return nil
			}
			if errors.Is(err, ErrQuestNotFound) {
				return nil // exchanged concurrently
			}
			if err != nil {
				return err
			}
			if now.After(q.ExpiresAt) {
				expired = append(expired, q)
			}
			return nil
		}); err != nil {
			return err
		}
		if questID != "" {
			res, err = s.completeQuest(txCtx, characterID, target, now)
			if err != nil {
				return err
			}
		}
		for _, old := range expired {
			replacement, err := GenerateQuest(s.randomSource, now, s.lookupMonster)
			if err != nil {
				return err
			}
			if err := s.quests.Delete(txCtx, old.ID); err != nil {
				return err
			}
			if err := s.quests.Save(txCtx, replacement); err != nil {
				return err
			}
			res.Renewed = append(res.Renewed, old)
		}
		return nil
	})
	if err != nil {
		return CompletionResult{}, err
	}
	return res, nil
}

// completeQuest uses the target row and transaction already locked by CompleteQuest.
func (s *Service) completeQuest(ctx context.Context, characterID string, q Quest, now time.Time) (CompletionResult, error) {
	char, err := s.characters.FindByIDForUpdate(ctx, characterID)
	if err != nil {
		return CompletionResult{}, err
	}

	var guildID string
	if q.IsGuild {
		gID, err := s.guilds.FindGuildIDByCharacterID(ctx, characterID)
		if err != nil {
			return CompletionResult{}, err
		}
		if gID == "" {
			return CompletionResult{}, ErrGuildRequired
		}
		guildID = gID
	}

	dep, err := depot.FindOrCreate(ctx, s.depotRepo, char)
	if err != nil {
		return CompletionResult{}, err
	}

	if q.Kind == KindMonster {
		monsters, err := s.farmRepo.ListRanchMonsters(ctx, characterID)
		if err != nil {
			return CompletionResult{}, err
		}

		var matching []FarmMonster
		for _, m := range monsters {
			if m.MonsterID == q.TargetID {
				matching = append(matching, m)
			}
		}

		if len(matching) < q.RequiredCount {
			return CompletionResult{}, ErrInsufficientItems
		}

		for i := 0; i < q.RequiredCount; i++ {
			if err := s.farmRepo.Delete(ctx, matching[i].ID); err != nil {
				return CompletionResult{}, err
			}
		}
	} else {
		if dep.Quantity(q.TargetID) < q.RequiredCount {
			return CompletionResult{}, ErrInsufficientItems
		}

		type consumeTarget struct {
			id  string
			qty int
		}
		needed := q.RequiredCount
		var targets []consumeTarget
		for _, it := range dep.Items {
			if it.DefinitionID == q.TargetID && needed > 0 {
				qty := it.Quantity
				if qty > needed {
					qty = needed
				}
				targets = append(targets, consumeTarget{id: it.ID, qty: qty})
				needed -= qty
			}
		}

		for _, t := range targets {
			if _, err := dep.Consume(t.id, t.qty); err != nil {
				return CompletionResult{}, err
			}
		}
	}

	// Deliver reward directly to Depot
	if q.RewardItemID != "" {
		rewardInst, err := item.NewInstance(q.RewardItemID, 1)
		if err != nil {
			return CompletionResult{}, err
		}
		dep.Deliver(rewardInst)
	}

	if err := s.depotRepo.Save(ctx, dep); err != nil {
		return CompletionResult{}, err
	}

	// Update character
	char.HelpCount++

	// Award Guild Points if Guild Quest
	if q.IsGuild {
		if err := s.guilds.AddGuildPoints(ctx, guildID, 100); err != nil {
			return CompletionResult{}, err
		}
	}

	if err := s.characters.Update(ctx, char); err != nil {
		return CompletionResult{}, err
	}
	if err := s.quests.Delete(ctx, q.ID); err != nil {
		return CompletionResult{}, err
	}

	// Generate replacement quest
	newQ, err := GenerateQuest(s.randomSource, now, s.lookupMonster)
	if err != nil {
		return CompletionResult{}, err
	}
	if err := s.quests.Save(ctx, newQ); err != nil {
		return CompletionResult{}, err
	}
	return CompletionResult{
		Character:      &char,
		Depot:          &dep,
		CompletedQuest: &q,
		NewQuest:       &newQ,
	}, nil
}
