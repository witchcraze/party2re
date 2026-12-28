package main

import (
	"context"
	"database/sql"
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
	medalService, err := medal.NewService(econ.depotRepo, core.economy)
	if err != nil {
		return nil, err
	}

	plazaPresence, err := eventplaza.NewValkeyPresenceTracker(valkeyClient)
	if err != nil {
		return nil, err
	}
	eventplazaService, err := eventplaza.NewService(
		plazaPresence,
		func(ctx context.Context) (int, error) {
			return soc.placeMembers.Count(ctx, placelog.Place{Kind: placelog.KindFacility, ID: "eventplaza"})
		},
		normalWriter(core),
		core.invRepo,
		eventplaza.WithTransactionProvider(core.txProvider),
		eventplaza.WithDepotRepository(econ.depotRepo),
	)
	if err != nil {
		return nil, err
	}

	rescueRepo, err := database.NewRescueRepository(db)
	if err != nil {
		return nil, err
	}
	rescueService, err := rescue.NewService(rescueRepo, core.charRepo, core.navigation, soc.timer, core.txProvider)
	if err != nil {
		return nil, err
	}

	monsterRepo, err := database.NewMonsterRepository(db)
	if err != nil {
		return nil, err
	}
	homeMemberRepo, err := database.NewHomeMemberRepository(db)
	if err != nil {
		return nil, err
	}
	species, err := loadSpeciesCatalog()
	if err != nil {
		return nil, err
	}
	monsterService, err := monster.NewService(
		core.charRepo,
		monsterRepo,
		monster.WithTransactionProvider(core.txProvider),
		monster.WithHomeCompanionStore(homeMemberRepo),
		monster.WithSpeciesCatalog(species),
		monster.WithCharacterNames(core.characterNames()),
	)
	if err != nil {
		return nil, err
	}

	helperRepo, err := database.NewHelperRepository(db)
	if err != nil {
		return nil, err
	}
	helperService, err := helperquest.NewService(
		helperRepo,
		normalWriter(core),
		&helperGuildAdapter{guild: soc.guild},
		core.txProvider,
		helperquest.WithDepotRepository(econ.depotRepo),
		helperquest.WithFarmRepository(&helperFarmAdapter{monsters: monsterService, repo: monsterRepo}),
		helperquest.WithMonsterLookup(species.Name),
	)
	if err != nil {
		return nil, err
	}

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
		job.WithNewsPublisher(soc.notification.PublishLine),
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
	collectionService, err := collection.NewService(
		collectionRepo, collection.DefaultTotalMonsters, collection.DefaultTotalItems,
		collection.WithMemoryRecorder(core.memories.AppendMemory),
		collection.WithItemDefinitionProvider(core.itemCatalog),
		collection.WithCharacterRepository(core.charRepo),
		collection.WithNewsPublisher(soc.notification.PublishLine),
	)
	if err != nil {
		return nil, err
	}

	lotteryRepo, err := database.NewLotteryRepository(db)
	if err != nil {
		return nil, err
	}
	lotteryRepo.SetTicketPurchaseCheck(normalWriter(core).check)
	lotteryService, err := lottery.NewService(
		lotteryRepo,
		lottery.WithCharacterRepository(normalWriter(core)),
		lottery.WithDepotRepository(econ.depotRepo),
		lottery.WithItemDefinitionProvider(core.itemCatalog),
		lottery.WithInventoryRepository(core.invRepo),
		lottery.WithTransactionProvider(core.txProvider),
		lottery.WithDeliveryNotifier(soc.home),
	)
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
		tavern.WithTransactionRunner(core.economy),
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
	casinoRoomRepo, err := casino.NewValkeyRoomRepository(valkeyClient, core.charRepo, casino.WithValkeyRoomIdle(soc.roomIdle))
	if err != nil {
		return nil, err
	}
	casinoService, err := casino.NewService(
		casinoRepo,
		casino.WithDepartureRepository(casinoRepo),
		casino.WithActionWait(soc.actionWait),
		casino.WithKickWait(soc.kickWait),
		casino.WithRoomIdle(soc.roomIdle),
		casino.WithSpeeds(soc.casinoSpeeds),
		casino.WithKickLog(soc.kickLog.Publish),
		casino.WithTransactionProvider(core.txProvider),
		casino.WithEconomy(core.economy),
		casino.WithDepotRepository(econ.depotRepo),
		casino.WithCharacterRepository(core.charRepo),
		casino.WithRoomRepository(casinoRoomRepo),
		casino.WithActivityReader(core.activity),
		casino.WithIdleRoomSleep(soc.timer),
		casino.WithBlessingProvider(chapelService),
		casino.WithFullnessResetter(tavernService),
	)
	if err != nil {
		return nil, err
	}

	godService, err := god.NewService(
		normalWriter(core),
		god.WithDepotRepository(econ.depotRepo),
		god.WithTransactionProvider(core.txProvider),
		god.WithCasinoRepository(casinoRepo),
		god.WithLotteryRepository(lotteryRepo),
		god.WithGuildRepository(soc.guild),
		god.WithHomeMemberRepository(homeMemberRepo),
		god.WithHomeRepository(econ.storeRepo),
		god.WithJobChanger(jobService),
		god.WithMemoryRecorder(core.memories.AppendMemory),
		god.WithCostumeApplier(econ.store),
	)
	if err != nil {
		return nil, err
	}

	contestRepo, err := database.NewContestRepository(db)
	if err != nil {
		return nil, err
	}
	contestService, err := contest.NewService(
		core.charRepo, contestRepo,
		contest.WithTransactionProvider(core.txProvider),
		contest.WithGuildService(contestGuildAdapter{guild: soc.guild}),
		contest.WithMemoryRecorder(core.memories.AppendMemory),
		contest.WithPrizeDelivery(soc.delivery),
		contest.WithNewsPublisher(soc.notification.PublishLine),
		contest.WithServiceScheduler(soc.sched),
	)
	if err != nil {
		return nil, err
	}

	valkeyMaintRepo := maintenance.NewValkeyRepository(valkeyClient, core.dbMaintRepo)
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
	return species.With(dungeon.SpeciesEntries()...).With(bossEntries...).WithoutAliases(adventure.GeneratedEncounterAliases()...), nil
}

type helperFarmAdapter struct {
	monsters *monster.Service
	repo     *database.MonsterRepository
}

func (a *helperFarmAdapter) ListRanchMonsters(ctx context.Context, characterID string) ([]helperquest.FarmMonster, error) {
	monsters, err := a.monsters.ListBoxMonsters(ctx, characterID)
	if err != nil {
		return nil, err
	}
	res := make([]helperquest.FarmMonster, len(monsters))
	for i, m := range monsters {
		res[i] = helperquest.FarmMonster{
			ID:        m.ID,
			MonsterID: m.MonsterID,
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
	g, _, ok, err := a.guild.FindByCharacter(ctx, characterID)
	if err != nil || !ok {
		return "", err
	}
	return g.ID, nil
}

func (a *helperGuildAdapter) AddGuildPoints(ctx context.Context, guildID string, points int) error {
	return a.guild.AddPoints(ctx, guildID, int64(points))
}
