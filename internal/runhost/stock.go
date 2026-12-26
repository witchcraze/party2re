package runhost

import (
	"context"
	"time"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/progression"
	"github.com/witchcraze/party2re/internal/core/random"
)

// stockLevel applies saved-EXP stock levels as an operation (system.cgi:49–67).
func (s *Service[R, P]) stockLevel(ctx context.Context, run *R, cmd Command, requester corecharacter.Character, now time.Time, fx *Effects) error {
	r := P(run).Host()
	var room []Choice
	if s.cfg.CombatRoom != nil {
		room = s.cfg.CombatRoom.Choices(run, cmd.ActorID)
	}
	ops, err := r.operations(cmd, OperationContext{Requester: &requester}, room)
	if err != nil {
		return err
	}
	parsed, err := ops.parseTyped(cmd)
	if err != nil {
		return err
	}
	if err := s.ready(r, cmd.ActorID, now); err != nil {
		return err
	}
	su, err := s.setupCombat(ctx, run, cmd.ActorID, &requester, nil, fx)
	if err != nil {
		return err
	}
	op := su.playerOperation(s.responds(run))
	op.First = parsed.First.PlayerAction
	op.First.Validate = func(*corebattle.LifetimeState) error { return nil } // Parsed and admitted above.
	op.First.Execute = func(b *corebattle.LifetimeState, rng random.Generator) (corebattle.PlayerActionFacts, error) {
		_, err := growRequester(b, corebattle.NarrateStockLevelUp, &requester, func(c *corecharacter.Character, held string) (progression.LevelGrowth, error) {
			return progression.ApplyStockLevels(c, su.def, rng, held, false)
		})
		return corebattle.PlayerActionFacts{}, err
	}
	op.LevelUp = func(b *corebattle.LifetimeState, rng random.Generator) (bool, error) {
		return s.growTail(b, &requester, su, true, 0, 0, rng) // Saved EXP only.
	}
	names := roomNames(&su.state)
	result, err := su.state.ApplyPlayerOperation(&op, s.cfg.RNG)
	if err != nil {
		return err
	}
	if !result.Accepted {
		return ErrUnavailable
	}
	fx.narrate(r, &su.state, names, s.cfg.Jobs)
	if err := r.ReconcileCombat(su.state, result.Target); err != nil {
		return err
	}
	if requester.Level == su.level {
		return nil
	}
	return s.cfg.Characters.Update(ctx, requester)
}
