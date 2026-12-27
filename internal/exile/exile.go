// Package exile implements the player-run exile vote board (legacy lib/exile.cgi).
package exile

import (
	"errors"
	"strconv"
	"strings"
	"time"
)

// Legacy settings from lib/exile.cgi.
const (
	MinJobLevel       = 50
	RequiredVotes     = 10
	MaxOpenPetitions  = 3 // compared after incrementing per existing row, so a 4th petition is admitted
	MaxCommandLength  = 500
	petitionSyntaxLen = 17 // escaped "＠ついほう>" and "＠りゆう>" around the name and reason
)

// Waits are the periods the board imposes.
type Waits struct {
	GuiltySleep    time.Duration // $vote_sleep_time
	AcquittalSleep time.Duration // $penalty_day
	CancelWait     time.Duration // $c_hour
}

// DefaultWaits returns the legacy periods.
func DefaultWaits() Waits {
	return Waits{GuiltySleep: time.Hour, AcquittalSleep: 5 * 24 * time.Hour, CancelWait: 3 * time.Hour}
}

// SleepText words a verdict's sleep, such as 5日間 or 1時間30分間.
func SleepText(d time.Duration) string {
	if d < time.Second {
		return "0秒間"
	}
	text := ""
	for _, u := range []struct {
		size time.Duration
		name string
	}{{24 * time.Hour, "日"}, {time.Hour, "時間"}, {time.Minute, "分"}, {time.Second, "秒"}} {
		if n := d / u.size; n > 0 {
			text += strconv.FormatInt(int64(n), 10) + u.name
			d %= u.size
		}
	}
	return strings.TrimSuffix(text, "間") + "間"
}

var (
	ErrInvalidTarget      = errors.New("exile target name and reason are required")
	ErrInvalidReason      = errors.New("exile reason is invalid")
	ErrJobLevelTooLow     = errors.New("exile requires at least 50 job changes")
	ErrSelfPetition       = errors.New("cannot petition to exile yourself")
	ErrTargetNotFound     = errors.New("exile target does not exist")
	ErrAlreadyPetitioned  = errors.New("target already has an open exile petition")
	ErrPetitionLimit      = errors.New("too many open exile petitions")
	ErrCancelLocked       = errors.New("exile petitions cannot be withdrawn shortly after a vote")
	ErrAlreadyVoted       = errors.New("already voted on this exile petition")
	ErrTargetCannotVote   = errors.New("the petitioned character cannot vote")
	ErrPetitionNotFound   = errors.New("no exile petition matched")
	ErrInvalidCharacterID = errors.New("invalid character ID")
)

// Vote is one ballot. The applicant's own approval is recorded on submission.
type Vote struct {
	VoterID   string    `json:"voter_id"`
	VoterName string    `json:"voter_name"`
	Approve   bool      `json:"approve"`
	VotedAt   time.Time `json:"voted_at"`
}

// Petition names are immutable copies; renaming is refused while involved.
type Petition struct {
	ID            string    `json:"id"`
	ApplicantID   string    `json:"applicant_id"`
	ApplicantName string    `json:"applicant_name"`
	TargetID      string    `json:"target_id"`
	TargetName    string    `json:"target_name"`
	Reason        string    `json:"reason"`
	CreatedAt     time.Time `json:"created_at"`
	Votes         []Vote    `json:"votes"` // newest first
}

// Tally counts approvals and oppositions.
func (p Petition) Tally() (approvals, oppositions int) {
	for _, v := range p.Votes {
		if v.Approve {
			approvals++
		} else {
			oppositions++
		}
	}
	return approvals, oppositions
}

func (p Petition) hasVoter(characterID string) bool {
	for _, v := range p.Votes {
		if v.VoterID == characterID {
			return true
		}
	}
	return false
}

// Sentence is a committed verdict sleep deadline awaiting timer projection.
type Sentence struct {
	CharacterID string
	SleepUntil  time.Time
}

// Verdict is empty while voting continues.
type Verdict string

const (
	VerdictGuilty    Verdict = "guilty"
	VerdictAcquitted Verdict = "acquitted"
)

// VoteResult reports withdrawn own petitions and the voted petition, if any.
type VoteResult struct {
	Withdrawn   []Petition `json:"withdrawn"`
	Petition    *Petition  `json:"petition,omitempty"`
	Approvals   int        `json:"approvals"`
	Oppositions int        `json:"oppositions"`
	Verdict     Verdict    `json:"verdict,omitempty"`
	// ApplicantSleep is the period an acquittal imposes on the applicant.
	ApplicantSleep time.Duration `json:"-"`
}

// Board is the eligible actor's view; ineligible actors see no petitions.
type Board struct {
	Eligible  bool       `json:"eligible"`
	Petitions []Petition `json:"petitions"`
}
