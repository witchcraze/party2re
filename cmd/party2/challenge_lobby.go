package main

import (
	"context"
	"database/sql"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/battle"
	"github.com/witchcraze/party2re/internal/challenge"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/runhost"
)

// challengeLobbyStages adapts the Challenge stage catalog to Party's Challenge rooms.
type challengeLobbyStages struct {
	tiers map[string]challenge.ChallengeTier
	hof   challenge.HallOfFame
}

func (s challengeLobbyStages) FindChallengeStage(id string) (party.ChallengeStage, error) {
	t, ok := s.tiers[id]
	if !ok {
		return party.ChallengeStage{}, party.ErrStageNotFound
	}
	return party.ChallengeStage{Name: t.Name, MaxMembers: t.MaxParticipants, NeedJoin: t.NeedJoin}, nil
}

func (s challengeLobbyStages) AdmitChallengeMember(id string, c corecharacter.Character, creator bool) error {
	t, ok := s.tiers[id]
	if !ok {
		return party.ErrStageNotFound
	}
	return t.Admit(c, creator)
}

func (s challengeLobbyStages) ChallengeRecord(ctx context.Context, stageID string) (int, error) {
	return challenge.ReadStageRecord(ctx, s.hof, stageID)
}

// newChallengeRuns composes the Challenge room library on the shared run host:
// the Challenge repository keeps the hall of fame, and lobby starts hand off a
// Challenge room's roster.
func newChallengeRuns(db *sql.DB, hof challenge.HallOfFame, core *coreServices, econ *econServices, builder *battle.Service, lobby runhost.Lobby, penalty runhost.Penalty,
	checkEntry func(context.Context, string) error, helpers func(context.Context) ([]int, error), tiers map[string]challenge.ChallengeTier) (*challenge.RunService, error) {
	store, err := database.NewRunRepository[challenge.Run](db)
	if err != nil {
		return nil, err
	}
	return challenge.NewRunService(challenge.RunConfig{
		Store: store, Characters: core.charRepo, Inventories: core.invRepo, Builder: builder, Settler: builder, HallOfFame: hof,
		Jobs: core.jobCatalog, Admission: lobby, Penalty: penalty, Activity: core.activity, Clock: adventure.RealClock{},
		CheckEntry: checkEntry, Tiers: tiers,
		JobAssetRunner: core.economy, JobAssetHelpers: helpers, JobAssetDepots: econ.depotRepo, JobAssetEquipment: econ.equipRepo,
	})
}
