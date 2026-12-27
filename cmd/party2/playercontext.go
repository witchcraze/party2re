package main

import (
	"context"
	"errors"

	"github.com/witchcraze/party2re/internal/alchemy"
	"github.com/witchcraze/party2re/internal/blackmarket"
	"github.com/witchcraze/party2re/internal/casino"
	"github.com/witchcraze/party2re/internal/god"
	"github.com/witchcraze/party2re/internal/home"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/secretshop"
	"github.com/witchcraze/party2re/internal/shop"
	"github.com/witchcraze/party2re/internal/town"
)

func newPlayerContext(core *coreServices, soc *socServices, econ *econServices, cmbt *cmbtServices, misc *miscServices, options ...func(*playercontext.Service)) *playercontext.Service {
	towns := town.AllTowns()
	townIDs := make([]string, len(towns))
	for i, t := range towns {
		townIDs[i] = t.ID
	}
	kinds := shop.AllShopTypes()
	shopTypes := make([]string, len(kinds))
	for i, kind := range kinds {
		shopTypes[i] = string(kind)
	}
	scenes := playercontext.DefaultScenes(playercontext.SceneProviders{
		BlackMarketEligible:   blackmarket.CheckEligibility,
		GodHeavenEligible:     god.CanEnterHeaven,
		GodUnderworldEligible: god.CanEnterUnderworld,
		SecretShopEligible:    secretshop.CheckEligibility,
		SecretShopAvailable:   misc.secretshop.HasItem,
		HomeAvailable:         soc.home.HasHome,
		HomeOwned:             home.OwnsHome,
		HomeImageCanEnter:     core.charService.CanEditImage,
		GuildAvailable:        soc.guild.HasGuild,
		GuildCanEnter:         soc.guild.IsMember,
		PartyAvailable:        cmbt.party.HasParty,
		SpectateRooms:         cmbt.spectatedRooms(),
		CasinoAvailable:       misc.casino.HasRoom,
		TownIDs:               townIDs,
		StoreAvailable:        econ.store.HasStoreInTown,
		StoreOwned:            econ.store.OwnsStore,
		ShopTypes:             shopTypes,
		ShopAvailable: func(ctx context.Context, shopType, actorID, itemID string) (bool, error) {
			return econ.shop.HasItem(ctx, shop.ShopType(shopType), actorID, itemID)
		},
	})
	activities := newContextActivities(cmbt, misc)
	base := []func(*playercontext.Service){
		playercontext.WithNavigation(core.navigation, scenes...),
		playercontext.WithCharacterNames(core.characterNames()),
		playercontext.WithGodVisitForfeit(misc.god.ForfeitVisit),
		playercontext.WithEntryEffects(playercontext.EntryEffects{
			ClaimAlchemy: func(ctx context.Context, characterID string) (any, error) {
				claim, err := econ.alchemy.Claim(ctx, characterID)
				if errors.Is(err, alchemy.ErrNoActiveSynthesis) || errors.Is(err, alchemy.ErrSynthesisNotReady) {
					return nil, nil
				}
				if err != nil {
					return nil, err
				}
				return claim, nil
			},
			OpenOwnRecord: func(ctx context.Context, playerID, characterID string) (any, error) {
				record, err := cmbt.record.OpenOwnRecord(ctx, playerID, characterID)
				if err != nil {
					return nil, err
				}
				return record, nil
			},
			Log: soc.placeLog,
		}),
		playercontext.WithPlaceDeparture(soc.placeMembers.Leave),
		playercontext.WithDepartureRecovery(
			playercontext.DepartureRecovery{
				Recover: misc.casino.RecoverCharacterDeparture,
				Unfinished: func(_ context.Context, _ string, queryErr error) (bool, error) {
					return errors.Is(queryErr, casino.ErrDepartureRecovery), nil
				},
			},
			playercontext.DepartureRecovery{
				Recover: cmbt.pvp.RecoverCharacterDeparture,
				Unfinished: func(ctx context.Context, characterID string, queryErr error) (bool, error) {
					if queryErr != nil {
						return false, nil
					}
					return cmbt.pvp.HasPendingKickWait(ctx, characterID)
				},
			},
		),
		playercontext.WithRunObserver(activities.ObserveRun),
		playercontext.WithActivities(activities.ReadOther),
		playercontext.WithPublicActivities(activities.PublicActivity),
	}
	if soc.home != nil {
		base = append(base, playercontext.WithSleepStatus(func(ctx context.Context, characterID string) (playercontext.SleepStatus, error) {
			status, err := soc.home.GetSleepStatus(ctx, characterID)
			if err != nil {
				return playercontext.SleepStatus{}, err
			}
			return playercontext.SleepStatus{
				Sleeping:         status.Sleeping,
				CanWake:          status.CanWake,
				RemainingSeconds: status.RemainingSeconds,
			}, nil
		}))
	}
	pc := playercontext.NewService(core.charRepo, soc.schedRepo, contextSleepReader{TimerReader: soc.timer, home: soc.home}, append(base, options...)...)
	if soc.guild != nil {
		soc.guild.SetFounderMover(func(ctx context.Context, playerID, characterID string) error {
			_, err := pc.Enter(ctx, playerID, characterID, "guild")
			return err
		})
	}
	return pc
}
