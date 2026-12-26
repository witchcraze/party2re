package database

import (
	"context"
	"database/sql"
	"errors"
)

// QuestNameRepository finds live quests by name in the SQL room stores.
type QuestNameRepository struct{ db *sql.DB }

func NewQuestNameRepository(db *sql.DB) (*QuestNameRepository, error) {
	if db == nil {
		return nil, errors.New("database is nil")
	}
	return &QuestNameRepository{db: db}, nil
}

// InUse reports whether an enrolled run or a claimed Colosseum room has name.
// One statement reads both, so a match being handed to its run is always seen.
func (r *QuestNameRepository) InUse(ctx context.Context, name string) (bool, error) {
	var inUse bool
	err := ExecutorFromContext(ctx, r.db).QueryRowContext(ctx, `SELECT EXISTS (
	SELECT 1 FROM run_enrollments e JOIN runs r ON r.run_id = e.run_id
	WHERE BINARY JSON_VALUE(r.state_json, '$.admission.name') = BINARY ?
) OR EXISTS (
	SELECT 1 FROM pvp_character_claims c JOIN pvp_room_transitions t ON t.room_id = c.room_id
	WHERE JSON_VALUE(t.transition_json, '$.Detail.room.status') <> 'disbanded'
	AND BINARY JSON_VALUE(t.transition_json, '$.Detail.room.name') = BINARY ?
)`, name, name).Scan(&inUse)
	return inUse, err
}
