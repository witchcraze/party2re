package main

import (
	"context"
	"database/sql"
	"errors"

	"github.com/witchcraze/party2re/internal/character"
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

func (s *dungeonLobbyStages) FindDungeonStage(id string) (party.DungeonStage, error) {
	d, err := s.runs.FindDungeon(id)
	if err != nil {
		return party.DungeonStage{}, lobbyStageErr(err)
	}
	floorName, roundLimit := d.InitialFloorHeader()
	return party.DungeonStage{Name: d.Name, InitialFloorName: floorName, InitialRoundLimit: roundLimit}, nil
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
func newDungeonRuns(db *sql.DB, common runhost.Common, lobby runhost.Lobby, quota *timer.OnceQuota, presence *character.PresenceService) (*dungeon.RunService, error) {
	store, err := database.NewRunRepository[dungeon.Run](db)
	if err != nil {
		return nil, err
	}
	return dungeon.NewRunService(dungeon.RunConfig{
		Common: common, Store: store, Admission: lobby, Quota: quota,
		LoginMessage: func(ctx context.Context, id string) (string, error) {
			state, err := presence.State(ctx, id)
			return state.LoginMessage, err
		},
	})
}
