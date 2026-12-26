package character

import "testing"

// A future recall can leave no previous job; a memory started then must still
// return to that state.
func TestRevertJobMemoryRestoresAnEmptyPreviousJob(t *testing.T) {
	c := Character{JobID: "job-03", SP: 80, OldJobID: "job-04", OldSP: 100,
		JobMemory: &JobMemory{Kind: JobMemoryKindTemporary, JobID: "job-01", SP: 50}}
	if !c.RevertJobMemory() || c.JobMemory != nil || c.JobID != "job-01" || c.SP != 50 || c.OldJobID != "" || c.OldSP != 0 {
		t.Fatalf("after revert: %+v", c)
	}
}
