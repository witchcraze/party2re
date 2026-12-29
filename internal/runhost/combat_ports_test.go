package runhost

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/core/random"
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
	callbacks := ports.callbacks(RoomCombat{}, &state, &requester, nil, &ports.damage)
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
		wantStatus corebattle.StatusEffect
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
	// Nil Gear causes ApplyDamage to reject the ordinary enemy with ErrInternal.
	state, frame, defs, roster := venomRunPortsFixture(t, nil)
	before, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}

	rng := &queuedFloatRNG{t: t}
	err = state.ApplyInvocations(&frame, defs.Invocations, []corebattle.CallbackInvocation{{Kind: "entry", EntryID: "job-87-venom"}}, rng)
	if !errors.Is(err, corebattle.ErrInternal) {
		t.Fatalf("expected ErrInternal, got %v", err)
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

type cursorCombatRoom struct {
	Room[testRun]
	combat RoomCombat
}

func (cursorCombatRoom) Conditional(*testRun) bool { return true }

func (r cursorCombatRoom) Choices(*testRun, string) []Choice { return nil }
func (r cursorCombatRoom) Responds(*testRun) bool            { return true }
func (r cursorCombatRoom) Combat(context.Context, *testRun, string, *corebattle.EquipmentResetContext, bool) (RoomCombat, error) {
	return r.combat, nil
}

// unadorned has no blessing and wears nothing.
type unadorned struct{}

func (unadorned) GetActiveBlessing(context.Context, string) (battle.Blessing, error) {
	return battle.BlessingNone, nil
}

func (unadorned) GetActiveAppearance(context.Context, string) (string, error) { return "", nil }

type cursorJobProvider struct{}

func (cursorJobProvider) FindByID(id string) (job.Definition, error) {
	return job.Definition{ID: id, Name: "戦士"}, nil
}

func (cursorJobProvider) FindAll() []job.Definition { return nil }

func TestRunHostCarriesRequestCursorToNPCResponse(t *testing.T) {
	for _, tc := range []struct {
		name      string
		accessory string
		wantGuard bool
	}{
		{name: "item159_holder_defeated_by_counter_gets_guard", accessory: "item-159", wantGuard: true},
		{name: "no_cursor_setter_guards_no_member", accessory: "", wantGuard: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC)
			var items []string
			if tc.accessory != "" {
				items = []string{tc.accessory}
			}
			run := &testRun{State: State{
				ID:        "run-cursor",
				Kind:      "normal",
				Round:     1,
				Admission: Admission{Name: "冒険", Speed: 10},
				LeaderID:  "player",
				Roster:    []string{"player", "ally"},
				Enemies:   []string{"boss"},
				LastActions: map[string]time.Time{
					"player": now.Add(-20 * time.Second),
					"ally":   now.Add(-20 * time.Second),
					"boss":   now.Add(-20 * time.Second),
				},
				Recipients: map[string]Recipient{
					"player": {PlayerID: "owner"},
					"ally":   {PlayerID: "owner-2"},
				},
				Battle: corebattle.LifetimeState{
					Actors: []corebattle.LifetimeActor{
						{
							Participant: corebattle.Participant{
								ID: "player", Name: "Alice", TeamID: "party",
								HP: 1, MaxHP: 100, Attack: 100, Defense: 10, Agility: 50,
								Gear:              &corebattle.BattleGearStats{AccessoryID: tc.accessory},
								ItemDefinitionIDs: items,
							},
							Jobs: corebattle.BattleJobs{JobID: "job-1"},
							Hit:  95, Tension: 1,
						},
						{
							Participant: corebattle.Participant{
								ID: "ally", Name: "Bob", TeamID: "party",
								HP: 100, MaxHP: 100, Attack: 50, Defense: 50, Agility: 50,
								Gear: &corebattle.BattleGearStats{},
							},
							Jobs: corebattle.BattleJobs{JobID: "job-1"},
							Hit:  95, Tension: 1,
						},
						{
							Participant: corebattle.Participant{
								ID: "boss", Name: "XS-0", TeamID: "enemy",
								HP: 500, MaxHP: 1000, MP: 200, MaxMP: 200, Attack: 200, Defense: 50, Agility: 50,
								Gear: &corebattle.BattleGearStats{},
							},
							Jobs: corebattle.BattleJobs{JobID: "job-503"},
							NPC:  true, Hit: 95, Tension: 1,
							Temporary: corebattle.TemporaryReflectAttack,
						},
					},
				},
			}}
			summon := corebattle.LifetimeActor{
				Participant: corebattle.Participant{
					ID: "drone", Name: "ドローン", TeamID: "enemy",
					HP: 100, MaxHP: 100, Attack: 40, Defense: 20, Agility: 20,
					Gear: &corebattle.BattleGearStats{},
				},
				NPC: true, EncounterIdentity: "drone-1", Hit: 95, Tension: 1,
			}
			room := cursorCombatRoom{combat: RoomCombat{
				NPCSkills: []corebattle.CallbackBinding{{CallbackEntry: corebattle.CallbackEntry{ID: "npc-job-503-position-6"}, Invocation: corebattle.CallbackInvocation{Kind: "entry", EntryID: "npc-job-503-position-6"}}},
				Summons: func() Summons {
					return Summons{
						EnemyTeamID: "enemy",
						EnemyPool:   []corebattle.LifetimeActor{summon},
					}
				},
			}}
			svc := &Service[testRun, *testRun]{cfg: Config[testRun]{ObserveRoom: ObserveNothing[testRun],
				Common: Common{
					Jobs: cursorJobProvider{}, Blessings: unadorned{}, Appearances: unadorned{},
					Clock: fixedClock{now: now},
					RNG:   &fixedRNG{value: 0.5},
				},
				Kind:       "normal",
				Room:       room,
				CombatRoom: room,
			}}
			requester := &corecharacter.Character{ID: "player", PlayerID: "owner", Name: "Alice", JobID: "job-1", Level: 20, Stats: corecharacter.Stats{MaxHP: 100}}
			cmd := Command{RunID: run.ID, PlayerID: "owner", ActorID: "player", Action: "attack", TargetID: "boss"}

			fx, err := svc.execute(context.Background(), run, cmd, requester, &corebattle.JobAssets{RequesterID: cmd.ActorID})
			if err != nil {
				t.Fatalf("execute failed: %v", err)
			}
			if fx.Responder != "XS-0" {
				t.Fatalf("expected boss NPC response, got responder=%q", fx.Responder)
			}
			player := run.Actor("player")
			if player.HP != 0 {
				t.Fatalf("expected player to fall to counter, got HP=%d", player.HP)
			}
			if tc.wantGuard {
				if player.Temporary != corebattle.TemporaryOneHitDefense {
					t.Fatalf("expected fallen item-159 holder to receive one-hit defense, got Temporary=%q", player.Temporary)
				}
			} else {
				for _, a := range run.Battle.Actors {
					if a.Temporary == corebattle.TemporaryOneHitDefense {
						t.Fatalf("expected no member to receive one-hit defense without cursor, but %s got it", a.ID)
					}
				}
			}
		})
	}
}

func effectDamageRunPortsFixture(t *testing.T, jobID string, items []string) (*corebattle.LifetimeState, corebattle.CallbackContext, skill.BattleDefinitions, skill.PlayerCallbackContexts, *corebattle.DamageContext) {
	t.Helper()
	state := &corebattle.LifetimeState{
		Actors: []corebattle.LifetimeActor{
			{
				Participant: corebattle.Participant{
					ID: "player", Name: "Machinist", TeamID: "party",
					HP: 500, MaxHP: 500, MP: 200, MaxMP: 200,
					Attack: 120, Defense: 50, Agility: 80,
					BaseStats:         corebattle.BattleBaseStats{Attack: 120, Defense: 50, Agility: 80},
					Gear:              &corebattle.BattleGearStats{},
					ItemDefinitionIDs: items,
				},
				Jobs:    corebattle.BattleJobs{JobID: jobID, SP: 150},
				Hit:     100,
				Tension: 1,
			},
			{
				Participant: corebattle.Participant{
					ID: "enemy", Name: "Golem", TeamID: "enemy",
					HP: 1000, MaxHP: 1000, MP: 50, MaxMP: 50,
					Attack: 50, Defense: 50, Agility: 50,
					BaseStats: corebattle.BattleBaseStats{Attack: 50, Defense: 50, Agility: 50},
					Gear:      &corebattle.BattleGearStats{},
				},
				NPC:     true,
				Hit:     95,
				Tension: 1,
			},
		},
	}
	target := corebattle.TargetContext{
		ActorID:  "player",
		PartyIDs: []string{"player"},
		EnemyIDs: []string{"enemy"},
	}
	level := 20
	seals := corebattle.WeaponSealTable{}
	requester := corecharacter.Character{ID: "player", Level: level, Gender: "m"}
	ports := newRunPorts(target, &level, &seals, "", nil, false, &fixedRNG{value: .5})
	ports.damage.Defeat = ports.defeat
	callbacks := ports.callbacks(RoomCombat{}, state, &requester, nil, &ports.damage)
	ports.damage.GuaranteedHit = true
	var defs skill.BattleDefinitions
	defs.RegisterPlayerCallbacks(callbacks, len(target.PartyIDs))
	defs.RegisterGemCallbacks(callbacks, &ports.damage)
	frame := corebattle.CallbackContext{
		TargetContext: target,
		Arguments:     []string{"enemy"},
		Damage:        &ports.damage,
		Status:        ports.status,
		Defeat:        ports.defeat,
	}
	return state, frame, defs, callbacks, &ports.damage
}

func TestRunPortsJob300DamageSkills(t *testing.T) {
	t.Run("job-300-strike deals damage, preserves counters and restores temporary", func(t *testing.T) {
		state, frame, defs, callbacks, damage := effectDamageRunPortsFixture(t, "job-300", nil)
		findActor(state.Actors, "enemy").Temporary = corebattle.TemporaryStrongDefense
		rng := &queuedFloatRNG{t: t, floats: []float64{0.0}}

		err := state.ApplyInvocations(&frame, defs.Invocations, []corebattle.CallbackInvocation{{Kind: "entry", EntryID: "job-300-strike"}}, rng)
		if err != nil {
			t.Fatalf("job-300-strike failed: %v", err)
		}
		rng.done()

		enemy := findActor(state.Actors, "enemy")
		if enemy.HP >= enemy.MaxHP {
			t.Fatalf("expected job-300-strike damage to enemy, got HP %d/%d", enemy.HP, enemy.MaxHP)
		}
		if enemy.Temporary != corebattle.TemporaryStrongDefense {
			t.Fatalf("enemy temporary = %q, want %q", enemy.Temporary, corebattle.TemporaryStrongDefense)
		}
		if callbacks.Transformations.DamageCalls != 1 || damage.DamageCalls != 1 {
			t.Fatalf("DamageCalls = transform:%d frame:%d, want 1/1", callbacks.Transformations.DamageCalls, damage.DamageCalls)
		}
	})

	t.Run("job-300-burst deals multi-hit breath damage, preserves counters and reverts form", func(t *testing.T) {
		state, frame, defs, callbacks, damage := effectDamageRunPortsFixture(t, "job-300", nil)
		// Draws: hit count (0.0 -> 2 hits), hit 1 variance, hit 2 target pick, hit 2 variance.
		rng := &queuedFloatRNG{t: t, floats: []float64{0.0, 0.0, 0.0, 0.0}}

		err := state.ApplyInvocations(&frame, defs.Invocations, []corebattle.CallbackInvocation{{Kind: "entry", EntryID: "job-300-burst"}}, rng)
		if err != nil {
			t.Fatalf("job-300-burst failed: %v", err)
		}
		rng.done()

		player := findActor(state.Actors, "player")
		enemy := findActor(state.Actors, "enemy")
		if enemy.HP >= enemy.MaxHP {
			t.Fatalf("expected job-300-burst damage to enemy, got HP %d/%d", enemy.HP, enemy.MaxHP)
		}
		if player.Status != corebattle.StatusDofuu || player.Jobs.JobID != "job-82" {
			t.Fatalf("player status=%q job=%q, want %q/%q", player.Status, player.Jobs.JobID, corebattle.StatusDofuu, "job-82")
		}
		if callbacks.Transformations.DamageCalls != 2 || damage.DamageCalls != 2 {
			t.Fatalf("DamageCalls = transform:%d frame:%d, want 2/2", callbacks.Transformations.DamageCalls, damage.DamageCalls)
		}
	})
}

func TestRunPortsStatAgilityItem201Damage(t *testing.T) {
	for _, tc := range []struct {
		name      string
		jobID     string
		entryID   string
		arguments []string
		draws     []float64
		wantCalls int
	}{
		{
			name:      "job-79-speed via Transformations",
			jobID:     "job-79",
			entryID:   "job-79-speed",
			draws:     []float64{0.0, 0.0},
			wantCalls: 1,
		},
		{
			name:    "job-300-tune via Transformations",
			jobID:   "job-300",
			entryID: "job-300-tune",
			// 2 loops: stat pick (0.0 -> StatAgility), item-201 enemy pick, item-201 damage variance.
			draws:     []float64{0.0, 0.0, 0.0, 0.0, 0.0, 0.0},
			wantCalls: 2,
		},
		{
			name:      "job-29-entry-1 via TimeMixedMagic",
			jobID:     "job-29",
			entryID:   "job-29-entry-1",
			arguments: []string{"player"},
			// item-201 enemy pick, item-201 damage variance.
			draws:     []float64{0.0, 0.0},
			wantCalls: 1,
		},
		{
			name:      "gem_buff_spd_1 via RecoveryStatGems",
			jobID:     "job-1",
			entryID:   "gem_buff_spd_1",
			arguments: []string{"player"},
			// item-201 enemy pick, item-201 damage variance.
			draws:     []float64{0.0, 0.0},
			wantCalls: 1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state, frame, defs, _, damage := effectDamageRunPortsFixture(t, tc.jobID, []string{"item-201"})
			frame.Arguments = tc.arguments
			rng := &queuedFloatRNG{t: t, floats: tc.draws}

			err := state.ApplyInvocations(&frame, defs.Invocations, []corebattle.CallbackInvocation{{Kind: "entry", EntryID: tc.entryID}}, rng)
			if err != nil {
				t.Fatalf("%s failed: %v", tc.entryID, err)
			}
			rng.done()

			player := findActor(state.Actors, "player")
			enemy := findActor(state.Actors, "enemy")
			if player.Agility <= player.BaseStats.Agility {
				t.Fatalf("expected agility buff on player, got %d (base %d)", player.Agility, player.BaseStats.Agility)
			}
			if enemy.HP >= enemy.MaxHP {
				t.Fatalf("expected item-201 extra damage to enemy, got HP %d/%d", enemy.HP, enemy.MaxHP)
			}
			if damage.DamageCalls != tc.wantCalls {
				t.Fatalf("frame DamageCalls = %d, want %d", damage.DamageCalls, tc.wantCalls)
			}
		})
	}
}

func TestRunPortsCustomSkillContinuesAfterItem201Strike(t *testing.T) {
	state, frame, defs, _, damage := effectDamageRunPortsFixture(t, "job-1", []string{"item-201"})
	player := findActor(state.Actors, "player")
	player.CMP = 200
	player.Custom = &corebattle.CustomLoadout{Name: "custom", Gems: [3]string{"gem_buff_spd_1", "gem_guard_1", "gem_buff_spd_1"}, Cost: 30}
	frame.Arguments = []string{"player"}
	// Each raise adds one item-201 enemy pick and damage variance.
	rng := &queuedFloatRNG{t: t, floats: []float64{0, 0, 0, 0}}
	if err := defs.ApplyPlayerCustomAction(state, &frame, nil, rng); err != nil {
		t.Fatal(err)
	}
	rng.done()
	player = findActor(state.Actors, "player")
	if player.Temporary != corebattle.TemporaryDefense || player.CMP != 170 || frame.Damage.DamageCalls != 2 || findActor(state.Actors, "enemy").HP >= 1000 {
		t.Fatalf("player %+v, damage calls %d/%d", player, frame.Damage.DamageCalls, damage.DamageCalls)
	}
}

func TestRunPortsItem201PreservesLatestCursor(t *testing.T) {
	state, frame, defs, cb, damage := effectDamageRunPortsFixture(t, "job-29", []string{"item-201"})
	frame.Arguments = []string{"player"}
	before := corebattle.TargetCursor{Source: "item159", ActorID: "player"}
	damage.Cursor, frame.Defeat.Cursor = before, before
	var fx Effects
	frame.Defeat.Rewards = defeatRewards(&State{Round: 1}, RoomCombat{}, corecharacter.Character{ID: "player", Level: 20}, battle.BlessingNone, false, &fixedRNG{value: .5}, &fx)
	enemy := &state.Actors[1]
	enemy.HP = 1
	enemy.Gear.AccessoryID = "item-159"
	enemy.ItemDefinitionIDs = []string{"item-159"}
	ops := []corebattle.CallbackInvocation{{Kind: "entry", EntryID: "job-29-entry-1"}, {Kind: "entry", EntryID: "reject"}}
	defs.Invocations.Entries["reject"] = corebattle.CallbackDefinition{
		Validate: func(*corebattle.LifetimeState, *corebattle.CallbackContext) error { return nil },
		Execute: func(*corebattle.LifetimeState, *corebattle.CallbackContext, random.Generator) error {
			return corebattle.ErrInternal
		},
	}
	if err := state.ApplyInvocations(&frame, defs.Invocations, ops, &fixedRNG{}); !errors.Is(err, corebattle.ErrInternal) {
		t.Fatalf("later slot rejection = %v", err)
	}
	if damage.Cursor != before || frame.Defeat.Cursor != before || cb.TimeMixedMagic.Cursor != (corebattle.TargetCursor{}) || state.Actors[1].HP != 1 {
		t.Fatal("rejected action leaked damage or cursor state")
	}
	if err := state.ApplyInvocations(&frame, defs.Invocations, ops[:1], &fixedRNG{}); err != nil {
		t.Fatal(err)
	}
	want := corebattle.TargetCursor{Source: "item159", ActorID: "enemy"}
	if damage.Cursor != want || frame.Defeat.Cursor != want {
		t.Fatalf("damage cursor=%+v defeat cursor=%+v, want %+v", damage.Cursor, frame.Defeat.Cursor, want)
	}
}

func TestRunPortsJob300StrikeRunFactsDefeatAndDarkness(t *testing.T) {
	state, frame, defs, callbacks, _ := effectDamageRunPortsFixture(t, "job-300", nil)
	state.Fields.Default = "darkness"
	findActor(state.Actors, "enemy").HP = 10
	var fx Effects
	frame.Defeat.Rewards = defeatRewards(&State{Round: 1}, RoomCombat{}, corecharacter.Character{ID: "player", Level: 20}, battle.BlessingNone, false, &fixedRNG{value: .5}, &fx)
	// Fixture sets GuaranteedHit = true only after callbacks(); with Hit = 0, a frozen false value would miss or draw a hit check.
	findActor(state.Actors, "player").Hit = 0
	rng := &queuedFloatRNG{t: t, floats: []float64{0.0}}

	facts, err := runFacts(frame, func(work *corebattle.CallbackContext) error {
		return state.ApplyInvocations(work, defs.Invocations, []corebattle.CallbackInvocation{{Kind: "entry", EntryID: "job-300-strike"}}, rng)
	})
	if err != nil {
		t.Fatalf("job-300-strike through runFacts failed: %v", err)
	}
	rng.done()

	enemy := findActor(state.Actors, "enemy")
	if enemy.HP != 0 || len(fx.Defeats) != 1 {
		t.Fatalf("expected lethal job-300-strike to defeat enemy, got HP=%d defeats=%d", enemy.HP, len(fx.Defeats))
	}
	if callbacks.Transformations.DamageCalls != 1 || facts.DamageCalls != 1 {
		t.Fatalf("DamageCalls = transform:%d facts:%d, want 1/1", callbacks.Transformations.DamageCalls, facts.DamageCalls)
	}
	if facts.End.DarknessDebit == nil || *facts.End.DarknessDebit <= 0 {
		t.Fatalf("expected positive DarknessDebit in facts.End, got %+v", facts.End.DarknessDebit)
	}
	if frame.Damage.End.DarknessDebit != nil {
		t.Fatalf("expected runFacts to restore frame.Damage.End, got %+v", frame.Damage.End.DarknessDebit)
	}
}

func TestRunPortsJobAssetsItem201ThroughBindRoomPorts(t *testing.T) {
	state := corebattle.LifetimeState{
		Actors: []corebattle.LifetimeActor{
			{
				Participant: corebattle.Participant{
					ID: "player", Name: "Thief", TeamID: "party",
					HP: 500, MaxHP: 500, MP: 200, MaxMP: 200,
					Attack: 100, Defense: 50, Agility: 80,
					BaseStats:         corebattle.BattleBaseStats{Attack: 100, Defense: 50, Agility: 80},
					Gear:              &corebattle.BattleGearStats{},
					ItemDefinitionIDs: []string{"item-201"},
				},
				HeldToolID: new("item-201"),
				Jobs:       corebattle.BattleJobs{JobID: "job-78", SP: 150},
				Hit:        100,
				Tension:    1,
			},
			{
				Participant: corebattle.Participant{
					ID: "enemy", Name: "Golem", TeamID: "enemy",
					HP: 1000, MaxHP: 1000, MP: 50, MaxMP: 50,
					Attack: 50, Defense: 50, Agility: 50,
					BaseStats: corebattle.BattleBaseStats{Attack: 50, Defense: 50, Agility: 50},
					Gear:      &corebattle.BattleGearStats{},
				},
				NPC:     true,
				Hit:     95,
				Tension: 1,
			},
		},
	}
	target := corebattle.TargetContext{
		ActorID:  "player",
		PartyIDs: []string{"player"},
		EnemyIDs: []string{"enemy"},
	}
	level := 20
	seals := corebattle.WeaponSealTable{}
	requester := corecharacter.Character{ID: "player", Level: level, Gender: "m"}
	ports := newRunPorts(target, &level, &seals, "", nil, false, &fixedRNG{value: .5})
	ports.damage.Defeat = ports.defeat
	ports.damage.GuaranteedHit = true
	callbacks := ports.callbacks(RoomCombat{}, &state, &requester, nil, &ports.damage)
	reset := ports.defeat.EquipmentResetContext
	assets := &corebattle.JobAssets{RequesterID: "player", HeldToolID: new("item-201")}
	runState := &State{Round: 1}
	bindRoomPorts(runState, RoomCombat{}, &state, target, &reset, &callbacks, &ports, assets)

	var defs skill.BattleDefinitions
	defs.RegisterPlayerCallbacks(callbacks, len(target.PartyIDs))
	defs.RegisterGemCallbacks(callbacks, &ports.damage)
	frame := corebattle.CallbackContext{
		TargetContext: target,
		Arguments:     []string{"enemy"},
		Damage:        &ports.damage,
		Status:        ports.status,
		Defeat:        ports.defeat,
		Assets:        assets,
	}

	// Draws: job-78-entry-5 hit variance, item-201 enemy pick, item-201 damage variance.
	rng := &queuedFloatRNG{t: t, floats: []float64{0.0, 0.0, 0.0}}
	facts, err := runFacts(frame, func(work *corebattle.CallbackContext) error {
		return state.ApplyInvocations(work, defs.Invocations, []corebattle.CallbackInvocation{{Kind: "entry", EntryID: "job-78-entry-5"}}, rng)
	})
	if err != nil {
		t.Fatalf("job-78-entry-5 through bindRoomPorts failed: %v", err)
	}
	rng.done()

	player := findActor(state.Actors, "player")
	enemy := findActor(state.Actors, "enemy")
	if player.Agility <= player.BaseStats.Agility {
		t.Fatalf("expected agility buff on player, got %d (base %d)", player.Agility, player.BaseStats.Agility)
	}
	if enemy.HP >= enemy.MaxHP {
		t.Fatalf("expected damage to enemy, got HP %d/%d", enemy.HP, enemy.MaxHP)
	}
	if facts.DamageCalls != 2 {
		t.Fatalf("facts.DamageCalls = %d, want 2 (initial hit + item-201)", facts.DamageCalls)
	}
}

func TestRunHostNPCResponseStatAgilityItem201(t *testing.T) {
	now := time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC)
	run := &testRun{State: State{
		ID:        "run-npc-item201",
		Kind:      "normal",
		Round:     1,
		Admission: Admission{Name: "冒険", Speed: 10},
		LeaderID:  "player",
		Roster:    []string{"player"},
		Enemies:   []string{"boss"},
		LastActions: map[string]time.Time{
			"player": now.Add(-20 * time.Second),
			"boss":   now.Add(-20 * time.Second),
		},
		Recipients: map[string]Recipient{
			"player": {PlayerID: "owner"},
		},
		Battle: corebattle.LifetimeState{
			Actors: []corebattle.LifetimeActor{
				{
					Participant: corebattle.Participant{
						ID: "player", Name: "Alice", TeamID: "party",
						HP: 500, MaxHP: 500, Attack: 50, Defense: 20, Agility: 50,
						BaseStats: corebattle.BattleBaseStats{Attack: 50, Defense: 20, Agility: 50},
						Gear:      &corebattle.BattleGearStats{},
					},
					Jobs: corebattle.BattleJobs{JobID: "job-1"},
					Hit:  95, Tension: 1,
				},
				{
					Participant: corebattle.Participant{
						ID: "boss", Name: "BoostBoss", TeamID: "enemy",
						HP: 1000, MaxHP: 1000, MP: 200, MaxMP: 200, Attack: 80, Defense: 50, Agility: 100,
						BaseStats:         corebattle.BattleBaseStats{Attack: 80, Defense: 50, Agility: 100},
						Gear:              &corebattle.BattleGearStats{AccessoryID: "item-201"},
						ItemDefinitionIDs: []string{"item-201"},
					},
					Jobs: corebattle.BattleJobs{JobID: "job-402"},
					NPC:  true, Hit: 100, Tension: 1,
				},
			},
		},
	}}
	room := cursorCombatRoom{combat: RoomCombat{
		NPCSkills: []corebattle.CallbackBinding{{
			CallbackEntry: corebattle.CallbackEntry{ID: "npc-job-402-position-1"},
			Invocation:    corebattle.CallbackInvocation{Kind: "entry", EntryID: "npc-job-402-position-1"},
		}},
	}}
	svc := &Service[testRun, *testRun]{cfg: Config[testRun]{ObserveRoom: ObserveNothing[testRun],
		Common: Common{
			Jobs: cursorJobProvider{}, Blessings: unadorned{}, Appearances: unadorned{},
			Clock: fixedClock{now: now},
			RNG:   &fixedRNG{value: 0.0},
		},
		Kind:       "normal",
		Room:       room,
		CombatRoom: room,
	}}
	requester := &corecharacter.Character{ID: "player", PlayerID: "owner", Name: "Alice", JobID: "job-1", Level: 20, Stats: corecharacter.Stats{MaxHP: 500}}
	cmd := Command{RunID: run.ID, PlayerID: "owner", ActorID: "player", Action: "attack", TargetID: "boss"}

	fx, err := svc.execute(context.Background(), run, cmd, requester, &corebattle.JobAssets{RequesterID: cmd.ActorID})
	if err != nil {
		t.Fatalf("execute failed: %v", err)
	}
	if fx.Responder != "BoostBoss" {
		t.Fatalf("expected BoostBoss NPC response, got responder=%q", fx.Responder)
	}
	boss := run.Actor("boss")
	if boss.Agility <= boss.BaseStats.Agility {
		t.Fatalf("expected npc-job-402-position-1 to raise boss agility, got %d (base %d)", boss.Agility, boss.BaseStats.Agility)
	}
	player := run.Actor("player")
	if player.HP >= player.MaxHP {
		t.Fatalf("expected boss item-201 agility response to damage player, got HP=%d/%d", player.HP, player.MaxHP)
	}
}

func TestRunHostNPCIdleTailSpecterPharaohItem201(t *testing.T) {
	now := time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC)
	run := &testRun{State: State{
		ID:        "run-npc-specter-item201",
		Kind:      "normal",
		Round:     1,
		Admission: Admission{Name: "冒険", Speed: 10},
		LeaderID:  "player",
		Roster:    []string{"player"},
		Enemies:   []string{"specter", "pharaoh"},
		LastActions: map[string]time.Time{
			"player":  now.Add(-20 * time.Second),
			"specter": now.Add(-20 * time.Second),
			"pharaoh": now.Add(-20 * time.Second),
		},
		Recipients: map[string]Recipient{
			"player": {PlayerID: "owner"},
		},
		Battle: corebattle.LifetimeState{
			Actors: []corebattle.LifetimeActor{
				{
					Participant: corebattle.Participant{
						ID: "player", Name: "Alice", TeamID: "party",
						HP: 500, MaxHP: 500, Attack: 20, Defense: 20, Agility: 50,
						BaseStats: corebattle.BattleBaseStats{Attack: 20, Defense: 20, Agility: 50},
						Gear:      &corebattle.BattleGearStats{},
					},
					Jobs: corebattle.BattleJobs{JobID: "job-1"},
					Hit:  95, Tension: 1,
				},
				{
					Participant: corebattle.Participant{
						ID: "specter", Name: "Specter", TeamID: "enemy",
						HP: 500, MaxHP: 500, Attack: 50, Defense: 50, Agility: 50,
						BaseStats: corebattle.BattleBaseStats{Attack: 50, Defense: 50, Agility: 50},
						Gear:      &corebattle.BattleGearStats{},
						Abilities: []string{"specter"},
						Status:    corebattle.StatusParalyze,
					},
					NPC: true, Hit: 95, Tension: 1,
				},
				{
					Participant: corebattle.Participant{
						ID: "pharaoh", Name: "Pharaoh", TeamID: "enemy",
						HP: 1000, MaxHP: 1000, Attack: 80, Defense: 50, Agility: 100,
						BaseStats:         corebattle.BattleBaseStats{Attack: 80, Defense: 50, Agility: 100},
						Gear:              &corebattle.BattleGearStats{AccessoryID: "item-201"},
						ItemDefinitionIDs: []string{"item-201"},
						Abilities:         []string{"pharaoh"},
					},
					NPC: true, Hit: 95, Tension: 1,
				},
			},
		},
	}}
	room := cursorCombatRoom{combat: RoomCombat{}}
	svc := &Service[testRun, *testRun]{cfg: Config[testRun]{ObserveRoom: ObserveNothing[testRun],
		Common: Common{
			Jobs: cursorJobProvider{}, Blessings: unadorned{}, Appearances: unadorned{},
			Clock: fixedClock{now: now},
			// 0.9 picks specterStats[2] (StatAgility) during absorbSpecter.
			RNG: &fixedRNG{value: 0.9},
		},
		Kind:       "normal",
		Room:       room,
		CombatRoom: room,
	}}
	requester := &corecharacter.Character{ID: "player", PlayerID: "owner", Name: "Alice", JobID: "job-1", Level: 20, Stats: corecharacter.Stats{MaxHP: 500}}
	cmd := Command{RunID: run.ID, PlayerID: "owner", ActorID: "player", Action: "attack", TargetID: "pharaoh"}

	fx, err := svc.execute(context.Background(), run, cmd, requester, &corebattle.JobAssets{RequesterID: cmd.ActorID})
	if err != nil {
		t.Fatalf("execute failed: %v", err)
	}
	if fx.Responder != "Specter" {
		t.Fatalf("expected Specter NPC response, got responder=%q", fx.Responder)
	}
	if run.Actor("specter").HP != 0 {
		t.Fatalf("expected Specter to be absorbed, got HP=%d", run.Actor("specter").HP)
	}
	pharaoh := run.Actor("pharaoh")
	if pharaoh.Agility <= pharaoh.BaseStats.Agility {
		t.Fatalf("expected Pharaoh agility buff from absorbSpecter, got %d (base %d)", pharaoh.Agility, pharaoh.BaseStats.Agility)
	}
	player := run.Actor("player")
	if player.HP >= player.MaxHP {
		t.Fatalf("expected item-201 damage on player during Pharaoh agility buff, got HP=%d/%d", player.HP, player.MaxHP)
	}
}

func TestRunHostNPCResponseEffectDamageDarknessAndCursor(t *testing.T) {
	now := time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC)
	run := &testRun{State: State{
		ID:        "run-npc-effect-damage-darkness-cursor",
		Kind:      "normal",
		Round:     1,
		Admission: Admission{Name: "冒険", Speed: 10},
		LeaderID:  "player",
		Roster:    []string{"player", "ally"},
		Enemies:   []string{"boss"},
		LastActions: map[string]time.Time{
			"player": now.Add(-20 * time.Second),
			"ally":   now.Add(-20 * time.Second),
			"boss":   now.Add(-20 * time.Second),
		},
		Recipients: map[string]Recipient{
			"player": {PlayerID: "owner"},
			"ally":   {PlayerID: "owner-2"},
		},
		Battle: corebattle.LifetimeState{
			Fields: corebattle.LifetimeFields{Default: "darkness"},
			Actors: []corebattle.LifetimeActor{
				{
					Participant: corebattle.Participant{
						ID: "player", Name: "Alice", TeamID: "party",
						HP: 10, MaxHP: 500, Attack: 50, Defense: 20, Agility: 50,
						BaseStats:         corebattle.BattleBaseStats{Attack: 50, Defense: 20, Agility: 50},
						Gear:              &corebattle.BattleGearStats{AccessoryID: "item-159"},
						ItemDefinitionIDs: []string{"item-159"},
					},
					Jobs: corebattle.BattleJobs{JobID: "job-1"},
					Hit:  95, Tension: 1,
				},
				{
					Participant: corebattle.Participant{
						ID: "ally", Name: "Bob", TeamID: "party",
						HP: 500, MaxHP: 500, Attack: 50, Defense: 20, Agility: 50,
						BaseStats: corebattle.BattleBaseStats{Attack: 50, Defense: 20, Agility: 50},
						Gear:      &corebattle.BattleGearStats{},
					},
					Jobs: corebattle.BattleJobs{JobID: "job-1"},
					Hit:  95, Tension: 1,
				},
				{
					Participant: corebattle.Participant{
						ID: "boss", Name: "BoostBoss", TeamID: "enemy",
						HP: 1000, MaxHP: 1000, MP: 200, MaxMP: 200, Attack: 80, Defense: 50, Agility: 100,
						BaseStats:         corebattle.BattleBaseStats{Attack: 80, Defense: 50, Agility: 100},
						Gear:              &corebattle.BattleGearStats{AccessoryID: "item-201"},
						ItemDefinitionIDs: []string{"item-201"},
					},
					Jobs: corebattle.BattleJobs{JobID: "job-402"},
					NPC:  true, Hit: 100, Tension: 1,
				},
			},
		},
	}}

	var observedDebit *int
	var observedCursor corebattle.TargetCursor
	room := cursorCombatRoom{combat: RoomCombat{
		NPCSkills: []corebattle.CallbackBinding{{
			CallbackEntry: corebattle.CallbackEntry{ID: "probe-npc-effect-damage"},
			Invocation:    corebattle.CallbackInvocation{Kind: "entry", EntryID: "probe-npc-effect-damage"},
		}},
		NPCEntries: map[string]corebattle.CallbackDefinition{
			"probe-npc-effect-damage": {
				Validate: func(_ *corebattle.LifetimeState, _ *corebattle.CallbackContext) error { return nil },
				Execute: func(s *corebattle.LifetimeState, f *corebattle.CallbackContext, rng random.Generator) error {
					if f.Damage == nil || f.Damage.Damage == nil {
						t.Fatalf("expected bound EffectContext.Damage on NPC frame")
					}
					hit := corebattle.TargetEffect{
						TargetID:  "player",
						Category:  corebattle.CategoryBreath,
						Payload:   corebattle.CallbackPayload{Number: 100},
						Arguments: []string{"1"},
					}
					if err := f.Damage.Damage(f.TargetContext, hit, rng); err != nil {
						return err
					}
					if f.Damage.End.DarknessDebit != nil {
						v := *f.Damage.End.DarknessDebit
						observedDebit = &v
					}
					observedCursor = f.Damage.Cursor
					return nil
				},
			},
		},
	}}
	svc := &Service[testRun, *testRun]{cfg: Config[testRun]{ObserveRoom: ObserveNothing[testRun],
		Common: Common{
			Jobs: cursorJobProvider{}, Blessings: unadorned{}, Appearances: unadorned{},
			Clock: fixedClock{now: now},
			RNG:   &fixedRNG{value: 0.0},
		},
		Kind:       "normal",
		Room:       room,
		CombatRoom: room,
	}}
	requester := &corecharacter.Character{ID: "player", PlayerID: "owner", Name: "Alice", JobID: "job-1", Level: 20, Stats: corecharacter.Stats{MaxHP: 500}}
	cmd := Command{RunID: run.ID, PlayerID: "owner", ActorID: "player", Action: "attack", TargetID: "boss"}

	fx, err := svc.execute(context.Background(), run, cmd, requester, &corebattle.JobAssets{RequesterID: cmd.ActorID})
	if err != nil {
		t.Fatalf("execute failed: %v", err)
	}
	if fx.Responder != "BoostBoss" {
		t.Fatalf("expected BoostBoss NPC response, got responder=%q", fx.Responder)
	}
	if observedDebit == nil || *observedDebit != 45 {
		t.Fatalf("expected f.Damage.End.DarknessDebit = 45 (50%% of 90), got %+v", observedDebit)
	}
	wantCursor := corebattle.TargetCursor{Source: "item159", ActorID: "player"}
	if observedCursor != wantCursor {
		t.Fatalf("f.Damage.Cursor = %+v, want %+v", observedCursor, wantCursor)
	}
	boss := run.Actor("boss")
	// Player hit boss first (attack 50 direct=false -> ~13 dmg), then boss takes 45 darkness recoil.
	if boss.HP > boss.MaxHP-45 {
		t.Fatalf("expected boss darkness HP recoil >= 45, got HP=%d/%d", boss.HP, boss.MaxHP)
	}
}

func TestRunPortsMultiSlotDarknessDebitFirstHitPrecedence(t *testing.T) {
	t.Run("slot1 EffectContext.Damage beats slot2 ApplyDamage", func(t *testing.T) {
		state, frame, defs, _, _ := effectDamageRunPortsFixture(t, "job-300", nil)
		state.Fields.Default = "darkness"
		// Player Attack=120 -> job-300-strike (CategoryPhysical in darkness 1.3x) deals int(156*0.9)=140 -> DarknessDebit=70.
		// Slot 2 ApplyDamage with power 400 direct -> int(400*0.9)=360 -> DarknessDebit=180.
		rng := &queuedFloatRNG{t: t, floats: []float64{0.0, 0.0}}

		facts, err := runFacts(frame, func(work *corebattle.CallbackContext) error {
			if err := state.ApplyInvocations(work, defs.Invocations, []corebattle.CallbackInvocation{{Kind: "entry", EntryID: "job-300-strike"}}, rng); err != nil {
				return err
			}
			_, err := state.ApplyDamage(work.Damage, corebattle.TargetEffect{
				TargetID:  "enemy",
				Category:  corebattle.CategoryBreath,
				Payload:   corebattle.CallbackPayload{Number: 400},
				Arguments: []string{"1"},
			}, rng)
			return err
		})
		if err != nil {
			t.Fatalf("multi-slot runFacts failed: %v", err)
		}
		rng.done()

		if facts.End.DarknessDebit == nil || *facts.End.DarknessDebit != 70 {
			var got any = nil
			if facts.End.DarknessDebit != nil {
				got = *facts.End.DarknessDebit
			}
			t.Fatalf("facts.End.DarknessDebit = %v, want 70 (slot 1 first hit)", got)
		}
		if frame.Damage.End.DarknessDebit != nil {
			t.Fatalf("expected runFacts to restore frame.Damage.End.DarknessDebit, got %+v", frame.Damage.End.DarknessDebit)
		}
	})

	t.Run("slot1 ApplyDamage beats slot2 EffectContext.Damage", func(t *testing.T) {
		state, frame, defs, _, _ := effectDamageRunPortsFixture(t, "job-300", nil)
		state.Fields.Default = "darkness"
		// Slot 1 ApplyDamage with power 400 direct -> int(400*0.9)=360 -> DarknessDebit=180.
		// Slot 2 job-300-strike deals 140 -> DarknessDebit=70.
		rng := &queuedFloatRNG{t: t, floats: []float64{0.0, 0.0}}

		facts, err := runFacts(frame, func(work *corebattle.CallbackContext) error {
			if _, err := state.ApplyDamage(work.Damage, corebattle.TargetEffect{
				TargetID:  "enemy",
				Category:  corebattle.CategoryBreath,
				Payload:   corebattle.CallbackPayload{Number: 400},
				Arguments: []string{"1"},
			}, rng); err != nil {
				return err
			}
			return state.ApplyInvocations(work, defs.Invocations, []corebattle.CallbackInvocation{{Kind: "entry", EntryID: "job-300-strike"}}, rng)
		})
		if err != nil {
			t.Fatalf("multi-slot runFacts failed: %v", err)
		}
		rng.done()

		if facts.End.DarknessDebit == nil || *facts.End.DarknessDebit != 180 {
			var got any = nil
			if facts.End.DarknessDebit != nil {
				got = *facts.End.DarknessDebit
			}
			t.Fatalf("facts.End.DarknessDebit = %v, want 180 (slot 1 first hit)", got)
		}
		if frame.Damage.End.DarknessDebit != nil {
			t.Fatalf("expected runFacts to restore frame.Damage.End.DarknessDebit, got %+v", frame.Damage.End.DarknessDebit)
		}
	})
}

func TestRunPortsStatusPreservesSharedDamageAndDefeatPointers(t *testing.T) {
	t.Run("StatusInvocation -> EffectContext.Damage -> ApplyDamage keeps first-hit DarknessDebit", func(t *testing.T) {
		state, frame, defs, _, _ := effectDamageRunPortsFixture(t, "job-300", nil)
		state.Fields.Default = "darkness"
		state.Actors[0].Status = corebattle.StatusPoison
		// Slot 1: gem_cure_poison (StatusInvocation, cures party poison, no RNG)
		// Slot 2: job-300-strike (EffectContext.Damage, Attack=120 * 1.3 * 0.9 = 140 -> DarknessDebit=70)
		// Slot 3: ApplyDamage (power 400 direct * 0.9 = 360 -> would be 180 if first-hit were lost)
		rng := &queuedFloatRNG{t: t, floats: []float64{0.0, 0.0}}

		facts, err := runFacts(frame, func(work *corebattle.CallbackContext) error {
			if err := state.ApplyInvocations(work, defs.Invocations, []corebattle.CallbackInvocation{
				{Kind: "entry", EntryID: "gem_cure_poison"},
				{Kind: "entry", EntryID: "job-300-strike"},
			}, rng); err != nil {
				return err
			}
			_, err := state.ApplyDamage(work.Damage, corebattle.TargetEffect{
				TargetID:  "enemy",
				Category:  corebattle.CategoryBreath,
				Payload:   corebattle.CallbackPayload{Number: 400},
				Arguments: []string{"1"},
			}, rng)
			return err
		})
		if err != nil {
			t.Fatalf("multi-slot runFacts failed: %v", err)
		}
		rng.done()

		if facts.End.DarknessDebit == nil || *facts.End.DarknessDebit != 70 {
			var got any = nil
			if facts.End.DarknessDebit != nil {
				got = *facts.End.DarknessDebit
			}
			t.Fatalf("facts.End.DarknessDebit = %v, want 70 (slot 2 first hit)", got)
		}
		if frame.Damage.End.DarknessDebit != nil {
			t.Fatalf("expected runFacts to restore frame.Damage.End.DarknessDebit, got %+v", frame.Damage.End.DarknessDebit)
		}
	})

	t.Run("post-revival EffectContext.Damage item-159 cursor overrides earlier status cursor", func(t *testing.T) {
		state, frame, defs, _, _ := effectDamageRunPortsFixture(t, "job-300", nil)
		var fx Effects
		frame.Defeat.Rewards = defeatRewards(&State{Round: 1}, RoomCombat{}, corecharacter.Character{ID: "player", Level: 20}, battle.BlessingNone, false, &fixedRNG{value: .5}, &fx)
		player := findActor(state.Actors, "player")
		enemy := findActor(state.Actors, "enemy")
		player.Gear.AccessoryID = "item-159"
		player.ItemDefinitionIDs = []string{"item-159"}
		enemy.HP = 1
		enemy.Gear.AccessoryID = "item-159"
		enemy.ItemDefinitionIDs = []string{"item-159"}
		// Place enemy before player so slot 1 (job-35-entry-1) ends with cursor=player,
		// then revival carries it until job-300-strike defeats enemy and updates cursor=enemy.
		state.Actors[0], state.Actors[1] = state.Actors[1], state.Actors[0]
		rng := &queuedFloatRNG{t: t, floats: []float64{
			0.5, 0.5, 0.5, // enemy reset item-159
			0.5, 0.5, 0.5, // player reset item-159 (cursor -> player)
			0.0,           // job-300-strike damage variance
			0.5, 0.5, 0.5, // enemy defeat reset item-159 (cursor -> enemy)
		}}

		facts, err := runFacts(frame, func(work *corebattle.CallbackContext) error {
			return state.ApplyInvocations(work, defs.Invocations, []corebattle.CallbackInvocation{
				{Kind: "entry", EntryID: "job-35-entry-1"},
				{Kind: "entry", EntryID: "job-32-entry-4"},
				{Kind: "entry", EntryID: "job-300-strike"},
			}, rng)
		})
		if err != nil {
			t.Fatalf("multi-slot runFacts failed: %v", err)
		}
		rng.done()

		want := corebattle.TargetCursor{Source: "item159", ActorID: "enemy"}
		if facts.Cursor != want {
			t.Fatalf("facts.Cursor = %+v, want %+v", facts.Cursor, want)
		}
	})
}

func TestRunPortsCallbackDamageFacts(t *testing.T) {
	for _, tc := range []struct {
		job, entry   string
		second       bool
		debit, risks int
	}{
		{"job-5", "job-5-entry-0", false, 16, 0},
		{"job-5", "job-5-entry-0", true, 16, 0},
		{"job-44", "job-44-entry-2", false, 0, 1},
		{"job-22", "job-22-entry-5", false, 0, 1},
		{"job-1", "tool-87", false, 0, 0},
	} {
		t.Run(tc.entry, func(t *testing.T) {
			state, frame, defs, cb, damage := effectDamageRunPortsFixture(t, tc.job, nil)
			switch tc.entry {
			case "job-22-entry-5":
				damage.GuaranteedHit = false
				cb.Fields.SubmittedCommand, cb.Fields.SubmittedTarget = "＠dark-strike", "enemy"
				cb.Fields.NameKey, cb.Fields.EntryKey = nil, nil
				cb.Fields.Discovered = corebattle.JobEntries(22)
			case "tool-87":
				reset := frame.Defeat.EquipmentResetContext
				cb.Tools.EquipmentReset = &reset
				state.Actors[1].Gear.AccessoryID = "item-159"
				state.Actors[1].ItemDefinitionIDs = []string{"item-159"}
			default:
				state.Fields.Default = "darkness"
			}
			ops := []corebattle.CallbackInvocation{{Kind: "entry", EntryID: tc.entry}}
			if tc.second {
				ops = append(ops, corebattle.CallbackInvocation{Kind: "entry", EntryID: "job-300-strike"})
			}
			facts, err := runFacts(frame, func(work *corebattle.CallbackContext) error {
				return state.ApplyInvocations(work, defs.Invocations, ops, &fixedRNG{})
			})
			if err != nil {
				t.Fatal(err)
			}
			if tc.debit > 0 && (!facts.End.Flush(&state.Actors[0]) || state.Actors[0].HP != 500-tc.debit) {
				t.Fatalf("expected debit %d, HP=%d", tc.debit, state.Actors[0].HP)
			}
			if facts.End.ImmediateRiskCalls != tc.risks || !facts.GuaranteedHit {
				t.Fatalf("risks=%d guaranteed=%t", facts.End.ImmediateRiskCalls, facts.GuaranteedHit)
			}
			if tc.entry == "tool-87" && facts.Cursor != (corebattle.TargetCursor{Source: "item159", ActorID: "enemy"}) {
				t.Fatalf("cursor=%+v", facts.Cursor)
			}
		})
	}
}

func TestRunPortsTransformationAreaFacts(t *testing.T) {
	state, frame, _, cb, damage := effectDamageRunPortsFixture(t, "job-1", nil)
	state.Fields.Default = "darkness"
	var fx Effects
	frame.Defeat.Rewards = defeatRewards(&State{Round: 1}, RoomCombat{}, corecharacter.Character{ID: "player", Level: 20}, battle.BlessingNone, false, &fixedRNG{value: .5}, &fx)
	damage.Defeat = nil
	enemy := &state.Actors[1]
	enemy.Gear.AccessoryID = "item-159"
	enemy.ItemDefinitionIDs = []string{"item-159"}
	for _, power := range []float64{100, 2000} {
		if err := cb.Transformations.AreaDamage(frame.TargetContext, power, corebattle.CategoryBreath, true, &fixedRNG{}); err != nil {
			t.Fatal(err)
		}
		if damage.End.DarknessDebit == nil || *damage.End.DarknessDebit != 45 {
			t.Fatalf("end=%+v", damage.End)
		}
	}
	if damage.Cursor != (corebattle.TargetCursor{Source: "item159", ActorID: "enemy"}) {
		t.Fatalf("cursor=%+v", damage.Cursor)
	}
}
