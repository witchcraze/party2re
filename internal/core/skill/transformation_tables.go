package skill

import corebattle "github.com/witchcraze/party2re/internal/core/battle"

// Full source order at _skill.cgi:2910–2966,6240–6304,6537–6612,7465–7532.
// Unbound positions prevent these contributions from narrowing random pools.
func transformationTables(c *corebattle.TransformationContext) map[int]corebattle.CallbackTable {
	breath := []corebattle.CallbackEntry{
		{ID: "job-79-entry-0", Name: "drain", RequiredSP: 11, MPCost: 2},
		{ID: "job-79-entry-1", Name: "bite", RequiredSP: 33, MPCost: 8},
		{ID: "job-79-entry-2", Name: "time", RequiredSP: 55, MPCost: 30},
		{ID: "job-79-breath", Name: "wing-shift", RequiredSP: 77, MPCost: 21},
		{ID: "job-79-entry-4", Name: "tension-bite", RequiredSP: 99, MPCost: 27},
	}
	speed := append([]corebattle.CallbackEntry(nil), breath...)
	speed[3].ID, speed[3].Name = "job-79-speed", "wing-release"
	return map[int]corebattle.CallbackTable{
		36: {Variants: [][]corebattle.CallbackEntry{corebattle.CounterResetEntries(36)}},
		79: {Variants: [][]corebattle.CallbackEntry{breath, speed}, Select: func(s *corebattle.LifetimeState, frame *corebattle.CallbackContext) int {
			if c == nil {
				return -1
			}
			for _, a := range s.Actors {
				if a.ID == frame.ActorID && a.TransformationEntries("job-79", c.RequesterGender)[0].ID == "job-79-speed" {
					return 1
				}
			}
			return 0
		}},
		82: {Variants: [][]corebattle.CallbackEntry{{
			{ID: "job-82-entry-0", Name: "generated", RequiredSP: 10},
			{ID: "job-82-entry-1", Name: "hammer", RequiredSP: 25, MPCost: 7},
			{ID: "job-82-entry-2", Name: "tea", RequiredSP: 50, MPCost: 23},
			{ID: "job-82-entry-3", Name: "tune", RequiredSP: 65, MPCost: 3},
			{ID: "job-82-entry-4", Name: "arrows", RequiredSP: 80, MPCost: 11},
			{ID: "job-82-entry-5", Name: "cannon", RequiredSP: 111, MPCost: 20},
			{ID: "job-82-form", Name: "form-change", RequiredSP: 111, MPCost: 10},
		}}},
		300: {Variants: [][]corebattle.CallbackEntry{{
			{ID: "job-300-tune", Name: "mechanical-tune", MPCost: 30},
			{ID: "job-300-strike", Name: "piercing-strike", MPCost: 48},
			{ID: "job-300-burst", Name: "mechanical-burst", MPCost: 99},
			{ID: "job-300-form", Name: "form-change"},
		}}},
	}
}
