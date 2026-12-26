package battle

import (
	"context"
	"errors"
	"strings"
)

// ErrMonsterBoxFull is returned or matched when a character's monster box is at capacity.
var ErrMonsterBoxFull = errors.New("monster box full")

// MonsterTameResult contains the outcome of a monster rising / taming attempt.
type MonsterTameResult struct {
	MonsterID   string `json:"monster_id"`
	MonsterName string `json:"monster_name"`
	Success     bool   `json:"success"`
	BoxFull     bool   `json:"box_full"`
	TamerName   string `json:"tamer_name"`
	// Registered: the monster is new to the book; Completed: it completed the book.
	Registered bool `json:"registered,omitempty"`
	Completed  bool `json:"completed,omitempty"`
}

// MonsterTamer handles saving a tamed monster to storage.
type MonsterTamer interface {
	TameMonster(ctx context.Context, characterID, monsterID, customName string) error
}

// Blessing identifies the active combat effect. Its zero value grants no bonus.
type Blessing uint8

const (
	BlessingNone Blessing = iota
	BlessingGold
	BlessingExp
	BlessingMonster
	BlessingTreasure
)

func ActiveBlessing(ctx context.Context, provider BlessingProvider, characterID string) (Blessing, error) {
	if provider == nil {
		return BlessingNone, nil
	}
	return provider.GetActiveBlessing(ctx, characterID)
}

// BlessingProvider queries active chapel blessings for a character.
type BlessingProvider interface {
	GetActiveBlessing(ctx context.Context, characterID string) (Blessing, error)
}

// DefeatedMonsterRecord contains snapshot data of a defeated monster for the monster book.
type DefeatedMonsterRecord struct {
	MonsterID        string
	SpeciesID        string `json:",omitempty"`
	MonsterName      string
	Habitat          string
	Icon             string
	Strong           int
	HP               int
	MP               int
	Attack           int
	Defense          int
	Agility          int
	ExperienceReward int
	GoldReward       int
}

// MonsterDefeatRecorder registers defeated monsters into the monster book and
// reports whether the entry is new and whether it completed the book.
type MonsterDefeatRecorder interface {
	RecordMonsterDefeat(ctx context.Context, characterID string, record DefeatedMonsterRecord) (added, completed bool, err error)
}

// Strong calculates combat strength metric matching legacy Perl CGI (party2/lib/_battle.cgi:1380-1383):
// int(mhp + mmp + at + df * 0.5 + ag)
func Strong(mhp, mmp, at, df, ag int) int {
	return int(float64(mhp) + float64(mmp) + float64(at) + float64(df)*0.5 + float64(ag))
}

// IsStrongEnemy determines whether an enemy is considered "strong" relative to the player:
// strong(enemy) > strong(player) * 0.5
func IsStrongEnemy(enemyStrong, playerStrong int) bool {
	return float64(enemyStrong) > float64(playerStrong)*0.5
}

// CalculateTamePar computes the recruitment probability parameter $par (out of 200)
// matching legacy party2/lib/_battle.cgi:230-240.
func CalculateTamePar(
	isStrong bool,
	jobID string,
	hasMonsterFood bool,
	hasMonsterBlessing bool,
	hasDragonRulerSet bool,
	isCaptured bool,
) float64 {
	par := 2.0 // Base: enemy is weaker
	if isStrong {
		// Strong enemy: par drops to 1, unless player is Monster Tamer (job-12)
		if jobID == "job-12" || jobID == "12" {
			par = 2.0
		} else {
			par = 1.0
		}
	}

	if hasMonsterFood {
		par += 2.0
	}
	if hasMonsterBlessing {
		par += 0.5
	}
	if hasDragonRulerSet {
		par += 0.5
	}
	if isCaptured {
		par += 4.0
	}
	return par
}

// CleanMonsterName cleans legacy prefixes and suffixes from monster names.
// e.g. "@スライムA" -> "スライム", "スライムB" -> "スライム"
func CleanMonsterName(name string) string {
	name = strings.TrimPrefix(name, "@")
	name = strings.TrimSpace(name)
	if len(name) > 1 {
		last := name[len(name)-1]
		if last >= 'A' && last <= 'Z' {
			name = strings.TrimSpace(name[:len(name)-1])
		}
	}
	return name
}

// ParseDefeatedMonsterID extracts the canonical monster ID from participant IDs
// e.g. "monster-002-f1-1" -> "monster-002"
func ParseDefeatedMonsterID(id string) string {
	if strings.HasPrefix(id, "monster-") {
		parts := strings.Split(id, "-")
		if len(parts) >= 2 {
			return parts[0] + "-" + parts[1]
		}
	}
	return id
}
