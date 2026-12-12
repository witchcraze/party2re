package runhost

import (
	"encoding/json"
	"errors"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/skill"
)

type queuedFloatRNG struct {
	t      *testing.T
	floats []float64
}

func (r *queuedFloatRNG) Intn(n int) int {
	if n <= 0 {
		return 0
	}
	return int(r.Float64() * float64(n))
}

func (r *queuedFloatRNG) IntN(n int) int { return r.Intn(n) }

func (r *queuedFloatRNG) Float64() float64 {
	r.t.Helper()
	if len(r.floats) == 0 {
		r.t.Fatal("unexpected extra RNG draw")
	}
	v := r.floats[0]
	r.floats = r.floats[1:]
	return v
}

func (r *queuedFloatRNG) done() {
	r.t.Helper()
	if len(r.floats) != 0 {
		r.t.Fatalf("unconsumed RNG draws: %v", r.floats)
	}
}

func venomRunPortsFixture(t *testing.T, enemyGear *corebattle.BattleGearStats) (corebattle.LifetimeState, corebattle.CallbackContext, skill.BattleDefinitions, *corebattle.RosterContext) {
	t.Helper()
	state := corebattle.LifetimeState{
		Actors: []corebattle.LifetimeActor{
			{
				Participant: corebattle.Participant{
					ID: "player", Name: "SnakeMaster", TeamID: "party",
					HP: 500, MaxHP: 500, MP: 200, MaxMP: 200,
					Attack: 100, Defense: 50, Agility: 50,
					BaseStats: corebattle.BattleBaseStats{Attack: 100, Defense: 50, Agility: 50},
					Gear:      &corebattle.BattleGearStats{},
				},
				Jobs:    corebattle.BattleJobs{JobID: "job-87", SP: 150},
				Hit:     95,
				Tension: 1,
			},
			{
				Participant: corebattle.Participant{
					ID: "snake", Name: "Snake", TeamID: "party",
					HP: 300, MaxHP: 300, MP: 100, MaxMP: 100,
					Attack: 100, Defense: 50, Agility: 50,
					BaseStats: corebattle.BattleBaseStats{Attack: 100, Defense: 50, Agility: 50},
					Gear:      &corebattle.BattleGearStats{},
				},
				RosterIdentity: "calling-87",
				Hit:            95,
				Tension:        1,
			},
			{
				Participant: corebattle.Participant{
					ID: "enemy", Name: "Slime", TeamID: "enemy",
					HP: 300, MaxHP: 300, MP: 50, MaxMP: 50,
					Attack: 50, Defense: 50, Agility: 50,
					BaseStats: corebattle.BattleBaseStats{Attack: 50, Defense: 50, Agility: 50},
					Gear:      enemyGear,
				},
				NPC:     true,
				Hit:     95,
				Tension: 1,
			},
		},
	}
	target := corebattle.TargetContext{
		ActorID:  "player",
		PartyIDs: []string{"player", "snake"},
		EnemyIDs: []string{"enemy"},
	}
	level := 20
	seals := corebattle.WeaponSealTable{}
	requester := corecharacter.Character{ID: "player", Level: level}
	ports := newRunPorts(target, &level, &seals, "", nil, false, &fixedRNG{value: .5})
	callbacks := ports.callbacks(RoomCombat{}, &state, &requester, nil)
	var defs skill.BattleDefinitions
	defs.RegisterCallingJobs(callbacks.Roster)
	frame := corebattle.CallbackContext{TargetContext: target, Damage: &callbacks.Roster.DamageContext}
	return state, frame, defs, callbacks.Roster
}

func TestRunPortsVenomAppliesStatusToOrdinaryEnemy(t *testing.T) {
	for _, tc := range []struct {
		name       string
		statusPick float64
		statusDraw float64
		wantStatus string
		wantKind   corebattle.NarrationKind
	}{
		{
			name:       "deadly poison hits under 75 percent",
			statusPick: 0.0,
			statusDraw: 0.50,
			wantStatus: corebattle.StatusDeadlyPoison,
			wantKind:   corebattle.NarrateStatus,
		},
		{
			name:       "paralyze hits under 75 percent",
			statusPick: 0.5,
			statusDraw: 0.74,
			wantStatus: corebattle.StatusParalyze,
			wantKind:   corebattle.NarrateStatus,
		},
		{
			name:       "status misses at 75 percent boundary",
			statusPick: 0.0,
			statusDraw: 0.75,
			wantStatus: "",
			wantKind:   corebattle.NarrateDodged,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state, frame, defs, _ := venomRunPortsFixture(t, &corebattle.BattleGearStats{})
			// Draws: breath damage variance (0.0), status choice (statusPick),
			// status probability draw (statusDraw), helper growth check (0.9 >= 1/5).
			rng := &queuedFloatRNG{t: t, floats: []float64{0.0, tc.statusPick, tc.statusDraw, 0.9}}
			err := state.ApplyInvocations(&frame, defs.Invocations, []corebattle.CallbackInvocation{{Kind: "entry", EntryID: "job-87-venom"}}, rng)
			if err != nil {
				t.Fatalf("job-87-venom failed: %v", err)
			}
			rng.done()

			enemy := findActor(state.Actors, "enemy")
			if enemy.HP >= enemy.MaxHP {
				t.Fatalf("expected breath damage to enemy, got HP %d/%d", enemy.HP, enemy.MaxHP)
			}
			if enemy.Status != tc.wantStatus {
				t.Fatalf("enemy status = %q, want %q", enemy.Status, tc.wantStatus)
			}
			narration := state.TakeNarration()
			if len(narration) == 0 || narration[len(narration)-1].Kind != tc.wantKind {
				t.Fatalf("last narration = %+v, want kind %q", narration, tc.wantKind)
			}
		})
	}
}

func TestRunPortsVenomStatusRejectionPrecedesAllDamage(t *testing.T) {
	// Nil Gear causes ValidateStatus to reject the ordinary enemy with ErrUnsupportedEffect.
	state, frame, defs, roster := venomRunPortsFixture(t, nil)
	before, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}

	rng := &queuedFloatRNG{t: t}
	err = state.ApplyInvocations(&frame, defs.Invocations, []corebattle.CallbackInvocation{{Kind: "entry", EntryID: "job-87-venom"}}, rng)
	if !errors.Is(err, corebattle.ErrUnsupportedEffect) {
		t.Fatalf("expected ErrUnsupportedEffect, got %v", err)
	}
	rng.done()

	after, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) || roster.DamageCalls != 0 {
		t.Fatalf("rejected venom mutated state or dealt damage: damageCalls=%d", roster.DamageCalls)
	}
}
