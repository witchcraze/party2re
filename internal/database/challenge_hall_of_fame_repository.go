package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"

	"github.com/witchcraze/party2re/internal/challenge"
)

// RaiseHallOfFame replaces a tier's record only with a higher round, so a
// concurrent lower record never overwrites it. It reports whether it wrote.
// Transaction: RunInTx (joins the run settlement transaction).
func (r *ChallengeRepository) RaiseHallOfFame(ctx context.Context, entry challenge.HallOfFameEntry) (bool, error) {
	if entry.HighestRound < 0 || entry.HighestRound > math.MaxInt32 {
		return false, errors.New("challenge record round is outside the supported range")
	}
	members, err := json.Marshal(entry.Members)
	if err != nil {
		return false, err
	}
	var raised bool
	err = RunInTx(ctx, r.db, func(ctx context.Context) error {
		e := ExecutorFromContext(ctx, r.db)
		// Lock or seed the row. The provisional round is below every valid record, including zero.
		if _, err := e.ExecContext(ctx, `
			INSERT INTO challenge_hall_of_fame (tier_id, highest_round, party_name, members_json)
			VALUES (?, -1, '', '[]') ON DUPLICATE KEY UPDATE tier_id = tier_id`, entry.TierID); err != nil {
			return err
		}
		res, err := e.ExecContext(ctx, `
			UPDATE challenge_hall_of_fame
			SET highest_round = ?, party_name = ?, party_color = ?, cleared_at = ?, members_json = ?
			WHERE tier_id = ? AND highest_round < ?`,
			entry.HighestRound, entry.PartyName, entry.PartyColor, entry.ClearedAt, string(members), entry.TierID, entry.HighestRound)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		raised = n == 1
		return err
	})
	return err == nil && raised, err
}

// GetHallOfFame retrieves the current record-holding party for a challenge tier.
func (r *ChallengeRepository) GetHallOfFame(ctx context.Context, tierID string) (*challenge.HallOfFameEntry, error) {
	query := `
		SELECT tier_id, highest_round, party_name, party_color, cleared_at, members_json
		FROM challenge_hall_of_fame
		WHERE tier_id = ?
	`
	var entry challenge.HallOfFameEntry
	var membersJSON string

	err := ExecutorFromContext(ctx, r.db).QueryRowContext(ctx, query, tierID).Scan(
		&entry.TierID,
		&entry.HighestRound,
		&entry.PartyName,
		&entry.PartyColor,
		&entry.ClearedAt,
		&membersJSON,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	var members []challenge.HallOfFameMember
	err = json.Unmarshal([]byte(membersJSON), &members)
	if err != nil {
		return nil, err
	}
	entry.Members = members

	return &entry, nil
}

// ListHallOfFame returns all Hall of Fame records ordered by tier.
func (r *ChallengeRepository) ListHallOfFame(ctx context.Context) ([]challenge.HallOfFameEntry, error) {
	query := `
		SELECT tier_id, highest_round, party_name, party_color, cleared_at, members_json
		FROM challenge_hall_of_fame
		ORDER BY tier_id ASC
	`
	rows, err := ExecutorFromContext(ctx, r.db).QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []challenge.HallOfFameEntry
	for rows.Next() {
		var entry challenge.HallOfFameEntry
		var membersJSON string
		if err := rows.Scan(
			&entry.TierID,
			&entry.HighestRound,
			&entry.PartyName,
			&entry.PartyColor,
			&entry.ClearedAt,
			&membersJSON,
		); err != nil {
			return nil, err
		}
		var members []challenge.HallOfFameMember
		err = json.Unmarshal([]byte(membersJSON), &members)
		if err != nil {
			return nil, err
		}
		entry.Members = members
		list = append(list, entry)
	}
	return list, rows.Err()
}
