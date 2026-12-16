package party

import corecharacter "github.com/witchcraze/party2re/internal/core/character"

// KindDungeon marks a Dungeon room (quest.cgi dungeon, type 2) waiting for its
// members before the run host takes it over.
const KindDungeon = "dungeon"

// DungeonStage holds the stage facts a Dungeon waiting lobby needs.
type DungeonStage struct {
	Name              string
	InitialFloorName  string
	InitialRoundLimit int
}

// DungeonStages supplies the Dungeon maps a lobby may be created on.
type DungeonStages interface {
	// AdmitDungeonLeader reports whether the map consumes the leader's once
	// quota when c may create its room (quest.cgi:536–541,653); joiners are
	// not gated (add_member).
	AdmitDungeonLeader(stageID string, c corecharacter.Character) (once bool, err error)
	FindDungeonStage(stageID string) (DungeonStage, error)
}

// WithDungeonStages enables Dungeon rooms.
func WithDungeonStages(stages DungeonStages) Option {
	return func(s *Service) { s.dungeonStages = stages }
}

func (s *Service) findDungeonStage(id string) (DungeonStage, error) {
	if s.dungeonStages == nil {
		return DungeonStage{}, ErrStageNotFound
	}
	return s.dungeonStages.FindDungeonStage(id)
}
