package runhost

import (
	"strings"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/random"
	"github.com/witchcraze/party2re/internal/economy"
)

// defeatRewards binds the shared defeat routine (_battle.cgi:28–277) to a
// single command's result. The caller publishes effects only after the
// complete operation succeeds. conditional is try mode, whose earnings are
// announced when they settle.
func defeatRewards(r *State, room RoomCombat, requester corecharacter.Character, blessing battle.Blessing, conditional bool, rng random.Generator, effects *Effects) *corebattle.DefeatRewards {
	// A final strike without a target defeats a blank name, worth no EXP or gold.
	// All of a command's blank defeats share this record, which keeps a won crystal.
	var nobody corebattle.LifetimeActor
	defeated := func(s *corebattle.LifetimeState, id string) *corebattle.LifetimeActor {
		if id == "" {
			return &nobody
		}
		return findActor(s.Actors, id)
	}
	validate := func(s *corebattle.LifetimeState, c corebattle.TargetContext, id string) error {
		actor, target := findActor(s.Actors, c.ActorID), defeated(s, id)
		if actor == nil || target == nil {
			return ErrConflict
		}
		if actor.NPC || id == c.ActorID {
			return nil
		}
		if requester.ID != c.ActorID {
			return ErrUnavailable
		}
		if target.ExperienceReward < 0 || target.GoldReward < 0 || target.CrystalReward < 0 {
			return ErrConflict
		}
		return nil
	}
	stats := requester.Stats
	requesterStrength := battle.Strong(stats.MaxHP, stats.MaxMP, stats.Attack, stats.Defense, stats.Agility)
	return &corebattle.DefeatRewards{
		AdjustRowEXP: func(actor, target *corebattle.LifetimeActor, partySize int) error {
			exp := target.ExperienceReward
			var err error
			if actor.Gear != nil && actor.Gear.AccessoryID == "item-167" {
				exp, err = economy.SafeAdd(exp, exp/5)
				if err != nil {
					return err
				}
			}
			if room.ScaleRowEXP != nil {
				exp, err = room.ScaleRowEXP(exp, partySize)
				if err != nil {
					return err
				}
			}
			target.ExperienceReward = exp
			return nil
		},
		Validate: validate,
		Apply: func(s *corebattle.LifetimeState, c corebattle.TargetContext, id string) error {
			if err := validate(s, c, id); err != nil {
				return err
			}
			actor, target := findActor(s.Actors, c.ActorID), defeated(s, id)
			if actor.NPC || id == c.ActorID || r.HasBox(id) {
				return nil
			}
			effects.recordKO(actor.ID, DefeatedMonster{Name: target.Name, Icon: target.Icon})
			strength := battle.Strong(target.MaxHP, target.MaxMP, target.Attack, target.Defense, target.Agility)
			strong := battle.IsStrongEnemy(strength, requesterStrength)
			reward := Earnings{EXP: target.ExperienceReward, Gold: target.GoldReward}
			rolled := target.CrystalDropRolled || target.CrystalDropped
			if !rolled {
				reward.Crystals = target.CrystalReward
				if reward.Crystals == 0 {
					chance := 1
					if strong {
						chance++
					}
					if rng.Intn(50) < chance {
						reward.Crystals = 1
					}
				}
			}
			drop := reward.Crystals
			reward, blessed, err := modifyDefeatEarnings(reward, actor.Gear, room, blessing, rng)
			if err != nil {
				return err
			}
			if blessed != "" {
				s.Narrate(corebattle.Narration{Kind: blessed, Actor: actor.ID})
			}
			if !conditional {
				credited := Reward(reward)
				earned := corebattle.Narration{Kind: corebattle.NarrateEarned, Actor: actor.ID, Reward: &credited}
				if drop > 0 {
					earned.Amount = 1
				}
				s.Narrate(earned)
			}
			if effects.Earnings == nil {
				effects.Earnings = make(map[string]Earnings)
			}
			for _, allyID := range r.Roster {
				ally := findActor(s.Actors, allyID)
				if ally == nil || ally.HP <= 0 || ally.TeamID != actor.TeamID || ally.RosterDetached || ally.Banished {
					continue
				}
				effects.Earnings[allyID], err = AddEarnings(effects.Earnings[allyID], reward)
				if err != nil {
					return err
				}
			}
			if id == "" {
				// The boss room's multiplier is kept with the drop; calm's halving is not.
				target.CrystalReward = max(drop, reward.Crystals)
				return nil
			}
			target.CrystalDropRolled = true
			target.CrystalDropped = target.CrystalDropped || drop > 0
			identity := target.EncounterIdentity
			if identity == "" {
				identity = target.ID
			}
			habitat := ""
			if room.Habitat != nil {
				habitat = room.Habitat()
			}
			fact := defeatFact(actor, target, c.DefeatedStatus, identity, habitat, strength, strong, blessing, room.Win, rng)
			effects.Defeats = append(effects.Defeats, fact)
			if fact.Capture {
				s.Narrate(corebattle.Narration{Kind: corebattle.NarrateMonsterRose, Actor: actor.ID, Name: fact.Monster.MonsterName})
			}
			if room.Credited != nil {
				room.Credited(identity, rng)
			}
			return nil
		},
	}
}

// modifyDefeatEarnings also names the blessing that hit, even for no bonus.
func modifyDefeatEarnings(e Earnings, gear *corebattle.BattleGearStats, room RoomCombat, blessing battle.Blessing, rng random.Generator) (Earnings, corebattle.NarrationKind, error) {
	if room.Scale != nil {
		e = room.Scale(e)
	}
	var bonus Earnings
	var blessed corebattle.NarrationKind
	switch {
	case blessing == battle.BlessingGold && rng.Intn(4) == 0:
		bonus.Gold, blessed = e.Gold/2, corebattle.NarrateGoldBlessed
	case blessing == battle.BlessingExp && rng.Intn(4) == 0:
		bonus.EXP, blessed = e.EXP/2, corebattle.NarrateEXPBlessed
	}
	if gear != nil && gear.WeaponID == "weapon-01" && gear.ArmorID == "armor-01" && rng.Intn(4) == 0 {
		bonus.EXP += 5
	}
	e, err := AddEarnings(e, bonus)
	if err == nil && room.CooperativeBonus != nil {
		e, err = room.CooperativeBonus(e)
	}
	return e, blessed, err
}

// win is legacy $win: a strong kill counts as a PvP win and capture never
// rolls (_battle.cgi:232–241).
func defeatFact(actor, target *corebattle.LifetimeActor, status corebattle.StatusEffect, identity, habitat string, strength int, strong bool, blessing battle.Blessing, win bool, rng random.Generator) battle.ExplicitDefeat {
	fact := battle.ExplicitDefeat{Monster: battle.DefeatedMonsterRecord{
		MonsterID: battle.ParseDefeatedMonsterID(strings.TrimRight(identity, "ABCDEFGH")), MonsterName: battle.CleanMonsterName(target.Name),
		SpeciesID: target.SpeciesID,
		Habitat:   habitat, Icon: target.Icon, Strong: strength, HP: target.MaxHP, MP: target.MaxMP,
		Attack: target.Attack, Defense: target.Defense, Agility: target.Agility, ExperienceReward: target.ExperienceReward, GoldReward: target.GoldReward,
	}, StrongKill: strong && actor.HP > 0, PvP: win}
	if actor.HP > 0 && target.NPC && !win {
		foodID := ""
		if actor.Gear != nil {
			foodID = actor.Gear.AccessoryID
		}
		if actor.HeldToolID != nil {
			foodID = *actor.HeldToolID
		}
		food := foodID == "item-077" || foodID == "item-77"
		dragonSet := actor.Gear != nil && actor.Gear.WeaponID == "weapon-36" && actor.Gear.ArmorID == "armor-39"
		chance := battle.CalculateTamePar(strong, actor.Jobs.JobID, food, blessing == battle.BlessingMonster, dragonSet, status == corebattle.StatusCapture)
		// Consume the capture draw before checking uploaded icons to match _battle.cgi:241.
		fact.Capture = rng.Float64()*200 < chance && !isUploadedIcon(target.Icon)
	}
	return fact
}

// isUploadedIcon matches legacy _is_upload_icon (_battle.cgi:1824–1834) and
// uploaded/external player avatar references so they are never captured.
func isUploadedIcon(icon string) bool {
	icon = strings.ToLower(strings.TrimSpace(icon))
	return icon == "upload" ||
		strings.HasPrefix(icon, "upload/") ||
		strings.HasPrefix(icon, "upload_") ||
		strings.HasPrefix(icon, "https://") ||
		strings.HasPrefix(icon, "http://") ||
		strings.HasPrefix(icon, "data:")
}
