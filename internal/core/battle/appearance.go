package battle

import (
	"slices"
	"strconv"
	"strings"
)

// Battle appearances are asset IDs numbered as the original's images
// (docs/architecture/content-data.md#appearance-references). Skills read them
// back, so an ID is part of the rules, not only of the picture.
const (
	// UnknownAppearance stands for whoever has no appearance of its own.
	UnknownAppearance = "chr_098"
	// FallenAppearance is shown for anyone at 0 HP, over their own look and avatar.
	FallenAppearance = "chr_099"

	frogAppearance    = "chr_022"
	revivedAppearance = "mon_040"
	mergedAppearance  = "job_0"
	pillarAppearance  = "item_090"
)

var (
	// callingAppearances are each calling job's helpers in the order of their forms.
	callingAppearances = map[int][]string{
		59: {"mon_001", "mon_006", "mon_004"},
		60: {"mon_083", "mon_084", "mon_224"},
		61: {"mon_040", "mon_041", "mon_064"},
		62: {"mon_025", "mon_026", "mon_027"},
		63: {"mon_030", "mon_031", "mon_032"},
		64: {"mon_035", "mon_036", "mon_070"},
		65: {"mon_200", "mon_206", "mon_203"},
		66: {"mon_043", "mon_044", "mon_056"},
		67: {"mon_020", "mon_021", "mon_022"},
		68: {"mon_101", "mon_102", "mon_103"},
		69: {"mon_106", "mon_107", "mon_108"},
		71: {"job_44_m", "chr_032", "chr_033"},
		80: {"job_55_m", "job_55_f", "mon_110", "mon_111"},
		87: {"mon_054", "mon_558", "mon_559"},
	}
	dummyAppearances   = [...]string{"item_001", "item_002", "item_003"}
	snowmanAppearances = [...]string{"mon_930", "mon_931", "mon_932"}
)

// callingAppearance is the form a helper looks like, or -1 when it looks like none of job's.
func callingAppearance(h *LifetimeActor, job int) int {
	return slices.Index(callingAppearances[job], h.Icon)
}

// jobForm names a job's changed look, such as job_79_m_change. The gender is
// the requesting player's, even when another actor changes.
func jobForm(job int, gender, form string) string {
	return "job_" + strconv.Itoa(job) + "_" + gender + "_" + form
}

func wingedAppearance(gender string) string     { return jobForm(79, gender, "change") }
func mechanicalAppearance(gender string) string { return jobForm(82, gender, "ex") }
func burningAppearance(gender string) string    { return jobForm(84, gender, "ex") }

// MonsterAppearance names a species' image by asset ID, mon_<number>.
func MonsterAppearance(speciesID string) string {
	if n, ok := strings.CutPrefix(speciesID, "monster-"); ok && n != "" {
		return "mon_" + n
	}
	return UnknownAppearance
}

// phantomAppearance is the shadow of an appearance: a kind of monster has its
// own, and anyone else is a dark figure of the requester's gender (_skill.cgi:10307–10372).
func phantomAppearance(icon, gender string) string {
	switch icon {
	case "job_39_m", "job_39_f", "job_40_m", "job_40_f":
		return "mon_160"
	case "job_79_m", "job_79_f":
		return "mon_161"
	}
	digits, ok := strings.CutPrefix(icon, "mon_")
	if !ok {
		return "job_0_" + gender
	}
	n, _ := strconv.Atoi(digits[:min(3, len(digits))]) // the source reads three digits
	switch {
	case n >= 1 && n <= 22, n == 234, n == 516, n == 517, n == 590, n == 160:
		return "mon_160"
	case n >= 25 && n <= 27, n == 526, n == 539, n == 161:
		return "mon_161"
	case n == 68, n == 162:
		return "mon_162"
	case n >= 40 && n <= 44, n == 223, n == 566, n == 163:
		return "mon_163"
	case n >= 70 && n <= 72, n == 577, n == 164:
		return "mon_164"
	case n == 56, n == 165:
		return "mon_165"
	case n == 46, n == 47:
		return "mon_046"
	case n == 527, n == 528:
		return "mon_527"
	}
	return "job_0_" + gender
}
