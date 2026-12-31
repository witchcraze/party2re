package stagedata

import "testing"

func TestBackground(t *testing.T) {
	for _, tc := range [][3]string{
		{"stage-00", "", "bg_stage0"}, {"stage-05", "", "bg_stage5"}, {"stage-20", "", "bg_stage20"},
		{"stage-26", "", "bg_stage26_1"}, {"stage-26", "winter", "bg_stage26_4"},
		{"0", "", "bg_stage0"}, {"7", "", "bg_stage7"}, {"10", "", "bg_stage10"},
	} {
		if got := Background(tc[0], tc[1]); got != tc[2] {
			t.Errorf("Background(%q, %q) = %q, want %q", tc[0], tc[1], got, tc[2])
		}
	}
}
