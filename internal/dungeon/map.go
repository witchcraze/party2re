package dungeon

import (
	"fmt"
	"slices"
	"strings"
)

type MapView struct {
	Radius              int        `json:"radius"`
	CenterX             int        `json:"center_x"`
	CenterY             int        `json:"center_y"`
	Tiles               [][]string `json:"tiles"`
	Formatted           string     `json:"formatted"`
	ScoutingBonusActive bool       `json:"scouting_bonus_active"`
	BonusReason         string     `json:"bonus_reason,omitempty"`
}

// isScoutingJob: the acting job 9, 26, 27 or 79 widens @ちず (vs_dungeon.cgi:44).
func isScoutingJob(jobID string) bool {
	switch jobID {
	case "job-09", "job-26", "job-27", "job-79":
		return true
	}
	return false
}

// hasScopeGoggles: item 197 in the tool hand; the inventory is the three hands.
func hasScopeGoggles(itemIDs []string) bool {
	return slices.Contains(itemIDs, "item-197")
}

// mapBonus is one viewer's @ちず radius sources and their display reasons.
type mapBonus struct {
	scout, goggles            bool
	scoutReason, goggleReason string
}

// projectMap renders the viewer's window around the party (vs_dungeon.cgi:114–127).
func projectMap(exp *ActiveExpedition, floor Floor, b mapBonus) (MapView, error) {
	if floor.Width <= 0 || floor.Height <= 0 || len(floor.Grid) != floor.Height || exp.PosX < 0 || exp.PosX >= floor.Width || exp.PosY < 0 || exp.PosY >= floor.Height {
		return MapView{}, fmt.Errorf("invalid dungeon map geometry")
	}
	for _, row := range floor.Grid {
		if len(row) != floor.Width {
			return MapView{}, fmt.Errorf("invalid dungeon map row")
		}
	}

	hasScoutJob, hasGoggles, scoutReason, goggleReason := b.scout, b.goggles, b.scoutReason, b.goggleReason
	radius := 1
	if hasScoutJob {
		radius++
	}
	if hasGoggles {
		radius++
	}

	bonusActive := hasScoutJob || hasGoggles
	bonusReason := ""
	if hasScoutJob && hasGoggles {
		bonusReason = scoutReason + " + " + goggleReason
	} else if hasScoutJob {
		bonusReason = scoutReason
	} else if hasGoggles {
		bonusReason = goggleReason
	}

	dim := 2*radius + 1
	tiles := make([][]string, dim)
	var formattedLines []string

	for rowIdx, dy := 0, -radius; dy <= radius; dy, rowIdx = dy+1, rowIdx+1 {
		tiles[rowIdx] = make([]string, dim)
		var lineBuilder strings.Builder
		for colIdx, dx := 0, -radius; dx <= radius; dx, colIdx = dx+1, colIdx+1 {
			var symbol string
			if dx == 0 && dy == 0 {
				symbol = "●" // player/party location
			} else {
				targetY := exp.PosY + dy
				targetX := exp.PosX + dx
				wall := "■"
				if m := floor.Marks[cellWall]; m != "" {
					wall = m // the map's own wall display (map8 $map_imgs{1})
				}
				if targetY < 0 || targetY >= floor.Height || targetX < 0 || targetX >= floor.Width {
					symbol = wall // out of bounds
				} else {
					tileChar := floor.Grid[targetY][targetX]
					var err error
					symbol, err = floor.event(tileChar).tileSymbol(exp, tileChar, targetX, targetY, floor.Marks[tileChar], wall)
					if err != nil {
						return MapView{}, err
					}
				}
			}
			tiles[rowIdx][colIdx] = symbol
			lineBuilder.WriteString(symbol)
		}
		formattedLines = append(formattedLines, lineBuilder.String())
	}

	return MapView{
		Radius:              radius,
		CenterX:             exp.PosX,
		CenterY:             exp.PosY,
		Tiles:               tiles,
		Formatted:           strings.Join(formattedLines, "\n"),
		ScoutingBonusActive: bonusActive,
		BonusReason:         bonusReason,
	}, nil
}
