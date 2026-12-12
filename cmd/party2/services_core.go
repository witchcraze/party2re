package main

import (
	"context"
	"database/sql"
	"errors"
	"time"

	valkeygo "github.com/valkey-io/valkey-go"
	"github.com/witchcraze/party2re/internal/character"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	corejob "github.com/witchcraze/party2re/internal/core/job"
	coreskill "github.com/witchcraze/party2re/internal/core/skill"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/logging"
	"github.com/witchcraze/party2re/internal/notification"
	"github.com/witchcraze/party2re/internal/player"
	"github.com/witchcraze/party2re/internal/playercontext"
)

type coreServices struct {
	normalGuard        func(context.Context, string) error
	txProvider         database.TransactionProvider
	charRepo           *database.CharacterRepository
	memories           *database.CharacterMemoryRepository
	invRepo            *database.InventoryRepository
	charJobRepo        *database.CharacterJobRepository
	playerRepo         *database.PlayerRepository
	playerAPITokenRepo *database.PlayerAPITokenRepository
	sessionRepo        player.SessionRepository
	dbMaintRepo        *database.MaintenanceRepository
	itemCatalog        *coreitem.Catalog
	jobCatalog         *corejob.Catalog
	skillCatalog       *coreskill.Catalog
	charService        *character.Service
	presence           *character.PresenceService
	activity           *character.ActivityService
	playerService      *player.Service
	economy            *economy.Service
	navigation         *playercontext.ValkeyNavigationRepository
}

func newCoreServices(db *sql.DB, valkeyClient valkeygo.Client) (*coreServices, error) {
	playerRepo, err := database.NewPlayerRepository(db)
	if err != nil {
		return nil, err
	}
	playerAPITokenRepo, err := database.NewPlayerAPITokenRepository(db)
	if err != nil {
		return nil, err
	}
	sessionRepo := player.NewValkeySessionRepository(valkeyClient)
	dbMaintRepo, err := database.NewMaintenanceRepository(db)
	if err != nil {
		return nil, err
	}

	charRepo, err := database.NewCharacterRepository(db)
	if err != nil {
		return nil, err
	}
	memories, err := database.NewCharacterMemoryRepository(db)
	if err != nil {
		return nil, err
	}
	txProvider := database.NewTransactionProvider(db)
	presenceRepo, err := database.NewPresenceRepository(db)
	if err != nil {
		return nil, err
	}
	presence, err := character.NewPresenceService(presenceRepo, txProvider, nil)
	if err != nil {
		return nil, err
	}
	activityRepo, err := database.NewActivityRepository(db)
	if err != nil {
		return nil, err
	}
	activity, err := character.NewActivityService(activityRepo, txProvider, nil)
	if err != nil {
		return nil, err
	}

	invRepo, err := database.NewInventoryRepository(db)
	if err != nil {
		return nil, err
	}
	charJobRepo, err := database.NewCharacterJobRepository(db)
	if err != nil {
		return nil, err
	}

	itemCatalog, err := coreitem.InitialCatalog()
	if err != nil {
		return nil, err
	}
	jobCatalog, err := corejob.InitialCatalog()
	if err != nil {
		return nil, err
	}

	economyService, err := economy.NewService(charRepo, invRepo, economy.WithTransactionProvider(txProvider))
	if err != nil {
		return nil, err
	}

	return &coreServices{
		navigation:         playercontext.NewValkeyNavigationRepository(valkeyClient),
		txProvider:         txProvider,
		presence:           presence,
		activity:           activity,
		charRepo:           charRepo,
		memories:           memories,
		invRepo:            invRepo,
		charJobRepo:        charJobRepo,
		playerRepo:         playerRepo,
		playerAPITokenRepo: playerAPITokenRepo,
		sessionRepo:        sessionRepo,
		dbMaintRepo:        dbMaintRepo,
		itemCatalog:        itemCatalog,
		jobCatalog:         jobCatalog,
		skillCatalog:       coreskill.InitialCatalog(),
		economy:            economyService,
	}, nil
}

func (c *coreServices) initPlayerAndChar(
	guildRepo *database.GuildRepository,
	guildService *guild.Service,
	fleamarketRepo *database.FleaMarketRepository,
	notificationService *notification.Service,
	exileChecker character.ExileChecker,
	referralDelivery character.ReferralDelivery,
	images character.ImageUnlockReader,
	maxPlayers int,
	logger logging.Logger,
) error {
	var charOpts []character.Option
	charOpts = append(charOpts,
		character.WithTransactionProvider(c.txProvider),
		character.WithReferralDelivery(referralDelivery),
		character.WithMemoryRepository(c.memories),
		character.WithNewsPublisher(character.NewsPublisherFunc(func(ctx context.Context, cat, title, content, author string, pubAt time.Time) error {
			_, err := notificationService.PublishNews(ctx, cat, title, content, author, pubAt)
			return err
		})),
		character.WithGuildChecker(guildMembership(guildRepo.GetGuildByCharacter)),
		character.WithFleaMarketChecker(character.FleaMarketCheckerFunc(func(ctx context.Context, characterID string) (bool, error) {
			count, err := fleamarketRepo.CountActiveListingsBySeller(ctx, characterID)
			if err != nil {
				return false, err
			}
			return count > 0, nil
		})),
		character.WithJobDefinitionProvider(c.jobCatalog),
		character.WithExileChecker(exileChecker),
		character.WithImageUnlocks(images),
	)

	if guildService != nil {
		charOpts = append(charOpts, character.WithCleanupHook(character.CleanupHookFunc(guildService.RemoveFromGuilds)))
	}

	charService, err := character.NewService(
		normalWriter(c),
		charOpts...,
	)
	if err != nil {
		return err
	}

	var playerOpts []player.Option
	playerOpts = append(playerOpts,
		player.WithCharacterService(charService),
		player.WithAPITokenRepository(c.playerAPITokenRepo),
		player.WithTransactionProvider(c.txProvider),
		player.WithLogger(logger),
		player.WithMaxPlayers(maxPlayers),
	)

	if guildService != nil {
		playerOpts = append(playerOpts, player.WithGuildCleaner(guildService))
	}

	playerService, err := player.NewService(
		c.playerRepo,
		c.sessionRepo,
		playerOpts...,
	)
	if err != nil {
		return err
	}

	c.charService = charService
	c.playerService = playerService
	return nil
}

// guildMembership reports active guild membership; only guild.ErrCharacterNotInGuild means "not a member".
func guildMembership(lookup func(context.Context, string) (guild.Guild, guild.Member, error)) character.GuildMembershipCheckerFunc {
	return func(ctx context.Context, characterID string) (bool, error) {
		_, _, err := lookup(ctx, characterID)
		if errors.Is(err, guild.ErrCharacterNotInGuild) {
			return false, nil
		}
		return err == nil, err
	}
}

// imageUnlocks reads the adventure record unlocks that gate own-Home いめーじ.
type imageUnlocks struct{ records *database.AdventureRepository }

func (u imageUnlocks) ImageUnlocks(ctx context.Context, characterID string) (character.ImageUnlocks, error) {
	unlocks, err := u.records.GetRecordUnlocks(ctx, characterID)
	return character.ImageUnlocks{Image: unlocks.Image, Avatar: unlocks.Avatar}, err
}
