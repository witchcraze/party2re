package eventplaza

import (
	"context"
	"fmt"
	"time"
)

// Presence keeps a display identity and a time marker, which may be in the future.
type Presence struct {
	Name   string
	Marker time.Time
	Icon   string // asset ID
}

const merchantRow = "merchant:traveling"

func crowdGuestIdentity(slot int) int {
	if slot == 64 {
		return 60
	}
	return slot
}

func crowdGuestName(slot int) string {
	return fmt.Sprintf("祝賀客 %02d", 1+crowdGuestIdentity(slot))
}

func crowdPropIdentity(slot int) int {
	if slot == 24 {
		return 20
	}
	if slot > 24 {
		return slot - 1
	}
	return slot
}

func crowdPropName(slot int) string {
	return fmt.Sprintf("祝いの品 %02d", 1+crowdPropIdentity(slot))
}

// crowdGuestAppearance is one of the townspeople and costumes 1–38 (_win_vs_king.cgi:17,61).
func crowdGuestAppearance(rng interface{ Intn(int) int }) string {
	return fmt.Sprintf("chr_%03d", 1+rng.Intn(38))
}

// crowdPropAppearances is the picture of each prop slot (_win_vs_king.cgi:20–54).
var crowdPropAppearances = [32]string{
	"item_010", "item_010", "item_010", "item_011", "item_020", "item_020", "item_020", "item_023",
	"item_023", "item_023", "item_021", "item_021", "item_022", "item_021", "item_016", "item_016",
	"item_016", "item_015", "item_015", "item_015", "chr_023", "chr_023", "chr_023", "chr_023",
	"chr_023", "chr_022", "chr_022", "chr_022", "chr_022", "chr_019", "chr_019", "chr_019",
}

// RecordVictoryCrowd appends the temporary guests and props after a successful sealing.
func (s *Service) RecordVictoryCrowd(ctx context.Context) error {
	now := s.clock.Now()
	guests, props := 2+s.rng.Intn(4), 1+s.rng.Intn(2)
	crowd := make([]Presence, 0, guests+props)
	// Generic identities replace legacy names/assets; 65/32 candidate slots map to
	// 64/31 identities with duplicate slots (60/64 and 20/24) preserving legacy weights.
	for _, group := range []struct {
		nameGen func(int) string
		icon    func(slot int) string
		count   int
		slots   int
	}{
		{crowdGuestName, func(int) string { return crowdGuestAppearance(s.rng) }, guests, 65},
		{crowdPropName, func(slot int) string { return crowdPropAppearances[slot] }, props, len(crowdPropAppearances)},
	} {
		for i := 0; i < group.count; i++ {
			marker := now.Add(time.Duration(3600+s.rng.Intn(3600)) * time.Second)
			slot := s.rng.Intn(group.slots)
			crowd = append(crowd, Presence{Name: group.nameGen(slot), Marker: marker, Icon: group.icon(slot)})
		}
	}
	return s.presenceTracker.AppendCrowd(ctx, crowd)
}

// visitRows adds the merchant's row when the stored count attracts one, then cleans up.
func visitRows(rows []Presence, visitors int, now time.Time) (active []Presence, stored int) {
	stored = len(rows) + visitors
	if merchantTier(stored) > 0 {
		rows = append(rows, Presence{Name: merchantRow, Marker: now})
	}
	return activeRows(rows, now), stored
}

// activeRows drops expired rows and keeps the first row of each name.
func activeRows(rows []Presence, now time.Time) []Presence {
	cutoff := now.Unix() - int64(PresenceWindow/time.Second)
	seen := make(map[string]bool, len(rows))
	active := make([]Presence, 0, len(rows))
	for _, row := range rows {
		if row.Marker.Unix() < cutoff || seen[row.Name] {
			continue
		}
		seen[row.Name] = true
		active = append(active, row)
	}
	return active
}
