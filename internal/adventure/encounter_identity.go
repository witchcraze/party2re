package adventure

// Generated job names can collide with ordinary NPC source names. These native
// aliases certify equality only, retaining no original names or user input.
// Evidence: ff97fc5:_data.cgi @jobs; stage15:47–73; ordinary NPC source positions.
var generatedEncounterAliases = map[string]string{
	"job-06": "ordinary-05-boss-28",
	"job-35": "ordinary-12-boss-29",
	"job-38": "ordinary-12-monster-162",
	"job-39": "ordinary-00-monster-38",
	"job-40": "ordinary-09-monster-297",
	"job-41": "ordinary-07-monster-165",
	"job-56": "ordinary-05-monster-120",
	"job-68": "ordinary-08-monster-38",
	"job-69": "ordinary-11-monster-58",
	"job-79": "ordinary-00-monster-65",
}

func generatedEncounterIdentity(job string) string {
	if alias, ok := generatedEncounterAliases[job]; ok {
		return alias
	}
	return "generated-job:" + job
}

// IsGeneratedEncounterAlias reports whether a past capture ID is shared by a
// generated combatant with a job icon.
func IsGeneratedEncounterAlias(id string) bool {
	for _, alias := range generatedEncounterAliases {
		if id == alias {
			return true
		}
	}
	return false
}
