package adventure

import (
	"fmt"
	"sync"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	corejob "github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/core/random"
)

var stage15JobCatalog = sync.OnceValues(corejob.InitialCatalog)

// SummonPool resolves the current stage table in source position order.
func (s Stage) SummonPool(catalog *MonsterCatalog) []corebattle.LifetimeActor {
	if s.Ordinary == nil {
		return nil
	}
	return catalog.payloads(s.Ordinary.MonsterIDs)
}

// payloads rejects incomplete tables so their source positions stay valid.
func (c *MonsterCatalog) payloads(ids []string) []corebattle.LifetimeActor {
	pool := make([]corebattle.LifetimeActor, 0, len(ids))
	for _, id := range ids {
		m, err := c.FindByID(id)
		if err != nil {
			return nil
		}
		pool = append(pool, m.NPCPayload())
	}
	return pool
}

// stage15GeneratedMonsters builds the ten stage15 generated entries from the
// current summoner, drawing gender and job per entry (stage/15.cgi:40-62).
func stage15GeneratedMonsters(summoner corebattle.LifetimeActor, rng random.Generator) []Monster {
	jobsCatalog, _ := stage15JobCatalog()
	pool := make([]Monster, 0, 10)
	for i := range 10 {
		gender := corecharacter.GenderFemale
		if rng.Float64()*2 < 1 {
			gender = corecharacter.GenderMale
		}
		job := int(rng.Float64() * 88)
		jobID := fmt.Sprintf("job-%02d", job)
		if job == 0 {
			jobID = "starter"
		}
		name := jobID
		if jobsCatalog != nil {
			if def, err := jobsCatalog.FindByID(jobID); err == nil {
				name = def.Name
				if def.RequiredGender != "" {
					gender = def.RequiredGender
				}
			}
		}
		icon := corecharacter.JobAppearance(jobID, gender)
		jobs := corebattle.BattleJobs{JobID: jobID, SP: summoner.Jobs.SP, OldJobID: "job-36", OldSP: 999}
		pool = append(pool, Monster{
			ID:                fmt.Sprintf("generated-%d", i),
			EncounterIdentity: generatedEncounterIdentity(jobID),
			SpeciesID:         "generated-job:" + jobID,
			Name:              name,
			HP:                summoner.MaxHP,
			MP:                summoner.MaxMP,
			Attack:            summoner.BaseStats.Attack,
			Defense:           summoner.BaseStats.Defense,
			Agility:           summoner.BaseStats.Agility,
			ExperienceReward:  summoner.ExperienceReward,
			GoldReward:        summoner.GoldReward,
			Combat:            &corebattle.LifetimeActor{Participant: corebattle.Participant{Icon: icon}, Jobs: jobs, OriginalJobs: jobs, NPCLoadout: &corebattle.NPCLoadout{Source: "ff97fc5:stage/15.cgi:47"}},
		})
	}
	return pool
}

func stage15SummonPool(summoner corebattle.LifetimeActor, rng random.Generator) []corebattle.LifetimeActor {
	monsters := stage15GeneratedMonsters(summoner, rng)
	pool := make([]corebattle.LifetimeActor, 0, len(monsters))
	for _, m := range monsters {
		pool = append(pool, m.NPCPayload())
	}
	return pool
}
