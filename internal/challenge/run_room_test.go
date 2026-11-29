package challenge

import (
	"errors"
	"slices"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/runhost"
)

// add_battle_action (vs_challenge.cgi:21–30): しらべる and no NPC response
// while a box remains, すすむ only once neither enemies nor boxes remain.
func TestTreasureWaveChoices(t *testing.T) {
	actions := func(r *Run) []string {
		var got []string
		for _, c := range (stageRoom{}).Choices(r, "hero") {
			got = append(got, c.Source)
		}
		return got
	}
	r := &Run{}
	r.Boxes = []runhost.TreasureBox{{ID: "box-1"}, {ID: "box-2", OpenedBy: "hero"}}
	if got := actions(r); !slices.Equal(got, []string{"しらべる"}) || (stageRoom{}).Responds(r) {
		t.Fatalf("box wave: %v responds=%v", got, (stageRoom{}).Responds(r))
	}
	r.Boxes[0].Defeated = true
	if got := actions(r); !slices.Equal(got, []string{"すすむ"}) || !(stageRoom{}).Responds(r) {
		t.Fatalf("emptied wave: %v", got)
	}
	r.Battle.Actors = []corebattle.LifetimeActor{{Participant: corebattle.Participant{ID: "slime", HP: 1}, NPC: true}}
	r.Enemies = []string{"slime"}
	if got := actions(r); len(got) != 0 || !(stageRoom{}).Responds(r) {
		t.Fatalf("monster wave: %v", got)
	}
}

// Admit is the room gate shared by lobby creation, joining and run start
// (quest.cgi:539–541,710–714,928–972).
func TestTierAdmitGates(t *testing.T) {
	stage2 := ChallengeTier{ID: "2", NeedJoin: "hp_100_o"}
	over := ChallengeTier{ID: "0", NeedOverLv: true}
	char := func(level, jobLevel, exp, maxHP int) corecharacter.Character {
		return corecharacter.Character{Level: level, JobLevel: jobLevel, Experience: exp, Stats: corecharacter.Stats{HP: maxHP, MaxHP: maxHP}}
	}
	for _, tc := range []struct {
		name    string
		tier    ChallengeTier
		c       corecharacter.Character
		creator bool
		want    error
	}{
		{"creator at job threshold", stage2, char(10, 3, 0, 200), true, nil},
		{"creator below job threshold", stage2, char(10, 2, 0, 200), true, ErrJobLevelTooLow},
		{"joiner skips job threshold", stage2, char(10, 0, 0, 200), false, nil},
		{"creator at level 100", stage2, char(100, 9, 0, 200), true, ErrLevelTooHigh},
		{"over-level creator at 99", over, char(99, 9, 0, 200), true, ErrNeedOverLvNotMet},
		{"over-level creator at 100", over, char(100, 9, 0, 200), true, nil},
		{"stocked level-up", stage2, char(10, 9, 1000, 200), false, ErrPendingLevelUp},
		{"join condition", stage2, char(10, 9, 0, 50), false, ErrNeedJoinNotMet},
	} {
		if err := tc.tier.Admit(tc.c, tc.creator); !errors.Is(err, tc.want) || (tc.want == nil && err != nil) {
			t.Errorf("%s: %v, want %v", tc.name, err, tc.want)
		}
	}
}

// quest.cgi:271–277 lists stages in order, stopping after the first whose
// (stage + 1) * 3 >= job_lv; ListTiers keeps the full public catalog.
func TestAvailableTiersJobLevelPrefix(t *testing.T) {
	tiers, err := LoadTiers()
	if err != nil {
		t.Fatal(err)
	}
	svc := &RunService{cfg: RunConfig{Tiers: tiers}}
	ids := func(list []ChallengeTier) []string {
		out := make([]string, len(list))
		for i, tier := range list {
			out[i] = tier.ID
		}
		return out
	}
	for _, tc := range []struct {
		jobLevel int
		want     []string
	}{
		{0, []string{"0"}},
		{1, []string{"0"}},
		{3, []string{"0"}},
		{4, []string{"0", "1"}},
		{6, []string{"0", "1"}},
		{7, []string{"0", "1", "2"}},
		{24, []string{"0", "1", "2", "3", "4", "5", "6", "7"}},
		{25, []string{"0", "1", "2", "3", "4", "5", "6", "7", "8"}},
		{99, []string{"0", "1", "2", "3", "4", "5", "6", "7", "8"}},
	} {
		if got := ids(svc.AvailableTiers(tc.jobLevel)); !slices.Equal(got, tc.want) {
			t.Errorf("jobLevel=%d: got %v, want %v", tc.jobLevel, got, tc.want)
		}
	}
	if got := ids(svc.ListTiers()); !slices.Equal(got, []string{"0", "1", "2", "3", "4", "5", "6", "7", "8"}) {
		t.Errorf("ListTiers: got %v", got)
	}
}
