package challenge

import (
	"context"
	"fmt"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/stagedata"
)

// advance is susumu (vs_challenge.cgi:36–55).
func (s *RunService) advance(ctx context.Context, r *Run, actorID string) (runhost.Effects, error) {
	a := r.Actor(actorID)
	if a == nil || a.HP <= 0 {
		return runhost.Effects{}, ErrActorFallen
	}
	if r.LivingEnemies() {
		return runhost.Effects{}, ErrEnemiesRemain
	}
	if r.Round < 1 && r.LeaderID != actorID {
		return runhost.Effects{}, ErrLeaderOnly
	}
	requester, err := s.cfg.Characters.FindByID(ctx, actorID)
	if err != nil {
		return runhost.Effects{}, err
	}
	effects := runhost.Effects{NPCComment: true, ResponseDisabled: true}
	if r.Round > r.Record {
		// update_record snapshots the members before the reset.
		entry := s.recordEntry(r, a.TeamID, requester)
		effects.Settled = func(ctx context.Context) error {
			raised, err := s.cfg.HallOfFame.RaiseHallOfFame(ctx, entry)
			if raised {
				r.Record = entry.HighestRound
				r.Battle.Narrate(corebattle.Narration{Kind: corebattle.NarrateRecordRaised, Name: s.cfg.Tiers[entry.TierID].Name, Amount: entry.HighestRound})
			}
			return err
		}
	}
	reset, err := r.ResetContext(ctx, actorID, &requester.Level)
	if err != nil {
		return runhost.Effects{}, err
	}
	if err := battle.ResetAll(&r.Battle, &reset, s.cfg.RNG); err != nil {
		return runhost.Effects{}, err
	}
	r.Battle.Fields.ResetFloor()
	r.DiscardEncounter()
	r.Round++
	r.Battle.Narrate(corebattle.Narration{Kind: corebattle.NarrateChallengeStarted, Name: s.cfg.Tiers[r.Admission.StageID].Name, Amount: r.Round})
	return effects, s.spawn(ctx, r, actorID, a.TeamID)
}

// recordEntry is update_record's line for the advancing actor's party
// (vs_challenge.cgi:80–84); a fallen member shows the fallen icon.
func (s *RunService) recordEntry(r *Run, team string, requester corecharacter.Character) HallOfFameEntry {
	entry := HallOfFameEntry{TierID: r.Admission.StageID, HighestRound: r.Round, PartyName: r.Admission.Name, PartyColor: requester.Color, ClearedAt: s.cfg.Clock.Now()}
	for _, m := range r.Battle.Actors {
		if m.TeamID != team {
			continue
		}
		icon := m.Icon
		if m.HP <= 0 {
			icon = fallenIcon
		}
		entry.Members = append(entry.Members, HallOfFameMember{CharacterID: m.ID, CharacterName: m.Name, Icon: icon, JobID: m.Jobs.JobID, OldJobID: m.Jobs.OldJobID, HP: m.HP, MP: m.MP, Attack: m.Attack, Defense: m.Defense, Agility: m.Agility})
	}
	return entry
}

// fallenIcon is the record icon of a fallen member.
const fallenIcon = "chr_099"

// spawn is set_monster (vs_challenge.cgi:57–70). Loading the stage file draws
// the treasure threshold, then a random job once for the whole wave; the
// treasure room needs the advancing actor's taken-treasure flag ($m{is_get})
// unset, which a new run starts with (quest.cgi:1169).
func (s *RunService) spawn(ctx context.Context, r *Run, actorID, team string) error {
	tier := s.cfg.Tiers[r.Admission.StageID]
	rng := s.cfg.RNG
	party, _ := partys(r, team)
	threshold := tier.TreasureRound + int(rng.Float64()*float64(max(tier.TreasureRoundMax-tier.TreasureRound+1, 1)))
	jobs := make([]string, len(tier.Monsters))
	for i, m := range tier.Monsters {
		if m.RandomJob > 0 {
			jobs[i] = legacyJobID(rng.Intn(m.RandomJob))
		}
	}
	if r.Recipients[actorID].Inspected == 0 && r.Round >= threshold && rng.Float64()*10 < 1 {
		return s.addTreasure(ctx, r, actorID, team, tier.TreasureItemPool)
	}
	// add_monster(0, 1 + 0.1 × round) (_npc_action.cgi:635–680).
	strength := 1 + 0.1*float64(r.Round)
	templates := make([]corebattle.LifetimeActor, len(tier.Monsters))
	for i, m := range tier.Monsters {
		a := m.Combat.Clone()
		if jobs[i] != "" {
			a.Jobs.JobID = jobs[i]
		}
		a.Name = m.Name
		a.EncounterIdentity = fmt.Sprintf("challenge-%s-%d", tier.ID, i)
		a.HP, a.MP, a.Attack, a.Defense, a.Agility = m.HP, m.MP, m.Attack, m.Defense, m.Agility
		a.ExperienceReward, a.GoldReward = m.ExperienceReward, m.GoldReward
		templates[i] = a
	}
	for i, a := range stagedata.EncounterGroup(templates, nil, party, strength, rng.Float64, nil) {
		a.ID = fmt.Sprintf("%s-r%d-v%d-%d", r.ID, r.Round, r.Version+1, i)
		if i < stagedata.MaxEncounterEnemies {
			a.Name += string(rune('A' + i))
			a.EncounterIdentity += string(rune('A' + i))
		}
		a.TeamID = enemyTeamID
		r.Battle.Actors = append(r.Battle.Actors, a)
		r.Enemies = append(r.Enemies, a.ID)
	}
	return nil
}

// partys counts @partys, fallen included, and its fallen members.
func partys(r *Run, team string) (total, fallen int) {
	for _, a := range r.Battle.Actors {
		if a.TeamID == team && !a.Banished && !a.RosterDetached {
			total++
			if a.HP <= 0 {
				fallen++
			}
		}
	}
	return total, fallen
}

// addTreasure is add_treasure (_npc_action.cgi:498–549): it replaces the
// chests with ones drawn from items plus the weekday orb.
func (s *RunService) addTreasure(ctx context.Context, r *Run, actorID, team string, items []string) error {
	blessing, err := battle.ActiveBlessing(ctx, s.cfg.Blessings, actorID)
	if err != nil {
		return fmt.Errorf("treasure blessing: %w", err)
	}
	total, fallen := partys(r, team)
	count := runhost.TreasureCount(0, total, fallen, blessing == battle.BlessingTreasure, s.cfg.RNG.Intn)
	r.Boxes = runhost.GenerateTreasureBoxes(count, runhost.TreasurePools{Items: items}, s.cfg.Clock.Now(), s.cfg.RNG.Intn)
	return nil
}

// legacyJobID names legacy job number n.
func legacyJobID(n int) string {
	if n == 0 {
		return "starter"
	}
	return fmt.Sprintf("job-%02d", n)
}
