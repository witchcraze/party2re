package adventure_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/witchcraze/party2re/internal/adventure"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/runhost"
)

func TestNormalRoomActionIncapacitation(t *testing.T) {
	for _, action := range []string{"advance", "chest"} {
		for _, tc := range []struct {
			name, status, wantStatus string
			draws                    []float64
			hp, wantHP               int
			item                     string
			blocked                  bool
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
				})
				before := readStockRoom(t, f, runID)
				rng := &scriptRNG{draws: tc.draws}
				f.cfg.RNG = rng
				f.restart(t)
				receipt := f.send(t, runID, 0, action, target)
				after := readStockRoom(t, f, runID)
				a := after.Actor(actor)
				if !after.LastActions[actor].Equal(f.clock.Now()) || !after.LastActivity.Equal(f.clock.Now()) || receipt.Version != before.Version+1 || after.Version != receipt.Version {
					t.Fatalf("action timing or receipt version: %v %+v", after.LastActions, receipt)
				}
				if tc.blocked {
					if after.Round != before.Round || !reflect.DeepEqual(after.Boxes, before.Boxes) || receipt.Box != nil || receipt.Recipient != before.Recipients[actor] || receipt.BlockedByStatus != tc.status {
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
