package battle

import "strings"

func nativeFormIcon(form, gender string) string {
	return "assets/images/placeholders/battle/forms.svg#" + form + "-" + gender
}

// TransformationEntries describes the transformation positions contributed to job tables.
func TransformationEntries(job int) []CallbackEntry {
	switch job {
	case 36:
		return []CallbackEntry{{ID: "job-36-copy", Name: "copy-form", RequiredSP: 100, MPCost: 50}}
	case 79:
		return []CallbackEntry{
			{ID: "job-79-breath", Name: "wing-shift", RequiredSP: 77, MPCost: 21},
			{ID: "job-79-speed", Name: "wing-release", RequiredSP: 77, MPCost: 21},
		}
	case 82:
		return []CallbackEntry{{ID: "job-82-form", Name: "form-change", RequiredSP: 111, MPCost: 10}}
	case 300:
		return []CallbackEntry{
			{ID: "job-300-tune", Name: "mechanical-tune", MPCost: 30},
			{ID: "job-300-strike", Name: "piercing-strike", MPCost: 48},
			{ID: "job-300-burst", Name: "mechanical-burst", MPCost: 99},
			{ID: "job-300-form", Name: "form-change"},
		}
	}
	return nil
}

// WingTransformationVariant selects the job-79 variant by the actor's current
// appearance and the requesting player's gender.
func (a LifetimeActor) WingTransformationVariant(requesterGender string) int {
	if strings.Contains(a.Icon, nativeFormIcon("winged", requesterGender)) {
		return 1
	}
	return 0
}

// BetweenEncounterForm follows name-keyed discovery: reverse is registered
// last and wins when both forms coexist. Callback execution still prefers the
// current matching job over the previous matching job, independently of SP.
func (a LifetimeActor) BetweenEncounterForm(round, enemies int) (CallbackEntry, bool) {
	if round <= 0 || enemies != 0 || hasAbility(a.Abilities, "cursed") {
		return CallbackEntry{}, false
	}
	if a.Jobs.JobID == "job-300" || a.Jobs.OldJobID == "job-300" {
		return TransformationEntries(300)[3], true
	}
	form := TransformationEntries(82)[0]
	if (a.Jobs.JobID == "job-82" && a.Jobs.SP >= form.RequiredSP) || (a.Jobs.OldJobID == "job-82" && a.Jobs.OldSP >= form.RequiredSP) {
		return form, true
	}
	return CallbackEntry{}, false
}
