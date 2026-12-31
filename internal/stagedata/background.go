package stagedata

import (
	"fmt"
	"slices"
	"strings"
)

var seasons = []string{"spring", "summer", "autumn", "winter"}

// Background is the asset ID of the picture behind a stage. Stage 26 has one for
// each season, and spring where none is marked (vs_monster.cgi:19–31). PvP and
// GvG rooms name their stage by its bare number (vs_player.cgi:26).
func Background(stageID, season string) string {
	n := strings.TrimPrefix(stageID, "stage-")
	if len(n) == 2 {
		n = strings.TrimPrefix(n, "0")
	}
	if n == "26" {
		n = fmt.Sprintf("26_%d", 1+max(0, slices.Index(seasons, season)))
	}
	return fmt.Sprintf("bg_stage%s", n)
}
