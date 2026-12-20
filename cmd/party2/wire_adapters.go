package main

import (
	"context"
	"errors"

	"github.com/witchcraze/party2re/internal/battle"
	"github.com/witchcraze/party2re/internal/boss"
	"github.com/witchcraze/party2re/internal/collection"
	"github.com/witchcraze/party2re/internal/contest"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/home"
	"github.com/witchcraze/party2re/internal/monster"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/tavern"
)

type victoryPlaza interface {
	RecordVictoryCrowd(context.Context) error
}

func buildVictoryBanquetHook(plaza victoryPlaza) boss.VictoryBanquetHook {
	return func(ctx context.Context) error {
		// An inner RunInTx may have joined an outer transaction that can still roll back.
		if database.TxFromContext(ctx) != nil {
			return errors.New("victory banquet requires a committed settlement")
		}
		return plaza.RecordVictoryCrowd(ctx)
	}
}

type partyTavernSettler interface {
	ResetFullness(ctx context.Context, characterID string) error
	SettleDelivery(ctx context.Context, characterID string) (*tavern.DeliveryOutcome, error)
}

type partyTavernExitAdapter struct {
	tavern partyTavernSettler
}

func (a partyTavernExitAdapter) ResetFullness(ctx context.Context, characterID string) error {
	return a.tavern.ResetFullness(ctx, characterID)
}

func (a partyTavernExitAdapter) SettleDelivery(ctx context.Context, characterID string) (*party.DeliveryOutcome, error) {
	res, err := a.tavern.SettleDelivery(ctx, characterID)
	if err != nil || res == nil {
		return nil, err
	}
	return &party.DeliveryOutcome{ItemName: res.ItemName, Paid: res.Paid}, nil
}

// buildRoomExitHook translates Tavern's exit settlement into a room feature's outcome type.
func buildRoomExitHook[T any](settle func(context.Context, string) (*tavern.DeliveryOutcome, error), outcome func(itemName string, paid bool) *T) func(context.Context, string) (*T, error) {
	return func(ctx context.Context, characterID string) (*T, error) {
		res, err := settle(ctx, characterID)
		if err != nil || res == nil {
			return nil, err
		}
		return outcome(res.ItemName, res.Paid), nil
	}
}

type contestGuildAdapter struct {
	guild *guild.Service
}

func (a contestGuildAdapter) GuildOf(ctx context.Context, characterID string) (contest.GuildRef, bool, error) {
	if a.guild == nil {
		return contest.GuildRef{}, false, nil
	}
	g, _, err := a.guild.GetByCharacter(ctx, characterID)
	if err != nil {
		if errors.Is(err, guild.ErrCharacterNotInGuild) {
			return contest.GuildRef{}, false, nil
		}
		return contest.GuildRef{}, false, err
	}
	return contest.GuildRef{
		ID:   g.ID,
		Name: g.Name,
	}, true, nil
}

func (a contestGuildAdapter) AddPoints(ctx context.Context, guildID string, points int64) error {
	if a.guild == nil {
		return nil
	}
	return a.guild.AddPoints(ctx, guildID, points)
}

type battleMonsterDefeatAdapter struct {
	svc *collection.Service
}

func (a battleMonsterDefeatAdapter) RecordMonsterDefeat(ctx context.Context, characterID string, record battle.DefeatedMonsterRecord) error {
	if a.svc == nil {
		return nil
	}
	return a.svc.RecordMonsterDefeat(ctx, characterID, collection.DefeatedMonsterRecord{
		MonsterID:        record.MonsterID,
		SpeciesID:        record.SpeciesID,
		MonsterName:      record.MonsterName,
		Habitat:          record.Habitat,
		Icon:             record.Icon,
		Strong:           record.Strong,
		HP:               record.HP,
		MP:               record.MP,
		Attack:           record.Attack,
		Defense:          record.Defense,
		Agility:          record.Agility,
		ExperienceReward: record.ExperienceReward,
		GoldReward:       record.GoldReward,
	})
}

type homePetAdapter struct {
	monsters *monster.Service
}

func (a *homePetAdapter) ListHomePets(ctx context.Context, characterID string) ([]home.HomePet, error) {
	monsters, err := a.monsters.ListHomeMonsters(ctx, characterID)
	if err != nil {
		return nil, err
	}
	res := make([]home.HomePet, len(monsters))
	for i, m := range monsters {
		res[i] = home.HomePet{
			ID:         m.ID,
			CustomName: m.CustomName,
			MonsterID:  m.MonsterID,
		}
	}
	return res, nil
}
