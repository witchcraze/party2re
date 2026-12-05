package boss_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/boss"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/runhost"
)

func TestSealingAmuletRevivalConsumesHeldInstanceOnce(t *testing.T) {
	ctx := context.Background()

	cases := []struct {
		name         string
		boss         boss.BossMonster
		reflectBoss  bool
		otherMember  bool
		dropFromBags bool
	}{
		{
			name: "npc response",
			boss: boss.BossMonster{Name: "強敵", HP: 900000, Defense: 900000, Attack: 5000, Agility: 1},
		},
		{
			name:        "own reflected attack",
			boss:        boss.BossMonster{Name: "鏡敵", HP: 900000, Defense: 1, Attack: 1, Agility: 1},
			reflectBoss: true,
		},
		{
			name:        "other party member on npc response",
			boss:        boss.BossMonster{Name: "強敵", HP: 900000, Defense: 900000, Attack: 5000, Agility: 1},
			otherMember: true,
		},
		{
			name:         "missing inventory instance rejects",
			boss:         boss.BossMonster{Name: "強敵", HP: 900000, Defense: 900000, Attack: 5000, Agility: 1},
			dropFromBags: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newSealFixture(t, fixedRNG{v: 0.4}, tc.boss)
			runID := f.open(t)

			actor := f.hero(t)
			holder := actor
			if tc.otherMember {
				holder = f.hero(t)
			}
			if !tc.dropFromBags {
				if _, err := f.runner.ExecuteTransaction(ctx, economy.TransactionRequest{
					CharacterID: holder.ID,
					Grant:       economy.ResourceGrant{ItemDefinitionID: "item-193", ItemQuantity: 1},
				}, nil); err != nil {
					t.Fatal(err)
				}
			}

			// Join holder first so fixedRNG{v: 0} selects holder as the NPC target.
			if tc.otherMember {
				f.join(t, holder, runID)
			}
			f.join(t, actor, runID)

			f.editRun(t, runID, func(r *boss.Run) {
				h := r.Actor(holder.ID)
				h.HP = 1
				if tc.dropFromBags {
					h.SetHeldTool("item-193")
				}
				if tc.reflectBoss {
					r.Actor(r.Leader).Temporary = corebattle.TemporaryReflectAttack
					r.LastActions[r.Leader] = f.clock.Now().Add(time.Hour)
				}
			})

			beforeRun := f.room(t)
			f.clock.Add(13 * time.Second)
			cmd := runhost.Command{
				PlayerID: actor.PlayerID,
				ActorID:  actor.ID,
				RunID:    runID,
				ID:       id.New(),
				Version:  beforeRun.Version,
				Action:   "attack",
				TargetID: beforeRun.Leader,
			}
			receipt, err := f.svc.Command(ctx, cmd)
			if tc.dropFromBags {
				if !errors.Is(err, runhost.ErrConflict) {
					t.Fatalf("err = %v, want ErrConflict", err)
				}
				afterRun := f.room(t)
				if afterRun.Version != beforeRun.Version || afterRun.Actor(holder.ID).HP != 1 {
					t.Fatalf("rejected command mutated run: version=%d/%d hp=%d", afterRun.Version, beforeRun.Version, afterRun.Actor(holder.ID).HP)
				}
				return
			}
			if err != nil {
				t.Fatalf("command failed: %v", err)
			}

			afterRun := f.room(t)
			revived := afterRun.Actor(holder.ID)
			if revived.HP != holder.Stats.MaxHP/2 || revived.Status != corebattle.StatusDofuu {
				t.Fatalf("holder not revived as expected: hp=%d status=%q", revived.HP, revived.Status)
			}
			if revived.HeldToolID == nil || *revived.HeldToolID != "" ||
				(revived.Gear != nil && revived.Gear.AccessoryID != "") ||
				slices.Contains(revived.ItemDefinitionIDs, "item-193") {
				t.Fatalf("amulet combat identity not cleared: held=%v gear=%+v items=%v", revived.HeldToolID, revived.Gear, revived.ItemDefinitionIDs)
			}

			inv, err := f.invs.FindByCharacterID(ctx, holder.ID)
			if err != nil {
				t.Fatal(err)
			}
			if len(inv.Items) != 0 {
				t.Fatalf("inventory still holds amulet: %+v", inv.Items)
			}

			replayed, err := f.svc.Command(ctx, cmd)
			if err != nil || !reflect.DeepEqual(replayed, receipt) {
				t.Fatalf("replay = %+v, err = %v; want %+v", replayed, err, receipt)
			}
			if got := f.room(t); got.Version != afterRun.Version || got.Actor(holder.ID).HP != revived.HP {
				t.Fatalf("replay mutated run state: version=%d/%d hp=%d/%d", got.Version, afterRun.Version, got.Actor(holder.ID).HP, revived.HP)
			}
		})
	}
}
