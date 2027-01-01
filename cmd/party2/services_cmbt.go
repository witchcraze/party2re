package main

import (
	"context"
	"database/sql"
	"log/slog"
	"reflect"

	valkeygo "github.com/valkey-io/valkey-go"
	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/api/http"
	"github.com/witchcraze/party2re/internal/battle"
	"github.com/witchcraze/party2re/internal/boss"
	"github.com/witchcraze/party2re/internal/challenge"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/random"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/costume"
	"github.com/witchcraze/party2re/internal/customskill"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/gemstore"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/replay"
	"github.com/witchcraze/party2re/internal/runhost"
)

type cmbtServices struct {
	pvp         *pvp.Service
	pvpRuns     *pvp.RunService
	gvg         *gvg.Service
	gvgRuns     *gvg.RunService
	boss        *boss.RunService
	dungeon     *dungeon.RunService
	replay      *replay.ArchiveService
	challenge   *challenge.RunService
	customSkill *customskill.Service
	party       *party.Service
	stages      *adventure.StageCatalog
	// recordPartyScene follows a row written to a waiting Party lobby.
	recordPartyScene placelog.LobbySceneRecorder
	adv              *adventure.Service
	record           *adventure.RecordService
	normal           *adventure.NormalRunService
	battle           *battle.Service
	appearances      costumeAppearanceAdapter
}

type customSkillGemCatalog struct{ catalog *gemstore.Catalog }

func (c customSkillGemCatalog) FindGemByID(id string) (customskill.GemDefinition, bool) {
	gem, ok := c.catalog.FindGemByID(id)
	if !ok {
		return customskill.GemDefinition{}, false
	}
	return customskill.GemDefinition{
		ID: gem.ID, Name: gem.Name, SlotCost: gem.SlotCost, MPCost: gem.MPCost,
	}, true
}

type costumeAppearanceAdapter struct {
	repo costume.Repository
}

func (a costumeAppearanceAdapter) GetActiveAppearance(ctx context.Context, characterID string) (string, error) {
	active, err := a.repo.GetActiveCostume(ctx, characterID)
	if err != nil || active == nil {
		return "", err
	}
	return active.Icon, nil
}

func (a costumeAppearanceAdapter) GetActiveAppearances(ctx context.Context, characterIDs []string) (map[string]string, error) {
	costumes, err := a.repo.GetActiveCostumes(ctx, characterIDs)
	if err != nil {
		return nil, err
	}
	icons := make(map[string]string, len(costumes))
	for id, c := range costumes {
		icons[id] = c.Icon
	}
	return icons, nil
}

func newCmbtServices(
	db *sql.DB,
	core *coreServices,
	soc *socServices,
	econ *econServices,
	misc *miscServices,
	valkeyClient valkeygo.Client,
) (*cmbtServices, error) {
	customSkillRepo, err := database.NewCustomSkillRepository(db)
	if err != nil {
		return nil, err
	}
	bossRepo, err := database.NewBossRepository(db)
	if err != nil {
		return nil, err
	}

	pvpRoomRepo, err := pvp.NewValkeyRoomRepository(valkeyClient, pvp.WithRepositoryIdle(soc.roomIdle))
	if err != nil {
		return nil, err
	}
	appearances := costumeAppearanceAdapter{repo: costume.NewValkeyCostumeRepository(valkeyClient)}
	battleAdapter, err := battle.NewService(
		battle.WithAppearanceProvider(appearances),
		battle.WithCharacterRepository(normalWriter(core)),
		battle.WithInventoryRepository(core.invRepo),
		battle.WithEquipmentRepository(econ.equipRepo),
		battle.WithDepotRepository(econ.depotRepo),
		battle.WithCustomSkillRepository(customSkillRepo),
		battle.WithJobDefinitionProvider(core.jobCatalog),
		battle.WithJobHistoryRepository(core.charJobRepo),
		battle.WithTransactionProvider(core.txProvider),
		battle.WithTransactionRunner(core.economy),
		battle.WithRandomSource(random.Default()),
		battle.WithUnsealClockWriter(bossRepo),
	)
	if err != nil {
		return nil, err
	}

	pvpTransitions, err := database.NewPvPTransitionRepository(db)
	if err != nil {
		return nil, err
	}
	gvgRoomRepo, err := gvg.NewValkeyRoomRepository(valkeyClient, gvg.WithRepositoryIdle(soc.roomIdle))
	if err != nil {
		return nil, err
	}
	partyRepo := party.NewValkeyRepository(valkeyClient, party.WithLobbyIdle(soc.roomIdle))
	sqlNames, err := database.NewQuestNameRepository(db)
	if err != nil {
		return nil, err
	}
	questNames := runhost.NewQuestNames(soc.timer, partyRepo.NameInUse, gvgRoomRepo.NameInUse, sqlNames.InUse)

	leaveLog := placelog.LeaveLog{Log: soc.placeLog, Rows: http.LeaveRows}
	pvpService, err := pvp.NewService(
		pvpRoomRepo,
		normalWriter(core),
		pvp.WithParticipantBuilder(battleAdapter),
		pvp.WithPostBattleSettler(battleAdapter),
		pvp.WithTransactionProvider(core.txProvider),
		pvp.WithTransitionRepository(pvpTransitions),
		pvp.WithTimerService(soc.timer),
		pvp.WithActivityReader(core.activity),
		pvp.WithActionWait(soc.actionWait),
		pvp.WithKickWait(soc.kickWait),
		pvp.WithRoomIdle(soc.roomIdle),
		pvp.WithKickLog(soc.kickLog.Publish),
		pvp.WithLeaveLog(leaveLog.Publish),
		pvp.WithQuestNames(questNames),
	)
	if err != nil {
		return nil, err
	}

	gvgRepo, err := database.NewGvGRepository(db)
	if err != nil {
		return nil, err
	}
	gvgService, err := gvg.NewService(
		gvgRoomRepo,
		soc.guildRepo,
		core.charRepo,
		gvg.WithParticipantBuilder(battleAdapter),
		gvg.WithPostBattleSettler(battleAdapter),
		gvg.WithTransactionProvider(core.txProvider),
		gvg.WithExitClaimRepository(gvgRepo),
		gvg.WithSleepTimer(soc.timer),
		gvg.WithActivityReader(core.activity),
		gvg.WithActionWait(soc.actionWait),
		gvg.WithKickWait(soc.kickWait),
		gvg.WithRoomIdle(soc.roomIdle),
		gvg.WithKickLog(soc.kickLog.Publish),
		gvg.WithLeaveLog(leaveLog.Publish),
		gvg.WithQuestNames(questNames),
	)
	if err != nil {
		return nil, err
	}

	replayRepo, err := database.NewReplayRepository(db)
	if err != nil {
		return nil, err
	}
	replayArchive, err := replay.NewArchiveService(replayRepo, core.charRepo, replay.NewValkeyLobbySceneStore(valkeyClient, soc.roomIdle))
	if err != nil {
		return nil, err
	}

	gemCatalog, err := gemstore.DefaultCatalog()
	if err != nil {
		return nil, err
	}
	customSkillService, err := customskill.NewService(customSkillRepo, normalWriter(core), core.txProvider, customSkillGemCatalog{catalog: gemCatalog}, econ.gemBoxRepo)
	if err != nil {
		return nil, err
	}

	adventureRepo, err := database.NewAdventureRepository(db)
	if err != nil {
		return nil, err
	}
	recordService, err := adventure.NewRecordService(adventureRepo, core.charRepo, core.txProvider)
	if err != nil {
		return nil, err
	}
	adventureStages, err := adventure.InitialStageCatalog()
	if err != nil {
		return nil, err
	}
	adventureMonsters, err := adventure.InitialMonsterCatalog()
	if err != nil {
		return nil, err
	}

	challengeTiers, err := challenge.LoadTiers()
	if err != nil {
		return nil, err
	}
	challengeHOF, err := database.NewChallengeRepository(db)
	if err != nil {
		return nil, err
	}
	onceQuota := timer.NewOnceQuota(soc.timer)
	dungeonStages := &dungeonLobbyStages{}
	var partyService *party.Service
	recordPartyScene := partySceneRecorder(func(ctx context.Context, partyID string) (party.PartyDetail, error) {
		return partyService.GetParty(ctx, partyID)
	}, adventureStages, replayArchive, core.charRepo)
	partyKicks := soc.kickLog
	partyKicks.Record = recordPartyScene
	partyLeaves := leaveLog
	partyLeaves.Record = recordPartyScene
	partyService, err = party.NewService(
		partyRepo,
		core.charRepo,
		adventureLobbyStages{adventureStages, adventureRepo},
		adventure.CalculateExitFatigue,
		party.WithTransactionProvider(core.txProvider),
		party.WithLifetimeActorBuilder(battleAdapter),
		party.WithOnceQuota(onceQuota),
		party.WithIdleSweep(partyRepo, soc.timer),
		party.WithActivityReader(core.activity),
		party.WithChallengeStages(challengeLobbyStages{tiers: challengeTiers, hof: challengeHOF}),
		party.WithDungeonStages(dungeonStages),
		party.WithActionWait(soc.actionWait),
		party.WithKickWait(soc.kickWait),
		party.WithRoomIdle(soc.roomIdle),
		party.WithKickLog(partyKicks.Publish),
		party.WithLeaveLog(partyLeaves.Publish),
		party.WithQuestNames(questNames),
	)
	if err != nil {
		return nil, err
	}

	advService, err := adventure.NewServiceWithCatalogs(adventureRepo, core.charRepo, adventureStages)
	if err != nil {
		return nil, err
	}

	var bossService *boss.RunService
	// Every stage19 unseal opens the missing sealing rooms after its settlement commits.
	unseal := adventure.UnsealHook(func(ctx context.Context, name string, unsealers []corebattle.LifetimeActor) {
		if err := bossService.OpenSealingRooms(ctx, name, unsealers); err != nil {
			slog.WarnContext(ctx, "sealing room opening failed", "error_type", reflect.TypeOf(err).String())
		}
	})

	// Each match run's entry gate omits its own lobby, which the first かいし hands off.
	baseBusySources := []runhost.BusySource{
		{Kind: "home", Busy: soc.home.HasActiveSleep},
		{Kind: "gvg", Busy: gvgService.HasLiveRoom},
		{Kind: "pvp", Busy: pvpService.HasLiveRoom},
	}
	runAdmission := runhost.NewAdmissionGate(baseBusySources...)
	normalRepo, err := database.NewRunRepository[adventure.NormalRun](db)
	if err != nil {
		return nil, err
	}
	shared := runhost.Common{
		Characters: core.charRepo, Inventories: core.invRepo, Builder: battleAdapter, Settler: battleAdapter, Appearances: appearances,
		Jobs: core.jobCatalog, Penalty: soc.timer, Activity: core.activity, ActionWait: soc.actionWait, KickWait: soc.kickWait, Idle: soc.roomIdle, Speeds: soc.battleSpeeds, PublishKick: soc.kickLog.Publish, Names: questNames, Clock: adventure.RealClock{},
		JobAssetRunner: core.economy, JobAssetDepots: econ.depotRepo, JobAssetEquipment: econ.equipRepo,
	}
	// A waiting room's log opens its run's log (_battle.cgi:20).
	shared.WaitingLog = func(ctx context.Context, roomID string) ([]placelog.Entry, error) {
		return soc.placeLog.ReadAll(ctx, placelog.Place{Kind: placelog.KindQuestRoom, ID: roomID})
	}
	shared.LogLimit = soc.placeLog.Limit()
	shared.JobAssetHelpers = misc.helper.ActiveItemNumbers
	shared.ExitEffects = buildRoomExitHook(misc.tavern.SettleExit, func(itemName string, paid bool) *runhost.DeliveryOutcome {
		return &runhost.DeliveryOutcome{ItemName: itemName, Paid: paid}
	})
	shared.Blessings = chapelBlessingAdapter{svc: misc.chapel}
	withEntry := func(check func(context.Context, string) error) runhost.Common {
		c := shared
		c.CheckEntry = check
		return c
	}
	normalService, err := adventure.NewNormalRunService(adventure.NormalRunConfig{
		Common: withEntry(runAdmission.Check), Store: normalRepo, History: adventureRepo,
		Stages: adventureStages, Monsters: adventureMonsters,
		Admission:     lobbyAdmissionAdapter{service: partyService, store: partyRepo, onCleanup: replayArchive.DeleteLobbyScenes},
		WaitingScenes: replayArchive.PrepareAdoptLobbyScenes,
		OnceQuota:     onceQuota, Unsealed: unseal, Scenes: replayArchive,
	})
	if err != nil {
		return nil, err
	}
	challengeRuns, err := newChallengeRuns(db, challengeHOF, withEntry(runAdmission.Check), lobbyAdmissionAdapter{service: partyService, store: partyRepo, kind: party.KindChallenge}, challengeTiers)
	if err != nil {
		return nil, err
	}
	core.normalGuard = normalService.CheckMutation
	core.economy.SetMutationCheck(normalService.CheckMutation)
	runBusy := runhost.NewAdmissionGate(runhost.BusySource{Kind: "run", Busy: normalService.HasActiveRun})
	partyAdmission := runhost.NewAdmissionGate(append([]runhost.BusySource{{Kind: "run", Busy: normalService.HasActiveRun}}, baseBusySources...)...)
	soc.home.SetSleepAdmissionCheck(runBusy.Check)
	soc.home.SetSleepPenaltyReaders(normalService.PendingSleepPenalty, pvpService.GetPendingSleepPenalty)
	bossStore, err := database.NewRunRepository[boss.Run](db)
	if err != nil {
		return nil, err
	}
	bossService, err = boss.NewRunService(boss.RunConfig{
		Common:      withEntry(runAdmission.Check),
		Store:       bossStore,
		UnsealClock: bossRepo,
		News:        soc.notification.PublishLine,
	})
	if err != nil {
		return nil, err
	}
	pvpRunStore, err := database.NewRunRepository[pvp.Run](db)
	if err != nil {
		return nil, err
	}
	pvpRuns, err := pvp.NewRunService(pvp.RunConfig{
		Common: withEntry(runAdmission.CheckExcept("pvp")),
		Store:  pvpRunStore, Lobby: pvpService, Prizes: pvpPrizeRemitter{soc.delivery},
	})
	if err != nil {
		return nil, err
	}
	gvgRunStore, err := database.NewRunRepository[gvg.Run](db)
	if err != nil {
		return nil, err
	}
	gvgRuns, err := gvg.NewRunService(gvg.RunConfig{
		Common: withEntry(runAdmission.CheckExcept("gvg")),
		Store:  gvgRunStore, Lobby: gvgService, Rewards: gvgRepo,
	})
	if err != nil {
		return nil, err
	}
	// Lobbies see run-host enrollment of every kind, including a handed-off match.
	pvpService.SetEntryCheck(runBusy.Check)
	gvgService.SetEntryCheck(runBusy.Check)
	partyService.SetMemberActivityCheck(partyAdmission.Check)
	partyService.SetLobbyDisposeHook(replayArchive.DeleteLobbyScenes)
	partyService.SetLobbyReplayCopier(replayArchive)
	dungeonRuns, err := newDungeonRuns(db, withEntry(runAdmission.Check),
		lobbyAdmissionAdapter{service: partyService, store: partyRepo, kind: party.KindDungeon}, onceQuota, core.presence)
	if err != nil {
		return nil, err
	}
	dungeonStages.runs = dungeonRuns
	partyService.SetLobbyBoundaries(map[string]party.LobbyBoundary{
		"":                  normalService,
		party.KindChallenge: challengeRuns,
		party.KindDungeon:   dungeonRuns,
	})

	return &cmbtServices{
		pvp:              pvpService,
		pvpRuns:          pvpRuns,
		gvgRuns:          gvgRuns,
		gvg:              gvgService,
		boss:             bossService,
		dungeon:          dungeonRuns,
		replay:           replayArchive,
		challenge:        challengeRuns,
		customSkill:      customSkillService,
		party:            partyService,
		recordPartyScene: recordPartyScene,
		stages:           adventureStages,
		adv:              advService,
		record:           recordService,
		normal:           normalService,
		battle:           battleAdapter,
		appearances:      appearances,
	}, nil
}
