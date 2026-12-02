package party

import corecharacter "github.com/witchcraze/party2re/internal/core/character"

// KindDungeon marks a Dungeon room (quest.cgi dungeon, type 2) waiting for its
// members before the run host takes it over.
const KindDungeon = "dungeon"

// DungeonStages supplies the Dungeon maps a lobby may be created on.
type DungeonStages interface {
	// AdmitDungeonLeader returns the map's name when c may create its room
	// (quest.cgi:536–541); joiners are not gated (add_member).
	AdmitDungeonLeader(stageID string, c corecharacter.Character) (string, error)
	DungeonStageName(stageID string) (string, error)
}

// WithDungeonStages enables Dungeon rooms.
func WithDungeonStages(stages DungeonStages) Option {
	return func(s *Service) { s.dungeonStages = stages }
}

func (s *Service) dungeonStageName(id string) (string, error) {
	if s.dungeonStages == nil {
		return "", ErrStageNotFound
	}
	return s.dungeonStages.DungeonStageName(id)
}
