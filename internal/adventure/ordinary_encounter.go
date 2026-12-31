package adventure

import (
	"fmt"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/random"
	"github.com/witchcraze/party2re/internal/stagedata"
)

// OrdinaryStage is the complete source-position table. Persist it with the room.
type OrdinaryStage = stagedata.Stage

// OrdinaryEncounter retains the complete unrolled summon table as well as the
// selected opponents. Summons use their own nonrandom scaling, not boss rolls.
type OrdinaryEncounter struct {
	Actors []corebattle.LifetimeActor
	Pool   []corebattle.LifetimeActor
}

// OrdinarySeason follows room-marker priority. An unmarked room is spring;
// calendar time is not an input.
func (s Stage) OrdinarySeason(markers ...string) Stage {
	for _, season := range []string{"spring", "summer", "autumn", "winter"} {
		for _, marker := range markers {
			if marker == season {
				return s.ForSeason(season)
			}
		}
	}
	if len(s.Seasons) > 0 {
		return s.ForSeason("spring")
	}
	return s
}

// BuildOrdinaryEncounter freezes branch selection and stat rolls once. party
// includes helpers and fallen members in semantic order; requester is distinct
// from the acting NPC and supplies stage15's generated monster baselines.
func (s Stage) BuildOrdinaryEncounter(catalog *MonsterCatalog, party []corebattle.LifetimeActor, requester corebattle.LifetimeActor, floor int, mode, encounterID string, rng random.Generator) (OrdinaryEncounter, error) {
	if rng == nil || len(party) == 0 || floor < 1 || floor > EXBossFloor || floor == TreasureRoomFloor || encounterID == "" {
		return OrdinaryEncounter{}, ErrInvalidMonster
	}
	if s.Ordinary == nil || floor == EXBossFloor && len(s.Ordinary.EXRoster) == 0 {
		return OrdinaryEncounter{}, corebattle.ErrChoiceUnavailable
	}
	table := s.Ordinary
	if floor == EXBossFloor {
		// add_ex_boss shares add_boss scaling and draws no branch.
		cp := *table
		cp.BossRosters, cp.PartyCopy = [][]string{table.EXRoster}, false
		table = &cp
	}
	var pool, bosses []Monster
	if table.PartyCopy {
		for i, a := range party {
			m := Monster{ID: fmt.Sprintf("copy-%d", i), EncounterIdentity: "party-echo:" + a.ID, Name: a.Name, HP: a.MaxHP, MP: a.MaxMP, Attack: a.Attack, Defense: a.Defense, Agility: a.Agility, ExperienceReward: a.ExperienceReward, GoldReward: a.GoldReward,
				Combat: &corebattle.LifetimeActor{Participant: corebattle.Participant{Icon: a.Icon}, Jobs: a.Jobs, OriginalJobs: a.Jobs, Temporary: corebattle.TemporaryReflectMagic, CrystalReward: 5, NPCLoadout: &corebattle.NPCLoadout{Source: "ff97fc5:stage/15.cgi:15"}}}
			bosses = append(bosses, m)
		}
		pool = stage15GeneratedMonsters(requester, rng)
	} else {
		if len(table.BossRosters) == 0 || len(table.MonsterIDs) == 0 {
			return OrdinaryEncounter{}, ErrInvalidMonster
		}
		branch := 0
		if len(table.BossRosters) > 1 {
			branch = int(rng.Float64() * float64(len(table.BossRosters)))
		}
		for _, group := range []struct {
			ids []string
			dst *[]Monster
		}{{table.BossRosters[branch], &bosses}, {table.MonsterIDs, &pool}} {
			for _, id := range group.ids {
				m, err := catalog.FindByID(id)
				if err != nil {
					return OrdinaryEncounter{}, err
				}
				*group.dst = append(*group.dst, m)
			}
		}
	}
	var actors []corebattle.LifetimeActor
	if floor < BossFloor {
		templates := make([]corebattle.LifetimeActor, len(pool))
		for i, m := range pool {
			templates[i] = ordinaryActorTemplate(m, mode, false)
		}
		actors = stagedata.EncounterGroup(templates, table.Appears, len(party), 1, rng.Float64, nil)
		for i := range actors {
			actors[i].ID = fmt.Sprintf("%s-%d", encounterID, i)
			if i < stagedata.MaxEncounterEnemies {
				suffix := string(rune('A' + i))
				actors[i].Name += suffix
				actors[i].EncounterIdentity += suffix
			}
			actors[i].TeamID = "enemies"
		}
	} else {
		actors = make([]corebattle.LifetimeActor, 0, len(bosses))
		for i, m := range bosses {
			a := stagedata.ScaleEncounterActor(ordinaryActorTemplate(m, mode, true), len(party), 1, rng.Float64)
			a.ID = fmt.Sprintf("%s-%d", encounterID, i)
			a.TeamID, a.Boss = "enemies", true
			actors = append(actors, a)
		}
	}
	result := OrdinaryEncounter{Actors: actors}
	for _, m := range pool {
		result.Pool = append(result.Pool, m.NPCPayload())
	}
	return result, nil
}

// ordinaryActorTemplate prepares one monster payload, applying the 1.5x hard
// mode multiplier to ordinary monsters before stat rolls (lib/_npc_action.cgi:649-653).
func ordinaryActorTemplate(m Monster, mode string, isBoss bool) corebattle.LifetimeActor {
	a := m.NPCPayload()
	if !isBoss && mode == CrawlModeHard {
		a.HP = int(float64(a.HP) * 1.5)
		a.MP = int(float64(a.MP) * 1.5)
		a.Attack = int(float64(a.Attack) * 1.5)
		a.Defense = int(float64(a.Defense) * 1.5)
		a.Agility = int(float64(a.Agility) * 1.5)
		a.CMP = int(float64(a.CMP) * 1.5)
		a.ExperienceReward = int(float64(a.ExperienceReward) * 1.5)
		a.GoldReward = int(float64(a.GoldReward) * 1.5)
		a.Jobs = corebattle.BattleJobs{JobID: a.Jobs.JobID, OldJobID: a.Jobs.OldJobID, SP: int(float64(a.Jobs.SP) * 1.5), OldSP: int(float64(a.Jobs.OldSP) * 1.5)}
		a.OriginalJobs = a.Jobs
		a.CrystalReward = int(float64(a.CrystalReward) * 1.5)
	}
	return a
}
