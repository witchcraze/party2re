package dungeon

import (
	"context"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
)

// ListDungeons is the ＠ダンジョン form's map list (quest.cgi tsukuru,
// 208–273) in catalog order: maps whose leader job level viewer meets, and a
// Once map only while viewer's once quota is unused.
func (s *RunService) ListDungeons(ctx context.Context, viewer corecharacter.Character) ([]Dungeon, error) {
	out := make([]Dungeon, 0, len(s.cfg.Dungeons))
	for _, d := range s.cfg.Dungeons {
		if d.suspended || viewer.JobLevel < d.LeaderJobLevel {
			continue
		}
		if d.Once {
			if s.cfg.Quota == nil {
				continue
			}
			used, err := s.cfg.Quota.Used(ctx, viewer.ID)
			if err != nil {
				return nil, err
			}
			if used {
				continue
			}
		}
		out = append(out, d)
	}
	return out, nil
}

// AdmitLeader is the ＠ダンジョン form's map check for a room's creator
// (quest.cgi:536–541): an available catalog map whose leader job level c meets.
func (s *RunService) AdmitLeader(stageID string, c corecharacter.Character) (Dungeon, error) {
	d, err := s.FindDungeon(stageID)
	if err != nil {
		return Dungeon{}, err
	}
	if d.suspended {
		return Dungeon{}, ErrDungeonNotFound
	}
	if c.JobLevel < d.LeaderJobLevel {
		return Dungeon{}, ErrJobLevelRequired
	}
	return d, nil
}

// FindDungeon returns a catalog map.
func (s *RunService) FindDungeon(stageID string) (Dungeon, error) {
	d, ok := s.dungeons[stageID]
	if !ok {
		return Dungeon{}, ErrDungeonNotFound
	}
	return d, nil
}
