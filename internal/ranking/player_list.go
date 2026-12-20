package ranking

import (
	"context"
	"time"
)

// PlayerListEntry is one row of the public player list (login.cgi write_player_list_html).
type PlayerListEntry struct {
	CharacterID   string `json:"character_id"`
	CharacterName string `json:"character_name"`
	Color         string `json:"color"`
	Icon          string `json:"icon"`
	Gender        string `json:"gender"`
	GuildName     string `json:"guild_name"`
	Level         int    `json:"level"`
	JobChanges    int    `json:"job_changes"`
	JobID         string `json:"job_id"`
	SP            int    `json:"sp"`
	OldJobID      string `json:"old_job_id"`
	OldSP         int    `json:"old_sp"`
	MaxHP         int    `json:"max_hp"`
	MaxMP         int    `json:"max_mp"`
	Attack        int    `json:"attack"`
	Defense       int    `json:"defense"`
	Agility       int    `json:"agility"`
	Gold          int64  `json:"gold"`
	Coins         int64  `json:"coins"`
	SmallMedals   int    `json:"small_medals"`
	WeaponID      string `json:"weapon_id"`
	ArmorID       string `json:"armor_id"`
	ItemID        string `json:"item_id"`
	MonsterKills  int    `json:"monster_kills"`
	PlayerKills   int    `json:"player_kills"`
	SealCount     int    `json:"seal_count"`    // 封印, hero_c
	ReleaseCount  int    `json:"release_count"` // 解放, mao_c
	CasinoWins    int    `json:"casino_wins"`
	// LastSavedAt is nil while only a migration has dated the character.
	LastSavedAt *time.Time `json:"last_saved_at,omitempty"`
}

// GetPlayerList pages the published player list, ordered by job changes and then level.
func (s *Service) GetPlayerList(ctx context.Context, limit, offset int) (RankingPage[PlayerListEntry], error) {
	return snapshotPage[PlayerListEntry](ctx, s, RankingTypePlayerList, limit, offset)
}
