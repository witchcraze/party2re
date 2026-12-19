package progression

import (
	"errors"
	"testing"

	"github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/core/skill"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

func TestClampLevel(t *testing.T) {
	ClampLevel(nil)
	for _, tc := range []struct {
		level, want int
		overLevel   bool
	}{
		{50, 50, false},
		{99, 99, false},
		{100, 99, false},
		{120, 99, false},
		{99, 99, true},
		{100, 100, true},
		{150, 150, true},
		{151, 150, true},
	} {
		value := character.Character{Level: tc.level, OverLevel: tc.overLevel, Experience: 200000, SP: 123}
		want := value
		want.Level = tc.want
		ClampLevel(&value)
		if value != want {
			t.Errorf("ClampLevel(%d, overLevel=%v) = %+v, want %+v", tc.level, tc.overLevel, value, want)
		}
	}
}

func TestExperienceForNextLevelUsesCumulativeSquareThreshold(t *testing.T) {
	tests := []struct {
		level int
		want  int
	}{
		{level: 1, want: 10},
		{level: 2, want: 40},
		{level: 10, want: 1000},
	}
	for _, test := range tests {
		got, err := ExperienceForNextLevel(test.level)
		if err != nil {
			t.Fatalf("ExperienceForNextLevel(%d) error = %v", test.level, err)
		}
		if got != test.want {
			t.Errorf("ExperienceForNextLevel(%d) = %d, want %d", test.level, got, test.want)
		}
	}
}

func TestApplyExperienceLevelsUpAtThreshold(t *testing.T) {
	value, err := character.NewWithOptions("Alice", "job-01", "m", nil)
	if err != nil {
		t.Fatal(err)
	}

	res, err := ApplyExperienceWithJobFull(&value, 9, job.Definition{}, zeroRandomSource{}, ApplyExperienceOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res.LevelsGained != 0 || value.Level != 1 || value.Experience != 9 {
		t.Fatalf("below threshold = levels %d, character %#v", res.LevelsGained, value)
	}

	res, err = ApplyExperienceWithJobFull(&value, 1, job.Definition{}, zeroRandomSource{}, ApplyExperienceOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res.LevelsGained != 1 || value.Level != 2 || value.Experience != 10 {
		t.Fatalf("at threshold = levels %d, character %#v", res.LevelsGained, value)
	}
}

func TestApplyExperienceCanGainMultipleLevels(t *testing.T) {
	value, err := character.NewWithOptions("Alice", "job-01", "m", nil)
	if err != nil {
		t.Fatal(err)
	}

	res, err := ApplyExperienceWithJobFull(&value, 100, job.Definition{}, zeroRandomSource{}, ApplyExperienceOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res.LevelsGained != 3 || value.Level != 4 || value.Experience != 100 {
		t.Fatalf("multiple levels = levels %d, character %#v", res.LevelsGained, value)
	}
}

func TestApplyExperienceRejectsInvalidAmountsAndLevels(t *testing.T) {
	value, err := character.NewWithOptions("Alice", "job-01", "m", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyExperienceWithJobFull(&value, -1, job.Definition{}, zeroRandomSource{}, ApplyExperienceOptions{}); !errors.Is(err, ErrInvalidExperience) {
		t.Fatalf("negative amount error = %v, want %v", err, ErrInvalidExperience)
	}
	if _, err := ApplyExperienceWithJobFull(nil, 1, job.Definition{}, zeroRandomSource{}, ApplyExperienceOptions{}); !errors.Is(err, ErrNilCharacter) {
		t.Fatalf("nil character error = %v, want %v", err, ErrNilCharacter)
	}
	value.Level = MaxLevel + 1
	if _, err := ApplyExperienceWithJobFull(&value, 1, job.Definition{}, zeroRandomSource{}, ApplyExperienceOptions{}); !errors.Is(err, ErrInvalidCharacterLevel) {
		t.Fatalf("invalid level error = %v, want %v", err, ErrInvalidCharacterLevel)
	}
}

func TestApplyExperienceStopsAtMaximumLevel(t *testing.T) {
	value, err := character.NewWithOptions("Alice", "job-01", "m", nil)
	if err != nil {
		t.Fatal(err)
	}
	value.Level = MaxLevel

	res, err := ApplyExperienceWithJobFull(&value, 1000000, job.Definition{}, zeroRandomSource{}, ApplyExperienceOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res.LevelsGained != 0 || value.Level != MaxLevel || value.Experience != 1000000 {
		t.Fatalf("maximum level = levels %d, character %#v", res.LevelsGained, value)
	}
}

func TestApplyExperienceWithJobAppliesRandomGrowthAndDoesNotRestoreCurrentResources(t *testing.T) {
	value, err := character.NewWithOptions("Alice", "job-01", "m", nil)
	if err != nil {
		t.Fatal(err)
	}
	value.Stats = character.Stats{MaxHP: 30, HP: 12, MaxMP: 8, MP: 3, Attack: 6, Defense: 6, Agility: 6}
	definition := job.Definition{ID: "vanguard", Name: "Vanguard", HPGrowth: 6, MPGrowth: 1, AttackGrowth: 3, DefenseGrowth: 5, AgilityGrowth: 2, CMPTier: 1, RequiredGender: ""}
	random := &sequenceRandomSource{values: []int{6, 1, 3, 0, 2}}

	result, err := ApplyExperienceWithJobFull(&value, 10, definition, random, ApplyExperienceOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if result.LevelsGained != 1 || value.Level != 2 {
		t.Fatalf("level result = %d, character = %#v", result.LevelsGained, value)
	}
	want := character.Stats{MaxHP: 37, HP: 12, MaxMP: 9, MP: 3, Attack: 9, Defense: 6, Agility: 8}
	if value.Stats != want {
		t.Fatalf("stats = %#v, want %#v", value.Stats, want)
	}
}

func TestApplyExperienceWithJobGivesHPMinimumGrowth(t *testing.T) {
	value, err := character.NewWithOptions("Alice", "job-01", "m", nil)
	if err != nil {
		t.Fatal(err)
	}
	value.Stats = character.Stats{MaxHP: 30, HP: 30, MaxMP: 6, MP: 6, Attack: 6, Defense: 6, Agility: 6}
	definition := job.Definition{ID: "novice", Name: "Novice", HPGrowth: 0, MPGrowth: 0, AttackGrowth: 0, DefenseGrowth: 0, AgilityGrowth: 0, CMPTier: 1, RequiredGender: ""}

	result, err := ApplyExperienceWithJobFull(&value, 10, definition, &sequenceRandomSource{values: []int{0, 0, 0, 0, 0}}, ApplyExperienceOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if result.LevelsGained != 1 || value.Stats.MaxHP != 31 {
		t.Fatalf("level result = %d, stats = %#v", result.LevelsGained, value.Stats)
	}
}

func TestApplyExperienceWithJobAppliesGrowthForMultipleLevels(t *testing.T) {
	value, err := character.NewWithOptions("Alice", "job-01", "m", nil)
	if err != nil {
		t.Fatal(err)
	}
	value.Stats = character.Stats{MaxHP: 30, HP: 30, MaxMP: 6, MP: 6, Attack: 6, Defense: 6, Agility: 6}
	definition := job.Definition{ID: "vanguard", Name: "Vanguard", HPGrowth: 1, MPGrowth: 1, AttackGrowth: 1, DefenseGrowth: 1, AgilityGrowth: 1, CMPTier: 1, RequiredGender: ""}
	random := &sequenceRandomSource{values: []int{
		1, 1, 1, 1, 1,
		0, 0, 0, 0, 0,
		1, 1, 1, 1, 1,
	}}

	result, err := ApplyExperienceWithJobFull(&value, 100, definition, random, ApplyExperienceOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if result.LevelsGained != 3 || value.Level != 4 {
		t.Fatalf("level result = %d, character = %#v", result.LevelsGained, value)
	}
	if value.Stats.MaxHP != 35 || value.Stats.MaxMP != 8 ||
		value.Stats.Attack != 8 || value.Stats.Defense != 8 || value.Stats.Agility != 8 {
		t.Fatalf("stats = %#v", value.Stats)
	}
}

func TestApplyExperienceWithJobRejectsInvalidGrowthAndRandomSource(t *testing.T) {
	value, err := character.NewWithOptions("Alice", "job-01", "m", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyExperienceWithJobFull(&value, 10, job.Definition{ID: "broken", HPGrowth: -1}, &sequenceRandomSource{}, ApplyExperienceOptions{}); !errors.Is(err, ErrInvalidGrowth) {
		t.Fatalf("invalid growth error = %v, want %v", err, ErrInvalidGrowth)
	}
	definition := job.Definition{ID: "novice", Name: "Novice", HPGrowth: 1, MPGrowth: 1, AttackGrowth: 1, DefenseGrowth: 1, AgilityGrowth: 1, CMPTier: 1, RequiredGender: ""}
	if _, err := ApplyExperienceWithJobFull(&value, 10, definition, nil, ApplyExperienceOptions{}); !errors.Is(err, ErrInvalidGrowth) {
		t.Fatalf("nil random error = %v, want %v", err, ErrInvalidGrowth)
	}
}

func TestExperienceForNextLevelBoundary(t *testing.T) {
	invalidLevels := []int{-5, 0, MaxLevel, MaxLevel + 1}
	for _, lvl := range invalidLevels {
		if _, err := ExperienceForNextLevel(lvl); !errors.Is(err, ErrInvalidCharacterLevel) {
			t.Fatalf("ExperienceForNextLevel(%d) error = %v, want %v", lvl, err, ErrInvalidCharacterLevel)
		}
	}
}

func TestApplyExperienceWithJobRandomError(t *testing.T) {
	value, err := character.NewWithOptions("Alice", "job-01", "m", nil)
	if err != nil {
		t.Fatal(err)
	}
	definition := job.Definition{ID: "vanguard", Name: "Vanguard", HPGrowth: 1, MPGrowth: 1, AttackGrowth: 1, DefenseGrowth: 1, AgilityGrowth: 1, CMPTier: 1, RequiredGender: ""}
	errRandom := errRandomSource{}
	if _, err := ApplyExperienceWithJobFull(&value, 10, definition, errRandom, ApplyExperienceOptions{}); err == nil {
		t.Fatal("ApplyExperienceWithJobFull(errRandom) expected error, got nil")
	}
}

func TestApplyExperienceWithJobNegativeGrowthFields(t *testing.T) {
	random := &sequenceRandomSource{values: []int{0}}

	definitions := []job.Definition{
		{ID: "bad1", HPGrowth: -1},
		{ID: "bad2", MPGrowth: -1},
		{ID: "bad3", AttackGrowth: -1},
		{ID: "bad4", DefenseGrowth: -1},
		{ID: "bad5", AgilityGrowth: -1},
	}
	for _, def := range definitions {
		char, err := character.NewWithOptions("Alice", "job-01", "m", nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ApplyExperienceWithJobFull(&char, 10, def, random, ApplyExperienceOptions{}); !errors.Is(err, ErrInvalidGrowth) {
			t.Fatalf("ApplyExperienceWithJobFull(%#v) error = %v, want %v", def, err, ErrInvalidGrowth)
		}
	}
}

func TestApplyExperience_OverLevel_GrowthTo150(t *testing.T) {
	char, err := character.NewWithOptions("Legend", "job-01", "m", nil)
	if err != nil {
		t.Fatal(err)
	}
	char.Level = 99
	char.Experience = 99 * 99 * 10
	char.OverLevel = true

	def := job.Definition{
		ID:            "hero",
		Name:          "Hero",
		HPGrowth:      5,
		MPGrowth:      3,
		AttackGrowth:  2,
		DefenseGrowth: 2,
		AgilityGrowth: 1,
	}
	random := &sequenceRandomSource{values: []int{0, 0, 0, 0, 0, 0, 0, 0, 0, 0}}

	// Gain experience to reach Lv100
	needed100, err := ExperienceForNextLevelWithMax(99, OverMaxLevel)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	result, err := ApplyExperienceWithJobFull(&char, needed100-char.Experience, def, random, ApplyExperienceOptions{})
	if err != nil {
		t.Fatalf("ApplyExperienceWithJobFull failed: %v", err)
	}
	if result.LevelsGained != 1 || char.Level != 100 {
		t.Fatalf("expected level 100 with 1 level gained, got level %d with %d gained", char.Level, result.LevelsGained)
	}
}

func TestApplyExperience_AfterJobChange_OverLevelReGrowth(t *testing.T) {
	def := job.Definition{
		ID:            "hero",
		Name:          "Hero",
		HPGrowth:      5,
		MPGrowth:      3,
		AttackGrowth:  2,
		DefenseGrowth: 2,
		AgilityGrowth: 1,
	}
	random := zeroRandomSource{}

	t.Run("same job change preserves OverLevel and allows re-growth to 150", func(t *testing.T) {
		char, err := character.NewWithOptions("RbrnLgd", "job-01", "m", nil)
		if err != nil {
			t.Fatal(err)
		}
		char.JobID = "hero"
		char.Level = 99
		char.Experience = 99 * 99 * 10
		char.OverLevel = true

		// Apply same-job change
		if err := char.ApplyJobChange("hero", 0); err != nil {
			t.Fatal(err)
		}
		if char.Level != 1 || char.Experience != 0 || !char.OverLevel {
			t.Fatalf("expected Lv 1, Exp 0, OverLevel true, got Lv %d, Exp %d, OverLevel %v",
				char.Level, char.Experience, char.OverLevel)
		}

		// Re-grow to Lv 99
		expFor99 := 98 * 98 * 10
		if _, err := ApplyExperienceWithJobFull(&char, expFor99, def, random, ApplyExperienceOptions{}); err != nil {
			t.Fatal(err)
		}
		if char.Level != 99 {
			t.Fatalf("expected Lv 99, got Lv %d", char.Level)
		}

		// Advance past 99 to Lv 100
		needed100, err := ExperienceForNextLevelWithMax(99, OverMaxLevel)
		if err != nil {
			t.Fatal(err)
		}
		res, err := ApplyExperienceWithJobFull(&char, needed100-char.Experience, def, random, ApplyExperienceOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if res.LevelsGained != 1 || char.Level != 100 {
			t.Fatalf("expected Lv 100, got Lv %d with %d gained", char.Level, res.LevelsGained)
		}
	})

	t.Run("different job change resets OverLevel and caps at Lv 99", func(t *testing.T) {
		char, err := character.NewWithOptions("FrmrLgd", "job-01", "m", nil)
		if err != nil {
			t.Fatal(err)
		}
		char.JobID = "hero"
		char.Level = 99
		char.Experience = 98 * 98 * 10
		char.OverLevel = true

		// Apply different-job change
		if err := char.ApplyJobChange("warrior", 0); err != nil {
			t.Fatal(err)
		}
		if char.Level != 1 || char.Experience != 0 || char.OverLevel {
			t.Fatalf("expected Lv 1, Exp 0, OverLevel false, got Lv %d, Exp %d, OverLevel %v",
				char.Level, char.Experience, char.OverLevel)
		}

		// Re-grow to Lv 99
		expFor99 := 98 * 98 * 10
		if _, err := ApplyExperienceWithJobFull(&char, expFor99, def, random, ApplyExperienceOptions{}); err != nil {
			t.Fatal(err)
		}
		if char.Level != 99 {
			t.Fatalf("expected Lv 99, got Lv %d", char.Level)
		}

		// Cannot advance past 99
		res, err := ApplyExperienceWithJobFull(&char, 100000, def, random, ApplyExperienceOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if res.LevelsGained != 0 || char.Level != 99 {
			t.Fatalf("expected Lv 99 (capped), got Lv %d with %d gained", char.Level, res.LevelsGained)
		}
	})
}

// ---------------------------------------------------------------------------
// SP gain tests (旧CGI仕様)
// ---------------------------------------------------------------------------

func TestApplyExperienceIncrementsSPOnEachLevelUp(t *testing.T) {
	char, err := character.NewWithOptions("Bob", "job-01", "m", nil)
	if err != nil {
		t.Fatal(err)
	}
	// Gain enough XP for 3 level-ups (Lv1→4 needs XP ≥ 100)
	result, err := ApplyExperienceWithJobFull(&char, 100, job.Definition{}, zeroRandomSource{}, ApplyExperienceOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if result.LevelsGained != 3 {
		t.Fatalf("expected 3 levels gained, got %d", result.LevelsGained)
	}
	if char.SP != 3 {
		t.Fatalf("SP after 3 level-ups = %d, want 3", char.SP)
	}
}

func TestApplyExperienceSPBasedSkillLearning(t *testing.T) {
	char, err := character.NewWithOptions("Bob", "job-01", "m", nil)
	if err != nil {
		t.Fatal(err)
	}
	// Define a skill that is learned when SP == 2
	fireball := skill.Definition{
		ID: "fireball", Name: "Fireball", RequiredSP: 2, MPCost: 5,
		Effect: corebattle.Effect{Kind: "damage", Power: 30},
	}
	jobSkills := []skill.Definition{fireball}

	// Gain enough XP to level up to Lv3 (SP will become 2 at Lv3)
	result, err := ApplyExperienceWithJobFull(&char, 100, job.Definition{}, zeroRandomSource{}, ApplyExperienceOptions{JobSkills: jobSkills})
	if err != nil {
		t.Fatal(err)
	}
	if result.LevelsGained != 3 {
		t.Fatalf("expected 3 levels gained, got %d", result.LevelsGained)
	}
	if char.SP != 3 {
		t.Fatalf("SP = %d, want 3", char.SP)
	}
	// Fireball should have been learned exactly once (when SP == 2)
	if len(result.NewlyLearnedSkillIDs) != 1 || result.NewlyLearnedSkillIDs[0] != "fireball" {
		t.Fatalf("newly learned skills = %v, want [fireball]", result.NewlyLearnedSkillIDs)
	}
}

func TestApplyExperienceSkillOrbGivesExtraSPWithProbability(t *testing.T) {
	char, err := character.NewWithOptions("Bob", "job-01", "m", nil)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a single level-up; item 157 orb roll = 0 (< 1) → grants extra SP.
	// Sequence: roll for HasSkillOrb (0 = triggers), then stat growth rolls (5 zeros).
	random := &sequenceRandomSource{values: []int{0}}

	result, err := ApplyExperienceWithJobFull(&char, 10, job.Definition{}, random, ApplyExperienceOptions{HasSkillOrb: true})
	if err != nil {
		t.Fatal(err)
	}
	if result.LevelsGained != 1 {
		t.Fatalf("expected 1 level, got %d", result.LevelsGained)
	}
	// SP = 1 (base) + 1 (skill orb bonus) = 2
	if char.SP != 2 {
		t.Fatalf("SP after skill orb level-up = %d, want 2", char.SP)
	}
}

func TestApplyExperienceSkillOrbNoExtraSPWhenRollFails(t *testing.T) {
	char, err := character.NewWithOptions("Bob", "job-01", "m", nil)
	if err != nil {
		t.Fatal(err)
	}
	// Roll = 1 (≥ 1) → no extra SP.
	random := &sequenceRandomSource{values: []int{1}}

	result, err := ApplyExperienceWithJobFull(&char, 10, job.Definition{}, random, ApplyExperienceOptions{HasSkillOrb: true})
	if err != nil {
		t.Fatal(err)
	}
	if result.LevelsGained != 1 {
		t.Fatalf("expected 1 level, got %d", result.LevelsGained)
	}
	if char.SP != 1 {
		t.Fatalf("SP after failed skill orb = %d, want 1", char.SP)
	}
}

// ---------------------------------------------------------------------------
// growthValue cap tests (旧CGI: $v > 9 → rand(9)+1)
// ---------------------------------------------------------------------------

func TestGrowthValueCapsBeyondNineWithReroll(t *testing.T) {
	// First Intn(max+1) returns 10 (> growthCap=9), then re-roll Intn(9) returns 4 → value = 5.
	random := &sequenceRandomSource{values: []int{10, 4}}
	value, err := growthValue(15, func(bound float64) (int, error) { return random.Intn(int(bound)) }, false)
	if err != nil {
		t.Fatal(err)
	}
	if value != 5 {
		t.Fatalf("growthValue cap re-roll = %d, want 5", value)
	}
}

func TestGrowthValueNoCapWhenBelowOrEqualNine(t *testing.T) {
	random := &sequenceRandomSource{values: []int{9}}
	value, err := growthValue(9, func(bound float64) (int, error) { return random.Intn(int(bound)) }, false)
	if err != nil {
		t.Fatal(err)
	}

	if value != 9 {
		t.Fatalf("growthValue(9) = %d, want 9", value)
	}
}

func TestApplyExperienceStatOrbsAddOneToMatchingGrowthRoll(t *testing.T) {
	char, _ := character.NewWithOptions("OrbBear", "job-01", "m", nil)
	char.Stats = character.Stats{}
	def := job.Definition{ID: "orb-job"}
	random := &sequenceRandomSource{values: []int{1, 0, 0, 0, 0}}

	_, err := ApplyExperienceWithJobFull(&char, 10, def, random, ApplyExperienceOptions{
		StatOrbItems: map[string]bool{ItemLifeStatOrb: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if char.Stats.MaxHP != 2 || char.Stats.MaxMP != 0 || char.Stats.Attack != 0 {
		t.Fatalf("stat orb growth = %#v, want HP 2 and other stats 0", char.Stats)
	}
}

func TestStatsClampUsesOverLevelDoubleCaps(t *testing.T) {
	stats := character.Stats{MaxHP: 3000, HP: 3000, MaxMP: 3000, MP: 3000, Attack: 700, Defense: 700, Agility: 700}
	stats.Clamp(false, 99)
	if stats.MaxHP != 999 || stats.Attack != 255 {
		t.Fatalf("standard clamp = %#v", stats)
	}

	stats = character.Stats{MaxHP: 3000, HP: 3000, MaxMP: 3000, MP: 3000, Attack: 700, Defense: 700, Agility: 700}
	stats.Clamp(true, 100)
	if stats.MaxHP != 1998 || stats.Attack != 510 {
		t.Fatalf("over-level clamp = %#v", stats)
	}
}

func TestApplyHappySeed(t *testing.T) {
	if err := ApplyHappySeed(nil); !errors.Is(err, ErrNilCharacter) {
		t.Fatalf("expected ErrNilCharacter, got %v", err)
	}

	char := &character.Character{
		Level:      5,
		Experience: 10,
	}
	if err := ApplyHappySeed(char); err != nil {
		t.Fatalf("ApplyHappySeed failed: %v", err)
	}
	// level 5 * 5 * 10 = 250
	if char.Experience != 250 {
		t.Errorf("expected 250 experience, got %d", char.Experience)
	}
}

func TestApplyExperience_Job49DynamicSPGrowth(t *testing.T) {
	char, err := character.NewWithOptions("OnionKgt", "job-01", "m", nil)
	if err != nil {
		t.Fatal(err)
	}
	char.Level = 20
	char.SP = 300 // request-start growth = 300 * 0.02 = 6
	char.Experience = 4000
	beforeHP := char.Stats.MaxHP
	beforeAtk := char.Stats.Attack

	onionDef := job.Definition{ID: "job-49", Name: "若芽剣士"}
	// Sequence random returns max growth: 6
	rnd := &sequenceRandomSource{values: []int{6, 6, 6, 6, 6}}

	threshold, _ := ExperienceForNextLevel(20) // 21 * 21 * 10 = 4410
	needed := threshold - char.Experience

	res, err := ApplyExperienceWithJobFull(&char, needed, onionDef, rnd, ApplyExperienceOptions{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.LevelsGained != 1 {
		t.Fatalf("expected 1 level gained, got %d", res.LevelsGained)
	}
	// HP gets +1 guaranteed bonus: 6 + 1 = 7
	if char.Stats.MaxHP != beforeHP+7 {
		t.Errorf("expected HP gain of 7, got %d", char.Stats.MaxHP-beforeHP)
	}
	if char.Stats.Attack != beforeAtk+6 {
		t.Errorf("expected Attack gain of 6, got %d", char.Stats.Attack-beforeAtk)
	}
}

type sequenceFloatRandomSource struct {
	values []float64
	index  int
}

func (s *sequenceFloatRandomSource) Intn(max int) (int, error) {
	return int(s.Float64() * float64(max)), nil
}

func (s *sequenceFloatRandomSource) Float64() float64 {
	v := s.values[s.index]
	if s.index < len(s.values)-1 {
		s.index++
	}
	return v
}

func TestApplyExperienceJob49PreservesFractionalRequestStartSP(t *testing.T) {
	onionDef := job.Definition{ID: "job-49", Name: "たまねぎ剣士"}

	t.Run("fractional bound uses request-start SP 25 with float draw", func(t *testing.T) {
		char, err := character.NewWithOptions("Onion25", "job-01", "m", nil)
		if err != nil {
			t.Fatal(err)
		}
		char.JobID = "job-49"
		char.SP = 25
		char.Stats = character.Stats{MaxHP: 30, HP: 30, MaxMP: 6, MP: 6, Attack: 6, Defense: 6, Agility: 6}

		// bound = 25*0.02 + 1 = 1.5 -> int(0.8 * 1.5) = 1 (+1 HP min = +2)
		res, err := ApplyExperienceWithJobFull(&char, 10, onionDef, &sequenceFloatRandomSource{values: []float64{0.8}}, ApplyExperienceOptions{})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.LevelsGained != 1 || char.Level != 2 || char.SP != 26 {
			t.Fatalf("level/SP mismatch: gained=%d char=%+v", res.LevelsGained, char)
		}
		want := character.Stats{MaxHP: 32, HP: 30, MaxMP: 7, MP: 6, Attack: 7, Defense: 7, Agility: 7}
		if char.Stats != want {
			t.Fatalf("stats = %+v, want %+v", char.Stats, want)
		}
	})

	t.Run("multi-level SP crossing 50 preserves request-start bound 49", func(t *testing.T) {
		for _, hasSkillOrb := range []bool{false, true} {
			char, err := character.NewWithOptions("Onion49", "job-01", "m", nil)
			if err != nil {
				t.Fatal(err)
			}
			char.JobID = "job-49"
			char.SP = 49
			char.Stats = character.Stats{MaxHP: 30, HP: 30, MaxMP: 6, MP: 6, Attack: 6, Defense: 6, Agility: 6}

			var draws []float64
			if hasSkillOrb {
				// Level 1: skill orb 0.0 (bonus SP -> 51), 5 stat rolls 0.502.
				// Level 2: skill orb 0.0 (bonus SP -> 53), 5 stat rolls 0.502.
				draws = []float64{
					0.0, 0.502, 0.502, 0.502, 0.502, 0.502,
					0.0, 0.502, 0.502, 0.502, 0.502, 0.502,
				}
			} else {
				draws = []float64{0.502}
			}

			res, err := ApplyExperienceWithJobFull(&char, 40, onionDef, &sequenceFloatRandomSource{values: draws}, ApplyExperienceOptions{
				HasSkillOrb: hasSkillOrb,
			})
			if err != nil {
				t.Fatalf("unexpected error (hasSkillOrb=%v): %v", hasSkillOrb, err)
			}
			wantSP := 51
			if hasSkillOrb {
				wantSP = 53
			}
			if res.LevelsGained != 2 || char.Level != 3 || char.SP != wantSP {
				t.Fatalf("level/SP (hasSkillOrb=%v): gained=%d level=%d sp=%d", hasSkillOrb, res.LevelsGained, char.Level, char.SP)
			}
			// bound stays 49*0.02 + 1 = 1.98; int(0.502 * 1.98) = 0 on both levels.
			want := character.Stats{MaxHP: 32, HP: 30, MaxMP: 6, MP: 6, Attack: 6, Defense: 6, Agility: 6}
			if char.Stats != want {
				t.Fatalf("stats (hasSkillOrb=%v) = %+v, want %+v", hasSkillOrb, char.Stats, want)
			}
		}
	})

	t.Run("matching stat orb and cap re-roll with job 49", func(t *testing.T) {
		// Part A: SP=25 with Power Orb (Attack bound = 0.5 + 1 + 1 = 2.5, draw 0.8 -> Attack +2).
		char, err := character.NewWithOptions("OnionOrb", "job-01", "m", nil)
		if err != nil {
			t.Fatal(err)
		}
		char.JobID = "job-49"
		char.SP = 25
		char.Stats = character.Stats{MaxHP: 30, HP: 30, MaxMP: 6, MP: 6, Attack: 6, Defense: 6, Agility: 6}

		_, err = ApplyExperienceWithJobFull(&char, 10, onionDef, &sequenceFloatRandomSource{values: []float64{0.8}}, ApplyExperienceOptions{
			StatOrbItems: map[string]bool{ItemPowerStatOrb: true},
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := character.Stats{MaxHP: 32, HP: 30, MaxMP: 7, MP: 6, Attack: 8, Defense: 7, Agility: 7}
		if char.Stats != want {
			t.Fatalf("orb stats = %+v, want %+v", char.Stats, want)
		}

		// Part B: SP=450 (spGrowth=9.0) + Power Orb (Attack bound=11.0): 0.95 -> 10 (>9) -> re-roll 0.5 -> 5.
		capChar, err := character.NewWithOptions("OnionCap", "job-01", "m", nil)
		if err != nil {
			t.Fatal(err)
		}
		capChar.JobID = "job-49"
		capChar.SP = 450
		capChar.Stats = character.Stats{MaxHP: 30, HP: 30, MaxMP: 6, MP: 6, Attack: 6, Defense: 6, Agility: 6}

		draws := []float64{
			0.0,        // HP
			0.0,        // MP
			0.95, 0.50, // Attack: int(0.95*11)=10 > 9 -> int(0.5*9)+1 = 5
			0.0, // Defense
			0.0, // Agility
		}
		_, err = ApplyExperienceWithJobFull(&capChar, 10, onionDef, &sequenceFloatRandomSource{values: draws}, ApplyExperienceOptions{
			StatOrbItems: map[string]bool{ItemPowerStatOrb: true},
		})
		if err != nil {
			t.Fatalf("unexpected error on cap reroll: %v", err)
		}
		if capChar.Stats.Attack != 11 {
			t.Fatalf("expected Attack = 11 after cap re-roll (+5), got %d", capChar.Stats.Attack)
		}
	})
}

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

type sequenceRandomSource struct {
	values []int
	index  int
}

func (s *sequenceRandomSource) Intn(max int) (int, error) {
	value := s.values[s.index]
	s.index++
	return value, nil
}

type zeroRandomSource struct{}

func (zeroRandomSource) Intn(int) (int, error) {
	return 0, nil
}

type errRandomSource struct{}

func (errRandomSource) Intn(int) (int, error) {
	return 0, errors.New("random generator failed")
}
