package job

import (
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
)

func TestAppearanceOfAJobForOneGender(t *testing.T) {
	open, closed := Definition{ID: "job-01"}, Definition{ID: "job-20", RequiredGender: corecharacter.GenderFemale}
	if got := open.Appearance(corecharacter.GenderMale); got != "job_1_m" {
		t.Errorf("open job looks %q", got)
	}
	// Someone who changed gender since still held the job as it is drawn.
	if got := closed.Appearance(corecharacter.GenderMale); got != "job_20_f" {
		t.Errorf("women's job looks %q", got)
	}
}
