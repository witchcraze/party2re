package main

import (
	"context"
	"time"

	"github.com/witchcraze/party2re/internal/chapel"
	"github.com/witchcraze/party2re/internal/character"
	"github.com/witchcraze/party2re/internal/contest"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/logging"
	"github.com/witchcraze/party2re/internal/lottery"
	"github.com/witchcraze/party2re/internal/ranking"
	"github.com/witchcraze/party2re/internal/scheduling"
)

func registerWorkers(soc *socServices, cmbt *cmbtServices, misc *miscServices) error {
	if err := registerRankingWorker(soc); err != nil {
		return err
	}
	if cmbt.pvp != nil {
		soc.worker.RegisterReconciler("pvp_inactivity_sweep", cmbt.pvp.SweepInactiveRooms)
	}
	if misc.casino != nil {
		soc.worker.RegisterReconciler("casino_room_idle_sweep", misc.casino.PurgeIdleRooms)
	}
	if cmbt.party != nil {
		soc.worker.RegisterReconciler("party_lobby_idle_sweep", cmbt.party.SweepIdle)
	}
	if cmbt.normal != nil {
		soc.worker.RegisterReconciler("normal_run_idle_sweep", cmbt.normal.SweepIdle)
	}
	if cmbt.challenge != nil {
		soc.worker.RegisterReconciler("challenge_run_idle_sweep", cmbt.challenge.SweepIdle)
	}
	if cmbt.boss != nil {
		soc.worker.RegisterReconciler("boss_run_idle_sweep", cmbt.boss.SweepIdle)
	}
	if cmbt.pvpRuns != nil {
		soc.worker.RegisterReconciler("pvp_run_idle_sweep", cmbt.pvpRuns.SweepIdle)
	}
	if cmbt.gvg != nil {
		soc.worker.RegisterReconciler("gvg_lobby_idle_sweep", cmbt.gvg.SweepIdle)
	}
	if cmbt.gvgRuns != nil {
		soc.worker.RegisterReconciler("gvg_run_idle_sweep", cmbt.gvgRuns.SweepIdle)
	}
	if cmbt.dungeon != nil {
		soc.worker.RegisterReconciler("dungeon_run_idle_sweep", cmbt.dungeon.SweepIdle)
	}

	soc.registerWorkerHandlers(misc.chapel, misc.lottery, misc.contest)

	if soc.sched != nil && misc.lottery != nil {
		if err := wireTakarakujiDrawing(soc.sched, misc.lottery); err != nil {
			return err
		}
	}
	if soc.sched != nil && soc.guild != nil {
		if err := wireGuildInactivityCheck(soc.sched, soc.guild); err != nil {
			return err
		}
		if err := wireGuildPointDecay(soc.sched, soc.guild); err != nil {
			return err
		}
	}
	if soc.sched != nil && misc.contest != nil {
		if err := wireContestSettlement(soc.sched, misc.contest); err != nil {
			return err
		}
	}
	return nil
}

// registerInactivityExpiry registers the handler even while disabled, so a run reserved
// before disabling completes without deleting anything.
func registerInactivityExpiry(core *coreServices, soc *socServices, retention time.Duration, logger logging.Logger) error {
	expiry, err := character.NewInactivityExpiry(core.charService, normalWriter(core), soc.sched, retention, logger, nil)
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

// wireContestSettlement enqueues the contest settlement action if not already scheduled.
func wireContestSettlement(sched *scheduling.Service, contestSvc *contest.Service) error {
	if contestSvc == nil {
		return nil
	}
	if sched != nil {
		contestSvc.SetScheduler(sched)
	}
	return contestSvc.ReconcileSettlementSchedule(context.Background())
}

// wireGuildInactivityCheck ensures the daily JST midnight inactivity check is scheduled.
func wireGuildInactivityCheck(sched *scheduling.Service, guildSvc *guild.Service) error {
	return guild.NewInactivityCheckHandler(guildSvc, guild.WithScheduler(sched)).Reconcile(context.Background())
}

// wireGuildPointDecay ensures the daily JST midnight guild point decay is scheduled.
func wireGuildPointDecay(sched *scheduling.Service, guildSvc *guild.Service) error {
	return guild.NewPointDecayHandler(guildSvc, guild.WithPointDecayScheduler(sched)).Reconcile(context.Background())
}

// wireTakarakujiDrawing enqueues the recurring Takarakuji drawing action if not already scheduled.
func wireTakarakujiDrawing(sched *scheduling.Service, lotterySvc *lottery.Service) error {
	return lottery.NewDrawHandler(lotterySvc, lottery.WithScheduler(sched)).Reconcile(context.Background())
}

func registerRankingWorker(soc *socServices) error {
	weekly := ranking.NewRotateWeeklyHandler(soc.ranking, soc.sched)
	if err := weekly.Reconcile(context.Background()); err != nil {
		return err
	}
	soc.worker.RegisterHandler(ranking.RankingActionTypeRotateWeekly, weekly)
	soc.worker.RegisterReconciler(ranking.RankingActionTypeRotateWeekly, weekly.Reconcile)
	daily := ranking.NewRefreshHandler(soc.ranking, ranking.WithRefreshScheduler(soc.sched))
	if err := daily.Reconcile(context.Background()); err != nil {
		return err
	}
	soc.worker.RegisterHandler(ranking.RankingActionTypeRefresh, daily)
	soc.worker.RegisterReconciler(ranking.RankingActionTypeRefresh, daily.Reconcile)
	return nil
}

func (s *socServices) registerWorkerHandlers(chapelService *chapel.Service, lotteryService *lottery.Service, contestService *contest.Service) {
	if s.worker != nil {
		if chapelService != nil {
			s.worker.RegisterHandler(chapel.ActionTypeChapelReset, chapel.NewResetHandler())
		}
		if lotteryService != nil {
			draw := lottery.NewDrawHandler(lotteryService, lottery.WithScheduler(s.sched))
			s.worker.RegisterHandler(lottery.ActionTypeTakarakujiDraw, draw)
			s.worker.RegisterReconciler(lottery.ActionTypeTakarakujiDraw, draw.Reconcile)
		}
		if s.guild != nil {
			inactivity := guild.NewInactivityCheckHandler(s.guild, guild.WithScheduler(s.sched))
			s.worker.RegisterHandler(guild.ActionTypeGuildInactivityCheck, inactivity)
			s.worker.RegisterReconciler(guild.ActionTypeGuildInactivityCheck, inactivity.Reconcile)

			decay := guild.NewPointDecayHandler(s.guild, guild.WithPointDecayScheduler(s.sched))
			s.worker.RegisterHandler(guild.ActionTypeGuildPointDecay, decay)
			s.worker.RegisterReconciler(guild.ActionTypeGuildPointDecay, decay.Reconcile)
		}
		if contestService != nil {
			handler := contest.NewContestSettlementHandler(contestService, contest.WithScheduler(s.sched))
			s.worker.RegisterHandler(contest.ActionTypeContestSettlement, handler)
			s.worker.RegisterReconciler(contest.ActionTypeContestSettlement, handler.Reconcile)
		}
	}
}
