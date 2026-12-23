package battle

import "strings"

func nativeFormIcon(form, gender string) string {
	return "assets/images/placeholders/battle/forms.svg#" + form + "-" + gender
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
		return MustJobEntry("job-300-form"), true
	}
	form := MustJobEntry("job-82-form")
	if (a.Jobs.JobID == "job-82" && a.Jobs.SP >= form.RequiredSP) || (a.Jobs.OldJobID == "job-82" && a.Jobs.OldSP >= form.RequiredSP) {
		return form, true
	}
	return CallbackEntry{}, false
}
