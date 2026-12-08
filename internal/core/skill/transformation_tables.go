package skill

import corebattle "github.com/witchcraze/party2re/internal/core/battle"

// Full source order at _skill.cgi:2910–2966,6240–6304,6537–6612,7465–7532.
// Unbound positions prevent these contributions from narrowing random pools.
func transformationTables(c *corebattle.TransformationContext) map[int]corebattle.CallbackTable {
	wings := corebattle.TransformationEntries(79)
	breath := []corebattle.CallbackEntry{
		{ID: "job-79-entry-0", Name: "drain", RequiredSP: 11, MPCost: 2},
		{ID: "job-79-entry-1", Name: "bite", RequiredSP: 33, MPCost: 8},
		{ID: "job-79-entry-2", Name: "time", RequiredSP: 55, MPCost: 30},
		wings[0],
		{ID: "job-79-entry-4", Name: "tension-bite", RequiredSP: 99, MPCost: 27},
	}
	speed := append([]corebattle.CallbackEntry(nil), breath...)
	speed[3] = wings[1]
	return map[int]corebattle.CallbackTable{
		36: {Variants: [][]corebattle.CallbackEntry{corebattle.CounterResetEntries(36)}},
		79: {Variants: [][]corebattle.CallbackEntry{breath, speed}, Select: func(s *corebattle.LifetimeState, frame *corebattle.CallbackContext) int {
			if c == nil {
				return -1
			}
			for _, a := range s.Actors {
				if a.ID == frame.ActorID && a.WingTransformationVariant(c.RequesterGender) == 1 {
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
			corebattle.TransformationEntries(82)[0],
		}}},
		300: {Variants: [][]corebattle.CallbackEntry{corebattle.TransformationEntries(300)}},
	}
}
