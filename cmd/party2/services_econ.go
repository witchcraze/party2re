package main

import (
	"database/sql"

	valkeygo "github.com/valkey-io/valkey-go"
	"github.com/witchcraze/party2re/internal/alchemy"
	"github.com/witchcraze/party2re/internal/bank"
	"github.com/witchcraze/party2re/internal/blacksmith"
	"github.com/witchcraze/party2re/internal/costume"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/fleamarket"
	gemstore "github.com/witchcraze/party2re/internal/gemstore"
	"github.com/witchcraze/party2re/internal/plantation"
	"github.com/witchcraze/party2re/internal/shop"
	"github.com/witchcraze/party2re/internal/store"
)

type econServices struct {
	shop           *shop.Service
	depot          *depot.Service
	blacksmith     *blacksmith.Service
	alchemy        *alchemy.Service
	plantation     *plantation.Service
	bank           *bank.Service
	fleamarket     *fleamarket.Service
	gemStore       *gemstore.Service
	store          *store.Service
	depotRepo      *database.DepotRepository
	equipRepo      *database.EquipmentRepository
	blacksmithRepo *database.BlacksmithRepository
	plantationRepo *database.PlantationRepository
	gemBoxRepo     *database.GemBoxRepository
	fleamarketRepo *database.FleaMarketRepository
	storeRepo      *database.StoreRepository
	homeRepo       *database.HomeRepository
}

func newEconServices(db *sql.DB, core *coreServices) (*econServices, error) {
	depotRepo, err := database.NewDepotRepository(db)
	if err != nil {
		return nil, err
	}

	gemBoxRepo, err := database.NewGemBoxRepository(db)
	if err != nil {
		return nil, err
	}

	equipRepo, err := database.NewEquipmentRepository(db)
	if err != nil {
		return nil, err
	}

	shopService, err := shop.NewService(
		normalWriter(core),
		core.invRepo,
		core.itemCatalog,
		shop.WithTransactionProvider(core.txProvider),
		shop.WithDepotRepository(depotRepo),
		shop.WithEquipmentRepository(equipRepo),
	)
	if err != nil {
		return nil, err
	}
	depotService, err := depot.NewService(
		depotRepo,
		core.charRepo,
		core.invRepo,
		depot.WithEconomy(core.economy),
		depot.WithTransactionProvider(core.txProvider),
		depot.WithItemDefinitionProvider(core.itemCatalog),
		depot.WithEquipmentRepository(equipRepo),
		depot.WithRemittanceRepository(depotRepo),
		depot.WithCharacterNames(core.characterNames()),
	)
	if err != nil {
		return nil, err
	}

	blacksmithRepo, err := database.NewBlacksmithRepository(db)
	if err != nil {
		return nil, err
	}

	blacksmithService, err := blacksmith.NewService(
		normalWriter(core),
		core.invRepo,
		core.itemCatalog,
		blacksmith.WithEquipmentRepository(equipRepo),
		blacksmith.WithStorageRepository(blacksmithRepo),
		blacksmith.WithTransactionProvider(core.txProvider),
	)
	if err != nil {
		return nil, err
	}

	recipeCatalog, err := alchemy.InitialRecipeCatalog()
	if err != nil {
		return nil, err
	}
	alcRepo, err := database.NewAlchemyRepository(db)
	if err != nil {
		return nil, err
	}
	alchemyService, err := alchemy.NewService(
		normalWriter(core),
		depotRepo,
		alcRepo,
		recipeCatalog,
		core.itemCatalog,
		alchemy.WithTransactionProvider(core.txProvider),
		alchemy.WithMemoryRecorder(core.memories.AppendMemory),
	)
	if err != nil {
		return nil, err
	}

	plantationRepo, err := database.NewPlantationRepository(db)
	if err != nil {
		return nil, err
	}
	plantationService, err := plantation.NewService(
		normalWriter(core),
		core.invRepo,
		depotRepo,
		plantationRepo,
		core.itemCatalog,
		plantation.WithTransactionProvider(core.txProvider),
		plantation.WithTransactionRunner(core.economy),
	)
	if err != nil {
		return nil, err
	}

	bankRepo, err := database.NewBankRepository(db)
	if err != nil {
		return nil, err
	}
	bankService, err := bank.NewService(normalBankRepository{BankRepository: bankRepo, writer: normalWriter(core)})
	if err != nil {
		return nil, err
	}

	fleamarketRepo, err := database.NewFleaMarketRepository(db)
	if err != nil {
		return nil, err
	}
	fleamarketService, err := fleamarket.NewService(
		fleamarketRepo,
		core.charRepo,
		depotRepo,
		fleamarket.WithInventoryRepository(core.invRepo),
		fleamarket.WithItemDefinitionProvider(core.itemCatalog),
		fleamarket.WithTransactionProvider(core.txProvider),
	)
	if err != nil {
		return nil, err
	}

	gemCatalog, err := gemstore.DefaultCatalog()
	if err != nil {
		return nil, err
	}
	gemStoreService, err := gemstore.NewService(
		gemCatalog,
		core.charRepo,
		gemstore.WithItemDefinitionProvider(core.itemCatalog),
		gemstore.WithTransactionProvider(core.txProvider),
		gemstore.WithTransactionRunner(core.economy),
		gemstore.WithGemBoxRepository(gemBoxRepo),
		gemstore.WithDepotRepository(depotRepo),
		gemstore.WithCharacterNames(core.characterNames()),
	)
	if err != nil {
		return nil, err
	}

	storeRepo, err := database.NewStoreRepository(db)
	if err != nil {
		return nil, err
	}

	homeRepo, err := database.NewHomeRepository(db)
	if err != nil {
		return nil, err
	}

	depotService.SetMutationCheck(normalWriter(core).check)
	fleamarketService.SetMutationCheck(normalWriter(core).check)
	gemStoreService.SetMutationCheck(normalWriter(core).check)

	return &econServices{
		shop:           shopService,
		depot:          depotService,
		blacksmith:     blacksmithService,
		alchemy:        alchemyService,
		plantation:     plantationService,
		bank:           bankService,
		fleamarket:     fleamarketService,
		gemStore:       gemStoreService,
		depotRepo:      depotRepo,
		equipRepo:      equipRepo,
		blacksmithRepo: blacksmithRepo,
		plantationRepo: plantationRepo,
		gemBoxRepo:     gemBoxRepo,
		fleamarketRepo: fleamarketRepo,
		storeRepo:      storeRepo,
		homeRepo:       homeRepo,
	}, nil
}

func (e *econServices) initStore(core *coreServices, gp store.GuildPointsRegistrar, valkeyClient valkeygo.Client, delivery store.DeliveryService) error {
	svc, err := store.NewService(
		e.storeRepo,
		core.charRepo,
		e.depotRepo,
		core.itemCatalog,
		core.txProvider,
		store.WithTransactionRunner(core.economy),
		store.WithDeliveryService(delivery),
		store.WithGuildPoints(gp),
		store.WithHomeWallpaperRepository(e.homeRepo),
		store.WithInventoryRepository(core.invRepo),
		store.WithCostumeRepository(costume.NewValkeyCostumeRepository(valkeyClient)),
	)
	if err != nil {
		return err
	}
	svc.SetMutationCheck(normalWriter(core).check)
	e.store = svc
	return nil
}
