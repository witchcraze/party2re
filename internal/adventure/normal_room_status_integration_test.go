package adventure_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/adventure"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/runhost"
)

func TestNormalRoomActionIncapacitation(t *testing.T) {
	for _, action := range []string{"advance", "chest"} {
		for _, tc := range []struct {
			name               string
			status, wantStatus corebattle.StatusEffect
			draws              []float64
			hp, wantHP         int
			item               string
			blocked            bool
		}{
			{"action seal", corebattle.StatusDofuu, "", nil, 100, 100, "", true},
			{"paralysis remains", corebattle.StatusParalyze, corebattle.StatusParalyze, []float64{0.5}, 100, 100, "", true},
			{"paralysis cure skips action", corebattle.StatusParalyze, "", []float64{0.25}, 100, 100, "", true},
			{"sleep remains", corebattle.StatusSleep, corebattle.StatusSleep, []float64{0.5}, 100, 100, "", true},
			{"sleep cure skips action", corebattle.StatusSleep, "", []float64{0.25}, 100, 100, "", true},
			{"curse remains", corebattle.StatusKinju, corebattle.StatusKinju, []float64{0.25}, 100, 100, "", false},
			{"curse damage", corebattle.StatusKinju, "", []float64{0.2}, 100, 90, "", true},
			{"curse defeat", corebattle.StatusKinju, "", []float64{0.2}, 10, 0, "", true},
			{"binding remains", corebattle.StatusSabaku, corebattle.StatusSabaku, []float64{0.2, 0.5}, 100, 100, "", true},
			{"binding cure skips action", corebattle.StatusSabaku, "", []float64{0.2, 0.4}, 100, 100, "", true},
			{"binding misses", corebattle.StatusSabaku, corebattle.StatusSabaku, []float64{0.25}, 100, 100, "", false},
			{"accessory bypass", corebattle.StatusDofuu, corebattle.StatusDofuu, nil, 100, 100, "item-204", false},
			{"accessory bypass draws for curse", corebattle.StatusKinju, corebattle.StatusKinju, []float64{0.2}, 100, 100, "item-204", false},
			{"accessory cure before status", corebattle.StatusDofuu, "", []float64{0.2}, 100, 100, "item-246", false},
			{"confusion cure allows action", corebattle.StatusConfusion, "", []float64{0.19}, 100, 100, "", false},
			{"confusion remains", corebattle.StatusConfusion, corebattle.StatusConfusion, []float64{0.2}, 100, 100, "", false},
		} {
			t.Run(action+"/"+tc.name, func(t *testing.T) {
				f := newNormalFixture(t, 1)
				runID := f.enter(t, "normal").Command.RunID
				actor := f.actors[0].ID
				target := ""
				f.stage(t, runID, func(r *adventure.NormalRun) {
					a := r.Actor(actor)
					a.HP, a.MaxHP, a.Status, a.Temporary = tc.hp, 100, tc.status, corebattle.TemporaryDefense
					if tc.item != "" {
						a.SetHeldTool(tc.item)
					}
					if action == "chest" {
						target = "box"
						r.Round = adventure.TreasureRoomFloor
						r.Boxes = []runhost.TreasureBox{{ID: target, Name: "Box"}}
					}
					if action == "advance" && !tc.blocked {
						r.Battle.Fields.Default = "burn"
					}
				})
				before := readStockRoom(t, f, runID)
				rng := &scriptRNG{draws: append([]float64{.5}, tc.draws...)}
				f.cfg.RNG = rng
				f.restart(t)
				receipt := f.send(t, runID, 0, action, target)
				after := readStockRoom(t, f, runID)
				a := after.Actor(actor)
				if !after.LastActions[actor].Equal(f.clock.Now()) || !after.LastActivity.Equal(f.clock.Now()) || receipt.Version != before.Version+1 || after.Version != receipt.Version {
					t.Fatalf("action timing or receipt version: %v %+v", after.LastActions, receipt)
				}
				if tc.blocked {
					if after.Round != before.Round || !reflect.DeepEqual(after.Boxes, before.Boxes) || receipt.Box != nil || receipt.Recipient != before.Recipients[actor] || receipt.BlockedByStatus != string(tc.status) {
						t.Fatalf("blocked command dispatched: round %d, boxes %+v, receipt %+v", after.Round, after.Boxes, receipt)
					}
					if tc.wantHP > 0 && a.Temporary != corebattle.TemporaryDefense {
						t.Fatalf("blocked action cleared defense: %s", a.Temporary)
					}
				} else if (action == "advance" && after.Round != before.Round+1) || (action == "chest" && (receipt.Box == nil || receipt.Box.OpenedBy != actor)) {
					t.Fatalf("allowed command did not dispatch: round %d, receipt %+v", after.Round, receipt)
				} else if receipt.BlockedByStatus != "" {
					t.Fatalf("allowed command reported a block: %+v", receipt)
				}
				if (tc.blocked || action == "chest") && (a.HP != tc.wantHP || a.Status != tc.wantStatus) {
					t.Fatalf("actor HP/status = %d/%q, want %d/%q", a.HP, a.Status, tc.wantHP, tc.wantStatus)
				}
				if !tc.blocked && a.Temporary != "" {
					t.Fatalf("normal action left defense: %s", a.Temporary)
				}
				if !tc.blocked && action == "advance" {
					if len(after.Enemies) == 0 {
						t.Fatal("advance created no encounter")
					}
					if a.HP != tc.wantHP || after.Battle.Fields.Default != "burn" {
						t.Fatalf("advance exercised the default field: HP %d, field %q", a.HP, after.Battle.Fields.Default)
					}
					for _, id := range after.Enemies {
						if !after.LastActions[id].IsZero() {
							t.Fatalf("new encounter answered the advance: %v", after.LastActions)
						}
					}
				}
				if len(rng.draws) != 0 {
					t.Fatalf("unconsumed status draws: %v", rng.draws)
				}
				if tc.blocked {
					f.restart(t)
					draws := rng.calls.Load()
					if replay := replayReceipt(t, f, receipt.Command); !reflect.DeepEqual(replay, receipt) {
						t.Fatalf("replay differs: %+v != %+v", replay, receipt)
					}
					if rng.calls.Load() != draws {
						t.Fatal("receipt replay consumed RNG")
					}
					next := receipt.Command
					next.ID, next.Version = "cooldown", receipt.Version
					if _, err := f.svc.Command(t.Context(), next); !errors.Is(err, runhost.ErrCooldown) {
						t.Fatalf("next command error = %v, want cooldown", err)
					}
				}
			})
		}
	}
}

func TestNormalRoomExitIncapacitation(t *testing.T) {
	for _, hp := range []int{0, 100} {
		name := "living"
		if hp == 0 {
			name = "fallen"
		}
		t.Run(name, func(t *testing.T) {
			f := newNormalFixture(t, 1)
			runID := f.enter(t, "normal").Command.RunID
			actor := f.actors[0].ID
			f.stage(t, runID, func(r *adventure.NormalRun) {
				a := r.Actor(actor)
				a.HP, a.Status = hp, corebattle.StatusDofuu
			})
			receipt := f.send(t, runID, 0, "exit", "")
			if hp == 0 {
				if receipt.Disposition != "exit" || receipt.BlockedByStatus != "" {
					t.Fatalf("fallen actor could not exit: %+v", receipt)
				}
				return
			}
			r := readStockRoom(t, f, runID)
			if receipt.Disposition != "" || receipt.BlockedByStatus != corebattle.StatusDofuu || r.Actor(actor) == nil || r.Actor(actor).Status != "" || !r.LastActions[actor].Equal(f.clock.Now()) {
				t.Fatalf("living actor exited or did not take a turn: %+v", receipt)
			}
			if receipt := f.send(t, runID, 0, "exit", ""); receipt.Disposition != "exit" {
				t.Fatalf("recovered actor could not exit: %+v", receipt)
			}
		})
	}
}

func TestBlockedAdvanceRunsTailAndReplaysOnce(t *testing.T) {
	f, c, cmd, _ := stockRun(t, 1, 0, false)
	rng := &scriptRNG{draws: []float64{.5, .5}}
	f.cfg.RNG = rng
	f.restart(t)
	cmd.Action = "advance"
	before := editStockRoom(t, f, &cmd, func(r *adventure.NormalRun) {
		a := r.Actor(c.ID)
		a.Status, a.Temporary = corebattle.StatusDofuu, corebattle.TemporaryDefense
		a.SetHeldTool("item-164")
		p := r.Recipients[c.ID]
		p.Pending = runhost.Earnings{EXP: 40, Gold: 5}
		r.Recipients[c.ID] = p
	})
	f.clock.add(3 * time.Second)
	receipt := replayReceipt(t, f, cmd)
	after := readStockRoom(t, f, cmd.RunID)
	a := after.Actor(c.ID)
	got, err := f.chars.FindByID(t.Context(), c.ID)
	if err != nil || a.Status != "" || a.Temporary != "" || a.Tension != 1 || before.Round != after.Round ||
		receipt.BlockedByStatus != corebattle.StatusDofuu || got.Level != 2 || got.Experience != 40 || got.Money != c.Money+5 {
		t.Fatalf("blocked advance: actor=%+v character=%+v receipt=%+v err=%v", a, got, receipt, err)
	}
	if !after.LastActions[c.ID].Equal(f.clock.Now()) || receipt.Recipient.Pending != (runhost.Earnings{}) {
		t.Fatalf("blocked advance did not renew time or release stock: %+v", receipt)
	}
	draws := rng.calls.Load()
	f.restart(t)
	if replay := replayReceipt(t, f, cmd); !reflect.DeepEqual(replay, receipt) || rng.calls.Load() != draws {
		t.Fatalf("replay changed receipt or used RNG: %+v", replay)
	}
	if reloaded := readStockRoom(t, f, cmd.RunID); !reflect.DeepEqual(reloaded, after) {
		t.Fatalf("receipt replay changed room: %+v", reloaded)
	}
}

func TestBlockedExitRespondsFromCurrentEncounter(t *testing.T) {
	f := combatFixture(t, 1)
	withAssetSession(t, f)
	f.restart(t)
	cmd := combatRoom(t, f, f.actors[0], func(r *adventure.NormalRun) {
		a := r.Actor(f.actors[0].ID)
		a.Status, a.Temporary = corebattle.StatusDofuu, corebattle.TemporaryDefense
		a.SetHeldTool("item-164")
	}, runEnemy("first", 900), runEnemy("second", 900))
	receipt := replayReceipt(t, f, combatCommand(cmd, "blocked-exit", "exit", "", ""))
	after := readStockRoom(t, f, cmd.RunID)
	if receipt.Disposition != "" || receipt.BlockedByStatus != corebattle.StatusDofuu ||
		after.Actor(cmd.ActorID).Temporary != "" || !after.LastActions["first"].Equal(f.clock.Now()) ||
		!after.LastActions["second"].IsZero() || !reflect.DeepEqual(after.Enemies, []string{"second", "first"}) {
		t.Fatalf("blocked exit did not apply a single response: receipt=%+v times=%v enemies=%v", receipt, after.LastActions, after.Enemies)
	}
}

func TestChestRunsFieldTailWithoutNPCResponse(t *testing.T) {
	f := combatFixture(t, 1)
	c := f.actors[0]
	cmd := combatRoom(t, f, c, func(r *adventure.NormalRun) {
		r.Round = adventure.TreasureRoomFloor
		r.Boxes = []runhost.TreasureBox{{ID: "box", Name: "Box"}}
		r.Battle.Fields.Temporary, r.Battle.Fields.Turns = "burn", 2
	}, runEnemy("ready", 900))
	before := readStockRoom(t, f, cmd.RunID)
	bad := combatCommand(cmd, "bad-chest", "chest", "missing", "")
	if _, err := f.svc.Command(t.Context(), bad); !errors.Is(err, runhost.ErrNoUnopenedTreasure) {
		t.Fatalf("bad chest: %v", err)
	}
	assertStockUnchanged(t, f, bad, c, before)
	receipt := replayReceipt(t, f, combatCommand(cmd, "chest", "chest", "box", ""))
	after := readStockRoom(t, f, cmd.RunID)
	if receipt.Box == nil || receipt.Box.OpenedBy != cmd.ActorID || after.Battle.Fields.Turns != 1 ||
		after.Actor(cmd.ActorID).HP != before.Actor(cmd.ActorID).HP || !after.LastActions["ready"].IsZero() {
		t.Fatalf("chest field/response: receipt=%+v field=%+v HP=%d times=%v",
			receipt, after.Battle.Fields, after.Actor(cmd.ActorID).HP, after.LastActions)
	}
}
