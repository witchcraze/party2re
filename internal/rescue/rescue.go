package rescue

import (
	"errors"
	"math"
	"time"
)

const (
	// DefaultPenalty is twice the legacy $sleep_time (rescue.cgi:5).
	DefaultPenalty = 10 * time.Minute
	// MaxPenalty is the largest penalty the rescue_records.penalty_seconds INT column stores.
	MaxPenalty = math.MaxInt32 * time.Second
)

var (
	ErrInvalidCharacterID = errors.New("invalid character ID")
	ErrInvalidReason      = errors.New("rescue reason cannot be empty")
	ErrNoRescueRecord     = errors.New("no rescue record found")
	ErrActivityRemaining  = errors.New("character still has unrecovered feature activity")
	errPenaltyLapsed      = errors.New("rescue penalty lapsed before it was applied")
)

type RescueRecord struct {
	ID             string    `json:"id"`
	CharacterID    string    `json:"character_id"`
	Reason         string    `json:"reason"`
	PenaltySeconds int       `json:"penalty_seconds"`
	CreatedAt      time.Time `json:"created_at"`
	// SleepUntil is the owed sleep deadline: prior remaining sleep plus the penalty.
	SleepUntil time.Time `json:"-"`
	// AppliedAt is zero until SleepUntil reaches the sleep timer or lapses unapplied.
	AppliedAt time.Time `json:"-"`
}
