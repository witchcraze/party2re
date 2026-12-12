package dungeon

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/skill"
)

// An NPC whose job or old job has no callback table rejects the player's whole
// command. Map-owned rosters live inside event closures, so every job literal in
// a listed map's files counts; shared stage pools are walked from the catalog.
func TestListedMapsCarryOnlyBoundNPCJobs(t *testing.T) {
	var d skill.BattleDefinitions
	d.RegisterNPCCallbacks(skill.PlayerCallbackContexts{}, &corebattle.CallbackContext{Damage: &corebattle.DamageContext{}})
	check := func(where, job string) {
		t.Helper()
		if job == "starter" {
			return
		}
		n, err := strconv.Atoi(strings.TrimPrefix(job, "job-"))
		_, bound := d.Invocations.JobTables[n]
		if err != nil || !bound {
			t.Errorf("%s: %s has no NPC callback table", where, job)
		}
	}

	literal := regexp.MustCompile(`"(job-\d+)"`)
	for _, m := range DefaultDungeonCatalog() {
		if m.suspended {
			continue
		}
		number := strings.TrimPrefix(m.ID, "native-map-")
		var files []string
		for _, pattern := range []string{"native_map" + number + ".go", "native_map" + number + "_*.go"} {
			found, err := filepath.Glob(pattern)
			if err != nil {
				t.Fatal(err)
			}
			files = append(files, found...)
		}
		if len(files) == 0 && number != "0" {
			t.Errorf("%s: no native_map%s*.go file", m.ID, number)
		}
		for _, file := range files {
			if strings.HasSuffix(file, "_test.go") {
				continue
			}
			src, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			for _, match := range literal.FindAllStringSubmatch(string(src), -1) {
				check(file, match[1])
			}
		}

		pools := []EncounterPool{m.SummonPool}
		for _, f := range m.Variants {
			pools = append(pools, f.SummonPool)
			pools = append(pools, f.Pools...)
			for _, roster := range f.Bosses {
				pools = append(pools, EncounterPool{Bosses: roster})
			}
		}
		for _, pool := range pools {
			for _, monsters := range [][]DungeonMonster{pool.Monsters, pool.Bosses} {
				for _, monster := range monsters {
					check(m.ID+" "+monster.ID, monster.combat.Jobs.JobID)
					check(m.ID+" "+monster.ID, monster.combat.Jobs.OldJobID)
				}
			}
		}
	}
}
