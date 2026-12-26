package validation_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/witchcraze/party2re/internal/validation"
)

func TestStripLegacyText(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"unchanged ascii", "Hello, World!", "Hello, World!"},
		{"deletes CR and LF", "a\r\nb\nc\rd", "abcd"},
		{"deletes combining diacritics U+0300-U+036F", "e\u0300\u0301\u036f", "e"},
		{"deletes Thai marks U+0E34-U+0E3A and U+0E47-U+0E4E", "ก\u0E34\u0E3A\u0E47\u0E4Eข", "กข"},
		{"preserves precomposed accent and dakuten", "éか\u3099", "éか\u3099"},
		{"preserves tab and other controls", "a\tb\u20D0", "a\tb\u20D0"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := validation.StripLegacyText(tc.input); got != tc.want {
				t.Errorf("StripLegacyText(%q) = %q; want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestSanitizeText(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "trims whitespace",
			input:    "   hello world   ",
			expected: "hello world",
		},
		{
			name:     "nfc normalization for decomposed e and acute accent",
			input:    "e\u0301",
			expected: "é",
		},
		{
			name:     "nfc normalization for decomposed japanese dakuten",
			input:    "か\u3099",
			expected: "が",
		},
		{
			name:     "empty string",
			input:    "   \t\n  ",
			expected: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := validation.SanitizeText(tc.input)
			if got != tc.expected {
				t.Errorf("SanitizeText(%q) = %q; want %q", tc.input, got, tc.expected)
			}
		})
	}
}

func TestValidateSingleLine(t *testing.T) {
	tests := []struct {
		name       string
		input      string
		maxRunes   int
		wantErr    error
		wantOutput string
	}{
		{
			name:       "valid ascii string",
			input:      "  ValidName123  ",
			maxRunes:   20,
			wantErr:    nil,
			wantOutput: "ValidName123",
		},
		{
			name:       "valid unicode string",
			input:      "  勇者アリス  ",
			maxRunes:   10,
			wantErr:    nil,
			wantOutput: "勇者アリス",
		},
		{
			name:       "empty string",
			input:      "   ",
			maxRunes:   10,
			wantErr:    validation.ErrEmpty,
			wantOutput: "",
		},
		{
			name:       "exceeds max runes",
			input:      "123456",
			maxRunes:   5,
			wantErr:    validation.ErrTooLong,
			wantOutput: "",
		},
		{
			name:       "strips newline in single line as decode_pt does",
			input:      "Line1\nLine2",
			maxRunes:   20,
			wantErr:    nil,
			wantOutput: "Line1Line2",
		},
		{
			name:       "strips carriage return in single line as decode_pt does",
			input:      "Line1\rLine2",
			maxRunes:   20,
			wantErr:    nil,
			wantOutput: "Line1Line2",
		},
		{
			name:       "contains tab control character",
			input:      "Line1\tLine2",
			maxRunes:   20,
			wantErr:    validation.ErrControlCharacter,
			wantOutput: "",
		},
		{
			name:       "contains null byte",
			input:      "Hello\x00World",
			maxRunes:   20,
			wantErr:    validation.ErrControlCharacter,
			wantOutput: "",
		},
		{
			name:       "contains zero-width space",
			input:      "Invisible\u200BSpace",
			maxRunes:   20,
			wantErr:    validation.ErrZeroWidth,
			wantOutput: "",
		},
		{
			name:       "contains Unicode line separator U+2028",
			input:      "a\u2028b",
			maxRunes:   20,
			wantErr:    validation.ErrControlCharacter,
			wantOutput: "",
		},
		{
			name:       "contains Unicode paragraph separator U+2029",
			input:      "a\u2029b",
			maxRunes:   20,
			wantErr:    validation.ErrControlCharacter,
			wantOutput: "",
		},
		{
			name:       "contains zero-width non-joiner",
			input:      "Invisible\u200CChar",
			maxRunes:   20,
			wantErr:    validation.ErrZeroWidth,
			wantOutput: "",
		},
		{
			name:       "contains byte order mark BOM",
			input:      "BOM\uFEFFText",
			maxRunes:   20,
			wantErr:    validation.ErrZeroWidth,
			wantOutput: "",
		},
		{
			name:       "contains RLO bidi override",
			input:      "Hello\u202EWorld",
			maxRunes:   20,
			wantErr:    validation.ErrBidiOverride,
			wantOutput: "",
		},
		{
			name:       "contains LRO bidi override",
			input:      "Hello\u202DWorld",
			maxRunes:   20,
			wantErr:    validation.ErrBidiOverride,
			wantOutput: "",
		},
		{
			name:       "contains bidi isolate",
			input:      "Hello\u2066World",
			maxRunes:   20,
			wantErr:    validation.ErrBidiOverride,
			wantOutput: "",
		},
		{
			name:       "strips decode_pt combining marks",
			input:      "Z\u0300\u0301\u0302algo",
			maxRunes:   20,
			wantErr:    nil,
			wantOutput: "Zalgo",
		},
		{
			name:       "zalgo text with more than 2 consecutive combining marks outside decode_pt",
			input:      "Z\u20D0\u20D1\u20D2algo",
			maxRunes:   20,
			wantErr:    validation.ErrZalgo,
			wantOutput: "",
		},
		{
			name:       "valid combining marks up to 2 outside decode_pt",
			input:      "Z\u20D0\u20D1algo",
			maxRunes:   20,
			wantErr:    nil,
			wantOutput: "Z\u20D0\u20D1algo",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := validation.ValidateSingleLine(tc.input, tc.maxRunes)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("ValidateSingleLine(%q, %d) error = %v; want %v", tc.input, tc.maxRunes, err, tc.wantErr)
				}
			} else {
				if err != nil {
					t.Fatalf("ValidateSingleLine(%q, %d) unexpected error = %v", tc.input, tc.maxRunes, err)
				}
				if got != tc.wantOutput {
					t.Errorf("ValidateSingleLine(%q, %d) = %q; want %q", tc.input, tc.maxRunes, got, tc.wantOutput)
				}
			}
		})
	}
}

func TestCheckText(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantErr error
	}{
		{"accepts plain text unchanged", " a,;<>＠ ", nil},
		{"rejects LF", "a\nb", validation.ErrControlCharacter},
		{"rejects CR", "a\rb", validation.ErrControlCharacter},
		{"rejects tab", "a\tb", validation.ErrControlCharacter},
		{"rejects other controls", "a\x07b", validation.ErrControlCharacter},
		{"rejects C1 control", "a\u0085b", validation.ErrControlCharacter},
		{"rejects Unicode line separator U+2028", "a\u2028b", validation.ErrControlCharacter},
		{"rejects Unicode paragraph separator U+2029", "a\u2029b", validation.ErrControlCharacter},
		{"rejects zero-width", "a\u200bb", validation.ErrZeroWidth},
		{"rejects bidi override", "a\u202eb", validation.ErrBidiOverride},
		{"rejects zalgo", "Z\u20D0\u20D1\u20D2", validation.ErrZalgo},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := validation.CheckText(tc.input); !errors.Is(err, tc.wantErr) {
				t.Fatalf("CheckText(%q) = %v; want %v", tc.input, err, tc.wantErr)
			}
		})
	}
}

func TestValidateCharacterName(t *testing.T) {
	tests := []struct {
		name       string
		input      string
		wantErr    error
		wantOutput string
	}{
		{
			name:       "valid 1-character ascii name",
			input:      "A",
			wantErr:    nil,
			wantOutput: "A",
		},
		{
			name:       "valid 1-character japanese name",
			input:      "あ",
			wantErr:    nil,
			wantOutput: "あ",
		},
		{
			name:       "valid 8-character ascii name",
			input:      "12345678",
			wantErr:    nil,
			wantOutput: "12345678",
		},
		{
			name:       "valid 8-character japanese name",
			input:      "あいうえおかきく",
			wantErr:    nil,
			wantOutput: "あいうえおかきく",
		},
		{
			name:       "9-character ascii name exceeds limit",
			input:      "123456789",
			wantErr:    validation.ErrTooLong,
			wantOutput: "",
		},
		{
			name:       "9-character japanese name exceeds limit",
			input:      "あいうえおかきくけ",
			wantErr:    validation.ErrTooLong,
			wantOutput: "",
		},
		{
			name:       "33-character name exceeds limit",
			input:      strings.Repeat("あ", 33),
			wantErr:    validation.ErrTooLong,
			wantOutput: "",
		},
		{
			name:       "empty name",
			input:      "",
			wantErr:    validation.ErrEmpty,
			wantOutput: "",
		},
		{
			name:       "whitespace only name",
			input:      "   ",
			wantErr:    validation.ErrInternalWhitespace,
			wantOutput: "",
		},
		{
			name:       "leading whitespace rejected",
			input:      " Merino",
			wantErr:    validation.ErrInternalWhitespace,
			wantOutput: "",
		},
		{
			name:       "trailing whitespace rejected",
			input:      "Merino ",
			wantErr:    validation.ErrInternalWhitespace,
			wantOutput: "",
		},
		{
			name:       "surrounding whitespace rejected",
			input:      "  Merino  ",
			wantErr:    validation.ErrInternalWhitespace,
			wantOutput: "",
		},
		{
			name:       "leading fullwidth whitespace rejected",
			input:      "　Merino",
			wantErr:    validation.ErrInternalWhitespace,
			wantOutput: "",
		},
		{
			name:       "trailing fullwidth whitespace rejected",
			input:      "Merino　",
			wantErr:    validation.ErrInternalWhitespace,
			wantOutput: "",
		},
		{
			name:       "contains internal whitespace",
			input:      "A Bob",
			wantErr:    validation.ErrInternalWhitespace,
			wantOutput: "",
		},
		{
			name:       "contains fullwidth whitespace",
			input:      "アリ　ボブ",
			wantErr:    validation.ErrInternalWhitespace,
			wantOutput: "",
		},
		{
			name:       "contains internal tab",
			input:      "A\tB",
			wantErr:    validation.ErrInternalWhitespace,
			wantOutput: "",
		},
		{
			name:       "contains nbsp",
			input:      "A\u00A0B",
			wantErr:    validation.ErrInternalWhitespace,
			wantOutput: "",
		},
		{
			name:       "contains em space",
			input:      "A\u2003B",
			wantErr:    validation.ErrInternalWhitespace,
			wantOutput: "",
		},
		{
			name:       "strips internal newline as decode_pt does",
			input:      "A\nB",
			wantErr:    nil,
			wantOutput: "AB",
		},
		{
			name:       "strips decode_pt combining marks before NFC",
			input:      "Ka\u0301",
			wantErr:    nil,
			wantOutput: "Ka",
		},
		{
			name:       "nfc normalization converts decomposed dakuten",
			input:      "か\u3099",
			wantErr:    nil,
			wantOutput: "が",
		},
		{
			name:       "contains prohibited comma",
			input:      "Alice,B",
			wantErr:    validation.ErrProhibitedCharacter,
			wantOutput: "",
		},
		{
			name:       "contains prohibited at sign",
			input:      "@Alice",
			wantErr:    validation.ErrProhibitedCharacter,
			wantOutput: "",
		},
		{
			name:       "contains prohibited fullwidth at sign",
			input:      "＠Alice",
			wantErr:    validation.ErrProhibitedCharacter,
			wantOutput: "",
		},
		{
			name:       "contains prohibited quotes",
			input:      `"Alice"`,
			wantErr:    validation.ErrProhibitedCharacter,
			wantOutput: "",
		},
		{
			name:       "contains prohibited single quote",
			input:      "'Alice'",
			wantErr:    validation.ErrProhibitedCharacter,
			wantOutput: "",
		},
		{
			name:       "contains prohibited semicolon",
			input:      "Alice;",
			wantErr:    validation.ErrProhibitedCharacter,
			wantOutput: "",
		},
		{
			name:       "contains prohibited ampersand",
			input:      "A&B",
			wantErr:    validation.ErrProhibitedCharacter,
			wantOutput: "",
		},
		{
			name:       "accepts backslash on creation",
			input:      "A\\B",
			wantErr:    nil,
			wantOutput: "A\\B",
		},
		{
			name:       "accepts slash on creation",
			input:      "A/B",
			wantErr:    nil,
			wantOutput: "A/B",
		},
		{
			name:       "contains prohibited angle brackets",
			input:      "<Alice>",
			wantErr:    validation.ErrProhibitedCharacter,
			wantOutput: "",
		},
		{
			name:       "contains zero-width character",
			input:      "A\u200Blice",
			wantErr:    validation.ErrZeroWidth,
			wantOutput: "",
		},
		{
			name:       "contains bidi override",
			input:      "A\u202Elice",
			wantErr:    validation.ErrBidiOverride,
			wantOutput: "",
		},
		{
			name:       "contains zalgo marks outside decode_pt",
			input:      "Z\u20D0\u20D1\u20D2al",
			wantErr:    validation.ErrZalgo,
			wantOutput: "",
		},
		{
			name:       "perl-false zero",
			input:      "0",
			wantErr:    validation.ErrEmpty,
			wantOutput: "",
		},
		{
			name:       "perl-false zero after legacy strip",
			input:      "0\n\u0301",
			wantErr:    validation.ErrEmpty,
			wantOutput: "",
		},
		{
			name:       "non-false zero-prefixed name",
			input:      "00",
			wantErr:    nil,
			wantOutput: "00",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := validation.ValidateCharacterName(tc.input)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("ValidateCharacterName(%q) error = %v; want %v", tc.input, err, tc.wantErr)
				}
			} else {
				if err != nil {
					t.Fatalf("ValidateCharacterName(%q) unexpected error = %v", tc.input, err)
				}
				if got != tc.wantOutput {
					t.Errorf("ValidateCharacterName(%q) = %q; want %q", tc.input, got, tc.wantOutput)
				}
			}
		})
	}
}

func TestValidateCharacterRename(t *testing.T) {
	if _, err := validation.ValidateCharacterRename("A\\B"); !errors.Is(err, validation.ErrProhibitedCharacter) {
		t.Fatalf("ValidateCharacterRename backslash = %v; want ErrProhibitedCharacter", err)
	}
	if _, err := validation.ValidateCharacterRename("A/B"); !errors.Is(err, validation.ErrProhibitedCharacter) {
		t.Fatalf("ValidateCharacterRename slash = %v; want ErrProhibitedCharacter", err)
	}
	if got, err := validation.ValidateCharacterRename("A\nB\u0301"); err != nil || got != "AB" {
		t.Fatalf("ValidateCharacterRename stripped = %q, %v; want %q, nil", got, err, "AB")
	}
	if _, err := validation.ValidateCharacterRename("A\u00A0B"); !errors.Is(err, validation.ErrInternalWhitespace) {
		t.Fatalf("ValidateCharacterRename nbsp = %v; want ErrInternalWhitespace", err)
	}
	if _, err := validation.ValidateCharacterRename("A\u2003B"); !errors.Is(err, validation.ErrInternalWhitespace) {
		t.Fatalf("ValidateCharacterRename em space = %v; want ErrInternalWhitespace", err)
	}
	if _, err := validation.ValidateCharacterRename("0"); !errors.Is(err, validation.ErrEmpty) {
		t.Fatalf("ValidateCharacterRename zero = %v; want ErrEmpty", err)
	}
	if _, err := validation.ValidateCharacterRename("0\n\u0301"); !errors.Is(err, validation.ErrEmpty) {
		t.Fatalf("ValidateCharacterRename stripped zero = %v; want ErrEmpty", err)
	}
	if got, err := validation.ValidateCharacterRename("00"); err != nil || got != "00" {
		t.Fatalf("ValidateCharacterRename 00 = %q, %v; want %q, nil", got, err, "00")
	}
}

func TestValidateGuildName(t *testing.T) {
	tests := []struct {
		name       string
		input      string
		wantErr    error
		wantOutput string
	}{
		{
			name:       "valid standard name",
			input:      "Knights",
			wantErr:    nil,
			wantOutput: "Knights",
		},
		{
			name:       "valid japanese name",
			input:      "勇者のギルド",
			wantErr:    nil,
			wantOutput: "勇者のギルド",
		},
		{
			name:    "Perl-false zero rejected",
			input:   "0",
			wantErr: validation.ErrEmpty,
		},
		{
			name:       "valid 16-character ascii name",
			input:      strings.Repeat("a", 16),
			wantErr:    nil,
			wantOutput: strings.Repeat("a", 16),
		},
		{
			name:       "valid 16-character japanese name",
			input:      strings.Repeat("あ", 16),
			wantErr:    nil,
			wantOutput: strings.Repeat("あ", 16),
		},
		{
			name:       "strips decode_pt combining marks",
			input:      "Ka\u0301",
			wantErr:    nil,
			wantOutput: "Ka",
		},
		{
			name:       "nfc normalization converts decomposed dakuten",
			input:      "か\u3099",
			wantErr:    nil,
			wantOutput: "が",
		},
		{
			name:       "17-character ascii name exceeds limit",
			input:      strings.Repeat("a", 17),
			wantErr:    validation.ErrTooLong,
			wantOutput: "",
		},
		{
			name:       "17-character japanese name exceeds limit",
			input:      strings.Repeat("あ", 17),
			wantErr:    validation.ErrTooLong,
			wantOutput: "",
		},
		{
			name:       "empty name",
			input:      "",
			wantErr:    validation.ErrEmpty,
			wantOutput: "",
		},
		{
			name:       "whitespace only name",
			input:      "   ",
			wantErr:    validation.ErrInternalWhitespace,
			wantOutput: "",
		},
		{
			name:       "leading whitespace rejected",
			input:      " Knights",
			wantErr:    validation.ErrInternalWhitespace,
			wantOutput: "",
		},
		{
			name:       "trailing whitespace rejected",
			input:      "Knights ",
			wantErr:    validation.ErrInternalWhitespace,
			wantOutput: "",
		},
		{
			name:       "internal ascii whitespace rejected",
			input:      "Alice Bob",
			wantErr:    validation.ErrInternalWhitespace,
			wantOutput: "",
		},
		{
			name:       "japanese fullwidth space rejected",
			input:      "アリス　ボブ",
			wantErr:    validation.ErrInternalWhitespace,
			wantOutput: "",
		},
		{
			name:       "tab whitespace rejected",
			input:      "Alice\tBob",
			wantErr:    validation.ErrInternalWhitespace,
			wantOutput: "",
		},
		{
			name:       "nbsp rejected",
			input:      "Alice\u00A0Bob",
			wantErr:    validation.ErrInternalWhitespace,
			wantOutput: "",
		},
		{
			name:       "em space rejected",
			input:      "Alice\u2003Bob",
			wantErr:    validation.ErrInternalWhitespace,
			wantOutput: "",
		},
		{
			name:       "strips newline as decode_pt does",
			input:      "Alice\nBob",
			wantErr:    nil,
			wantOutput: "AliceBob",
		},
		{
			name:       "contains prohibited comma",
			input:      "Alice,Bob",
			wantErr:    validation.ErrProhibitedCharacter,
			wantOutput: "",
		},
		{
			name:       "contains prohibited semicolon",
			input:      "Alice;Bob",
			wantErr:    validation.ErrProhibitedCharacter,
			wantOutput: "",
		},
		{
			name:       "contains prohibited double quote",
			input:      `"Alice"`,
			wantErr:    validation.ErrProhibitedCharacter,
			wantOutput: "",
		},
		{
			name:       "contains prohibited single quote",
			input:      "'Alice'",
			wantErr:    validation.ErrProhibitedCharacter,
			wantOutput: "",
		},
		{
			name:       "contains prohibited ampersand",
			input:      "Alice&Bob",
			wantErr:    validation.ErrProhibitedCharacter,
			wantOutput: "",
		},
		{
			name:       "contains prohibited less than",
			input:      "<Alice>",
			wantErr:    validation.ErrProhibitedCharacter,
			wantOutput: "",
		},
		{
			name:       "contains prohibited greater than",
			input:      "Alice>Bob",
			wantErr:    validation.ErrProhibitedCharacter,
			wantOutput: "",
		},
		{
			name:       "contains prohibited at sign",
			input:      "@Alice",
			wantErr:    validation.ErrProhibitedCharacter,
			wantOutput: "",
		},
		{
			name:       "contains prohibited fullwidth at sign",
			input:      "＠Alice",
			wantErr:    validation.ErrProhibitedCharacter,
			wantOutput: "",
		},
		{
			name:       "accepts backslash",
			input:      `Alice\Bob`,
			wantErr:    nil,
			wantOutput: `Alice\Bob`,
		},
		{
			name:       "accepts slash",
			input:      "Alice/Bob",
			wantErr:    nil,
			wantOutput: "Alice/Bob",
		},
		{
			name:       "contains c0 control character",
			input:      "Alice\x00Bob",
			wantErr:    validation.ErrControlCharacter,
			wantOutput: "",
		},
		{
			name:       "contains c1 control character",
			input:      "Alice\u0080Bob",
			wantErr:    validation.ErrControlCharacter,
			wantOutput: "",
		},
		{
			name:       "contains zero-width space",
			input:      "Alice\u200BBob",
			wantErr:    validation.ErrZeroWidth,
			wantOutput: "",
		},
		{
			name:       "contains zero-width non-joiner",
			input:      "Alice\u200CBob",
			wantErr:    validation.ErrZeroWidth,
			wantOutput: "",
		},
		{
			name:       "contains bidi override",
			input:      "Alice\u202EBob",
			wantErr:    validation.ErrBidiOverride,
			wantOutput: "",
		},
		{
			name:       "contains zalgo marks outside decode_pt",
			input:      "Z\u20D0\u20D1\u20D2algo",
			wantErr:    validation.ErrZalgo,
			wantOutput: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := validation.ValidateGuildName(tc.input)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("ValidateGuildName(%q) error = %v; want %v", tc.input, err, tc.wantErr)
				}
			} else {
				if err != nil {
					t.Fatalf("ValidateGuildName(%q) unexpected error = %v", tc.input, err)
				}
				if got != tc.wantOutput {
					t.Errorf("ValidateGuildName(%q) = %q; want %q", tc.input, got, tc.wantOutput)
				}
			}
		})
	}
}

// PvP and GvG stage bounds (quest.cgi:543–548).
func TestValidMatchStage(t *testing.T) {
	for _, tc := range []struct {
		stage, jobLevel int
		want            bool
	}{
		{-1, 30, false}, {0, 0, true}, {2, 0, true}, {3, 0, false},
		{27, 25, true}, {27, 30, true}, {28, 30, false},
	} {
		if got := validation.ValidMatchStage(tc.stage, tc.jobLevel); got != tc.want {
			t.Errorf("ValidMatchStage(%d, %d) = %v", tc.stage, tc.jobLevel, got)
		}
	}
}

// PvP/GvG offered stages (quest.cgi:207–228) vs accepted stages (quest.cgi:543–548).
func TestOfferedAndValidMatchStages(t *testing.T) {
	cases := []struct {
		jobLevel  int
		wantOffer []int
		accept22  bool
		accept24  bool
	}{
		{5, []int{0, 1, 2, 3, 4, 5, 6, 7}, false, false},
		{6, []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 22}, false, false},
		{19, []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 22}, false, false},
		{20, []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 22}, true, false},
		{49, []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 22}, true, true},
		{50, []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 22, 24}, true, true},
	}

	for _, tc := range cases {
		gotOffer := validation.OfferedMatchStages(tc.jobLevel)
		if !slices.Equal(gotOffer, tc.wantOffer) {
			t.Errorf("OfferedMatchStages(%d) = %v, want %v", tc.jobLevel, gotOffer, tc.wantOffer)
		}
		if got := validation.ValidMatchStage(22, tc.jobLevel); got != tc.accept22 {
			t.Errorf("ValidMatchStage(22, %d) = %v, want %v", tc.jobLevel, got, tc.accept22)
		}
		if got := validation.ValidMatchStage(24, tc.jobLevel); got != tc.accept24 {
			t.Errorf("ValidMatchStage(24, %d) = %v, want %v", tc.jobLevel, got, tc.accept24)
		}
		for _, stage := range gotOffer {
			wantAccept := stage != 22 || tc.accept22
			if got := validation.ValidMatchStage(stage, tc.jobLevel); got != wantAccept {
				t.Errorf("ValidMatchStage(%d, %d) = %v, want %v", stage, tc.jobLevel, got, wantAccept)
			}
		}
	}
}

func TestValidateQuestName(t *testing.T) {
	tests := []struct {
		name       string
		input      string
		wantErr    error
		wantOutput string
	}{
		{name: "valid 50 runes", input: strings.Repeat("あ", 50), wantOutput: strings.Repeat("あ", 50)},
		{name: "51 runes exceeds limit", input: strings.Repeat("あ", 51), wantErr: validation.ErrTooLong},
		{name: "empty name", input: "", wantErr: validation.ErrEmpty},
		{name: "ascii whitespace rejected", input: "solo quest", wantErr: validation.ErrInternalWhitespace},
		{name: "fullwidth whitespace rejected", input: "冒険　隊", wantErr: validation.ErrInternalWhitespace},
		{name: "nbsp rejected", input: "冒険\u00A0隊", wantErr: validation.ErrInternalWhitespace},
		{name: "em space rejected", input: "冒険\u2003隊", wantErr: validation.ErrInternalWhitespace},
		{name: "prohibited at sign rejected", input: "quest@1", wantErr: validation.ErrProhibitedCharacter},
		{name: "prohibited fullwidth at sign rejected", input: "＠冒険", wantErr: validation.ErrProhibitedCharacter},
		{name: "Perl-false zero rejected", input: "0", wantErr: validation.ErrEmpty},
		{name: "other zeros accepted", input: "00", wantOutput: "00"},
		{name: "decode_pt marks stripped", input: "Ka\u0301", wantOutput: "Ka"},
		{name: "nfc normalized", input: "か\u3099", wantOutput: "が"},
		{name: "backslash rejected", input: `a\b`, wantErr: validation.ErrProhibitedCharacter},
		{name: "slash rejected", input: "a/b", wantErr: validation.ErrProhibitedCharacter},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := validation.ValidateQuestName(tc.input)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("ValidateQuestName(%q) error = %v; want %v", tc.input, err, tc.wantErr)
				}
			} else if err != nil || got != tc.wantOutput {
				t.Fatalf("ValidateQuestName(%q) = %q, %v; want %q, nil", tc.input, got, err, tc.wantOutput)
			}
		})
	}
}

func TestValidateLegacyComment(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		max     int
		want    string
		wantErr error
	}{
		{"plain text at the limit", "あいう", 3, "あいう", nil},
		{"plain text over the limit", "あいう", 2, "", validation.ErrTooLong},
		{"ampersand is 5", "&", 5, "&", nil},
		{"ampersand over", "&", 4, "", validation.ErrTooLong},
		{"semicolon is 5", ";", 5, ";", nil},
		{"semicolon over", ";", 4, "", validation.ErrTooLong},
		{"comma is 5", ",", 5, ",", nil},
		{"comma over", ",", 4, "", validation.ErrTooLong},
		{"less-than is 4", "<", 4, "<", nil},
		{"less-than over", "<", 3, "", validation.ErrTooLong},
		{"greater-than is 4", ">", 4, ">", nil},
		{"greater-than over", ">", 3, "", validation.ErrTooLong},
		{"double quote is 6", "\"", 6, "\"", nil},
		{"double quote over", "\"", 5, "", validation.ErrTooLong},
		{"single quote is 1", "'", 1, "'", nil},
		{"line breaks are removed and not counted", "1\r\n2\n3\r4", 4, "1234", nil},
		{"only line breaks is empty", "\r\n\n", 10, "", validation.ErrEmpty},
		{"control character", "a\x00b", 10, "", validation.ErrControlCharacter},
		{"zero width", "a\u200Bb", 10, "", validation.ErrZeroWidth},
		{"bidi override", "a\u202Eb", 10, "", validation.ErrBidiOverride},
		{"decode_pt combining marks are removed", "e\u0301\u0E34\u0E47", 10, "e", nil},
		{"zalgo", "Z\u20D0\u20D1\u20D2", 10, "", validation.ErrZalgo},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := validation.ValidateLegacyComment(tt.input, tt.max)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("expected error %v, got %v", tt.wantErr, err)
			}
			if got != tt.want {
				t.Fatalf("expected %q, got %q", tt.want, got)
			}
		})
	}
}

func TestValidateVerbatimLine(t *testing.T) {
	ok := []string{
		"",
		"  前後の空白　も保持 ",
		`<script>alert("x")</script> & ' ; DROP TABLE x;--`,
		"café à́",                      // decomposed accents, two marks
		strings.Repeat("a", 60),          // ASCII boundary
		strings.Repeat("あ", 60),          // 180 UTF-8 bytes
		strings.Repeat("\U0001F600", 60), // supplementary plane, 240 bytes
	}
	for _, in := range ok {
		if err := validation.ValidateVerbatimLine(in, 60); err != nil {
			t.Errorf("%q: unexpected %v", in, err)
		}
	}
	bad := map[string]error{
		strings.Repeat("a", 61):          validation.ErrTooLong,
		strings.Repeat("あ", 61):          validation.ErrTooLong,
		strings.Repeat("\U0001F600", 61): validation.ErrTooLong,
		"bad\xffutf8":                    validation.ErrControlCharacter,
		"tab\there":                      validation.ErrControlCharacter,
		"line\nbreak":                    validation.ErrControlCharacter,
		"cr\rhere":                       validation.ErrControlCharacter,
		"c1\u0085":                       validation.ErrControlCharacter,
		"ls ":                            validation.ErrControlCharacter,
		"ps ":                            validation.ErrControlCharacter,
		"zw​":                            validation.ErrZeroWidth,
		"bidi‮":                          validation.ErrBidiOverride,
		"zalgo à́̂":                     validation.ErrZalgo,
	}
	for in, want := range bad {
		if err := validation.ValidateVerbatimLine(in, 60); !errors.Is(err, want) {
			t.Errorf("%q: got %v, want %v", in, err, want)
		}
	}
}

func TestValidatePlainLine(t *testing.T) {
	if got, err := validation.ValidatePlainLine(" ようこそ！ ", 10); err != nil || got != "ようこそ！" {
		t.Fatalf("plain line = %q, %v", got, err)
	}
	for _, in := range []string{"a,b", "a;b", `a"b`, "a'b", "a&b", "a<b", "a>b"} {
		if _, err := validation.ValidatePlainLine(in, 10); !errors.Is(err, validation.ErrProhibitedCharacter) {
			t.Fatalf("%q: %v", in, err)
		}
	}
	if _, err := validation.ValidatePlainLine("", 10); !errors.Is(err, validation.ErrEmpty) {
		t.Fatalf("empty: %v", err)
	}
}

func TestIsWhitespaceAndContainsWhitespace(t *testing.T) {
	ws := []rune{' ', '\t', '\n', '\r', '\f', '\v', '\u3000', '\u00A0', '\u2003'}
	for _, r := range ws {
		if !validation.IsWhitespace(r) {
			t.Errorf("IsWhitespace(%U) = false, want true", r)
		}
		if !validation.ContainsWhitespace("a" + string(r) + "b") {
			t.Errorf("ContainsWhitespace(%U) = false, want true", r)
		}
	}
	nonWS := []rune{'a', 'あ', '\x00', '\u200B'}
	for _, r := range nonWS {
		if validation.IsWhitespace(r) {
			t.Errorf("IsWhitespace(%U) = true, want false", r)
		}
		if validation.ContainsWhitespace("a" + string(r) + "b") {
			t.Errorf("ContainsWhitespace(%U) = true, want false", r)
		}
	}
}

func TestValidateMultiLine(t *testing.T) {
	tests := []struct {
		name       string
		input      string
		maxRunes   int
		wantOutput string
		wantErr    error
	}{
		{
			name:       "preserves LF line breaks and trims surrounding whitespace",
			input:      "  Line 1\nLine 2\n\nLine 3  \n",
			maxRunes:   100,
			wantOutput: "Line 1\nLine 2\n\nLine 3",
		},
		{
			name:       "normalizes CRLF and CR to LF",
			input:      "Line 1\r\nLine 2\rLine 3",
			maxRunes:   100,
			wantOutput: "Line 1\nLine 2\nLine 3",
		},
		{
			name:       "strips legacy decode_pt combining marks while keeping LF",
			input:      "Z\u0300\u0301\u0302algo\nNext",
			maxRunes:   100,
			wantOutput: "Zalgo\nNext",
		},
		{
			name:     "rejects empty or newline-only input",
			input:    " \r\n\n ",
			maxRunes: 100,
			wantErr:  validation.ErrEmpty,
		},
		{
			name:     "rejects input exceeding maxRunes",
			input:    "ab\ncd",
			maxRunes: 4,
			wantErr:  validation.ErrTooLong,
		},
		{
			name:     "rejects NUL control character",
			input:    "Line 1\nLine\x002",
			maxRunes: 100,
			wantErr:  validation.ErrControlCharacter,
		},
		{
			name:     "rejects Unicode line separator U+2028",
			input:    "Line 1\nLine\u20282",
			maxRunes: 100,
			wantErr:  validation.ErrControlCharacter,
		},
		{
			name:     "rejects Unicode paragraph separator U+2029",
			input:    "Line 1\nLine\u20292",
			maxRunes: 100,
			wantErr:  validation.ErrControlCharacter,
		},
		{
			name:     "rejects tab control character",
			input:    "Line 1\n\tLine 2",
			maxRunes: 100,
			wantErr:  validation.ErrControlCharacter,
		},
		{
			name:     "rejects zero-width character",
			input:    "Line 1\nLine\u200B2",
			maxRunes: 100,
			wantErr:  validation.ErrZeroWidth,
		},
		{
			name:     "rejects bidi override character",
			input:    "Line 1\nLine\u202E2",
			maxRunes: 100,
			wantErr:  validation.ErrBidiOverride,
		},
		{
			name:     "rejects zalgo combining marks outside decode_pt",
			input:    "Line 1\nZ\u20D0\u20D1\u20D2algo",
			maxRunes: 100,
			wantErr:  validation.ErrZalgo,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := validation.ValidateMultiLine(tc.input, tc.maxRunes)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("ValidateMultiLine(%q) err = %v, want %v", tc.input, err, tc.wantErr)
			}
			if got != tc.wantOutput {
				t.Fatalf("ValidateMultiLine(%q) = %q, want %q", tc.input, got, tc.wantOutput)
			}
		})
	}
}

func TestValidateSafeLink(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantErr error
	}{
		{name: "root-relative path", input: " /home ", want: "/home"},
		{name: "root-relative path with query and fragment", input: "/guilds?tab=1#top", want: "/guilds?tab=1#top"},
		{name: "root path", input: "/", want: "/"},
		{name: "http URL", input: "http://example.com/a?b=c", want: "http://example.com/a?b=c"},
		{name: "https URL with port", input: "https://example.com:8443/path", want: "https://example.com:8443/path"},
		{name: "mixed-case https scheme", input: "HTTPS://example.com", want: "HTTPS://example.com"},
		{name: "legacy newline stripped before checks", input: "/home\n", want: "/home"},
		{name: "empty", input: "  ", wantErr: validation.ErrEmpty},
		{name: "too long", input: "/" + strings.Repeat("a", 64), wantErr: validation.ErrTooLong},
		{name: "javascript scheme", input: "javascript:alert(1)", wantErr: validation.ErrInvalidLink},
		{name: "mixed-case javascript scheme", input: "JaVaScRiPt:alert(1)", wantErr: validation.ErrInvalidLink},
		{name: "newline-split javascript scheme", input: "java\nscript:alert(1)", wantErr: validation.ErrInvalidLink},
		{name: "data scheme", input: "data:text/html,<script>", wantErr: validation.ErrInvalidLink},
		{name: "vbscript scheme", input: "vbscript:msgbox", wantErr: validation.ErrInvalidLink},
		{name: "file scheme", input: "file:///etc/passwd", wantErr: validation.ErrInvalidLink},
		{name: "protocol-relative", input: "//evil.example", wantErr: validation.ErrInvalidLink},
		{name: "backslash bypass", input: "/\\evil.example", wantErr: validation.ErrInvalidLink},
		{name: "percent-encoded protocol-relative", input: "/%2F/evil.example", wantErr: validation.ErrInvalidLink},
		{name: "percent-encoded backslash bypass", input: "/%5Cevil.example", wantErr: validation.ErrInvalidLink},
		{name: "tab that browsers drop", input: "/\t/evil.example", wantErr: validation.ErrControlCharacter},
		{name: "stripped combining mark forming protocol-relative", input: "/\u0301/evil.example", wantErr: validation.ErrInvalidLink},
		{name: "percent-encoded slash later in path", input: "/files/a%2Fb", want: "/files/a%2Fb"},
		{name: "backslash in authority", input: "https://example.com\\@evil.example", wantErr: validation.ErrInvalidLink},
		{name: "relative path", input: "home", wantErr: validation.ErrInvalidLink},
		{name: "http without host", input: "https://", wantErr: validation.ErrInvalidLink},
		{name: "http with port only", input: "https://:443/x", wantErr: validation.ErrInvalidLink},
		{name: "opaque http", input: "http:example.com", wantErr: validation.ErrInvalidLink},
		{name: "userinfo", input: "https://user:pass@example.com", wantErr: validation.ErrInvalidLink},
		{name: "internal whitespace", input: "/home page", wantErr: validation.ErrInvalidLink},
		{name: "ideographic space", input: "https://example.com/\u3000x", wantErr: validation.ErrInvalidLink},
		{name: "malformed escape", input: "/%zz", wantErr: validation.ErrInvalidLink},
		{name: "control character", input: "/a\x00b", wantErr: validation.ErrControlCharacter},
		{name: "zero-width character", input: "/a\u200Bb", wantErr: validation.ErrZeroWidth},
		{name: "bidi override", input: "/a\u202Eb", wantErr: validation.ErrBidiOverride},
		{name: "zalgo", input: "/z\u20D0\u20D1\u20D2", wantErr: validation.ErrZalgo},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := validation.ValidateSafeLink(tt.input, 64)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("ValidateSafeLink(%q) error = %v, want %v", tt.input, err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("ValidateSafeLink(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}
