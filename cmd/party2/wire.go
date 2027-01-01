package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"

	valkeygo "github.com/valkey-io/valkey-go"
	"github.com/witchcraze/party2re/internal/alchemy"
	"github.com/witchcraze/party2re/internal/api/http"
	"github.com/witchcraze/party2re/internal/assets"
	"github.com/witchcraze/party2re/internal/battle"
	"github.com/witchcraze/party2re/internal/chapel"
	"github.com/witchcraze/party2re/internal/character"
	"github.com/witchcraze/party2re/internal/core/random"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/costume"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/home"
	"github.com/witchcraze/party2re/internal/logging"
	"github.com/witchcraze/party2re/internal/monster"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/player"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/ranking"
	"github.com/witchcraze/party2re/internal/scheduling"
	"github.com/witchcraze/party2re/internal/theme"
	"github.com/witchcraze/party2re/web"
)

type appWiring struct {
	handler *http.Handler
	worker  *scheduling.Worker
}

// wireApp coordinates all service groups, hooks, and HTTP handler construction.
func wireApp(
	db *sql.DB,
	valkeyClient valkeygo.Client,
	cfg Config,
	logger logging.Logger,
) (*appWiring, error) {
	core, err := newCoreServices(db, valkeyClient)
	if err != nil {
		return nil, err
	}
	econ, err := newEconServices(db, core)
	if err != nil {
		return nil, err
	}
	soc, err := newSocServices(db, core, econ, valkeyClient, logger)
	if err != nil {
		return nil, err
	}
	soc.home.SetCompanionPhraseLimit(cfg.Home.CompanionPhraseLimit)
	soc.home.SetLetterLimits(cfg.Home.LetterLogLimit, cfg.Home.LetterMaxLength, cfg.Home.LetterWait)
	soc.exile.SetWaits(cfg.Exile)
	home.WithBaseSleepDuration(cfg.Home.SleepBase)(soc.home)
	soc.placeLog = placelog.New(valkeyClient, cfg.PlaceLog)
	soc.kickLog = placelog.KickLog{Log: soc.placeLog, Speakers: core.charRepo, Rows: http.KickRows}
	soc.placeMembers = placelog.NewMembers(valkeyClient, cfg.PlaceMemberTTL)
	soc.actionWait = playercontext.NewActionWaitImposer(soc.timer, cfg.ActionWait)
	soc.kickWait = cfg.KickWait
	soc.roomIdle = cfg.RoomIdle
	soc.battleSpeeds, soc.casinoSpeeds = cfg.BattleSpeeds, cfg.CasinoSpeeds
	adventureRecords, err := database.NewAdventureRepository(db)
	if err != nil {
		return nil, err
	}
	if err := core.initPlayerAndChar(soc.guild, econ.fleamarketRepo, soc.notification, soc.exileRepo, soc.delivery.DeliverReferral, imageUnlocks{adventureRecords}, cfg.Player.MaxPlayers, logger); err != nil {
		return nil, err
	}
	player.WithPlaceLeave(soc.placeMembers.Leave)(core.playerService)
	player.WithCharacterStateCleaner(characterStateCleaner(core.navigation, soc.timer, costume.NewValkeyCostumeRepository(valkeyClient)))(core.playerService)
	if err := econ.initStore(core, soc.guildRepo, valkeyClient, storeDelivery{soc.delivery}); err != nil {
		return nil, err
	}
	misc, err := newMiscServices(db, core, soc, econ, valkeyClient)
	if err != nil {
		return nil, err
	}
	misc.rescue.SetPenalty(cfg.RescuePenalty)
	cmbt, err := newCmbtServices(db, core, soc, econ, misc, valkeyClient)
	if err != nil {
		return nil, err
	}
	wireHooks(core, cmbt, econ, misc, soc)
	if err := registerWorkers(soc, cmbt, misc); err != nil {
		return nil, err
	}
	if err := registerInactivityExpiry(core, soc, cfg.InactivityRetention, logger); err != nil {
		return nil, err
	}

	apiHandler, err := newHTTPHandler(cfg, logger, core, econ, cmbt, soc, misc)
	if err != nil {
		return nil, err
	}

	return &appWiring{
		handler: apiHandler,
		worker:  soc.worker,
	}, nil
}

// characterStateCleaner attempts every key, so one failure leaves only that key behind.
func characterStateCleaner(navigation *playercontext.ValkeyNavigationRepository, locks timer.Service, costumes costume.Repository) func(context.Context, string) error {
	return func(ctx context.Context, characterID string) error {
		return errors.Join(
			costumes.ClearActiveCostume(ctx, characterID),
			locks.ReleaseLock(ctx, timer.CategorySleep, characterID),
			locks.ReleaseLock(ctx, timer.CategoryDungeonOnce, characterID),
			navigation.Clear(ctx, characterID),
		)
	}
}

// wireTradeHooks gives the trade services the collection and helper services,
// which are built after them.
func wireTradeHooks(econ *econServices, misc *miscServices) {
	econ.depot.SetCollectionRecorder(misc.collection)
	econ.shop.SetCollectionRecorder(misc.collection)
	econ.store.SetCollectionRecorder(misc.collection)
	econ.fleamarket.SetCollectionRecorder(misc.collection)
	misc.eventplaza.SetCollectionRecorder(misc.collection)
	misc.secretshop.SetCollectionRecorder(misc.collection)

	econ.shop.SetHelperProvider(misc.helper)
	econ.store.SetHelperProvider(misc.helper)
	misc.eventplaza.SetHelperProvider(misc.helper)
}

// wireProgressHooks gives the job, naming, collection and recipe services the
// costume, ranking and Hall of Fame services.
func wireProgressHooks(core *coreServices, econ *econServices, soc *socServices, misc *miscServices) {
	core.charService.SetCostumeResetter(econ.store)
	misc.job.SetCostumeResetter(econ.store)
	misc.job.SetJobChangeTracker(soc.ranking)
	misc.job.SetJobPopularityTracker(soc.ranking)

	legendInductor := legendInductorAdapter{ranking: soc.ranking}
	misc.collection.SetLegendInductor(legendInductor)
	misc.job.SetLegendInductor(legendInductor)
	econ.alchemy.SetLegendInductor(legendInductor)
	econ.alchemy.SetNewsPublisher(soc.notification.PublishLine)
}

// wireCombatHooks gives settlements, sealings and lobby exits the monster,
// blessing, collection, plaza and tavern services.
func wireCombatHooks(cmbt *cmbtServices, misc *miscServices) {
	cmbt.battle.SetMonsterTamer(monsterTamerAdapter{misc.monster})
	cmbt.battle.SetBlessingProvider(chapelBlessingAdapter{misc.chapel})
	cmbt.battle.SetMonsterDefeatRecorder(battleMonsterDefeatAdapter{svc: misc.collection})
	cmbt.battle.SetCollectionRecorder(misc.collection)

	cmbt.boss.SetBanquet(buildVictoryBanquetHook(misc.eventplaza))
	cmbt.party.SetTavernExitSettler(partyTavernExitAdapter{tavern: misc.tavern})
	cmbt.gvg.SetPostExitHook(buildRoomExitHook(misc.tavern.SettleExit, func(itemName string, paid bool) *gvg.DeliveryOutcome {
		return &gvg.DeliveryOutcome{ItemName: itemName, Paid: paid}
	}))
	cmbt.pvp.SetPostExitHook(buildRoomExitHook(misc.tavern.SettleExit, func(itemName string, paid bool) *pvp.DeliveryOutcome {
		return &pvp.DeliveryOutcome{ItemName: itemName, Paid: paid}
	}))
}

// wireHooks consolidates the hook registrations across services.
func wireHooks(
	core *coreServices,
	cmbt *cmbtServices,
	econ *econServices,
	misc *miscServices,
	soc *socServices,
) {
	wireCombatHooks(cmbt, misc)
	misc.rescue.SetActivityReader(newContextActivities(cmbt, misc))

	wireTradeHooks(econ, misc)

	soc.home.SetFullnessResetter(misc.tavern)

	soc.home.SetHomePetReader(&homePetAdapter{monsters: misc.monster})
	soc.home.SetBlessingCleaner(misc.chapel)
	soc.home.SetAlchemyCompleter(econ.alchemy)
	soc.home.SetRecipeLearner(alchemyRecipeLearnerAdapter{alchemy: econ.alchemy})
	soc.home.SetCostumeResetter(econ.store)
	soc.home.SetCostumeApplier(econ.store)
	// Item 058: login message from presence, profile personality and news from the character service.
	soc.home.SetPersonalityRecorder(struct {
		*character.PresenceService
		*character.Service
	}{core.presence, core.charService})
	soc.home.SetJobStateRestorer(misc.job)
	soc.home.SetFutureMemorySaver(misc.job)
	wireProgressHooks(core, econ, soc, misc)
}

func newHTTPHandler(
	cfg Config,
	logger logging.Logger,
	core *coreServices,
	econ *econServices,
	cmbt *cmbtServices,
	soc *socServices,
	misc *miscServices,
) (*http.Handler, error) {
	inspector, err := character.NewInspector(character.Inspector{Characters: core.charRepo, Players: core.playerRepo, Inventory: core.invRepo, Items: core.itemCatalog, RNG: random.Default()})
	if err != nil {
		return nil, err
	}
	shareCards, err := character.NewShareCardService(character.ShareCardService{Profiles: core.charService, Players: core.playerRepo, Equipment: inspector, Presence: core.presence, Activity: core.activity, Homes: homeShareCardSource{homes: soc.home}, Members: soc.placeMembers})
	if err != nil {
		return nil, err
	}
	library, err := assets.Open(cfg.AssetPacks, cfg.PackHours...)
	if err != nil {
		return nil, fmt.Errorf("PARTY2_ASSET_PACKS, PARTY2_PACK_HOURS: %w", err)
	}
	for _, p := range library.Packs() {
		if len(p.Unknown) > 0 {
			logger.Warn(context.Background(), "assets.unknown_ids", slog.String("pack", p.ID), slog.Any("ids", p.Unknown))
		}
	}
	opts := []http.Option{
		http.WithLogger(logger),
		http.WithRateLimiter(soc.limiter),
		http.WithAdminAPIKey(cfg.Admin.APIKey),
		http.WithAllowedOrigins(http.ParseCORSOrigins(cfg.CORS.AllowedOrigins)...),
		http.WithWebClient(web.Dist()),
		http.WithAssets(library),
	}
	if cfg.Server.TrustedProxies != "" {
		prefixes, err := http.ParseTrustedProxies(cfg.Server.TrustedProxies)
		if err != nil {
			return nil, fmt.Errorf("invalid trusted proxies: %w", err)
		}
		opts = append(opts, http.WithTrustedProxies(prefixes...))
	}
	players := placeMemberLogout{PlayerService: core.playerService, characters: core.charService, members: soc.placeMembers}
	pc := newPlayerContext(core, soc, econ, cmbt, misc, cfg.ActionWait)
	speech, err := newSpeechService(core, soc, cmbt, misc)
	if err != nil {
		return nil, err
	}
	opts = append(opts,
		http.WithPlayerContext(pc),
		http.WithStatusHeader(inspector),
		http.WithPlaceLog(soc.placeLog),
		http.WithPlaceMembers(soc.placeMembers),
		http.WithAppearances(cmbt.appearances),
		http.WithSpeech(speech),
		http.WithActivity(core.activity),
		http.WithPresence(core.presence),
		http.WithRegistration(core.playerService, int64(cfg.InactivityRetention/(24*time.Hour))),
		http.WithHelper(misc.helper),
		http.WithRescue(misc.rescue),
		http.WithExile(soc.exile),
		http.WithMedal(misc.medal),
		http.WithRanking(soc.ranking),
		http.WithJob(misc.job),
		http.WithChapel(misc.chapel),
		http.WithCollection(misc.collection, core.itemCatalog),
		http.WithDepot(econ.depot),
		http.WithBank(econ.bank),
		http.WithLottery(misc.lottery),
		http.WithCasino(misc.casino),
		http.WithChallenge(cmbt.challenge),
		http.WithDungeon(cmbt.dungeon),
		http.WithPvP(cmbt.pvp),
		http.WithGvG(cmbt.gvg),
		http.WithReplay(cmbt.replay),
		http.WithShareCards(shareCards, cfg.Server.PublicBaseURL),
		http.WithPlayerInspect(playerInspectAdapter{status: inspector, guild: soc.guild, skills: cmbt.customSkill, presence: core.presence, activity: core.activity, location: pc, now: time.Now}),
		http.WithNotification(soc.notification),
		http.WithHome(soc.home),
		http.WithCustomSkill(cmbt.customSkill),
		http.WithHomeImage(core.charService),
		http.WithThemes(newThemes(library, core.playerRepo)),
		http.WithEventPlaza(misc.eventplaza),
		http.WithSecretShop(misc.secretshop),
		http.WithTavern(misc.tavern),
		http.WithAlchemy(econ.alchemy),
		http.WithPlantation(econ.plantation),
		http.WithBlackMarket(misc.blackmarket),
		http.WithFleaMarket(econ.fleamarket),
		http.WithGemStore(econ.gemStore),
		http.WithStore(econ.store),
		http.WithOracleShop(econ.store),
		http.WithGod(misc.god),
		http.WithMonster(misc.monster),
		http.WithContest(misc.contest),
		http.WithGuild(soc.guild),
		http.WithParty(cmbt.party),
		http.WithQuestStages(cmbt.stages),
		http.WithNormalRuns(cmbt.normal),
		http.WithRunHosts(cmbt.runHosts()),
		http.WithSealingRooms(cmbt.boss),
		http.WithSpectating(cmbt.spectatedRooms()),
		http.WithPvPRuns(cmbt.pvpRuns),
		http.WithGvGRuns(cmbt.gvgRuns),
		http.WithAltar(misc.altar),
		http.WithWishingWell(misc.wishingwell),
		http.WithBlacksmith(econ.blacksmith),
		http.WithMaintenance(misc.maint),
	)

	return http.NewHandler(players, core.charService, cmbt.adv, econ.shop, opts...)
}

func newThemes(library *assets.Library, store theme.Store) *theme.Service {
	var packs []theme.Choice
	for _, p := range library.Themes() {
		packs = append(packs, theme.Choice{ID: p.ID, Name: p.Name})
	}
	return theme.NewService(packs, len(library.Hours()) > 0, store)
}

type monsterTamerAdapter struct {
	svc *monster.Service
}

func (a monsterTamerAdapter) TameMonster(ctx context.Context, characterID, monsterID, customName string) error {
	_, err := a.svc.TameMonster(ctx, characterID, monsterID, customName)
	if errors.Is(err, monster.ErrBoxFull) {
		return battle.ErrMonsterBoxFull
	}
	return err
}

type chapelBlessingAdapter struct {
	svc *chapel.Service
}

func (a chapelBlessingAdapter) GetActiveBlessing(ctx context.Context, characterID string) (battle.Blessing, error) {
	b, err := a.svc.GetBlessing(ctx, characterID)
	if err != nil {
		return battle.BlessingNone, err
	}
	return combatBlessing(b.ActiveBlessing), nil
}

func combatBlessing(b chapel.BlessingType) battle.Blessing {
	switch b {
	case chapel.BlessingGold:
		return battle.BlessingGold
	case chapel.BlessingExp:
		return battle.BlessingExp
	case chapel.BlessingMonster:
		return battle.BlessingMonster
	case chapel.BlessingDrop:
		return battle.BlessingTreasure
	default:
		return battle.BlessingNone
	}
}

type legendInductorAdapter struct {
	ranking *ranking.Service
}

func (a legendInductorAdapter) RecordLegend(ctx context.Context, category, characterID string) error {
	_, err := a.ranking.RecordLegend(ctx, ranking.LegendEntry{
		Category:    ranking.LegendCategory(category),
		CharacterID: characterID,
	})
	return err
}

type alchemyRecipeLearnerAdapter struct {
	alchemy *alchemy.Service
}

func (a alchemyRecipeLearnerAdapter) LearnRecipe(ctx context.Context, characterID string, pool []string) (home.LearnedRecipe, error) {
	r, err := a.alchemy.LearnRecipe(ctx, characterID, pool)
	if err != nil {
		if errors.Is(err, alchemy.ErrNoRecipesToLearn) {
			return home.LearnedRecipe{}, home.ErrNoRecipesToLearn
		}
		return home.LearnedRecipe{}, err
	}
	baseName, materialName := a.alchemy.RecipeIngredientPair(r)
	return home.LearnedRecipe{
		BaseName:     baseName,
		MaterialName: materialName,
	}, nil
}
