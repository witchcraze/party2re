package skill

import corebattle "github.com/witchcraze/party2re/internal/core/battle"

// Unbound positions prevent these contributions from narrowing random pools.
func transformationTables(c *corebattle.TransformationContext) map[int]corebattle.CallbackTable {
	return map[int]corebattle.CallbackTable{
		36: {Variants: corebattle.JobEntryVariants(36)},
		79: {Variants: corebattle.JobEntryVariants(79), Select: func(s *corebattle.LifetimeState, frame *corebattle.CallbackContext) int {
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
		82:  {Variants: corebattle.JobEntryVariants(82)},
		300: {Variants: corebattle.JobEntryVariants(300)},
	}
}
