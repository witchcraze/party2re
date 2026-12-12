package main

import (
	"context"
	"database/sql"
	"errors"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/runhost"
)

// dungeonLobbyStages adapts the Dungeon map catalog to Party's Dungeon rooms.
// runs is set once the room library is composed, before any request.
type dungeonLobbyStages struct{ runs *dungeon.RunService }

func (s *dungeonLobbyStages) DungeonStageName(id string) (string, error) {
	d, err := s.runs.FindDungeon(id)
	return d.Name, lobbyStageErr(err)
}

// AdmitDungeonLeader words a too-low job level as the form's unavailable map
// (quest.cgi:536–541 says 冒険場所が異常です for both).
func (s *dungeonLobbyStages) AdmitDungeonLeader(id string, c corecharacter.Character) (bool, error) {
	d, err := s.runs.AdmitLeader(id, c)
	return d.Once, lobbyStageErr(err)
}

func lobbyStageErr(err error) error {
	if errors.Is(err, dungeon.ErrDungeonNotFound) || errors.Is(err, dungeon.ErrJobLevelRequired) {
		return errors.Join(party.ErrStageNotFound, err)
	}
	return err
}

// newDungeonRuns composes the Dungeon room library on the shared run host;
// lobby starts hand off a Dungeon room's roster.
func newDungeonRuns(db *sql.DB, core *coreServices, econ *econServices, builder *battle.Service, lobby runhost.Lobby, penalty runhost.Penalty,
	quota *timer.OnceQuota, checkEntry func(context.Context, string) error, helpers func(context.Context) ([]int, error)) (*dungeon.RunService, error) {
	store, err := database.NewRunRepository[dungeon.Run](db)
	if err != nil {
		return nil, err
	}
	return dungeon.NewRunService(dungeon.RunConfig{
		Store: store, Characters: core.charRepo, Inventories: core.invRepo, Builder: builder, Settler: builder,
		Jobs: core.jobCatalog, Admission: lobby, Penalty: penalty, Activity: core.activity, Clock: adventure.RealClock{}, CheckEntry: checkEntry, Quota: quota,
		JobAssetRunner: core.economy, JobAssetHelpers: helpers, JobAssetDepots: econ.depotRepo, JobAssetEquipment: econ.equipRepo,
	})
}
