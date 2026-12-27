package main

import (
	"context"
	"database/sql"
	"errors"
	"time"

	valkeygo "github.com/valkey-io/valkey-go"
	"github.com/witchcraze/party2re/internal/casino"
	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/costume"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/exile"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/home"
	"github.com/witchcraze/party2re/internal/inventory"
	"github.com/witchcraze/party2re/internal/logging"
	"github.com/witchcraze/party2re/internal/notification"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/ranking"
	"github.com/witchcraze/party2re/internal/ratelimit"
	"github.com/witchcraze/party2re/internal/scheduling"
)

type homeLetterAdapter struct {
	home *home.Service
}

func (a *homeLetterAdapter) SendLetter(ctx context.Context, senderID, recipientID, content string) error {
	_, err := a.home.SendLetter(ctx, senderID, recipientID, content)
	if errors.Is(err, home.ErrLetterThrottled) {
		return guild.ErrLetterThrottled
	}
	return err
}

type socServices struct {
	delivery     depot.Delivery
	guildRepo    *database.GuildRepository
	guild        *guild.Service
	ranking      *ranking.Service
	home         *home.Service
	notification *notification.Service
	sched        *scheduling.Service
	schedRepo    *scheduling.ValkeyRepository
	limiter      *ratelimit.ValkeyLimiter
	worker       *scheduling.Worker
	timer        timer.Service
	placeLog     *placelog.Log
	kickLog      placelog.KickLog
	placeMembers *placelog.Members
	actionWait   playercontext.ActionWaitImposer
	kickWait     time.Duration
	roomIdle     timer.RoomIdle
	battleSpeeds map[int]time.Duration
	casinoSpeeds map[casino.RoomSpeed]time.Duration
	exile        *exile.Service
	exileRepo    *database.ExileRepository
}

type exileCharacters struct {
	*database.CharacterRepository
	names activeCharacterNames
}

func (e exileCharacters) FindByName(ctx context.Context, name string) (corecharacter.Character, error) {
	return e.names.FindByName(ctx, name)
}

// presenceCounter feeds Home's sleep scaling from the public presence observation.
type presenceCounter struct{ presence *character.PresenceService }

func (c presenceCounter) GetOnlineCount(ctx context.Context) (int, error) {
	obs, err := c.presence.Observe(ctx)
	return obs.OnlineCount, err
}

func newSocServices(

	db *sql.DB,
	core *coreServices,
	econ *econServices,
	valkeyClient valkeygo.Client,
	logger logging.Logger,
) (*socServices, error) {
	guildRepo, err := database.NewGuildRepository(db)
	if err != nil {
		return nil, err
	}

	rankingRepo, err := database.NewRankingRepository(db,
		database.WithRankingCostumeReader(costume.NewValkeyCostumeRepository(valkeyClient)),
	)
	if err != nil {
		return nil, err
	}

	homeRepo, err := database.NewHomeRepository(db)
	if err != nil {
		return nil, err
	}

	notificationRepo, err := database.NewNotificationRepository(db)
	if err != nil {
		return nil, err
	}
	notificationService, err := notification.NewService(notificationRepo)
	if err != nil {
		return nil, err
	}

	txProvider := database.NewTransactionProvider(db)
	limiter := ratelimit.NewValkeyLimiter(valkeyClient)
	rankingCache := ranking.NewValkeySnapshotCache(valkeyClient)
	schedRepo := scheduling.NewValkeyRepository(valkeyClient)
	schedService := scheduling.NewService(schedRepo)
	rankingService, err := ranking.NewService(rankingRepo, ranking.WithSnapshotCache(rankingCache), ranking.WithTransactionProvider(txProvider))
	if err != nil {
		return nil, err
	}
	worker := scheduling.NewWorker(schedRepo, 5*time.Second, logger)

	timerService := timer.NewService(valkeyClient)

	invService, err := inventory.NewService(core.invRepo)
	if err != nil {
		return nil, err
	}
	homeService, err := home.NewService(
		homeRepo,
		core.charRepo,
		home.WithTimer(timerService),
		home.WithCharacterUpdater(core.charRepo),
		home.WithInventoryManager(invService),
		home.WithDepotManager(depot.Manager{Repository: econ.depotRepo}),
		home.WithItemCatalog(core.itemCatalog),
		home.WithEconomy(core.economy),
		home.WithTransactionProvider(core.txProvider),
		home.WithGuildPoints(guildRepo),
		home.WithOnlineCounter(presenceCounter{core.presence}),
		home.WithPlayerReader(core.playerRepo),
	)
	if err != nil {
		return nil, err
	}
	delivery := depot.Delivery{Depots: econ.depotRepo, Remittances: econ.depotRepo, Items: core.itemCatalog, Notifier: homeService}
	econ.depot.SetDeliveryNotifier(homeService)
	econ.gemStore.SetDeliveryNotifier(homeService)
	econ.fleamarket.SetPaymentHolder(fleaMarketDelivery{delivery})

	guildService, err := guild.NewService(
		guildRepo,
		guild.WithCharacterReader(core.charRepo),
		guild.WithLetterSender(&homeLetterAdapter{home: homeService}),
		guild.WithNewsPublisher(notificationService.PublishLine),
		guild.WithTransactionProvider(database.NewTransactionProvider(db)),
		guild.WithMemoryRecorder(core.memories.AppendMemory),
	)
	if err != nil {
		return nil, err
	}

	guildService.SetMutationCheck(normalWriter(core).check)

	exileRepo, err := database.NewExileRepository(db)
	if err != nil {
		return nil, err
	}
	exileChars := exileCharacters{
		CharacterRepository: core.charRepo,
		names:               activeCharacterNames{characters: core.charRepo, players: core.playerRepo},
	}
	exileService := exile.NewService(exileRepo, exileChars, timerService, database.NewTransactionProvider(db),
		notificationService.PublishLine)

	return &socServices{
		delivery:     delivery,
		exile:        exileService,
		exileRepo:    exileRepo,
		schedRepo:    schedRepo,
		guildRepo:    guildRepo,
		guild:        guildService,
		ranking:      rankingService,
		home:         homeService,
		notification: notificationService,
		sched:        schedService,
		limiter:      limiter,
		worker:       worker,
		timer:        timerService,
	}, nil
}
