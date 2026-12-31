package battle

import (
	"slices"
	"testing"
)

// The images each calling job's helpers, clones and snowmen wear (_skill.cgi).
func TestCallingAppearancesFollowTheirForms(t *testing.T) {
	for job, want := range map[int][]string{
		59: {"mon_001", "mon_006", "mon_004"}, 65: {"mon_200", "mon_206", "mon_203"}, 71: {"job_44_m", "chr_032", "chr_033"},
		80: {"job_55_m", "job_55_f", "mon_110", "mon_111"}, 87: {"mon_054", "mon_558", "mon_559"},
	} {
		if !slices.Equal(callingAppearances[job], want) {
			t.Errorf("job %d: %v, want %v", job, callingAppearances[job], want)
		}
		for form, icon := range want {
			if got := callingAppearance(&LifetimeActor{Participant: Participant{Icon: icon}}, job); got != form {
				t.Errorf("job %d %s: form %d, want %d", job, icon, got, form)
			}
		}
	}
	for job, forms := range callingStats {
		if len(callingAppearances[job]) != len(forms) {
			t.Errorf("job %d has %d looks for %d forms", job, len(callingAppearances[job]), len(forms))
		}
	}
	// A changed look is none of the job's own (_skill.cgi:4987–4991).
	if got := callingAppearance(&LifetimeActor{Participant: Participant{Icon: frogAppearance}}, 67); got != -1 {
		t.Errorf("frog reads as form %d", got)
	}
}

// job-79's branch, and the others that read a look back, follow the requesting
// player's gender alone (_skill.cgi:6242, 6679).
func TestChangedLooksKeepTheirGender(t *testing.T) {
	for _, row := range []struct {
		icon, requester string
		wing            int
		burn            bool
	}{
		{"job_79_m_change", "m", 1, false}, {"job_79_f_change", "f", 1, false},
		{"job_79_m_change", "f", 0, false}, {"job_79_f_change", "m", 0, false},
		{"job_79_m", "m", 0, false}, {"job_82_m_ex", "m", 0, false},
		{"job_84_m_ex", "m", 0, true}, {"job_84_f_ex", "f", 0, true}, {"job_84_f_ex", "m", 0, false}, {"job_84_m", "m", 0, false},
	} {
		a := LifetimeActor{Participant: Participant{Icon: row.icon}}
		if got := a.WingTransformationVariant(row.requester); got != row.wing {
			t.Errorf("%s for %s: wing %d, want %d", row.icon, row.requester, got, row.wing)
		}
		if got := a.LateBreathSongBurn("burn", row.requester); got != row.burn {
			t.Errorf("%s for %s: burn %v, want %v", row.icon, row.requester, got, row.burn)
		}
	}
}

// _skill.cgi:10307–10372 at the edges of each range, and its fallback at 8149.
func TestPhantomAppearance(t *testing.T) {
	for icon, want := range map[string]string{
		"mon_001": "mon_160", "mon_022": "mon_160", "mon_023": "job_0_f", "mon_024": "job_0_f", "mon_234": "mon_160", "mon_516": "mon_160", "mon_517": "mon_160", "mon_590": "mon_160",
		"mon_025": "mon_161", "mon_027": "mon_161", "mon_526": "mon_161", "mon_539": "mon_161", "mon_028": "job_0_f",
		"mon_068": "mon_162", "mon_040": "mon_163", "mon_044": "mon_163", "mon_223": "mon_163", "mon_566": "mon_163", "mon_045": "job_0_f",
		"mon_070": "mon_164", "mon_072": "mon_164", "mon_577": "mon_164", "mon_056": "mon_165",
		"mon_046": "mon_046", "mon_047": "mon_046", "mon_527": "mon_527", "mon_528": "mon_527",
		"mon_160": "mon_160", "mon_165": "mon_165", "mon_1601": "mon_160", "mon_919_EX_Phantom": "job_0_f",
		"job_39_m": "mon_160", "job_40_f": "mon_160", "job_79_m": "mon_161", "job_79_m_change": "job_0_f", "job_1_m": "job_0_f",
		"chr_022": "job_0_f", UnknownAppearance: "job_0_f", "": "job_0_f",
	} {
		if got := phantomAppearance(icon, "f"); got != want {
			t.Errorf("shadow of %q = %q, want %q", icon, got, want)
		}
	}
	if got := phantomAppearance("job_1_f", "m"); got != "job_0_m" {
		t.Errorf("the requester's gender decides the figure: %q", got)
	}
}
