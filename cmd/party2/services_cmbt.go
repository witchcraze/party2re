package main

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"reflect"
	"time"

	valkeygo "github.com/valkey-io/valkey-go"
	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/battle"
	"github.com/witchcraze/party2re/internal/boss"
	"github.com/witchcraze/party2re/internal/challenge"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/random"
	coreskill "github.com/witchcraze/party2re/internal/core/skill"
	"github.com/witchcraze/party2re/internal/core/timer"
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
	gems        customskill.GemProvider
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
	adv         *adventure.Service
	record      *adventure.RecordService
	normal      *adventure.NormalRunService
	battle      *battle.Service
}

// runHosts routes the mode-neutral run commands and observations to every
// run kind connected to the Gateway.
func (c *cmbtServices) runHosts() runhost.Hosts {
	var hosts runhost.Hosts
	if c.normal != nil {
		hosts = append(hosts, c.normal)
	}
	if c.pvpRuns != nil {
		hosts = append(hosts, c.pvpRuns)
	}
	if c.gvgRuns != nil {
		hosts = append(hosts, c.gvgRuns)
	}
	if c.challenge != nil {
		hosts = append(hosts, c.challenge)
	}
	if c.boss != nil {
		hosts = append(hosts, c.boss)
	}
	if c.dungeon != nil {
		hosts = append(hosts, c.dungeon)
	}
	return hosts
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

type productionRandomSource struct{}

func (productionRandomSource) Intn(max int) (int, error) {
	if max <= 0 {
		return 0, nil
	}
	return random.Intn(max), nil
}

func (productionRandomSource) Float64() float64 {
	return random.Float64()
}

func newCmbtServices(
	db *sql.DB,
	core *coreServices,
	soc *socServices,
	econ *econServices,
	valkeyClient valkeygo.Client,
) (*cmbtServices, error) {
	battleEngine := corebattle.Engine{}

	customSkillRepo, err := database.NewCustomSkillRepository(db)
	if err != nil {
		return nil, err
	}
	bossRepo, err := database.NewBossRepository(db)
	if err != nil {
		return nil, err
	}

	battleAdapter := battle.NewService(
		battle.WithCharacterRepository(normalWriter(core)),
		battle.WithInventoryRepository(core.invRepo),
		battle.WithEquipmentRepository(econ.equipRepo),
		battle.WithDepotRepository(econ.depotRepo),
		battle.WithBattleEngine(battleEngine),
		battle.WithCustomSkillRepository(customSkillRepo),
		battle.WithJobDefinitionProvider(core.jobCatalog),
		battle.WithJobHistoryRepository(core.charJobRepo),
		battle.WithTransactionProvider(core.txProvider),
		battle.WithTransactionRunner(core.economy),
		battle.WithRandomSource(productionRandomSource{}),
		battle.WithSkillProvider(core.skillCatalog),
		battle.WithBattleDefinitions(coreskill.ProductionBattleDefinitions()),
		battle.WithUnsealClockWriter(bossRepo),
	)

	pvpRoomRepo, err := pvp.NewValkeyRoomRepository(valkeyClient)
	if err != nil {
		return nil, err
	}
	pvpTransitions, err := database.NewPvPTransitionRepository(db)
	if err != nil {
		return nil, err
	}
	pvpService, err := pvp.NewService(
		pvpRoomRepo,
		normalWriter(core),
		pvp.WithParticipantBuilder(battleAdapter),
		pvp.WithPostBattleSettler(battleAdapter),
		pvp.WithTransactionProvider(core.txProvider),
		pvp.WithTransitionRepository(pvpTransitions),
		pvp.WithTimerService(soc.timer),
		pvp.WithActivityReader(core.activity),
	)
	if err != nil {
		return nil, err
	}

	gvgRoomRepo, err := gvg.NewValkeyRoomRepository(valkeyClient)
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
	)
	if err != nil {
		return nil, err
	}

	replayRepo, err := database.NewReplayRepository(db)
	if err != nil {
		return nil, err
	}
	replayArchive, err := replay.NewArchiveService(replayRepo, core.charRepo)
	if err != nil {
		return nil, err
	}
	replayArchive.SetLobbyScenes(replay.NewValkeyLobbySceneStore(valkeyClient, party.DefaultLobbyTTL))

	customSkillService, err := customskill.NewService(customSkillRepo, normalWriter(core))
	if err != nil {
		return nil, err
	}
	gemCatalog, err := gemstore.DefaultCatalog()
	if err != nil {
		return nil, err
	}
	customSkillService.ConfigureGemSynthesis(customSkillGemCatalog{catalog: gemCatalog}, econ.gemBoxRepo, core.txProvider)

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
	partyRepo := party.NewValkeyRepository(valkeyClient)
	onceQuota := timer.NewOnceQuota(soc.timer)
	dungeonStages := &dungeonLobbyStages{}
	partyService, err := party.NewService(
		partyRepo,
		core.charRepo,
		adventureLobbyStages{adventureStages},
		adventure.CalculateExitFatigue,
		party.WithTransactionProvider(core.txProvider),
		party.WithNewsPublisher(party.NewsPublisherFunc(func(ctx context.Context, cat, title, content, author string, pubAt time.Time) error {
			_, err := soc.notification.PublishNews(ctx, cat, title, content, author, pubAt)
			return err
		})),
		party.WithLifetimeActorBuilder(battleAdapter),
		party.WithOnceQuota(onceQuota),
		party.WithIdleSweep(partyRepo, soc.timer),
		party.WithActivityReader(core.activity),
		party.WithChallengeStages(challengeLobbyStages{tiers: challengeTiers, hof: challengeHOF}),
		party.WithDungeonStages(dungeonStages),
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
	pvpLobbyBusy := func(ctx context.Context, actor string) error {
		pv, err := pvpService.GetCharacterRoom(ctx, actor)
		if err != nil && !errors.Is(err, pvp.ErrRoomNotFound) {
			return err
		}
		if err == nil && pv.Room.Status != pvp.StatusDisbanded {
			return party.ErrMemberBusy
		}
		return nil
	}
	gvgLobbyBusy := func(ctx context.Context, actor string) error {
		gv, err := gvgService.GetCharacterRoom(ctx, actor)
		if err != nil && !errors.Is(err, gvg.ErrRoomNotFound) {
			return err
		}
		if err == nil && gv.Room.Status != gvg.StatusDisbanded {
			return party.ErrMemberBusy
		}
		return nil
	}
	gates := func(checks ...func(context.Context, string) error) func(context.Context, string) error {
		return func(ctx context.Context, actor string) error {
			for _, check := range checks {
				if err := check(ctx, actor); err != nil {
					return err
				}
			}
			return nil
		}
	}
	activityBusy := func(ctx context.Context, actor string) error {
		sleep, err := soc.home.GetSleepStatus(ctx, actor)
		if err != nil {
			return err
		}
		if sleep.Sleeping || sleep.CanWake {
			return party.ErrMemberBusy
		}
		pending, err := soc.sched.FindPendingByActorID(ctx, actor)
		if err != nil {
			return err
		}
		if len(pending) > 0 {
			return party.ErrMemberBusy
		}
		return nil
	}
	admission := combatAdmission{busy: gates(activityBusy, gvgLobbyBusy, pvpLobbyBusy)}
	normalRepo, err := database.NewRunRepository[adventure.NormalRun](db)
	if err != nil {
		return nil, err
	}
	helperRepo, err := database.NewHelperRepository(db)
	if err != nil {
		return nil, err
	}
	normalService, err := adventure.NewNormalRunService(adventure.NormalRunConfig{
		Store: normalRepo, Characters: core.charRepo, Inventories: core.invRepo, Builder: battleAdapter, Settler: battleAdapter, History: adventureRepo,
		Stages: adventureStages, Monsters: adventureMonsters, Admission: lobbyAdmissionAdapter{service: partyService, store: partyRepo, onCleanup: replayArchive.DeleteLobbyScenes},
		Jobs:    core.jobCatalog,
		Penalty: normalPenaltyAdapter{timers: soc.timer}, Activity: core.activity, Clock: adventure.RealClock{}, CheckEntry: admission.busy,
		OnceQuota: onceQuota, Unsealed: unseal, Scenes: replayArchive,
		JobAssetRunner: core.economy, JobAssetHelpers: helperToolNumbers(helperRepo), JobAssetDepots: econ.depotRepo, JobAssetEquipment: econ.equipRepo,
	})
	if err != nil {
		return nil, err
	}
	challengeRuns, err := newChallengeRuns(db, challengeHOF, core, econ, battleAdapter, lobbyAdmissionAdapter{service: partyService, store: partyRepo, kind: party.KindChallenge}, normalPenaltyAdapter{timers: soc.timer}, admission.busy, helperToolNumbers(helperRepo), challengeTiers)
	if err != nil {
		return nil, err
	}
	// Roster writers serialize with the handoff of the run kind the lobby starts.
	partyService.SetLobbyBoundary(func(ctx context.Context, partyID string, fn func(context.Context) error) error {
		p, err := partyRepo.GetParty(ctx, partyID)
		if err == nil && p.Kind == party.KindChallenge {
			return challengeRuns.WithWaitingLobby(ctx, partyID, fn)
		}
		if err == nil && p.Kind == party.KindDungeon {
			return dungeonStages.runs.WithWaitingLobby(ctx, partyID, fn)
		}
		if err != nil && !errors.Is(err, party.ErrNotFound) {
			return err
		}
		return normalService.WithWaitingLobby(ctx, partyID, fn)
	})
	core.normalGuard = normalService.CheckMutation
	core.economy.SetMutationCheck(normalService.CheckMutation)
	baseBusy := admission.busy
	normalAvailable := func(ctx context.Context, actor string) error {
		c, err := core.charRepo.FindByID(ctx, actor)
		if err != nil {
			return err
		}
		run, err := normalService.GetActorRun(ctx, c.PlayerID, actor)
		if err != nil {
			return err
		}
		if run != nil {
			return party.ErrMemberBusy
		}
		return nil
	}
	soc.home.SetSleepAdmissionCheck(normalAvailable)
	admission.busy = func(ctx context.Context, actor string) error {
		if err := normalAvailable(ctx, actor); err != nil {
			return err
		}
		return baseBusy(ctx, actor)
	}
	soc.home.SetSleepPenaltyReader(func(ctx context.Context, actor string) (time.Time, bool, error) {
		c, err := core.charRepo.FindByID(ctx, actor)
		if err != nil {
			return time.Time{}, false, err
		}
		var until time.Time
		var pending bool
		facts, err := normalService.GetActorPenalty(ctx, c.PlayerID, actor)
		if err != nil {
			return time.Time{}, false, err
		}
		if facts != nil {
			until = facts.Recipient.PenaltyUntil
			pending = facts.Recipient.TimerPending
		}
		pvpUntil, pvpPending, err := pvpService.GetPendingSleepPenalty(ctx, actor)
		if err != nil {
			return time.Time{}, false, err
		}
		if pvpUntil.After(until) {
			until = pvpUntil
		}
		pending = pending || pvpPending
		return until, pending, nil
	})
	bossStore, err := database.NewRunRepository[boss.Run](db)
	if err != nil {
		return nil, err
	}
	bossService, err = boss.NewRunService(boss.RunConfig{
		Store: bossStore, Characters: core.charRepo, Inventories: core.invRepo, Builder: battleAdapter, Settler: battleAdapter,
		Jobs: core.jobCatalog, Penalty: normalPenaltyAdapter{timers: soc.timer}, Activity: core.activity, Clock: adventure.RealClock{},
		CheckEntry:  func(ctx context.Context, actor string) error { return admission.busy(ctx, actor) },
		UnsealClock: bossRepo,
		News: boss.NewsPublisherFunc(func(ctx context.Context, cat, title, content, author string, pubAt time.Time) error {
			_, err := soc.notification.PublishNews(ctx, cat, title, content, author, pubAt)
			return err
		}),
		JobAssetRunner: core.economy, JobAssetHelpers: helperToolNumbers(helperRepo), JobAssetDepots: econ.depotRepo, JobAssetEquipment: econ.equipRepo,
	})
	if err != nil {
		return nil, err
	}
	pvpRunStore, err := database.NewRunRepository[pvp.Run](db)
	if err != nil {
		return nil, err
	}
	pvpRuns, err := pvp.NewRunService(pvp.RunConfig{
		Store: pvpRunStore, Characters: core.charRepo, Inventories: core.invRepo, Builder: battleAdapter, Settler: battleAdapter,
		Jobs: core.jobCatalog, Lobby: pvpService, Prizes: pvpPrizeRemitter{remittances: econ.depotRepo, notifier: soc.home},
		Penalty: normalPenaltyAdapter{timers: soc.timer}, Activity: core.activity, Clock: adventure.RealClock{}, CheckEntry: gates(activityBusy, gvgLobbyBusy),
		JobAssetRunner: core.economy, JobAssetHelpers: helperToolNumbers(helperRepo), JobAssetDepots: econ.depotRepo, JobAssetEquipment: econ.equipRepo,
	})
	if err != nil {
		return nil, err
	}
	gvgRunStore, err := database.NewRunRepository[gvg.Run](db)
	if err != nil {
		return nil, err
	}
	gvgRuns, err := gvg.NewRunService(gvg.RunConfig{
		Store: gvgRunStore, Characters: core.charRepo, Inventories: core.invRepo, Builder: battleAdapter, Settler: battleAdapter,
		Jobs: core.jobCatalog, Lobby: gvgService, Rewards: gvgRepo,
		Penalty: normalPenaltyAdapter{timers: soc.timer}, Activity: core.activity, Clock: adventure.RealClock{}, CheckEntry: gates(activityBusy, pvpLobbyBusy),
		JobAssetRunner: core.economy, JobAssetHelpers: helperToolNumbers(helperRepo), JobAssetDepots: econ.depotRepo, JobAssetEquipment: econ.equipRepo,
	})
	if err != nil {
		return nil, err
	}
	// Lobbies see run-host enrollment of every kind, including a handed-off match.
	runEntry := func(ctx context.Context, actor string) error {
		active, err := normalService.HasActiveRun(ctx, actor)
		if err == nil && active {
			err = runhost.ErrBusy
		}
		return err
	}
	pvpService.SetEntryCheck(runEntry)
	gvgService.SetEntryCheck(runEntry)
	partyService.SetMemberActivityCheck(func(ctx context.Context, actor string) error { return admission.busy(ctx, actor) })
	partyService.SetLobbyDisposeHook(replayArchive.DeleteLobbyScenes)
	normalService.SetWaitingScenes(replayArchive.AdoptLobbyScenes)
	dungeonRuns, err := newDungeonRuns(db, core, econ, battleAdapter, lobbyAdmissionAdapter{service: partyService, store: partyRepo, kind: party.KindDungeon},
		normalPenaltyAdapter{timers: soc.timer}, onceQuota, func(ctx context.Context, actor string) error { return admission.busy(ctx, actor) }, helperToolNumbers(helperRepo))
	if err != nil {
		return nil, err
	}
	dungeonStages.runs = dungeonRuns
	if soc.placeLog != nil {
		// A waiting room's log opens its run's log (_battle.cgi:20).
		waitingLog := func(ctx context.Context, roomID string) ([]placelog.Entry, error) {
			return soc.placeLog.ReadAll(ctx, placelog.Place{Kind: placelog.KindQuestRoom, ID: roomID})
		}
		limit := soc.placeLog.Limit()
		normalService.SetWaitingLog(waitingLog)
		challengeRuns.SetWaitingLog(waitingLog)
		dungeonRuns.SetWaitingLog(waitingLog)
		pvpRuns.SetWaitingLog(waitingLog)
		gvgRuns.SetWaitingLog(waitingLog)
		normalService.SetLogLimit(limit)
		challengeRuns.SetLogLimit(limit)
		dungeonRuns.SetLogLimit(limit)
		pvpRuns.SetLogLimit(limit)
		gvgRuns.SetLogLimit(limit)
		bossService.SetLogLimit(limit)
	}

	return &cmbtServices{
		gems:        customSkillGemCatalog{catalog: gemCatalog},
		pvp:         pvpService,
		pvpRuns:     pvpRuns,
		gvgRuns:     gvgRuns,
		gvg:         gvgService,
		boss:        bossService,
		dungeon:     dungeonRuns,
		replay:      replayArchive,
		challenge:   challengeRuns,
		customSkill: customSkillService,
		party:       partyService,
		stages:      adventureStages,
		adv:         advService,
		record:      recordService,
		normal:      normalService,
		battle:      battleAdapter,
	}, nil
}
