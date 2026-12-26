package runhost

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
)

type commandDepartures struct {
	left       []string
	kick       *KickNotice
	replayCopy string
	summary    *BattleSummary
	delivery   *DeliveryOutcome
}

func (s *Service[R, P]) settleCommand(ctx context.Context, run *R, actorID string, releaseStock, exited bool, deleted map[string]bool, fx *Effects, request battle.ApplyPostBattleRequest) ([]battle.MonsterTameResult, error) {
	r := P(run).Host()
	releaseStock = (releaseStock && fx.ReleaseStock) || exited
	if exited && s.cfg.Room.Conditional(run) {
		delete(fx.Earnings, actorID)
	}
	if err := r.RecordEarnings(fx.Earnings, s.cfg.Room.Conditional(run)); err != nil {
		return nil, err
	}
	if s.cfg.BattleSummary {
		if err := r.recordBattle(*fx); err != nil {
			return nil, err
		}
		if !s.cfg.Room.Conditional(run) {
			if err := r.recordBattleEarnings(fx.Earnings); err != nil {
				return nil, err
			}
		}
	}
	var retained []RetainedEarnings
	if releaseStock {
		recipient := r.Recipients[actorID]
		var due Earnings
		var err error
		retained, due, err = s.retainedDue(ctx, actorID, recipient.Pending)
		if err != nil {
			return nil, err
		}
		request.RecipientRewards[actorID] = Reward(due)
	}
	for id := range deleted {
		delete(fx.Consumed, id)
	}
	if err := s.resolveConsumed(ctx, r, actorID, fx.Consumed); err != nil {
		return nil, err
	}
	request.BattleResult.ConsumedItems = fx.Consumed
	response, err := s.cfg.Settler.ApplyPostBattleResult(ctx, request)
	if err != nil {
		return nil, err
	}
	tames := response.MonsterTames[actorID]
	fx.ResponseNarration = concludeTames(fx.ResponseNarration, tames)
	if fx.Settled != nil {
		if err := fx.Settled(ctx); err != nil {
			return nil, err
		}
		// A record raised by settlement precedes the advance (vs_challenge.cgi:46–52).
		advance := fx.ResponseNarration
		fx.ResponseNarration = nil
		fx.narrate(r, &r.Battle, nil, s.cfg.Jobs)
		fx.ResponseNarration = append(fx.ResponseNarration, advance...)
	}
	if releaseStock {
		recipient := r.Recipients[actorID]
		recipient.Applied, err = AddEarnings(recipient.Applied, recipient.Pending)
		if err != nil {
			return nil, err
		}
		recipient.Pending = Earnings{}
		r.Recipients[actorID] = recipient
		if err := s.settleRetained(ctx, actorID, retained); err != nil {
			return nil, err
		}
	}
	return tames, nil
}

func (s *Service[R, P]) applyDepartures(ctx context.Context, run *R, cmd Command, requester corecharacter.Character, room roomOperation, now time.Time) (commandDepartures, error) {
	r := P(run).Host()
	var out commandDepartures
	var err error
	if out.left, err = s.banish(ctx, run, room.Effects.freesPlaces()); err != nil {
		return commandDepartures{}, err
	}
	if room.kicked != "" {
		if err := s.removeKicked(ctx, r, room.kicked, now); err != nil {
			return commandDepartures{}, err
		}
		out.left = append(out.left, room.kicked)
		out.kick = &KickNotice{Room: r.Admission.Name, Leader: requester.Name, TargetID: room.kicked}
	}
	r.releasePuppets()
	if room.exited {
		// nigeru copies before its own rows and scene.
		if s.cfg.Scenes != nil {
			if out.replayCopy, err = s.cfg.Scenes.StageExitCopy(ctx, r.ID, cmd.ID, cmd.ActorID); err != nil {
				return commandDepartures{}, err
			}
		}
		if s.cfg.BattleSummary {
			out.summary = r.exitBattleSummary(cmd.ActorID, now)
		}
		if out.delivery, err = s.finishExit(ctx, run, cmd.ActorID); err != nil {
			return commandDepartures{}, err
		}
	}
	return out, nil
}

func (s *Service[R, P]) saveCommandRecipients(ctx context.Context, r *State, ids []string, deleted map[string]bool, left []string) error {
	recipients := make([]string, 0, len(r.Recipients))
	for id := range r.Recipients {
		recipients = append(recipients, id)
	}
	slices.Sort(recipients)
	for _, id := range recipients {
		// After removal the ledger owns the recipient's stock: a retained
		// claim or a rejoin changes the row, never this snapshot.
		if r.Recipients[id].Disposition == DispositionRemoved && !slices.Contains(left, id) {
			continue
		}
		if deleted[id] {
			continue
		}
		if !slices.Contains(ids, id) {
			if _, err := s.cfg.Characters.FindByID(ctx, id); errors.Is(err, corecharacter.ErrNotFound) {
				continue // a deleted watcher or departed recipient is skipped (system.cgi regist_you_data)
			} else if err != nil {
				return err
			}
		}
		if err := s.cfg.Store.SaveRunRecipient(ctx, r.ID, id, r.Recipients[id]); err != nil {
			return err
		}
	}
	return nil
}

// resolveConsumed validates settlement consumptions and resolves definition-only
// entries (such as ドクロのお守り revival) against each member's held inventory row.
func (s *Service[R, P]) resolveConsumed(ctx context.Context, r *State, actorID string, consumed map[string][]corebattle.ConsumedItem) error {
	for id, entries := range consumed {
		if !slices.Contains(r.Roster, id) && id != actorID {
			return ErrForbidden
		}
		var inv *coreinventory.Inventory
		resolvedHeld := false
		for i, entry := range entries {
			if entry.Quantity <= 0 {
				return ErrConflict
			}
			if entry.InstanceID != "" {
				continue
			}
			if entry.ID == "" || entry.Quantity != 1 || resolvedHeld {
				return ErrConflict
			}
			if inv == nil {
				loaded, err := s.cfg.Inventories.FindByCharacterID(ctx, id)
				if err != nil {
					return err
				}
				inv = &loaded
			}
			held, ok := inv.HeldTool()
			if !ok || held.ID == "" || held.DefinitionID != entry.ID {
				return ErrConflict
			}
			if slices.ContainsFunc(entries, func(other corebattle.ConsumedItem) bool { return other.InstanceID == held.ID }) {
				return ErrConflict
			}
			entries[i].InstanceID = held.ID
			resolvedHeld = true
		}
	}
	return nil
}
