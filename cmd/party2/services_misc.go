package main

import (
	"context"
	"database/sql"
	"errors"
	"time"

	valkeygo "github.com/valkey-io/valkey-go"
	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/altar"
	"github.com/witchcraze/party2re/internal/blackmarket"
	"github.com/witchcraze/party2re/internal/boss"
	"github.com/witchcraze/party2re/internal/casino"
	"github.com/witchcraze/party2re/internal/chapel"
	"github.com/witchcraze/party2re/internal/collection"
	"github.com/witchcraze/party2re/internal/contest"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/eventplaza"
	"github.com/witchcraze/party2re/internal/god"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/helperquest"
	"github.com/witchcraze/party2re/internal/job"
	"github.com/witchcraze/party2re/internal/lottery"
	"github.com/witchcraze/party2re/internal/maintenance"
	"github.com/witchcraze/party2re/internal/medal"
	"github.com/witchcraze/party2re/internal/monster"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/rescue"
	"github.com/witchcraze/party2re/internal/secretshop"
	"github.com/witchcraze/party2re/internal/stagedata"
	"github.com/witchcraze/party2re/internal/tavern"
	"github.com/witchcraze/party2re/internal/wishingwell"
)

type miscServices struct {
	medal          *medal.Service
	eventplaza     *eventplaza.Service
	secretshop     *secretshop.Service
	rescue         *rescue.Service
	helper         *helperquest.Service
	job            *job.Service
	chapel         *chapel.Service
	collection     *collection.Service
	lottery        *lottery.Service
	tavern         *tavern.Service
	blackmarket    *blackmarket.Service
	casino         *casino.Service
	god            *god.Service
	monster        *monster.Service
	monsterRepo    *database.MonsterRepository
	homeMemberRepo *database.HomeMemberRepository
	contest        *contest.Service
	altar          *altar.Service
	wishingwell    *wishingwell.Service
	maint          *maintenance.Service
}

func newMiscServices(
	db *sql.DB,
	core *coreServices,
	soc *socServices,
	econ *econServices,
	valkeyClient valkeygo.Client,
) (*miscServices, error) {
	medalService, err := medal.NewService(core.charRepo, econ.depotRepo, core.txProvider)
	if err != nil {
		return nil, err
	}

	var plazaOpts []eventplaza.Option
	if core.txProvider != nil {
		plazaOpts = append(plazaOpts, eventplaza.WithTransactionProvider(core.txProvider))
	}
	if econ.depotRepo != nil {
		plazaOpts = append(plazaOpts, eventplaza.WithDepotRepository(econ.depotRepo))
	}
	if core.itemCatalog != nil {
		plazaOpts = append(plazaOpts, eventplaza.WithItemDefinitionProvider(core.itemCatalog))
	}
	eventplazaService, err := eventplaza.NewService(
		eventplaza.NewValkeyPresenceTracker(valkeyClient),
		func(ctx context.Context) (int, error) {
			return soc.placeMembers.Count(ctx, placelog.Place{Kind: placelog.KindFacility, ID: "eventplaza"})
		},
		normalWriter(core),
		core.invRepo,
		plazaOpts...,
	)
	if err != nil {
		return nil, err
	}

	rescueRepo, err := database.NewRescueRepository(db)
	if err != nil {
		return nil, err
	}
	var actionCleaner rescue.ActionCleaner
	if soc.sched != nil {
		actionCleaner = soc.sched
	}
	rescueService := rescue.NewService(rescueRepo, core.charRepo, actionCleaner, soc.timer, core.txProvider)

	monsterRepo, err := database.NewMonsterRepository(db)
	if err != nil {
		return nil, err
	}
	homeMemberRepo, err := database.NewHomeMemberRepository(db)
	if err != nil {
		return nil, err
	}
	monsterService := monster.NewService(
		core.charRepo,
		monsterRepo,
		monster.WithTransactionProvider(core.txProvider),
		monster.WithHomeCompanionStore(homeMemberRepo),
	)

	helperRepo, err := database.NewHelperRepository(db)
	if err != nil {
		return nil, err
	}
	var helperGuild helperquest.GuildRepository
	if soc != nil && soc.guild != nil {
		helperGuild = &helperGuildAdapter{guild: soc.guild}
	}
	species, err := loadSpeciesCatalog()
	if err != nil {
		return nil, err
	}
	helperService := helperquest.NewService(
		helperRepo,
		normalWriter(core),
		helperGuild,
		core.txProvider,
		helperquest.WithDepotRepository(econ.depotRepo),
		helperquest.WithFarmRepository(&helperFarmAdapter{repo: monsterRepo, species: species}),
		helperquest.WithMonsterLookup(species.Name),
	)

	secretshopCatalog, err := secretshop.LoadDefaultCatalog()
	if err != nil {
		return nil, err
	}
	secretshopService, err := secretshop.NewService(
		normalWriter(core),
		core.invRepo,
		secretshopCatalog,
		secretshop.WithTransactionProvider(core.txProvider),
		secretshop.WithDepotRepository(econ.depotRepo),
		secretshop.WithItemDefinitionProvider(core.itemCatalog),
		secretshop.WithHelperFilter(secretShopHelperAdapter{helper: helperService}),
	)
	if err != nil {
		return nil, err
	}

	futureMemoryRepo, err := database.NewFutureMemoryRepository(db)
	if err != nil {
		return nil, err
	}
	jobService, err := job.NewService(
		core.charJobRepo,
		job.WithCatalog(core.jobCatalog),
		job.WithCharacterRepository(normalWriter(core)),
		job.WithInventoryRepository(core.invRepo),
		job.WithEquipmentRepository(econ.equipRepo),
		job.WithEconomy(core.economy),
		job.WithFutureMemoryRepository(futureMemoryRepo),
		job.WithGuildPointAwarder(soc.guild),
		job.WithMemoryRecorder(core.memories.AppendMemory),
		job.WithNewsPublisher(job.NewsPublisherFunc(func(ctx context.Context, cat, title, content, author string, pubAt time.Time) error {
			if soc.notification != nil {
				_, err := soc.notification.PublishNews(ctx, cat, title, content, author, pubAt)
				return err
			}
			return nil
		})),
	)
	if err != nil {
		return nil, err
	}

	chapelRepo, err := database.NewChapelRepository(db)
	if err != nil {
		return nil, err
	}
	chapelService, err := chapel.NewService(chapelRepo)
	if err != nil {
		return nil, err
	}

	collectionRepo, err := database.NewCollectionRepository(db)
	if err != nil {
		return nil, err
	}
	colOpts := []collection.Option{collection.WithMemoryRecorder(core.memories.AppendMemory)}
	if core.itemCatalog != nil {
		colOpts = append(colOpts, collection.WithItemDefinitionProvider(core.itemCatalog))
	}
	if core.charRepo != nil {
		colOpts = append(colOpts, collection.WithCharacterRepository(core.charRepo))
	}
	if soc.notification != nil {
		colOpts = append(colOpts, collection.WithNewsPublisher(collection.NewsPublisherFunc(func(ctx context.Context, cat, title, content, author string, pubAt time.Time) error {
			_, err := soc.notification.PublishNews(ctx, cat, title, content, author, pubAt)
			return err
		})))
	}
	collectionService, err := collection.NewService(collectionRepo, collection.DefaultTotalMonsters, collection.DefaultTotalItems, colOpts...)
	if err != nil {
		return nil, err
	}

	lotteryRepo, err := database.NewLotteryRepository(db)
	if err != nil {
		return nil, err
	}
	lotteryRepo.SetTicketPurchaseCheck(normalWriter(core).check)
	var lotOpts []lottery.Option
	if core.charRepo != nil {
		lotOpts = append(lotOpts, lottery.WithCharacterRepository(normalWriter(core)))
	}
	if econ.depotRepo != nil {
		lotOpts = append(lotOpts, lottery.WithDepotRepository(econ.depotRepo))
	}
	if core.itemCatalog != nil {
		lotOpts = append(lotOpts, lottery.WithItemDefinitionProvider(core.itemCatalog))
	}
	if core.invRepo != nil {
		lotOpts = append(lotOpts, lottery.WithInventoryRepository(core.invRepo))
	}
	if core.txProvider != nil {
		lotOpts = append(lotOpts, lottery.WithTransactionProvider(core.txProvider))
	}
	if soc.home != nil {
		lotOpts = append(lotOpts, lottery.WithDeliveryNotifier(soc.home))
	}
	lotteryService, err := lottery.NewService(lotteryRepo, lotOpts...)
	if err != nil {
		return nil, err
	}

	tavernCatalog, err := tavern.LoadDefaultCatalog()
	if err != nil {
		return nil, err
	}
	tavernRepo, err := database.NewTavernRepository(db)
	if err != nil {
		return nil, err
	}
	tavernService, err := tavern.NewService(
		tavernCatalog,
		tavernRepo,
		normalWriter(core),
		core.txProvider,
		tavern.WithLotteryRepository(lotteryRepo),
		tavern.WithGuildPointAwarder(soc.guild),
	)
	if err != nil {
		return nil, err
	}

	blackmarketCatalog, err := blackmarket.LoadDefaultCatalog()
	if err != nil {
		return nil, err
	}
	blackmarketRepo, err := database.NewBlackMarketRepository(db)
	if err != nil {
		return nil, err
	}
	blackmarketService, err := blackmarket.NewService(
		normalWriter(core),
		core.invRepo,
		blackmarketRepo,
		blackmarketCatalog,
		blackmarket.WithDepotRepository(econ.depotRepo),
		blackmarket.WithEquipmentRepository(econ.equipRepo),
		blackmarket.WithItemDefinitionProvider(core.itemCatalog),
		blackmarket.WithTransactionProvider(core.txProvider),
	)
	if err != nil {
		return nil, err
	}

	casinoRepo, err := database.NewCasinoRepository(db)
	if err != nil {
		return nil, err
	}
	casinoRoomRepo, err := casino.NewValkeyRoomRepository(valkeyClient, casino.WithValkeyCharacterRepository(core.charRepo))
	if err != nil {
		return nil, err
	}
	casinoService, err := casino.NewService(
		casinoRepo,
		casino.WithDepartureRepository(casinoRepo),
		casino.WithActionWait(soc.actionWait),
		casino.WithTransactionProvider(core.txProvider),
		casino.WithEconomy(core.economy),
		casino.WithDepotRepository(econ.depotRepo),
		casino.WithCharacterRepository(core.charRepo),
		casino.WithRoomRepository(casinoRoomRepo),
		casino.WithActivityReader(core.activity),
		casino.WithIdleRoomSleep(func(ctx context.Context, characterID string, until time.Time) error {
			return soc.timer.ExtendLockUntil(ctx, timer.CategorySleep, characterID, until)
		}),
		casino.WithBlessingProvider(casino.BlessingProviderFunc(func(ctx context.Context, characterID string) (bool, error) {
			b, err := chapelRepo.GetBlessing(ctx, characterID)
			if err != nil {
				return false, err
			}
			return b.ActiveBlessing == chapel.BlessingCasino, nil
		})),
	)
	if err != nil {
		return nil, err
	}

	godService, err := god.NewService(
		normalWriter(core),
		god.WithDepotRepository(econ.depotRepo),
		god.WithInventoryRepository(core.invRepo),
		god.WithTransactionProvider(core.txProvider),
		god.WithCasinoRepository(casinoRepo),
		god.WithLotteryRepository(lotteryRepo),
		god.WithGuildRepository(soc.guild),
		god.WithHomeMemberRepository(homeMemberRepo),
		god.WithProfileRepository(homeMemberRepo),
		god.WithHomeRepository(homeMemberRepo),
		god.WithJobChanger(jobService),
		god.WithMemoryRecorder(core.memories.AppendMemory),
	)
	if err != nil {
		return nil, err
	}

	contestRepo, err := database.NewContestRepository(db)
	if err != nil {
		return nil, err
	}
	contestOpts := []contest.Option{
		contest.WithTransactionProvider(core.txProvider),
		contest.WithGuildService(contestGuildAdapter{guild: soc.guild}),
		contest.WithMemoryRecorder(core.memories.AppendMemory),
		contest.WithPrizeDelivery(contestPrizeDelivery{econ.depotRepo, econ.depotRepo, soc.home, core.itemCatalog}),
		contest.WithNewsPublisher(contest.NewsPublisherFunc(func(ctx context.Context, cat, title, content, author string, pubAt time.Time) error {
			_, err := soc.notification.PublishNews(ctx, cat, title, content, author, pubAt)
			return err
		})),
	}
	if soc.sched != nil {
		contestOpts = append(contestOpts, contest.WithServiceScheduler(soc.sched))
	}
	contestService, err := contest.NewService(
		core.charRepo,
		contestRepo,
		contestOpts...,
	)
	if err != nil {
		return nil, err
	}

	valkeyMaintRepo := maintenance.NewValkeyRepository(valkeyClient, maintenance.WithFallback(core.dbMaintRepo))
	maintService, err := maintenance.NewService(valkeyMaintRepo)
	if err != nil {
		return nil, err
	}

	altarRepo, err := database.NewAltarRepository(db)
	if err != nil {
		return nil, err
	}
	altarService, err := altar.NewService(
		normalWriter(core),
		core.invRepo,
		econ.depotRepo,
		altarRepo,
		core.itemCatalog,
		core.txProvider,
		altar.WithCollectionRecorder(collectionService),
	)
	if err != nil {
		return nil, err
	}

	wishingwellService, err := wishingwell.NewService(
		normalWriter(core),
		wishingwell.WithTransactionProvider(core.txProvider),
	)
	if err != nil {
		return nil, err
	}

	medalService.SetMutationCheck(normalWriter(core).check)
	monsterService.SetMutationCheck(normalWriter(core).check)
	casinoService.SetMutationCheck(normalWriter(core).check)

	return &miscServices{
		medal:          medalService,
		eventplaza:     eventplazaService,
		secretshop:     secretshopService,
		rescue:         rescueService,
		helper:         helperService,
		job:            jobService,
		chapel:         chapelService,
		collection:     collectionService,
		lottery:        lotteryService,
		tavern:         tavernService,
		blackmarket:    blackmarketService,
		casino:         casinoService,
		god:            godService,
		monster:        monsterService,
		monsterRepo:    monsterRepo,
		homeMemberRepo: homeMemberRepo,
		contest:        contestService,
		maint:          maintService,
		altar:          altarService,
		wishingwell:    wishingwellService,
	}, nil
}

type secretShopHelperAdapter struct {
	helper *helperquest.Service
}

func (a secretShopHelperAdapter) GetActiveHelperItemIDs(ctx context.Context) ([]string, error) {
	return a.helper.GetActiveHelperItemIDs(ctx, time.Now().UTC())
}

func loadSpeciesCatalog() (stagedata.SpeciesCatalog, error) {
	species, err := stagedata.LoadSpeciesCatalog()
	if err != nil {
		return stagedata.SpeciesCatalog{}, err
	}
	bossEntries, err := boss.SpeciesEntries()
	if err != nil {
		return stagedata.SpeciesCatalog{}, err
	}
	return species.With(dungeon.SpeciesEntries()...).With(bossEntries...), nil
}

type helperFarmAdapter struct {
	repo    *database.MonsterRepository
	species stagedata.SpeciesCatalog
}

func (a *helperFarmAdapter) ListRanchMonsters(ctx context.Context, characterID string) ([]helperquest.FarmMonster, error) {
	monsters, err := a.repo.ListByCharacterIDAndLocation(ctx, characterID, monster.LocationBox)
	if err != nil {
		return nil, err
	}
	res := make([]helperquest.FarmMonster, len(monsters))
	for i, m := range monsters {
		monsterID := m.MonsterID
		if !adventure.IsGeneratedEncounterAlias(monsterID) {
			monsterID = a.species.CanonicalID(monsterID)
		}
		res[i] = helperquest.FarmMonster{
			ID:        m.ID,
			MonsterID: monsterID,
		}
	}
	return res, nil
}

func (a *helperFarmAdapter) Delete(ctx context.Context, id string) error {
	return a.repo.Delete(ctx, id)
}

type helperGuildAdapter struct {
	guild *guild.Service
}

func (a *helperGuildAdapter) FindGuildIDByCharacterID(ctx context.Context, characterID string) (string, error) {
	if a.guild == nil {
		return "", nil
	}
	g, _, err := a.guild.GetByCharacter(ctx, characterID)
	if err != nil {
		if errors.Is(err, guild.ErrCharacterNotInGuild) {
			return "", nil
		}
		return "", err
	}
	return g.ID, nil
}

func (a *helperGuildAdapter) AddGuildPoints(ctx context.Context, guildID string, points int) error {
	if a.guild == nil {
		return nil
	}
	return a.guild.AddPoints(ctx, guildID, int64(points))
}
