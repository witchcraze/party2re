package character_test

import (
	"testing"

	"github.com/witchcraze/party2re/internal/core/character"
)

func TestJobAppearance(t *testing.T) {
	tests := []struct {
		name   string
		jobID  string
		gender character.Gender
		want   string
	}{
		{name: "leading zero male", jobID: "job-01", gender: character.GenderMale, want: "job_1_m"},
		{name: "two digit female", jobID: "job-12", gender: character.GenderFemale, want: "job_12_f"},
		{name: "uppercase and long gender", jobID: " JOB-03 ", gender: "Female", want: "job_3_f"},
		{name: "bare number and long male", jobID: "4", gender: "male", want: "job_4_m"},
		{name: "high job id", jobID: "job-79", gender: character.GenderMale, want: "job_79_m"},
		{name: "zero job id", jobID: "job-00", gender: character.GenderMale, want: ""},
		{name: "non numeric job", jobID: "invalid", gender: character.GenderMale, want: ""},
		{name: "empty gender", jobID: "job-01", gender: "", want: ""},
		{name: "unknown gender", jobID: "job-01", gender: "x", want: ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := character.JobAppearance(tc.jobID, tc.gender); got != tc.want {
				t.Fatalf("JobAppearance(%q, %q) = %q, want %q", tc.jobID, tc.gender, got, tc.want)
			}
		})
	}
}
