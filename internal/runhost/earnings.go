package runhost

import (
	"cmp"
	"context"
	"slices"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/progression"
	"github.com/witchcraze/party2re/internal/core/random"
	"github.com/witchcraze/party2re/internal/core/skill"
	"github.com/witchcraze/party2re/internal/economy"
)

func AddEarnings(a, b Earnings) (Earnings, error) {
	if b.EXP < 0 || b.Gold < 0 || b.Crystals < 0 {
		return Earnings{}, ErrConflict
	}
	var err error
	a.EXP, err = economy.SafeAdd(a.EXP, b.EXP)
	if err != nil {
		return Earnings{}, err
	}
	a.Gold, err = economy.SafeAdd(a.Gold, b.Gold)
	if err != nil {
		return Earnings{}, err
	}
	a.Crystals, err = economy.SafeAdd(a.Crystals, b.Crystals)
	return a, err
}

// RecordEarnings credits new earnings to the roster, conditionally or pending.
func (r *State) RecordEarnings(earned map[string]Earnings, conditional bool) error {
	for id, e := range earned {
		if !slices.Contains(r.Roster, id) {
			return ErrForbidden
		}
		p := r.Recipients[id]
		var err error
		if conditional {
			p.Conditional, err = AddEarnings(p.Conditional, e)
		} else {
			p.Pending, err = AddEarnings(p.Pending, e)
		}
		if err != nil {
			return err
		}
		r.Recipients[id] = p
	}
	return nil
}

// retainedDue adds the actor's disposed-timeout balances to the stock being
// released by the current command. Idle cleanup retains unpaid earnings instead
// of paying them, so the next eligible stock release is their only settlement.
func (s *Service[R, P]) retainedDue(ctx context.Context, actor string, pending Earnings) ([]RetainedEarnings, Earnings, error) {
	retained, err := s.cfg.Store.FindRetainedEarnings(ctx, actor)
	if err != nil {
		return nil, Earnings{}, err
	}
	due := pending
	for _, entry := range retained {
		if due, err = AddEarnings(due, entry.Recipient.Pending); err != nil {
			return nil, Earnings{}, err
		}
	}
	return retained, due, nil
}

// settleRetained moves paid balances to Applied in the settlement transaction,
// after the settler (Rank 8 follows Ranks 3/4/5) and before commit.
// Conditional stock stays in Conditional, and the committed penalty is not rewritten.
func (s *Service[R, P]) settleRetained(ctx context.Context, actor string, retained []RetainedEarnings) error {
	for _, entry := range retained {
		p := entry.Recipient
		credited := p.Pending
		var err error
		if p.Applied, err = AddEarnings(p.Applied, p.Pending); err != nil {
			return err
		}
		p.Pending = Earnings{}
		if err := s.cfg.Store.SaveRetainedRecipient(ctx, entry.RunID, actor, credited, p); err != nil {
			return err
		}
	}
	return nil
}

// levelUpDue is the player step's branch input. released is any already
// pending (including retained) stock the operation releases; earned is the
// operation's own unconditional EXP. Conditional stock never counts.
func levelUpDue(s *corebattle.LifetimeState, requester corecharacter.Character, conditional bool, released, earned int) (bool, error) {
	threshold, err := progression.ExperienceForNextLevelWithMax(requester.Level, progression.MaxLevelForCharacter(&requester))
	if s.SpecialBossField || err != nil {
		return false, nil
	}
	exp := requester.Experience
	if !conditional {
		exp, err = economy.SafeAdd(exp, released)
		if err != nil {
			return false, err
		}
		exp, err = economy.SafeAdd(exp, earned)
	}
	return exp >= threshold && err == nil, err
}

// growTail applies at most one level using the EXP the command will settle.
func (s *Service[R, P]) growTail(b *corebattle.LifetimeState, requester *corecharacter.Character, su *combatSetup, conditional bool, released, earned int, rng random.Generator) (bool, error) {
	due, err := levelUpDue(b, *requester, conditional, released, earned)
	if err != nil || !due || requester.Level != su.level {
		return false, err
	}
	def := su.def
	if def.ID == "" {
		if s.cfg.Jobs == nil {
			return false, ErrUnavailable
		}
		def, err = s.cfg.Jobs.FindByID(requester.JobID)
		if err != nil {
			return false, err
		}
	}
	pending := 0
	if !conditional {
		pending = released + earned // levelUpDue checked the sum.
	}
	growth, err := growRequester(b, corebattle.NarrateLevelUp, requester, func(c *corecharacter.Character, held string) (progression.LevelGrowth, error) {
		return progression.ApplyTailLevel(c, def, rng, held, pending)
	})
	if err != nil || len(growth.Levels) == 0 {
		return false, err
	}
	su.narrateLearned(b, requester)
	return true, nil
}

// growRequester applies saved-EXP levels to the requester, mirrors the uncapped
// growth onto the battle actor (system.cgi:49–67) and narrates its total as kind.
func growRequester(b *corebattle.LifetimeState, kind corebattle.NarrationKind, requester *corecharacter.Character, apply func(*corecharacter.Character, string) (progression.LevelGrowth, error)) (progression.LevelGrowth, error) {
	a := findActor(b.Actors, requester.ID)
	if a == nil {
		return progression.LevelGrowth{}, ErrConflict
	}
	held := ""
	if a.HeldToolID != nil {
		held = *a.HeldToolID
	} else if a.Gear != nil {
		held = a.Gear.AccessoryID
	}
	startingLevel, startingSP := requester.Level, requester.SP
	growth, err := apply(requester, held)
	if err != nil || len(growth.Levels) == 0 {
		return growth, err
	}
	cappedLevels := 0
	if requester.OverLevel {
		cappedLevels = max(0, progression.MaxLevel-startingLevel)
	}
	a.ApplyLevelGrowth(growth.Levels, requester.SP-startingSP, cappedLevels)
	for range growth.OrbGlows {
		b.Narrate(corebattle.Narration{Kind: corebattle.NarrateSkillOrb, Item: held})
	}
	var total corecharacter.Stats
	for _, gain := range growth.Levels {
		total.MaxHP += gain.MaxHP
		total.MaxMP += gain.MaxMP
		total.Attack += gain.Attack
		total.Defense += gain.Defense
		total.Agility += gain.Agility
	}
	b.Narrate(
		corebattle.Narration{Kind: kind, Actor: requester.ID, Amount: requester.Level},
		corebattle.Narration{Kind: corebattle.NarrateStatGrowth, Stat: corebattle.StatHP, Amount: total.MaxHP},
		corebattle.Narration{Kind: corebattle.NarrateStatGrowth, Stat: corebattle.StatMP, Amount: total.MaxMP},
		corebattle.Narration{Kind: corebattle.NarrateStatGrowth, Stat: corebattle.StatAttack, Amount: total.Attack},
		corebattle.Narration{Kind: corebattle.NarrateStatGrowth, Stat: corebattle.StatDefense, Amount: total.Defense},
		corebattle.Narration{Kind: corebattle.NarrateStatGrowth, Stat: corebattle.StatAgility, Amount: total.Agility},
	)
	return growth, nil
}

// narrateLearned names the battle job's non-extended skills whose SP the
// requester's own SP reached exactly, which an orb's extra SP can skip.
// Legacy compares `$skills[$i][0] eq $m{sp}` without stripping `ex_`, so
// extended skills never match even with an extension item (_battle.cgi:347–353).
func (su *combatSetup) narrateLearned(b *corebattle.LifetimeState, requester *corecharacter.Character) {
	a := findActor(b.Actors, requester.ID)
	entries, err := su.defs.PlayerCallbackTable(b, &su.callback, a.Jobs.JobID)
	if err != nil {
		return // A job without a callback table teaches nothing.
	}
	burn := a.LateBreathSongBurn(b.Fields.Current(), string(requester.Gender))
	for _, entry := range entries {
		if entry.Extended || entry.ID == "job-73-gear-current" || entry.ID == "job-73-gear-previous" {
			continue
		}
		if entry.RequiredSP == requester.SP {
			b.Narrate(corebattle.Narration{Kind: corebattle.NarrateSkillLearned, Actor: a.ID, Name: cmp.Or(skill.BindingLabel(entry.CallbackBinding, burn), entry.ID)})
		}
	}
}
