package validation

import (
	"errors"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

var (
	ErrEmpty               = errors.New("input must not be empty or whitespace only")
	ErrTooLong             = errors.New("input exceeds maximum allowed length")
	ErrControlCharacter    = errors.New("input contains disallowed control characters")
	ErrZeroWidth           = errors.New("input contains invisible or zero-width formatting characters")
	ErrBidiOverride        = errors.New("input contains bidirectional override characters")
	ErrZalgo               = errors.New("input contains excessive combining diacritical marks")
	ErrProhibitedCharacter = errors.New("input contains prohibited characters")
	ErrInternalWhitespace  = errors.New("input contains disallowed whitespace")
	ErrWhitespace          = ErrInternalWhitespace
	ErrInvalidLink         = errors.New("input is not a root-relative path or http(s) URL")
)

// CSPDelimiters separate policies and directives in a Content-Security-Policy header.
const CSPDelimiters = ",;"

// Legacy prohibited-character sets. Each field's rule pairs one with its own
// whitespace, length and error checks; features use these instead of their own sets.
const (
	// MarkupChars: , ; " ' & < > (lib/guild.cgi:123, lib/farm.cgi:279, lib/store.cgi:678, lib/blacksmith.cgi:65).
	MarkupChars = ",;\"'&<>"
	// TitleChars adds ASCII @ (lib/guild.cgi:173, lib/photo.cgi:123, lib/join_guild.cgi:247, new_entry.cgi:111).
	TitleChars = MarkupChars + "@"
	// NameChars adds \ and / (lib/quest.cgi:559, lib/casino.cgi:291, lib/store.cgi:300, lib/name_change.cgi:122).
	NameChars = TitleChars + "\\/"
	// FullwidthAt is the ＠ that named fields reject alongside their set.
	FullwidthAt = "＠"
	// TagChars: ; < > & , " (lib/profile.cgi:121, lib/custom_skill.cgi:149,156).
	// Legacy decode_pt (lib/system.cgi:700-707) turns &, , and " into entities containing ;.
	TagChars = ";<>&,\""
)

// StripLegacyText removes CR, LF and the combining-mark runs deleted by
// legacy decode_pt (party2/lib/system.cgi:708,711-713) before any field rule runs.
func StripLegacyText(s string) string {
	hasRemoved := false
	for _, r := range s {
		if isLegacyStrippedRune(r) {
			hasRemoved = true
			break
		}
	}
	if !hasRemoved {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if !isLegacyStrippedRune(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func isLegacyCombiningRune(r rune) bool {
	return (r >= 0x0300 && r <= 0x036F) ||
		(r >= 0x0E34 && r <= 0x0E3A) ||
		(r >= 0x0E47 && r <= 0x0E4E)
}

func isLegacyStrippedRune(r rune) bool {
	return r == '\r' || r == '\n' || isLegacyCombiningRune(r)
}

// stripLegacyMultiLine normalizes CRLF and CR to LF and strips legacy decode_pt combining marks.
func stripLegacyMultiLine(s string) string {
	needsRewrite := false
	for _, r := range s {
		if r == '\r' || isLegacyCombiningRune(r) {
			needsRewrite = true
			break
		}
	}
	if !needsRewrite {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	prevCR := false
	for _, r := range s {
		if r == '\r' {
			b.WriteByte('\n')
			prevCR = true
			continue
		}
		if r == '\n' && prevCR {
			prevCR = false
			continue
		}
		prevCR = false
		if !isLegacyCombiningRune(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// SanitizeText returns the Unicode NFC normalized and whitespace-trimmed version of the input.
func SanitizeText(s string) string {
	return norm.NFC.String(strings.TrimSpace(s))
}

func validateText(input string, maxRunes int, allowNewlines bool) (string, error) {
	var cleaned string
	if allowNewlines {
		cleaned = stripLegacyMultiLine(input)
	} else {
		cleaned = StripLegacyText(input)
	}
	sanitized := SanitizeText(cleaned)
	if sanitized == "" {
		return "", ErrEmpty
	}
	if utf8.RuneCountInString(sanitized) > maxRunes {
		return "", ErrTooLong
	}

	consecutiveCombining := 0
	for _, r := range sanitized {
		if allowNewlines && r == '\n' {
			consecutiveCombining = 0
			continue
		}
		if err := checkSafeRune(r, &consecutiveCombining); err != nil {
			return "", err
		}
	}

	return sanitized, nil
}

// ValidateSingleLine validates that the input string is a valid single-line text within maxRunes.
// It strips legacy decode_pt characters, normalizes via NFC, trims whitespace, and rejects control
// characters, zero-width characters, bidi overrides, and excessive combining marks (Zalgo text).
func ValidateSingleLine(input string, maxRunes int) (string, error) {
	return validateText(input, maxRunes, false)
}

// ValidateMultiLine validates multi-line text within maxRunes on the same safety path as
// ValidateSingleLine, normalizing CRLF/CR to LF and preserving '\n' while rejecting all other
// control characters, zero-width characters, bidi overrides, and excessive combining marks.
func ValidateMultiLine(input string, maxRunes int) (string, error) {
	return validateText(input, maxRunes, true)
}

// ValidatePlainLine applies ValidateSingleLine and rejects MarkupChars.
func ValidatePlainLine(input string, maxRunes int) (string, error) {
	sanitized, err := ValidateSingleLine(input, maxRunes)
	if err != nil {
		return "", err
	}
	if strings.ContainsAny(sanitized, MarkupChars) {
		return "", ErrProhibitedCharacter
	}
	return sanitized, nil
}

// ValidateSafeLink applies ValidateSingleLine and accepts only navigable link targets:
// root-relative in-app paths ("/path", not "//host" even when percent-encoded) and http/https URLs with a host and
// no userinfo. Backslashes and whitespace are rejected because browsers reinterpret them.
func ValidateSafeLink(input string, maxRunes int) (string, error) { //lint:ignore production-deadcode shared navigable-link validator prescribed by 06-security.md §6
	link, err := ValidateSingleLine(input, maxRunes)
	if err != nil {
		return "", err
	}
	if ContainsWhitespace(link) || strings.ContainsRune(link, '\\') {
		return "", ErrInvalidLink
	}
	u, err := url.Parse(link)
	if err != nil {
		return "", ErrInvalidLink
	}
	switch u.Scheme {
	case "":
		// Check the decoded path too, so "/%2F/host" cannot become "//host" in a server-side redirect.
		if strings.HasPrefix(link, "/") && !strings.HasPrefix(link, "//") && !strings.HasPrefix(u.Path, "//") && !strings.HasPrefix(u.Path, "/\\") {
			return link, nil
		}
	case "http", "https":
		if u.Hostname() != "" && u.User == nil {
			return link, nil
		}
	}
	return "", ErrInvalidLink
}

// ValidateLegacyComment validates chat-style body text like the legacy comment field:
// decode_pt removals apply, and maxLength applies to the length after the legacy HTML escaping,
// whatever form the caller stores. It otherwise applies the ValidateSingleLine checks and returns
// the normalized text.
func ValidateLegacyComment(input string, maxLength int) (string, error) {
	sanitized, err := ValidateSingleLine(input, maxLength)
	if err != nil {
		return "", err
	}
	length := 0
	for _, r := range sanitized {
		switch r {
		case '&', ';', ',':
			length += 5
		case '<', '>':
			length += 4
		case '"':
			length += 6
		default:
			length++
		}
	}
	if length > maxLength {
		return "", ErrTooLong
	}
	return sanitized, nil
}

// ValidateVerbatimLine validates text that is stored exactly as given: no trimming,
// normalization or repair, and empty input is allowed. It applies the shared
// safety checks plus malformed UTF-8.
func ValidateVerbatimLine(input string, maxRunes int) error {
	if !utf8.ValidString(input) {
		return ErrControlCharacter
	}
	if utf8.RuneCountInString(input) > maxRunes {
		return ErrTooLong
	}
	consecutiveCombining := 0
	for _, r := range input {
		if err := checkSafeRune(r, &consecutiveCombining); err != nil {
			return err
		}
	}
	return nil
}

// IsWhitespace reports whether r is disallowed whitespace for named fields.
// Legacy Perl /　|\s/ matched Unicode whitespace on decoded strings
// (quest.cgi:556-557, custom_skill.cgi:149) and ASCII whitespace plus U+3000 on
// UTF-8 byte strings (new_entry.cgi:113, name_change.cgi:124, join_guild.cgi:246,
// casino.cgi:289, store.cgi:302,675, blacksmith.cgi:62,82, farm.cgi:276,
// guild.cgi:171, photo.cgi:122). Go standardizes all named fields on Unicode
// whitespace (unicode.IsSpace) so non-ASCII spaces such as U+00A0 and U+2003
// are rejected consistently (#2928).
func IsWhitespace(r rune) bool {
	return unicode.IsSpace(r)
}

// ContainsWhitespace reports whether s contains any rune matched by IsWhitespace.
func ContainsWhitespace(s string) bool {
	return strings.ContainsFunc(s, IsWhitespace)
}

// CheckText rejects control, zero-width, bidi-override and Zalgo characters
// without normalizing the text.
func CheckText(s string) error {
	consecutiveCombining := 0
	for _, r := range s {
		if err := checkSafeRune(r, &consecutiveCombining); err != nil {
			return err
		}
	}
	return nil
}

// MaxQuestNameLen is the legacy $max_title limit for quest/party names (quest.cgi:18).
const MaxQuestNameLen = 50

// validateName applies legacy identifier name constraints (decode_pt stripping, NFC,
// no prohibited symbols, no Unicode whitespace, safety checks, and maxRunes).
func validateName(name string, maxRunes int, prohibited string) (string, error) {
	name = StripLegacyText(name)
	if name == "" {
		return "", ErrEmpty
	}
	normalized := norm.NFC.String(name)
	if normalized == "" {
		return "", ErrEmpty
	}
	if strings.ContainsAny(normalized, prohibited) {
		return "", ErrProhibitedCharacter
	}

	consecutiveCombining := 0
	for _, r := range normalized {
		if IsWhitespace(r) {
			return "", ErrInternalWhitespace
		}
		if err := checkSafeRune(r, &consecutiveCombining); err != nil {
			return "", err
		}
	}

	if utf8.RuneCountInString(normalized) > maxRunes {
		return "", ErrTooLong
	}

	return normalized, nil
}

func validateCharacterName(name, prohibited string) (string, error) {
	normalized, err := validateName(name, 8, prohibited)
	if err != nil {
		return "", err
	}
	if normalized == "0" {
		return "", ErrEmpty
	}
	return normalized, nil
}

// ValidateCharacterName validates new character names (and recipient lookups) according to legacy Party2 rules and modern safety checks:
// - Non-empty and not "0" (Perl-false in legacy new_entry.cgi:106)
// - Max 8 runes (legacy: new_entry.cgi:114)
// - No Unicode whitespace (IsWhitespace) permitted anywhere in the name (surrounding or internal) (legacy: new_entry.cgi:113; standardized on Unicode whitespace in #2928)
// - No prohibited symbols ([,;\"\'&<>@＠]); \ and / are permitted on creation
// - decode_pt CR/LF and combining-mark stripping, Unicode NFC normalization, and no control/zero-width/bidi/Zalgo characters
func ValidateCharacterName(name string) (string, error) {
	return validateCharacterName(name, TitleChars+FullwidthAt)
}

// ValidateCharacterRename validates Naming Hall character renames according to legacy Party2 rules and modern safety checks:
// - Non-empty and not "0" (Perl-false in legacy name_change.cgi:99)
// - Max 8 runes (legacy: name_change.cgi:125)
// - No Unicode whitespace (IsWhitespace) permitted anywhere in the name (legacy: name_change.cgi:124; standardized on Unicode whitespace in #2928)
// - No prohibited symbols ([,;\"\'&<>\\\/@＠]) (legacy: name_change.cgi:122)
// - decode_pt CR/LF and combining-mark stripping, Unicode NFC normalization, and no control/zero-width/bidi/Zalgo characters
func ValidateCharacterRename(name string) (string, error) {
	return validateCharacterName(name, NameChars+FullwidthAt)
}

// ValidateGuildName validates guild names according to legacy Party2 rules and modern safety checks:
// - Max 16 runes (legacy: join_guild.cgi:26 $max_guild_name = 16; system.cgi:1723-1729 get_utf_length)
// - No Unicode whitespace (IsWhitespace) (internal or surrounding; standardized on Unicode whitespace in #2928)
// - No prohibited symbols ([,;\"\'&<>@＠]); \ and / are permitted (legacy: join_guild.cgi:247-248)
// - decode_pt CR/LF and combining-mark stripping, Unicode NFC normalization, and no control/zero-width/bidi/Zalgo characters
func ValidateGuildName(name string) (string, error) {
	return validateName(name, 16, TitleChars+FullwidthAt)
}

// ValidateQuestName validates quest/party names according to legacy Party2 rules (quest.cgi:18,554–561)
// and shared safety checks (decode_pt stripping, NFC, max 50 runes, no Unicode whitespace, no prohibited symbols).
func ValidateQuestName(name string) (string, error) {
	return validateName(name, MaxQuestNameLen, NameChars+FullwidthAt)
}

// LastMatchStage is the last index of quest.cgi @stages, the PvP and GvG battle backgrounds.
const LastMatchStage = 27

// ValidMatchStage reports whether a PvP or GvG creator may choose stage (quest.cgi:543–548).
func ValidMatchStage(stage, jobLevel int) bool {
	return stage >= 0 && stage <= LastMatchStage && stage <= jobLevel+2
}

// OfferedMatchStages returns the PvP/GvG stage indices offered in the room
// creation form (quest.cgi:207–228): 0..min(14, jobLevel+2), plus 22 from job
// level 6 and 24 from job level 50. Legacy intentionally offers stage 22 at
// job level 6 even though ValidMatchStage accepts it only from job level 20.
func OfferedMatchStages(jobLevel int) []int {
	ids := make([]int, 0, 17)
	for i := 0; i <= min(14, jobLevel+2); i++ {
		ids = append(ids, i)
	}
	for _, ex := range [][2]int{{22, 6}, {24, 50}} {
		if jobLevel >= ex[1] {
			ids = append(ids, ex[0])
		}
	}
	return ids
}

// checkSafeRune is the shared safety predicate: it rejects control, Unicode
// line/paragraph separator, invisible, bidi-override and excessive combining
// characters. combining carries the run of consecutive combining marks across calls.
func checkSafeRune(r rune, combining *int) error {
	if isC0OrC1Control(r) || r == '\u2028' || r == '\u2029' {
		return ErrControlCharacter
	}
	if isZeroWidth(r) {
		return ErrZeroWidth
	}
	if isBidiOverride(r) {
		return ErrBidiOverride
	}
	if isCombiningMark(r) {
		*combining++
		if *combining > 2 {
			return ErrZalgo
		}
	} else {
		*combining = 0
	}
	return nil
}

func isC0OrC1Control(r rune) bool {
	return (r >= 0x00 && r <= 0x1F) || r == 0x7F || (r >= 0x80 && r <= 0x9F)
}

func isZeroWidth(r rune) bool {
	switch r {
	case '\u200B', // Zero-width space
		'\u200C', // Zero-width non-joiner
		'\u200D', // Zero-width joiner
		'\u2060', // Word joiner
		'\uFEFF': // Zero-width no-break space / BOM
		return true
	default:
		return false
	}
}

func isBidiOverride(r rune) bool {
	// LRE, RLE, PDF, LRO, RLO (\u202A - \u202E)
	if r >= '\u202A' && r <= '\u202E' {
		return true
	}
	// LRI, RLI, FSI, PDI (\u2066 - \u2069)
	if r >= '\u2066' && r <= '\u2069' {
		return true
	}
	return false
}

func isCombiningMark(r rune) bool {
	return unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r)
}
