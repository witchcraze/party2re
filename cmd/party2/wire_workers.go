package main

import (
	"context"
	"time"

	"github.com/witchcraze/party2re/internal/casino"
	"github.com/witchcraze/party2re/internal/character"
	"github.com/witchcraze/party2re/internal/contest"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/logging"
	"github.com/witchcraze/party2re/internal/lottery"
	"github.com/witchcraze/party2re/internal/ranking"
	"github.com/witchcraze/party2re/internal/scheduling"
)

func registerWorkers(soc *socServices, cmbt *cmbtServices, misc *miscServices) error {
	if err := registerRankingWorker(soc); err != nil {
		return err
	}
	soc.worker.RegisterReconciler("pvp_inactivity_sweep", cmbt.pvp.SweepInactiveRooms)
	registerCasinoIdleSweep(soc.worker, misc.casino)
	soc.worker.RegisterReconciler("party_lobby_idle_sweep", cmbt.party.SweepIdle)
	soc.worker.RegisterReconciler("normal_run_idle_sweep", cmbt.normal.SweepIdle)
	soc.worker.RegisterReconciler("challenge_run_idle_sweep", cmbt.challenge.SweepIdle)
	soc.worker.RegisterReconciler("boss_run_idle_sweep", cmbt.boss.SweepIdle)
	soc.worker.RegisterReconciler("pvp_run_idle_sweep", cmbt.pvpRuns.SweepIdle)
	registerGvGIdleSweep(soc.worker, cmbt.gvg)
	soc.worker.RegisterReconciler("gvg_run_idle_sweep", cmbt.gvgRuns.SweepIdle)
	soc.worker.RegisterReconciler("dungeon_run_idle_sweep", cmbt.dungeon.SweepIdle)
	soc.worker.RegisterReconciler("news_expiry", soc.notification.DeleteExpiredNews)
	if err := registerLotteryWorker(soc, misc.lottery); err != nil {
		return err
	}
	if err := registerGuildWorker(soc); err != nil {
		return err
	}
	return registerContestWorker(soc.worker, misc.contest)
}

func registerCasinoIdleSweep(worker *scheduling.Worker, svc *casino.Service) {
	worker.RegisterReconciler("casino_room_idle_sweep", svc.PurgeIdleRooms)
}

func registerGvGIdleSweep(worker *scheduling.Worker, svc *gvg.Service) {
	worker.RegisterReconciler("gvg_lobby_idle_sweep", svc.SweepIdle)
}

// registerInactivityExpiry registers the handler even while disabled, so a run reserved
// before disabling completes without deleting anything.
func registerInactivityExpiry(core *coreServices, soc *socServices, retention time.Duration, logger logging.Logger) error {
	expiry, err := character.NewInactivityExpiry(core.playerService, core.charRepo, soc.sched, retention, logger, nil)
	if err != nil {
		return err
	}
	if err := expiry.Reconcile(context.Background()); err != nil {
		return err
	}
	soc.worker.RegisterHandler(character.ActionTypeInactivityExpiry, expiry)
	soc.worker.RegisterReconciler(character.ActionTypeInactivityExpiry, expiry.Reconcile)
	return nil
}

func registerRankingWorker(soc *socServices) error {
	weekly, err := ranking.NewRotateWeeklyHandler(soc.ranking, soc.sched)
	if err != nil {
		return err
	}
	if err := weekly.Reconcile(context.Background()); err != nil {
		return err
	}
	soc.worker.RegisterHandler(ranking.RankingActionTypeRotateWeekly, weekly)
	soc.worker.RegisterReconciler(ranking.RankingActionTypeRotateWeekly, weekly.Reconcile)
	daily, err := ranking.NewRefreshHandler(soc.ranking, soc.sched)
	if err != nil {
		return err
	}
	if err := daily.Reconcile(context.Background()); err != nil {
		return err
	}
	soc.worker.RegisterHandler(ranking.RankingActionTypeRefresh, daily)
	soc.worker.RegisterReconciler(ranking.RankingActionTypeRefresh, daily.Reconcile)
	return nil
}

func registerLotteryWorker(soc *socServices, lotteryService *lottery.Service) error {
	draw, err := lottery.NewDrawHandler(lotteryService, soc.sched)
	if err != nil {
		return err
	}
	// Reserve only: drawing here would let one failed draw keep the server from starting.
	if err := draw.Reserve(context.Background()); err != nil {
		return err
	}
	soc.worker.RegisterHandler(lottery.ActionTypeTakarakujiDraw, draw)
	soc.worker.RegisterReconciler(lottery.ActionTypeTakarakujiDraw, draw.Reconcile)
	return nil
}

func registerGuildWorker(soc *socServices) error {
	inactivity, err := guild.NewInactivityCheckHandler(soc.guild, soc.sched)
	if err != nil {
		return err
	}
	if err := inactivity.Reconcile(context.Background()); err != nil {
		return err
	}
	soc.worker.RegisterHandler(guild.ActionTypeGuildInactivityCheck, inactivity)
	soc.worker.RegisterReconciler(guild.ActionTypeGuildInactivityCheck, inactivity.Reconcile)
	soc.worker.RegisterReconciler("guild_point_decay", soc.guild.DecayDailyGuildPoints)
	return nil
}

func registerContestWorker(worker *scheduling.Worker, contestService *contest.Service) error {
	handler, err := contest.NewContestSettlementHandler(contestService)
	if err != nil {
		return err
	}
	// Reserve only: settling here would let one failed settlement keep the server from starting.
	if err := contestService.ReconcileSettlementSchedule(context.Background()); err != nil {
		return err
	}
	worker.RegisterHandler(contest.ActionTypeContestSettlement, handler)
	worker.RegisterReconciler(contest.ActionTypeContestSettlement, handler.Reconcile)
	return nil
}
