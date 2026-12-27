package ranking

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/witchcraze/party2re/internal/core/item"
	corejob "github.com/witchcraze/party2re/internal/core/job"
)

// ErrInvalidPlayerListColumn rejects a column the player list does not have.
var ErrInvalidPlayerListColumn = errors.New("invalid player list column")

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

// playerListColumns orders the list by each column of the original page, named by its response
// field. Text compares as printed but without case, as the original's sorter does.
var playerListColumns = map[string]func(list []PlayerListEntry, descending bool, limit, offset int) []PlayerListEntry{
	"character_name": orderedBy(func(e *PlayerListEntry) string { return strings.ToLower(e.CharacterName) }),
	"gender":         orderedBy(func(e *PlayerListEntry) string { return e.Gender }),
	"guild_name":     orderedBy(func(e *PlayerListEntry) string { return strings.ToLower(e.GuildName) }),
	"level":          orderedBy(func(e *PlayerListEntry) int { return e.Level }),
	"job_changes":    orderedBy(func(e *PlayerListEntry) int { return e.JobChanges }),
	"job_name":       orderedBy(func(e *PlayerListEntry) string { return printedJob(e.JobID, e.SP) }),
	"old_job_name":   orderedBy(func(e *PlayerListEntry) string { return printedJob(e.OldJobID, e.OldSP) }),
	"max_hp":         orderedBy(func(e *PlayerListEntry) int { return e.MaxHP }),
	"max_mp":         orderedBy(func(e *PlayerListEntry) int { return e.MaxMP }),
	"attack":         orderedBy(func(e *PlayerListEntry) int { return e.Attack }),
	"defense":        orderedBy(func(e *PlayerListEntry) int { return e.Defense }),
	"agility":        orderedBy(func(e *PlayerListEntry) int { return e.Agility }),
	"gold":           orderedBy(func(e *PlayerListEntry) int64 { return e.Gold }),
	"coins":          orderedBy(func(e *PlayerListEntry) int64 { return e.Coins }),
	"small_medals":   orderedBy(func(e *PlayerListEntry) int { return e.SmallMedals }),
	"weapon_name":    orderedBy(func(e *PlayerListEntry) string { return printedItem(e.WeaponID) }),
	"armor_name":     orderedBy(func(e *PlayerListEntry) string { return printedItem(e.ArmorID) }),
	"item_name":      orderedBy(func(e *PlayerListEntry) string { return printedItem(e.ItemID) }),
	"monster_kills":  orderedBy(func(e *PlayerListEntry) int { return e.MonsterKills }),
	"player_kills":   orderedBy(func(e *PlayerListEntry) int { return e.PlayerKills }),
	"seal_count":     orderedBy(func(e *PlayerListEntry) int { return e.SealCount }),
	"release_count":  orderedBy(func(e *PlayerListEntry) int { return e.ReleaseCount }),
	"casino_wins":    orderedBy(func(e *PlayerListEntry) int { return e.CasinoWins }),
	// The original prints no year and so sorts its dates as text; this list shows the full time.
	"last_saved_at": orderedBy(func(e *PlayerListEntry) int64 {
		if e.LastSavedAt == nil {
			return 0
		}
		return e.LastSavedAt.Unix()
	}),
}

// orderedBy sorts references and copies only the page, since the published list is shared; ties keep the opening order.
func orderedBy[K cmp.Ordered](key func(*PlayerListEntry) K) func([]PlayerListEntry, bool, int, int) []PlayerListEntry {
	return func(list []PlayerListEntry, descending bool, limit, offset int) []PlayerListEntry {
		type row struct {
			key   K
			entry *PlayerListEntry
		}
		rows := make([]row, len(list))
		for i := range list {
			rows[i] = row{key(&list[i]), &list[i]}
		}
		slices.SortStableFunc(rows, func(a, b row) int {
			if descending {
				a, b = b, a
			}
			return cmp.Compare(a.key, b.key)
		})
		rows = paginateSlice(rows, limit, offset)
		page := make([]PlayerListEntry, len(rows))
		for i, r := range rows {
			page[i] = *r.entry
		}
		return page
	}
}

var jobCatalog = sync.OnceValues(corejob.InitialCatalog)

func printedJob(id string, sp int) string {
	if id == "" {
		return ""
	}
	if catalog, err := jobCatalog(); err == nil {
		if def, err := catalog.FindByID(id); err == nil {
			id = def.Name
		}
	}
	return strings.ToLower(fmt.Sprintf("%s(%d)", id, sp))
}

func printedItem(id string) string {
	if catalog, err := item.DefaultCatalog(); err == nil {
		if def, err := catalog.FindByID(id); err == nil {
			id = def.Name
		}
	}
	return strings.ToLower(id)
}

// GetPlayerList pages the published player list sorted by column, or in its opening order of
// job changes and then level when column is empty.
func (s *Service) GetPlayerList(ctx context.Context, column string, descending bool, limit, offset int) (RankingPage[PlayerListEntry], error) {
	if column == "" {
		return snapshotPage[PlayerListEntry](ctx, s, RankingTypePlayerList, limit, offset)
	}
	order, ok := playerListColumns[column]
	if !ok {
		return RankingPage[PlayerListEntry]{}, ErrInvalidPlayerListColumn
	}
	return arrangedSnapshotPage(ctx, s, RankingTypePlayerList, limit, offset, func(list []PlayerListEntry, limit, offset int) []PlayerListEntry {
		return order(list, descending, limit, offset)
	})
}
