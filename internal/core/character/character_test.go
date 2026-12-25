package character

import (
	"errors"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/testutil/randomtest"
)

func TestNewCreatesLevelOneCharacter(t *testing.T) {
	got, err := NewWithOptions("Alice", "job-01", "m", nil)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if got.ID == "" || got.PlayerID != "" || got.Name != "Alice" || got.JobID != "job-01" ||
		got.Gender != "m" || got.Level != InitialLevel || got.Experience != 0 ||
		got.Money != InitialMoney {
		t.Fatalf("New() = %#v", got)
	}
	if got.Stats.MaxHP < 30 || got.Stats.MaxHP > 32 || got.Stats.MaxMP < 6 || got.Stats.MaxMP > 8 ||
		got.Stats.HP != got.Stats.MaxHP || got.Stats.MP != got.Stats.MaxMP ||
		got.Stats.Attack < 6 || got.Stats.Attack > 8 ||
		got.Stats.Defense < 6 || got.Stats.Defense > 8 ||
		got.Stats.Agility < 6 || got.Stats.Agility > 8 {
		t.Fatalf("New() stats = %#v", got.Stats)
	}
}

func TestNewWithOptionsUsesInitialValuesAndSelectedIdentity(t *testing.T) {
	got, err := NewWithOptions("Alice", "job-02", "f", &randomtest.Sequence{Draws: []int{2, 1, 0, 2, 1}})
	if err != nil {
		t.Fatalf("NewWithOptions() error = %v", err)
	}
	if got.JobID != "job-02" || got.Gender != "f" || got.Money != InitialMoney {
		t.Fatalf("NewWithOptions() identity = %#v", got)
	}
	wantStats := Stats{MaxHP: 32, MaxMP: 7, HP: 32, MP: 7, Attack: 6, Defense: 8, Agility: 7}
	if got.Stats != wantStats {
		t.Fatalf("NewWithOptions() stats = %#v, want %#v", got.Stats, wantStats)
	}
}

func TestNewWithOptionsPropagatesEveryDrawFailure(t *testing.T) {
	failure := errors.New("random source failure")
	for draw := range 5 {
		rng := &randomtest.Sequence{Draws: make([]int, draw), Err: failure}
		if got, err := NewWithOptions("Alice", "job-01", "m", rng); !errors.Is(err, failure) || got.ID != "" {
			t.Errorf("draw %d: character=%+v err=%v, want %v", draw, got, err, failure)
		}
		if len(rng.Bounds) != draw+1 || rng.Bounds[draw] != 3 {
			t.Errorf("draw %d: bounds=%v, want 3 each", draw, rng.Bounds)
		}
	}
}

func TestNewWithOptionsRejectsInvalidStarterJobsAndGenders(t *testing.T) {
	// Disallowed job
	if _, err := NewWithOptions("Alice", "starter", "m", nil); err == nil {
		t.Fatal("expected error for fictional starter job, got nil")
	}
	if _, err := NewWithOptions("Alice", "job-13", "m", nil); err == nil {
		t.Fatal("expected error for non-starter job-13, got nil")
	}
	if _, err := NewWithOptions("Alice", "", "m", nil); err == nil {
		t.Fatal("expected error for empty job, got nil")
	}

	if _, err := NewWithOptions("Alice", "job-01", "female", nil); err != ErrInvalidGender {
		t.Fatalf("gender alias: %v", err)
	}
	if _, err := NewWithOptions("Alice", "job-01", "unspecified", nil); err == nil {
		t.Fatal("expected error for fictional unspecified gender, got nil")
	}
	if _, err := NewWithOptions("Alice", "job-01", "other", nil); err == nil {
		t.Fatal("expected error for fictional other gender, got nil")
	}
	if _, err := NewWithOptions("Alice", "job-01", "", nil); err == nil {
		t.Fatal("expected error for empty gender, got nil")
	}
}

func TestNewRejectsInvalidNames(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{name: "empty", input: ""},
		{name: "whitespace only", input: "   "},
		{name: "leading ascii space", input: " Hero"},
		{name: "trailing ascii space", input: "Hero "},
		{name: "surrounding ascii space", input: "  Hero  "},
		{name: "internal ascii space", input: "He ro"},
		{name: "leading fullwidth space", input: "　Hero"},
		{name: "trailing fullwidth space", input: "Hero　"},
		{name: "internal fullwidth space", input: "アリ　ボブ"},
		{name: "tab whitespace", input: "He\tro"},
		{name: "newline whitespace", input: "He\nro"},
		{name: "carriage return whitespace", input: "He\rro"},
		{name: "9 runes ascii too long", input: "123456789"},
		{name: "9 runes japanese too long", input: "あいうえおかきくけ"},
		{name: "33 runes too long", input: "123456789012345678901234567890123"},
		{name: "control character", input: "Ali\x00ce"},
		{name: "invalid utf8", input: "Ali\xffce"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := NewWithOptions(test.input, "job-01", "m", nil); !errors.Is(err, ErrInvalidName) {
				t.Fatalf("New(%q) error = %v, want %v", test.input, err, ErrInvalidName)
			}
			if _, err := NewWithOptions(test.input, "job-01", "m", nil); !errors.Is(err, ErrInvalidName) {
				t.Fatalf("NewWithOptions(%q) error = %v, want %v", test.input, err, ErrInvalidName)
			}
		})
	}
}

func TestNewAcceptsValidBoundaries(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{name: "1 rune ascii", input: "A"},
		{name: "1 rune japanese", input: "あ"},
		{name: "8 runes ascii", input: "12345678"},
		{name: "8 runes japanese", input: "あいうえおかきく"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			char, err := NewWithOptions(test.input, "job-01", "m", nil)
			if err != nil {
				t.Fatalf("New(%q) unexpected error = %v", test.input, err)
			}
			if char.Name != test.input {
				t.Fatalf("New(%q).Name = %q; want %q", test.input, char.Name, test.input)
			}

			charOpt, err := NewWithOptions(test.input, "job-01", "m", nil)
			if err != nil {
				t.Fatalf("NewWithOptions(%q) unexpected error = %v", test.input, err)
			}
			if charOpt.Name != test.input {
				t.Fatalf("NewWithOptions(%q).Name = %q; want %q", test.input, charOpt.Name, test.input)
			}
		})
	}
}

func TestCharacterMoneyEncapsulation(t *testing.T) {
	c := Character{Money: 100}

	// HasMoney
	if !c.HasMoney(50) || !c.HasMoney(100) || c.HasMoney(101) || c.HasMoney(-1) {
		t.Errorf("unexpected HasMoney results")
	}

	// AddMoney
	if err := c.AddMoney(50); err != nil || c.Money != 150 {
		t.Errorf("AddMoney(50) failed: money=%d, err=%v", c.Money, err)
	}
	if err := c.AddMoney(-10); !errors.Is(err, ErrInvalidAmount) {
		t.Errorf("AddMoney(-10) expected ErrInvalidAmount, got %v", err)
	}
	if MaxMoney != 999_999 {
		t.Fatalf("MaxMoney must equal authentic 999,999 G ceiling, got %d", MaxMoney)
	}

	// Max cap
	c.Money = MaxMoney - 50
	if err := c.AddMoney(100); err != nil || c.Money != MaxMoney {
		t.Errorf("AddMoney overflow cap failed: money=%d, err=%v", c.Money, err)
	}
	// AddMoney when already at MaxMoney
	if err := c.AddMoney(5000); err != nil || c.Money != MaxMoney {
		t.Errorf("AddMoney at MaxMoney failed: money=%d, err=%v", c.Money, err)
	}
	// AddMoney when over MaxMoney (stale state clamp)
	c.Money = 1_200_000
	if err := c.AddMoney(50); err != nil || c.Money != MaxMoney {
		t.Errorf("AddMoney over MaxMoney failed: money=%d, err=%v", c.Money, err)
	}
	c.Money = 1_200_000
	if err := c.AddMoney(0); err != nil || c.Money != MaxMoney {
		t.Errorf("AddMoney(0) over MaxMoney failed: money=%d, err=%v", c.Money, err)
	}

	// DeductMoney
	c.Money = 100
	if err := c.DeductMoney(40); err != nil || c.Money != 60 {
		t.Errorf("DeductMoney(40) failed: money=%d, err=%v", c.Money, err)
	}
	if err := c.DeductMoney(100); !errors.Is(err, ErrInsufficientFunds) || c.Money != 60 {
		t.Errorf("DeductMoney(100) expected ErrInsufficientFunds, got %v", err)
	}
	if err := c.DeductMoney(-5); !errors.Is(err, ErrInvalidAmount) {
		t.Errorf("DeductMoney(-5) expected ErrInvalidAmount, got %v", err)
	}
}

func TestCharacterSmallMedalsEncapsulation(t *testing.T) {
	c := Character{SmallMedals: 10}

	// HasSmallMedals
	if !c.HasSmallMedals(5) || !c.HasSmallMedals(10) || c.HasSmallMedals(11) || c.HasSmallMedals(-1) {
		t.Errorf("unexpected HasSmallMedals results")
	}

	// AddSmallMedals
	if err := c.AddSmallMedals(5); err != nil || c.SmallMedals != 15 {
		t.Errorf("AddSmallMedals(5) failed: medals=%d, err=%v", c.SmallMedals, err)
	}
	if err := c.AddSmallMedals(-1); !errors.Is(err, ErrInvalidAmount) {
		t.Errorf("AddSmallMedals(-1) expected ErrInvalidAmount, got %v", err)
	}
	// Max cap
	c.SmallMedals = MaxSmallMedals - 5
	if err := c.AddSmallMedals(10); err != nil || c.SmallMedals != MaxSmallMedals {
		t.Errorf("AddSmallMedals overflow cap failed: medals=%d, err=%v", c.SmallMedals, err)
	}

	// DeductSmallMedals
	c.SmallMedals = 10
	if err := c.DeductSmallMedals(4); err != nil || c.SmallMedals != 6 {
		t.Errorf("DeductSmallMedals(4) failed: medals=%d, err=%v", c.SmallMedals, err)
	}
	if err := c.DeductSmallMedals(20); !errors.Is(err, ErrInsufficientMedals) || c.SmallMedals != 6 {
		t.Errorf("DeductSmallMedals(20) expected ErrInsufficientMedals, got %v", err)
	}
	if err := c.DeductSmallMedals(-1); !errors.Is(err, ErrInvalidAmount) {
		t.Errorf("DeductSmallMedals(-1) expected ErrInvalidAmount, got %v", err)
	}
}

func TestCharacterOrbEncapsulation(t *testing.T) {
	c := Character{Orb: ""}

	if c.OrbCount() != 0 {
		t.Fatalf("expected 0 orbs, got %d", c.OrbCount())
	}

	if c.HasAllOrbs() {
		t.Fatal("expected HasAllOrbs to be false for empty orb string")
	}
	if c.IsRamiaAwakened() {
		t.Fatal("expected IsRamiaAwakened to be false")
	}

	// Add valid orb
	added, err := c.AddOrb(OrbSilver)
	if err != nil || !added || !c.HasOrb(OrbSilver) {
		t.Fatalf("failed to add OrbSilver: added=%v, err=%v", added, err)
	}
	if c.OrbCount() != 1 {
		t.Fatalf("expected 1 orb, got %d", c.OrbCount())
	}

	// Duplicate add returns added=false, err=nil
	added, err = c.AddOrb(OrbSilver)
	if err != nil || added {
		t.Fatalf("expected duplicate AddOrb to return false, nil; got added=%v, err=%v", added, err)
	}

	// Invalid orb rune
	_, err = c.AddOrb('x')
	if !errors.Is(err, ErrInvalidOrbRune) {
		t.Fatalf("expected ErrInvalidOrbRune, got %v", err)
	}

	// Add remaining 5 orbs
	for _, orb := range []rune{OrbRed, OrbBlue, OrbGreen, OrbYellow, OrbPurple} {
		added, err := c.AddOrb(orb)
		if err != nil || !added {
			t.Fatalf("failed to add orb %c: %v", orb, err)
		}
	}

	if c.OrbCount() != 6 {
		t.Fatalf("expected 6 orbs, got %d", c.OrbCount())
	}
	if !c.HasAllOrbs() {
		t.Fatal("expected HasAllOrbs to be true")
	}

	// Awaken Ramia
	c.SetRamiaAwakened()
	if !c.IsRamiaAwakened() {
		t.Fatal("expected IsRamiaAwakened to be true")
	}
	if c.Orb != "G" {
		t.Fatalf("expected Orb to be 'G', got %q", c.Orb)
	}

	// Clear orbs
	c.ClearOrbs()
	if c.Orb != "" || c.OrbCount() != 0 || c.IsRamiaAwakened() {
		t.Fatalf("expected cleared orbs, got %q", c.Orb)
	}
}

func TestCharacterSetAllOrbs(t *testing.T) {
	cases := []struct {
		name       string
		initialOrb string
	}{
		{name: "empty", initialOrb: ""},
		{name: "partial", initialOrb: "sb"},
		{name: "all standard", initialOrb: "srbgyp"},
		{name: "awakened Ramia", initialOrb: "G"},
		{name: "hybrid corrupted state", initialOrb: "Gsrbgyp"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := Character{Orb: tc.initialOrb}
			c.SetAllOrbs()

			if c.Orb != "srbgyp" {
				t.Fatalf("expected Orb to be %q, got %q", "srbgyp", c.Orb)
			}
			if c.OrbCount() != 6 {
				t.Fatalf("expected OrbCount to be 6, got %d", c.OrbCount())
			}
			if !c.HasAllOrbs() {
				t.Fatal("expected HasAllOrbs to be true")
			}
			if c.IsRamiaAwakened() {
				t.Fatal("expected IsRamiaAwakened to be false")
			}
			for _, r := range ValidOrbRunes {
				if !c.HasOrb(r) {
					t.Fatalf("expected HasOrb(%c) to be true", r)
				}
			}
		})
	}
}

func TestApplyJobChangeHalvesStatsAndResetsProgression(t *testing.T) {
	value := Character{
		JobID: "job-old", Level: 42, Experience: 1234, SP: 7, JobLevel: 2, OverLevel: true,
		Stats: Stats{MaxHP: 101, MaxMP: 19, HP: 1, MP: 1, Attack: 25, Defense: 9, Agility: 20},
	}
	if err := value.ApplyJobChange("job-new", 3); err != nil {
		t.Fatal(err)
	}
	if value.JobID != "job-new" || value.OldJobID != "job-old" || value.OldSP != 7 || value.SP != 3 {
		t.Fatalf("job state = %#v", value)
	}
	if value.Stats.MaxHP != 50 || value.Stats.MaxMP != 10 || value.Stats.Attack != 12 ||
		value.Stats.Defense != 10 || value.Stats.Agility != 10 ||
		value.Stats.HP != value.Stats.MaxHP || value.Stats.MP != value.Stats.MaxMP {
		t.Fatalf("stats = %#v", value.Stats)
	}
	if value.Level != 1 || value.Experience != 0 || value.JobLevel != 3 || value.OverLevel {
		t.Fatalf("progression = %#v", value)
	}
}

func TestApplyJobChange_OverLevelPreservation(t *testing.T) {
	tests := []struct {
		name          string
		initialJob    string
		targetJob     string
		initOverLevel bool
		wantOverLevel bool
	}{
		{
			name:          "same job preserves OverLevel true",
			initialJob:    "job-01",
			targetJob:     "job-01",
			initOverLevel: true,
			wantOverLevel: true,
		},
		{
			name:          "same job preserves OverLevel false",
			initialJob:    "job-01",
			targetJob:     "job-01",
			initOverLevel: false,
			wantOverLevel: false,
		},
		{
			name:          "different job resets OverLevel true to false",
			initialJob:    "job-01",
			targetJob:     "job-02",
			initOverLevel: true,
			wantOverLevel: false,
		},
		{
			name:          "different job keeps OverLevel false",
			initialJob:    "job-01",
			targetJob:     "job-02",
			initOverLevel: false,
			wantOverLevel: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := Character{
				JobID:     tc.initialJob,
				Level:     50,
				OverLevel: tc.initOverLevel,
				Stats:     Stats{MaxHP: 100, MaxMP: 50, HP: 10, MP: 10, Attack: 30, Defense: 20, Agility: 20},
			}
			if err := c.ApplyJobChange(tc.targetJob, 10); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if c.OverLevel != tc.wantOverLevel {
				t.Errorf("OverLevel = %v, want %v", c.OverLevel, tc.wantOverLevel)
			}
			if c.Level != 1 {
				t.Errorf("Level = %d, want 1", c.Level)
			}
			if c.Experience != 0 {
				t.Errorf("Experience = %d, want 0", c.Experience)
			}
			if c.Stats.MaxHP != 50 || c.Stats.HP != 50 {
				t.Errorf("MaxHP = %d, HP = %d, want 50", c.Stats.MaxHP, c.Stats.HP)
			}
		})
	}
}

func TestFutureMemorySnapshotAndRestoration(t *testing.T) {
	c := Character{
		ID:         "char-1",
		JobID:      "job-05",
		OldJobID:   "job-01",
		Level:      45,
		Experience: 8900,
		SP:         80,
		OldSP:      50,
		Gender:     "m",
		OverLevel:  true,
		OverFuture: 1, // capacity for 1 + 1 = 2 snapshots (index 0, 1)
		Stats: Stats{
			MaxHP:   500,
			MaxMP:   200,
			HP:      150,
			MP:      80,
			Attack:  120,
			Defense: 90,
			Agility: 75,
		},
	}

	// CanSave checks
	if !c.CanSaveFutureMemory(0) {
		t.Fatal("expected CanSaveFutureMemory(0) with OverFuture=1 to be true")
	}
	if !c.CanSaveFutureMemory(1) {
		t.Fatal("expected CanSaveFutureMemory(1) with OverFuture=1 to be true")
	}
	if c.CanSaveFutureMemory(2) {
		t.Fatal("expected CanSaveFutureMemory(2) with OverFuture=1 to be false")
	}

	// If JobMemory is set (during recall), cannot save
	c.JobMemory = &JobMemory{JobID: "job-08"}
	if c.CanSaveFutureMemory(0) {
		t.Fatal("expected CanSaveFutureMemory to be false when JobMemory is active")
	}
	c.JobMemory = nil

	now := time.Now()
	snapshot := c.CreateFutureMemory("mem-1", now)
	if snapshot.ID != "mem-1" || snapshot.CharacterID != "char-1" || snapshot.JobID != "job-05" ||
		snapshot.OldJobID != "job-01" || snapshot.Level != 45 || snapshot.MaxHP != 500 || snapshot.Attack != 120 {
		t.Fatalf("unexpected snapshot: %#v", snapshot)
	}

	// Change character state to simulate different job / level
	c.JobID = "job-02"
	c.OldJobID = "job-05"
	c.Level = 10
	c.Experience = 200
	c.Stats = Stats{MaxHP: 100, MaxMP: 50, HP: 50, MP: 20, Attack: 30, Defense: 30, Agility: 30}
	c.SP = 10
	c.OldSP = 80
	c.OverLevel = false

	// Apply FutureMemory
	if err := c.ApplyFutureMemory(snapshot, 95, 60); err != nil {
		t.Fatalf("ApplyFutureMemory failed: %v", err)
	}

	if c.JobID != "job-05" || c.OldJobID != "job-01" || c.Level != 45 || c.Experience != 8900 {
		t.Fatalf("unexpected job/level state after recall: %#v", c)
	}
	if c.Stats.MaxHP != 500 || c.Stats.HP != 500 || c.Stats.MaxMP != 200 || c.Stats.MP != 200 ||
		c.Stats.Attack != 120 || c.Stats.Defense != 90 || c.Stats.Agility != 75 {
		t.Fatalf("unexpected stats after recall: %#v", c.Stats)
	}
	if c.SP != 95 || c.OldSP != 60 || !c.OverLevel {
		t.Fatalf("unexpected SP or OverLevel after recall: SP=%d, OldSP=%d, OverLevel=%v", c.SP, c.OldSP, c.OverLevel)
	}
}

func TestCharacterColor(t *testing.T) {
	char, err := NewWithOptions("Hero", "job-01", "m", nil)
	if err != nil {
		t.Fatalf("New() failed: %v", err)
	}
	if char.Color != DefaultColor {
		t.Errorf("expected initial color %q, got %q", DefaultColor, char.Color)
	}

	// home.cgi color takes the first #RRGGBB in the input, case kept.
	for input, want := range map[string]string{
		"#000000": "#000000", "#FF3333": "#FF3333", "#ff007f": "#ff007f",
		"赤 #FF0000 にする": "#FF0000", "#1234567": "#123456", "#12 #abcdef": "#abcdef",
	} {
		if err := char.SetColor(input); err != nil || char.Color != want {
			t.Errorf("SetColor(%q) = %q, %v; want %q", input, char.Color, err, want)
		}
	}

	for _, input := range []string{"", "red", "#12345", "#gggggg", "123456"} {
		before := char.Color
		if err := char.SetColor(input); !errors.Is(err, ErrInvalidColor) || char.Color != before {
			t.Errorf("SetColor(%q) = %q, %v; want ErrInvalidColor and %q kept", input, char.Color, err, before)
		}
	}
}

func TestConvertExperienceToMoney(t *testing.T) {
	for _, tc := range []struct {
		exp, money int
		rate       float64
		wantGain   int
		wantMoney  int
	}{
		{98020, 100, 1.4999, 14, 114},
		{98000, 100, 1.4999, -14, 86}, // truncates toward zero
		{96040, 100, 1.4999, -2954, -2854},
		{98020, MaxMoney, 1, 10, MaxMoney},
	} {
		c := Character{Experience: tc.exp, Money: tc.money}
		if gain := c.ConvertExperienceToMoney(98010, tc.rate); gain != tc.wantGain || c.Money != tc.wantMoney || c.Experience != 98010 {
			t.Errorf("%+v: gain=%d money=%d exp=%d", tc, gain, c.Money, c.Experience)
		}
	}
}
