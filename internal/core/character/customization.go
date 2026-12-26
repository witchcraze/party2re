package character

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const (
	// MaxCrystal is the maximum crystal currency (刻印晶) a character can hold (legacy: 999,999).
	MaxCrystal = 999_999
)

var (
	// ErrInsufficientCrystals indicates the character does not possess enough crystal currency.
	ErrInsufficientCrystals = errors.New("insufficient crystals for seal operation")
)

// AddCrystal adds crystal currency (刻印晶) clamped to MaxCrystal (999,999).
func (c *Character) AddCrystal(amount int) error {
	if c == nil {
		return ErrNotFound
	}
	if amount < 0 {
		return ErrInvalidAmount
	}
	c.Crystal += amount
	if c.Crystal > MaxCrystal {
		c.Crystal = MaxCrystal
	}
	return nil
}

// DeductCrystal subtracts crystal currency (刻印晶), returning ErrInsufficientCrystals if balance is insufficient.
func (c *Character) DeductCrystal(amount int) error {
	if c == nil {
		return ErrNotFound
	}
	if amount < 0 {
		return ErrInvalidAmount
	}
	if c.Crystal < amount {
		return ErrInsufficientCrystals
	}
	c.Crystal -= amount
	return nil
}

// ClearWeaponCustomization resets the weapon seal and custom weapon name.
func (c *Character) ClearWeaponCustomization() {
	if c == nil {
		return
	}
	c.WeaponSeal = 0
	c.WeaponCustomName = ""
}

// ClearArmorCustomization resets the custom armor name.
func (c *Character) ClearArmorCustomization() {
	if c == nil {
		return
	}
	c.ArmorCustomName = ""
}

// ParseJobNumber parses a canonical persisted job ID ("job-01", "job-70", "job-400")
// into its positive job number, rejecting bare numbers, signs, surrounding whitespace,
// uppercase, and non-canonical zero-padding.
func ParseJobNumber(jobID string) (int, bool) {
	numStr, ok := strings.CutPrefix(jobID, "job-")
	if !ok || len(numStr) < 2 {
		return 0, false
	}
	for i := range len(numStr) {
		if numStr[i] < '0' || numStr[i] > '9' {
			return 0, false
		}
	}
	num, err := strconv.Atoi(numStr)
	if err != nil || num <= 0 || fmt.Sprintf("job-%02d", num) != jobID {
		return 0, false
	}
	return num, true
}

// JobAppearance derives the default job appearance asset ID ("job_<n>_<sex>")
// from jobID and gender (docs/architecture/content-data.md).
func JobAppearance(jobID string, gender Gender) string {
	if !gender.Valid() {
		return ""
	}
	if jobID == "starter" {
		return fmt.Sprintf("job_0_%s", gender)
	}
	num, ok := ParseJobNumber(jobID)
	if !ok {
		return ""
	}
	return fmt.Sprintf("job_%d_%s", num, gender)
}
