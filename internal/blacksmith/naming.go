package blacksmith

import (
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/witchcraze/party2re/internal/validation"
)

var (
	ErrNameWhitespace    = errors.New("name contains invalid whitespace")
	ErrNameForbiddenChar = errors.New("name contains forbidden characters (,;\"'&<>)")
	ErrNameAtSymbol      = errors.New("name contains forbidden full-width at symbol (＠)")
	ErrNameTooLong       = errors.New("name cannot exceed 20 characters")
	ErrEmptyName         = errors.New("name cannot be empty")
)

// ValidateCustomName applies the legacy nazukeru name rules (blacksmith.cgi:60-71, 80-91)
// with shared legacy text stripping, Unicode whitespace, and safety checks.
func ValidateCustomName(name string) error {
	name = validation.StripLegacyText(name)
	// Perl-false "0" renames nothing either; legacy shows the prompt (blacksmith.cgi:59, 79).
	if name == "" || name == "0" {
		return ErrEmptyName
	}
	if validation.ContainsWhitespace(name) {
		return ErrNameWhitespace
	}
	if err := validation.CheckText(name); err != nil {
		return ErrNameForbiddenChar
	}
	if strings.ContainsAny(name, validation.MarkupChars) {
		return ErrNameForbiddenChar
	}
	if strings.Contains(name, validation.FullwidthAt) {
		return ErrNameAtSymbol
	}
	if utf8.RuneCountInString(name) > 20 {
		return ErrNameTooLong
	}
	return nil
}
