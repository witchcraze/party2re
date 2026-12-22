package main

import (
	"context"
	"time"

	"github.com/witchcraze/party2re/internal/character"
	"github.com/witchcraze/party2re/internal/contest"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/logging"
	"github.com/witchcraze/party2re/internal/lottery"
	"github.com/witchcraze/party2re/internal/ranking"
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

	return soc.registerWorkerHandlers(misc.lottery, misc.contest)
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

func (s *socServices) registerWorkerHandlers(lotteryService *lottery.Service, contestService *contest.Service) error {
	if lotteryService != nil {
		draw := lottery.NewDrawHandler(lotteryService, lottery.WithScheduler(s.sched))
		if s.worker != nil {
			s.worker.RegisterHandler(lottery.ActionTypeTakarakujiDraw, draw)
			s.worker.RegisterReconciler(lottery.ActionTypeTakarakujiDraw, draw.Reconcile)
		}
		if s.sched != nil {
			if err := draw.Reconcile(context.Background()); err != nil {
				return err
			}
		}
	}
	if s.guild != nil {
		inactivity := guild.NewInactivityCheckHandler(s.guild, guild.WithScheduler(s.sched))
		if s.worker != nil {
			s.worker.RegisterHandler(guild.ActionTypeGuildInactivityCheck, inactivity)
			s.worker.RegisterReconciler(guild.ActionTypeGuildInactivityCheck, inactivity.Reconcile)
			s.worker.RegisterReconciler("guild_point_decay", s.guild.DecayDailyGuildPoints)
		}
		if s.sched != nil {
			if err := inactivity.Reconcile(context.Background()); err != nil {
				return err
			}
		}
	}
	if contestService != nil {
		handler := contest.NewContestSettlementHandler(contestService)
		if s.worker != nil {
			s.worker.RegisterHandler(contest.ActionTypeContestSettlement, handler)
			s.worker.RegisterReconciler(contest.ActionTypeContestSettlement, handler.Reconcile)
		}
		if s.sched != nil {
			if err := handler.Reconcile(context.Background()); err != nil {
				return err
			}
		}
	}
	return nil
}
