package character_test

import (
	"testing"

	"github.com/witchcraze/party2re/internal/core/character"
)

func TestParseJobNumber(t *testing.T) {
	tests := []struct {
		name   string
		jobID  string
		want   int
		wantOK bool
	}{
		{name: "canonical single digit", jobID: "job-01", want: 1, wantOK: true},
		{name: "canonical two digit", jobID: "job-12", want: 12, wantOK: true},
		{name: "canonical high two digit", jobID: "job-99", want: 99, wantOK: true},
		{name: "canonical three digit", jobID: "job-100", want: 100, wantOK: true},
		{name: "canonical npc three digit", jobID: "job-405", want: 405, wantOK: true},
		{name: "bare single digit", jobID: "4", want: 0, wantOK: false},
		{name: "bare two digit", jobID: "70", want: 0, wantOK: false},
		{name: "bare zero-padded", jobID: "01", want: 0, wantOK: false},
		{name: "positive sign", jobID: "job-+1", want: 0, wantOK: false},
		{name: "positive sign padded", jobID: "job-+01", want: 0, wantOK: false},
		{name: "negative sign", jobID: "job--1", want: 0, wantOK: false},
		{name: "negative sign padded", jobID: "job--01", want: 0, wantOK: false},
		{name: "leading space", jobID: " job-01", want: 0, wantOK: false},
		{name: "trailing space", jobID: "job-01 ", want: 0, wantOK: false},
		{name: "surrounding spaces", jobID: " job-03 ", want: 0, wantOK: false},
		{name: "uppercase prefix", jobID: "JOB-03", want: 0, wantOK: false},
		{name: "mixed case prefix", jobID: "Job-01", want: 0, wantOK: false},
		{name: "unpadded single digit", jobID: "job-1", want: 0, wantOK: false},
		{name: "over-padded single digit", jobID: "job-001", want: 0, wantOK: false},
		{name: "over-padded two digit", jobID: "job-010", want: 0, wantOK: false},
		{name: "over-padded three digit", jobID: "job-0100", want: 0, wantOK: false},
		{name: "zero two digit", jobID: "job-00", want: 0, wantOK: false},
		{name: "zero one digit", jobID: "job-0", want: 0, wantOK: false},
		{name: "starter", jobID: "starter", want: 0, wantOK: false},
		{name: "empty", jobID: "", want: 0, wantOK: false},
		{name: "prefix only", jobID: "job-", want: 0, wantOK: false},
		{name: "non numeric", jobID: "job-ab", want: 0, wantOK: false},
		{name: "overflow", jobID: "job-999999999999999999999999999", want: 0, wantOK: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := character.ParseJobNumber(tc.jobID)
			if got != tc.want || ok != tc.wantOK {
				t.Fatalf("ParseJobNumber(%q) = (%d, %v), want (%d, %v)", tc.jobID, got, ok, tc.want, tc.wantOK)
			}
		})
	}
}

func TestJobAppearance(t *testing.T) {
	tests := []struct {
		name   string
		jobID  string
		gender character.Gender
		want   string
	}{
		{name: "starter male", jobID: "starter", gender: character.GenderMale, want: "job_0_m"},
		{name: "starter female", jobID: "starter", gender: character.GenderFemale, want: "job_0_f"},
		{name: "starter invalid gender", jobID: "starter", gender: "", want: ""},
		{name: "leading zero male", jobID: "job-01", gender: character.GenderMale, want: "job_1_m"},
		{name: "two digit female", jobID: "job-12", gender: character.GenderFemale, want: "job_12_f"},
		{name: "uppercase padded job rejected", jobID: " JOB-03 ", gender: character.GenderFemale, want: ""},
		{name: "bare number rejected", jobID: "4", gender: character.GenderMale, want: ""},
		{name: "noncanonical female", jobID: "job-01", gender: "female", want: ""},
		{name: "noncanonical male", jobID: "job-01", gender: "M", want: ""},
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
