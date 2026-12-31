package challenge

import (
	_ "embed"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"time"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

//go:embed data/challenge_tiers.json
var challengeTiersData []byte

var (
	ErrInvalidName         = errors.New("challenge name must be 1 to 50 characters without whitespace or prohibited characters")
	ErrTierNotFound        = errors.New("challenge tier not found")
	ErrJobLevelTooLow      = errors.New("character has not changed jobs enough for this tier")
	ErrTooManyPartyMembers = errors.New("challenge party exceeds stage maximum participants")
	ErrNeedJoinNotMet      = errors.New("character does not meet stage join condition")
	ErrNeedOverLvNotMet    = errors.New("character must be at least level 100 for this challenge tier")
	ErrLevelTooHigh        = errors.New("character level must be 99 or below for this challenge tier")
	ErrPendingLevelUp      = errors.New("character has pending level-up and cannot start challenge")
)

// ChallengeMonster is one @monsters entry of party2/challenge/<stage>.cgi.
type ChallengeMonster struct {
	Name             string `json:"name"`
	HP               int    `json:"hp"`
	MP               int    `json:"mp"`
	Attack           int    `json:"attack"`
	Defense          int    `json:"defense"`
	Agility          int    `json:"agility"`
	ExperienceReward int    `json:"exp_reward"`
	GoldReward       int    `json:"gold_reward"`
	// RandomJob draws the job as int(rand(RandomJob)) once per stage-file load.
	RandomJob int                      `json:"random_job,omitempty"`
	Combat    corebattle.LifetimeActor `json:"combat"`
}

type ChallengeTier struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	MaxParticipants  int      `json:"max_participants"`
	NeedJoin         string   `json:"need_join,omitempty"`
	NeedOverLv       bool     `json:"need_over_lv,omitempty"`
	TreasureRound    int      `json:"treasure_round"`
	TreasureRoundMax int      `json:"treasure_round_max,omitempty"`
	TreasureItemPool []string `json:"treasure_item_pool,omitempty"`
	// Monsters are internal spawn data, not part of the tier listing.
	Monsters []ChallengeMonster `json:"-"`
}

// Background is the asset ID of the picture behind the challenge (vs_challenge.cgi:15).
func (t ChallengeTier) Background() string { return fmt.Sprintf("bg_challenge%s", t.ID) }

type HallOfFameMember struct {
	CharacterID   string `json:"character_id"`
	CharacterName string `json:"character_name"`
	Icon          string `json:"icon"`
	JobID         string `json:"job_id"`
	JobName       string `json:"job_name,omitempty"`
	OldJobID      string `json:"old_job_id,omitempty"`
	OldJobName    string `json:"old_job_name,omitempty"`
	HP            int    `json:"hp"`
	MP            int    `json:"mp"`
	Attack        int    `json:"attack"`
	Defense       int    `json:"defense"`
	Agility       int    `json:"agility"`
}

type HallOfFameEntry struct {
	TierID       string             `json:"tier_id"`
	HighestRound int                `json:"highest_round"`
	PartyName    string             `json:"party_name"`
	PartyColor   string             `json:"party_color"`
	ClearedAt    time.Time          `json:"cleared_at"`
	Members      []HallOfFameMember `json:"members"`
}

// LoadTiers decodes the shipped stage catalog (challenge/*.cgi).
func LoadTiers() (map[string]ChallengeTier, error) {
	var list []struct {
		ChallengeTier
		Monsters []ChallengeMonster `json:"monsters"`
	}
	if err := jsonv2.Unmarshal(challengeTiersData, &list, jsonv2.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("decode challenge tiers JSON: %w", err)
	}
	tiers := make(map[string]ChallengeTier, len(list))
	for _, t := range list {
		if t.ID == "" || len(t.Monsters) == 0 {
			return nil, fmt.Errorf("challenge tier %q has no id or monsters", t.ID)
		}
		t.ChallengeTier.Monsters = t.Monsters
		tiers[t.ID] = t.ChallengeTier
	}
	return tiers, nil
}

// stageOrder is the legacy @challenges order (quest.cgi).
var stageOrder = []string{"0", "1", "2", "3", "4", "5", "6", "7", "8"}
