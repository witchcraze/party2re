package http

import (
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
)

func TestRegistrationGender(t *testing.T) {
	for input, want := range map[string]corecharacter.Gender{
		"m": "m", " Male ": "m", "男": "m", "f": "f", "FEMALE": "f", "女": "f", "unknown": "", "": "", "   ": "",
	} {
		if got := registrationGender(input); got != want {
			t.Errorf("registrationGender(%q) = %q, want %q", input, got, want)
		}
	}
}
