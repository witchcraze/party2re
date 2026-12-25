package medal

import (
	"context"
	_ "embed"
	jsonv2 "encoding/json/v2"
	"errors"
	"strings"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/economy"
)

//go:embed medal_rewards.json
var defaultMedalRewardsData []byte

var (
	ErrNilDependency      = errors.New("medal dependency is nil")
	ErrInsufficientMedals = errors.New("insufficient small medals")
	ErrRewardNotFound     = errors.New("reward tier not found")
)

type Reward struct {
	Cost   int    `json:"cost"`
	ItemID string `json:"item_id"`
}

type DepotRepository interface {
	FindByCharacterIDForUpdate(ctx context.Context, characterID string) (depot.Depot, error)
	Save(ctx context.Context, dep depot.Depot) error
}

type Service struct {
	depots   DepotRepository
	txRunner economy.TransactionRunner
	rewards  []Reward
}

// NewService serves the embedded medal.cgi prize tiers.
func NewService(depots DepotRepository, txRunner economy.TransactionRunner) (*Service, error) {
	var rewards []Reward
	if err := jsonv2.Unmarshal(defaultMedalRewardsData, &rewards, jsonv2.RejectUnknownMembers(true)); err != nil {
		return nil, err
	}
	return NewServiceWithRewards(depots, txRunner, rewards)
}

func NewServiceWithRewards(depots DepotRepository, txRunner economy.TransactionRunner, rewards []Reward) (*Service, error) {
	if depots == nil || txRunner == nil {
		return nil, ErrNilDependency
	}
	return &Service{depots: depots, txRunner: txRunner, rewards: rewards}, nil
}

func (s *Service) GetRewards() []Reward {
	return s.rewards
}

// Claim exchanges small medals for a reward tier and delivers the prize to the character's depot.
// Transaction: ExecuteTransaction
// Lock Order: characters(2) -> character_depots(5)
func (s *Service) Claim(ctx context.Context, characterID string, itemID string) (corecharacter.Character, error) {
	if strings.TrimSpace(characterID) == "" {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	if itemID == "" {
		return corecharacter.Character{}, ErrRewardNotFound
	}

	var targetReward *Reward
	for _, r := range s.rewards {
		if r.ItemID == itemID {
			targetReward = &r
			break
		}
	}
	if targetReward == nil {
		return corecharacter.Character{}, ErrRewardNotFound
	}

	res, err := s.txRunner.ExecuteTransaction(ctx, economy.TransactionRequest{
		CharacterID: characterID,
		Cost:        economy.ResourceCost{SmallMedals: targetReward.Cost},
	}, func(tc *economy.TxContext) error {
		dep, err := depot.FindOrCreate(tc, s.depots, tc.Character)
		if err != nil {
			return err
		}

		inst, err := coreitem.NewInstance(targetReward.ItemID, 1)
		if err != nil {
			return err
		}
		dep.Deliver(inst)

		return s.depots.Save(tc, dep)
	})
	if err != nil {
		if errors.Is(err, economy.ErrInsufficientMedals) {
			return corecharacter.Character{}, ErrInsufficientMedals
		}
		if errors.Is(err, economy.ErrCharacterNotFound) || errors.Is(err, economy.ErrInvalidCharacterID) {
			return corecharacter.Character{}, corecharacter.ErrNotFound
		}
		return corecharacter.Character{}, err
	}

	return res.Character, nil
}
