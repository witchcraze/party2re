package runhost

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/core/random"
	"github.com/witchcraze/party2re/internal/core/skill"
)

func treasureCombatRun(t *testing.T) (*State, corecharacter.Character) {
	t.Helper()
	requester := corecharacter.Character{
		ID:       "a",
		PlayerID: "p1",
		Name:     "Alice",
		Level:    10,
		Stats:    corecharacter.Stats{HP: 500, MaxHP: 500, MP: 120, MaxMP: 120, Attack: 100, Defense: 50, Agility: 50},
	}
	r := &State{ID: "run-treasure", Admission: Admission{Speed: 3}, Round: treasureFloor, LeaderID: "a", Roster: []string{"a"}, Recipients: map[string]Recipient{
		"a": {PlayerID: "p1"},
	}, Battle: corebattle.LifetimeState{
		Actors: []corebattle.LifetimeActor{
			{
				Participant: corebattle.Participant{
					ID:        "a",
					Name:      "Alice",
					TeamID:    "allies",
					HP:        500,
					MaxHP:     500,
					MP:        120,
					MaxMP:     120,
					Attack:    100,
					Defense:   50,
					Agility:   50,
					BaseStats: corebattle.BattleBaseStats{Attack: 100, Defense: 50, Agility: 50},
					Gear:      &corebattle.BattleGearStats{WeaponID: "weapon-01", ArmorID: "armor-01", WeaponAttack: new(10)},
				},
				Jobs:    corebattle.BattleJobs{JobID: "job-06", SP: 20, OldJobID: "job-78", OldSP: 200},
				Tension: 1,
			},
		},
	}, Boxes: []TreasureBox{
		{ID: "box-1", Name: "普通の宝箱A", ItemID: "item-001"},
		{ID: "box-2", Name: "青い宝箱B", OpenedBy: "b", ItemID: "item-002"},
	}}
	return r, requester
}

func TestNormalRunTreasureProjectCombatStatsAndReconcile(t *testing.T) {
	r, requester := treasureCombatRun(t)
	r.Boxes = append(r.Boxes, TreasureBox{ID: "box-3", Name: "金の宝箱A", ItemID: "item-267", Fixed: true})

	state, frame, inspection, err := r.ProjectCombat("a")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(frame.PartyIDs, []string{"a"}) || !slices.Equal(frame.EnemyIDs, []string{"box-1", "box-3"}) || len(frame.MemberOnlyIDs) != 0 {
		t.Fatalf("unexpected projected target context: %+v", frame)
	}
	if !inspection["box-1"].Treasure || inspection["box-1"].DefinitionID != "item-001" ||
		!inspection["box-3"].Treasure || inspection["box-3"].DefinitionID != "item-267" || inspection["box-2"].Treasure {
		t.Fatalf("unexpected inspection projection: %+v", inspection)
	}

	b1 := findActor(state.Actors, "box-1")
	if b1 == nil || b1.HP != 1000 || b1.MaxHP != 1000 || b1.Defense != 1000 || b1.BaseStats.Defense != 1000 ||
		b1.Temporary != corebattle.TemporaryNullMagic || !b1.NPC || b1.OverLevel || b1.Gear == nil || b1.Tension != 1 {
		t.Fatalf("unexpected ordinary box combat stats: %+v", b1)
	}
	b3 := findActor(state.Actors, "box-3")
	if b3 == nil || b3.HP != 2000 || b3.MaxHP != 2000 || b3.Defense != 2000 || b3.BaseStats.Defense != 2000 ||
		b3.Temporary != corebattle.TemporaryNullMagic || !b3.NPC || !b3.OverLevel {
		t.Fatalf("unexpected fixed box combat stats: %+v", b3)
	}

	// Magic attack against unopened box is nullified by TemporaryNullMagic.
	level := requester.Level
	effects := Effects{}
	rewards := defeatRewards(r, RoomCombat{}, requester, battle.BlessingExp, false, &fixedRNG{}, &effects)
	reset := corebattle.EquipmentResetContext{TargetContext: frame, RequesterLevel: &level}
	defeat := corebattle.DefeatContext{EquipmentResetContext: reset, Rewards: rewards}
	damage := corebattle.DamageContext{
		EffectContext: corebattle.EffectContext{TargetContext: frame, RequesterLevel: &level},
		Defeat:        &defeat,
	}
	res, err := state.ApplyDamage(&damage, corebattle.TargetEffect{
		TargetID: "box-1",
		Category: corebattle.CategoryMagic,
		Payload:  corebattle.CallbackPayload{Number: 500},
	}, &fixedRNG{})
	if err != nil || res.TargetID != "box-1" || b1.HP != 1000 {
		t.Fatalf("magic should be nullified by box TemporaryNullMagic: res=%+v b1=%+v err=%v", res, b1, err)
	}

	// Non-lethal physical damage persists onto r.Boxes[0].Combat and stays out of r.Battle.Actors.
	b1.HP = 700
	if err := r.ReconcileCombat(state, frame); err != nil {
		t.Fatal(err)
	}
	if len(r.Battle.Actors) != 1 || len(r.Enemies) != 0 || r.Boxes[0].Combat == nil || r.Boxes[0].Combat.HP != 700 || r.Boxes[0].Defeated || r.Boxes[2].Combat != nil {
		t.Fatalf("reconcile failed: actors=%+v boxes=%+v", r.Battle.Actors, r.Boxes)
	}
	if r.NextNPC(time.Unix(1000, 0), time.Duration(r.Admission.Speed)*time.Second) != "" {
		t.Fatal("treasure room must disable NPC response")
	}

	// Reload from JSON preserves partial box HP and rejects lethal prize/reward leaks.
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var reloaded State
	if err := json.Unmarshal(raw, &reloaded); err != nil {
		t.Fatal(err)
	}
	reloadedState, reloadedFrame, _, err := reloaded.ProjectCombat("a")
	if err != nil || findActor(reloadedState.Actors, "box-1").HP != 700 {
		t.Fatalf("reloaded box HP lost: err=%v actor=%+v", err, findActor(reloadedState.Actors, "box-1"))
	}

	// Defeating box-1 via ApplyPlayerOperation clears it from next request without rewards or prize.
	reloadedEffects := Effects{}
	credited := 0
	room := RoomCombat{Credited: func(string, random.Generator) { credited++ }}
	reloadedRewards := defeatRewards(&reloaded, room, requester, battle.BlessingMonster, false, &fixedRNG{}, &reloadedEffects)
	reloadedReset := corebattle.EquipmentResetContext{TargetContext: reloadedFrame, RequesterLevel: &level}
	reloadedDefeat := corebattle.DefeatContext{EquipmentResetContext: reloadedReset, Rewards: reloadedRewards}
	reloadedDmg := corebattle.DamageContext{
		EffectContext: corebattle.EffectContext{TargetContext: reloadedFrame, RequesterLevel: &level},
		Defeat:        &reloadedDefeat,
	}
	var defs skill.BattleDefinitions
	defs.RegisterPlayerCallbacks(skill.PlayerCallbackContexts{BaseGuard: &corebattle.BaseGuardContext{DamageContext: reloadedDmg}}, 1)
	op := corebattle.PlayerOperation{
		Tail: corebattle.PlayerTailContext{
			DamageContext: reloadedDmg,
			DefeatContext: &reloadedDefeat,
		},
		First: corebattle.PlayerAction{
			EntryID: "attack",
			Validate: func(s *corebattle.LifetimeState) error {
				return s.ValidateDamage(&reloadedDmg, corebattle.TargetEffect{TargetID: "box-1", Category: corebattle.CategoryBreath, Payload: corebattle.CallbackPayload{Number: 5000}, Arguments: []string{"1"}}, &fixedRNG{})
			},
			Execute: func(s *corebattle.LifetimeState, rng random.Generator) (corebattle.PlayerActionFacts, error) {
				d := reloadedDmg
				d.TargetContext = reloadedFrame
				_, err := s.ApplyDamage(&d, corebattle.TargetEffect{TargetID: "box-1", Category: corebattle.CategoryBreath, Payload: corebattle.CallbackPayload{Number: 5000}, Arguments: []string{"1"}}, rng)
				return corebattle.PlayerActionFacts{DamageCalls: 1}, err
			},
		},
		ResponseEnabled: false,
	}
	opRes, err := reloadedState.ApplyPlayerOperation(&op, &fixedRNG{})
	if err != nil || !opRes.Accepted || opRes.ResponseReached {
		t.Fatalf("player operation against chest failed: res=%+v err=%v", opRes, err)
	}
	if err := reloaded.ReconcileCombat(reloadedState, opRes.Target); err != nil {
		t.Fatal(err)
	}
	if !reloaded.Boxes[0].Defeated || reloaded.Boxes[0].OpenedBy != "" || reloaded.Boxes[0].Combat != nil {
		t.Fatalf("defeated box state wrong: box=%+v combat=%+v actor=%+v", reloaded.Boxes[0], reloaded.Boxes[0].Combat, findActor(reloadedState.Actors, "box-1"))
	}
	if len(reloadedEffects.Earnings) != 0 || len(reloadedEffects.Defeats) != 0 || credited != 0 {
		t.Fatalf("defeating box leaked rewards/defeats: %+v", reloadedEffects)
	}
	// box-3 is still unopened; once box-3 is defeated too, livingEnemies is false.
	reloaded.Boxes[2].Defeated = true
	if reloaded.LivingEnemies() {
		t.Fatal("expected livingEnemies=false after all boxes opened or defeated")
	}
	_, nextFrame, _, err := reloaded.ProjectCombat("a")
	if err != nil || len(nextFrame.EnemyIDs) != 0 {
		t.Fatalf("defeated boxes remained in next enemy pool: %+v err=%v", nextFrame, err)
	}
	if _, _, err := reloaded.ClaimChest(t.Context(), nil, "a", "box-1"); !errors.Is(err, ErrNoUnopenedTreasure) {
		t.Fatalf("defeated box still claimable: %v", err)
	}
}

func TestNormalRunTreasureReconcilePreservesOrderAfterMemberRemoval(t *testing.T) {
	r, _ := treasureCombatRun(t)
	r.Boxes = []TreasureBox{
		{ID: "box-1", Name: "普通の宝箱A", ItemID: "item-001"},
		{ID: "box-2", Name: "青い宝箱B", OpenedBy: "b", ItemID: "item-002"},
		{ID: "box-3", Name: "黒い宝箱C", ItemID: "item-003"},
	}
	state, frame, _, err := r.ProjectCombat("a")
	if err != nil {
		t.Fatal(err)
	}
	// Simulate job-79-entry-2 moving box-1 to MemberOnlyIDs while box-3 remains in EnemyIDs.
	frame.EnemyIDs = []string{"box-3"}
	frame.MemberOnlyIDs = []string{"box-1"}
	if err := r.ReconcileCombat(state, frame); err != nil {
		t.Fatal(err)
	}
	if r.Boxes[0].ID != "box-3" || r.Boxes[1].ID != "box-2" || r.Boxes[2].ID != "box-1" {
		t.Fatalf("unexpected box order after reconcile: %+v", r.Boxes)
	}
}

func TestNormalRunMixedEnemyAndTreasureInspectionPreservesEnemyReward(t *testing.T) {
	r, requester := treasureCombatRun(t)
	r.Round = 3
	r.Enemies = []string{"enemy-1"}
	r.Battle.Actors = append(r.Battle.Actors, corebattle.LifetimeActor{
		Participant: corebattle.Participant{ID: "enemy-1", Name: "Slime", TeamID: "enemies", HP: 100, MaxHP: 100},
		NPC:         true,
	})
	r.Boxes = []TreasureBox{{ID: "box-1", Name: "普通の宝箱A", ItemID: "item-001"}}

	state, frame, projectionInspection, err := r.ProjectCombat("a")
	if err != nil {
		t.Fatal(err)
	}
	level := requester.Level
	damage := corebattle.DamageContext{EffectContext: corebattle.EffectContext{TargetContext: frame, RequesterLevel: &level}}
	tools := &corebattle.OrdinaryToolContext{
		DamageContext: damage,
		OrdinaryToolInput: corebattle.OrdinaryToolInput{
			Inspection: map[string]corebattle.InspectionContent{
				"a":       {Empty: true},
				"enemy-1": {DefinitionID: "weapon-01", Price: 500},
			},
		},
	}
	var defs skill.BattleDefinitions
	defs.RegisterPlayerCallbacks(skill.PlayerCallbackContexts{Tools: tools}, len(r.Roster))
	defs.RegisterOrdinaryTools(tools)

	// Intentionally leave Callback.Inspection empty so operations overlays ProjectCombat's map.
	opCtx := OperationContext{
		Definitions: defs,
		Callback:    corebattle.CallbackContext{Damage: &damage},
		Requester:   &requester,
	}
	searchCmd, err := r.parseOperation(Command{ActorID: "a", Action: "job-78-entry-1", TargetID: "weapon-01"}, opCtx, nil)
	if err != nil {
		t.Fatalf("parse enemy reward search failed: %v", err)
	}
	typedFoundCmd, err := r.parseOperation(Command{ActorID: "a", Action: "job-78-entry-1", TargetID: itemName("item-001")}, opCtx, nil)
	if err != nil {
		t.Fatalf("parse typed item search failed: %v", err)
	}
	typedUnknownCmd, err := r.parseOperation(Command{ActorID: "a", Action: "job-78-entry-1", TargetID: "ないもの"}, opCtx, nil)
	if err != nil {
		t.Fatalf("parse unknown typed name search failed: %v", err)
	}
	boxCmd, err := r.parseOperation(Command{ActorID: "a", Action: "job-78-entry-1", TargetID: "box-1"}, opCtx, nil)
	if err != nil {
		t.Fatalf("parse box valuation failed: %v", err)
	}

	for _, parsed := range []parsedOperation{searchCmd, typedFoundCmd, typedUnknownCmd, boxCmd} {
		cb := corebattle.CallbackContext{
			TargetContext: frame,
			Arguments:     parsed.First.Arguments,
			Inspection:    projectionInspection,
		}
		if err := state.ValidateInvocations(&cb, defs.Invocations, []corebattle.CallbackInvocation{parsed.First.Invocation}, &fixedRNG{}); err != nil {
			t.Fatalf("validate %+v: %v", parsed.First, err)
		}
		if err := state.ApplyInvocations(&cb, defs.Invocations, []corebattle.CallbackInvocation{parsed.First.Invocation}, &fixedRNG{}); err != nil {
			t.Fatalf("apply %+v: %v", parsed.First, err)
		}
	}

	facts := loggedNarration(&state, nil, nil)
	if len(facts) != 4 {
		t.Fatalf("unexpected inspection facts: %+v", facts)
	}
	if f := facts[0]; f.Kind != corebattle.NarrateSearchFound || f.Item != itemName("weapon-01") || f.Item == "weapon-01" {
		t.Fatalf("ordinary enemy reward lost during mixed inspection: %+v", f)
	}
	if f := facts[1]; f.Kind != corebattle.NarrateSearchFound || f.Item != itemName("item-001") {
		t.Fatalf("typed item name chest search failed: %+v", f)
	}
	if f := facts[2]; f.Kind != corebattle.NarrateSearchMissing || f.Item != "ないもの" {
		t.Fatalf("unknown typed item name search failed: %+v", f)
	}
	if f := facts[3]; f.Kind != corebattle.NarrateInspectValue || *f.Target != (LoggedName{Name: "普通の宝箱A", NPC: true}) {
		t.Fatalf("projected box valuation failed: %+v", f)
	}
	if got := tools.Inspection["enemy-1"]; got.DefinitionID != "weapon-01" || got.Empty {
		t.Fatalf("ordinary enemy inspection entry overwritten: %+v", got)
	}
}

// pocketInventories holds one Treasure Pocket for every character.
type pocketInventories struct{ Inventories }

func (pocketInventories) FindByCharacterID(_ context.Context, id string) (coreinventory.Inventory, error) {
	return coreinventory.Inventory{CharacterID: id, Items: []item.Instance{{ID: "pocket-" + id, DefinitionID: ItemTreasurePocket, Quantity: 1}}}, nil
}

// A map box's allowance is the key of the actor's last opening in the run
// (_npc_action.cgi:15–26): a repeat needs item 215, a different key between
// two equal ones does not, and an empty chest still spends it.
func TestClaimChestMapAllowanceFollowsLastOpenedKey(t *testing.T) {
	ctx := t.Context()
	r, _ := treasureCombatRun(t)
	r.Boxes = []TreasureBox{
		{ID: "box-1", Name: "A", AllowanceKey: "2"},
		{ID: "box-2", Name: "B", ItemID: "item-001", AllowanceKey: "2"},
		{ID: "box-3", Name: "C", ItemID: "item-001", AllowanceKey: "3", Fixed: true},
		{ID: "box-4", Name: "D", ItemID: "item-001", AllowanceKey: "2"},
	}
	if box, consumed, err := r.ClaimChest(ctx, nil, "a", "box-1"); err != nil || box.OpenedBy != "a" || len(consumed["a"]) != 0 || r.Recipients["a"].TreasureKey != "2" {
		t.Fatal("first opening", box, consumed, err)
	}
	before, _ := json.Marshal(r)
	if _, _, err := r.ClaimChest(ctx, stubConsumedInventories{}, "a", "box-2"); !errors.Is(err, ErrTreasureLimitReached) {
		t.Fatal("repeat without item 215", err)
	}
	if after, _ := json.Marshal(r); string(after) != string(before) {
		t.Fatal("rejected claim changed the run")
	}
	box, consumed, err := r.ClaimChest(ctx, pocketInventories{}, "a", "box-2")
	if err != nil || box.OpenedBy != "a" || len(consumed["a"]) != 1 || consumed["a"][0].InstanceID != "pocket-a" {
		t.Fatal("repeat with item 215", box, consumed, err)
	}
	// A fixed map chest uses the same branch; its different key needs no item.
	if _, consumed, err := r.ClaimChest(ctx, nil, "a", "box-3"); err != nil || len(consumed["a"]) != 0 || r.Recipients["a"].TreasureKey != "3" {
		t.Fatal("different key", consumed, err)
	}
	if _, consumed, err := r.ClaimChest(ctx, nil, "a", "box-4"); err != nil || len(consumed["a"]) != 0 {
		t.Fatal("key 2 after key 3", consumed, err)
	}
	if r.Recipients["a"].Inspected != 0 {
		t.Fatal("map openings spent the ordinary allowance", r.Recipients["a"].Inspected)
	}
}

func TestTreasureBoxEncounterIdentityAndAdoptCombatRoomCollision(t *testing.T) {
	r, _ := treasureCombatRun(t)
	r.Boxes = []TreasureBox{
		{ID: "old-box-1", Name: "普通の宝箱A", ItemID: "item-001"},
		{ID: "old-box-2", Name: "大きい宝箱B", ItemID: "item-001"},
	}
	state, frame, _, err := r.ProjectCombat("a")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"old-box-1", "old-box-2"} {
		a := findActor(state.Actors, id)
		if a == nil || a.EncounterIdentity != a.Name {
			t.Fatalf("box %s EncounterIdentity=%+v", id, a)
		}
	}
	rooms := &roomPorts{}
	projected, err := r.adoptCombatRoom(&state, frame, rooms, func() error {
		r.Boxes = []TreasureBox{
			{ID: "new-box-1", Name: "普通の宝箱A", ItemID: "item-001"},
			{ID: "new-box-2", Name: "黒い宝箱B", ItemID: "item-001"},
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(projected.EnemyIDs, []string{"new-box-1", "old-box-2"}) {
		t.Fatalf("projected.EnemyIDs=%v, want [new-box-1 old-box-2]", projected.EnemyIDs)
	}
	if !slices.Equal(state.RetainedEnemyIDs, []string{"old-box-2"}) || !slices.Equal(rooms.replacedNewEnemies, []string{"new-box-1", "new-box-2"}) {
		t.Fatalf("rooms=%+v", rooms)
	}
	if !slices.Contains(projected.MemberOnlyIDs, "new-box-2") || findActor(state.Actors, "old-box-1") != nil || findActor(state.Actors, "old-box-2") == nil {
		t.Fatalf("unexpected actors/memberOnly: memberOnly=%v", projected.MemberOnlyIDs)
	}
}

func TestTreasureBoxReusedIDsAndCombatBackfillInAdoptCombatRoom(t *testing.T) {
	for _, tc := range []struct {
		name       string
		oldBoxes   []TreasureBox
		newBoxes   []TreasureBox
		wantEnemy  []string
		wantRetain int
	}{
		{
			name:       "same IDs non-colliding names",
			oldBoxes:   []TreasureBox{{ID: "box-1", Name: "普通の宝箱A", ItemID: "item-001", Combat: &corebattle.LifetimeActor{Participant: corebattle.Participant{ID: "box-1", Name: "普通の宝箱A", TeamID: "enemies", HP: 900, MaxHP: 1000}, NPC: true}}},
			newBoxes:   []TreasureBox{{ID: "box-1", Name: "黒い宝箱A", ItemID: "item-001"}},
			wantEnemy:  []string{"box-1#retained"},
			wantRetain: 1,
		},
		{
			name:       "partial ID overlap",
			oldBoxes:   []TreasureBox{{ID: "box-1", Name: "普通の宝箱A", OpenedBy: "a"}, {ID: "box-2", Name: "大きい宝箱B", ItemID: "item-001"}},
			newBoxes:   []TreasureBox{{ID: "box-1", Name: "丸い宝箱A", ItemID: "item-001"}, {ID: "box-2", Name: "黒い宝箱B", ItemID: "item-001"}},
			wantEnemy:  []string{"box-2#retained"},
			wantRetain: 1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, _ := treasureCombatRun(t)
			r.Boxes = tc.oldBoxes
			state, frame, _, err := r.ProjectCombat("a")
			if err != nil {
				t.Fatal(err)
			}
			rooms := &roomPorts{}
			projected, err := r.adoptCombatRoom(&state, frame, rooms, func() error {
				r.Boxes = tc.newBoxes
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(projected.EnemyIDs, tc.wantEnemy) || len(state.RetainedEnemyIDs) != tc.wantRetain {
				t.Fatalf("projected=%v retained=%v", projected.EnemyIDs, state.RetainedEnemyIDs)
			}
			// Ensure no duplicate actor IDs in state.Actors.
			seen := map[string]bool{}
			for _, a := range state.Actors {
				if seen[a.ID] {
					t.Fatalf("duplicate actor ID %s", a.ID)
				}
				seen[a.ID] = true
			}
			rooms.finishEncounterReplacement(&state, &projected)
			if err := r.ReconcileCombat(state, projected); err != nil {
				t.Fatal(err)
			}
			if len(r.Boxes) != len(tc.newBoxes) || r.Boxes[0].Name != tc.newBoxes[0].Name {
				t.Fatalf("boxes=%+v", r.Boxes)
			}
		})
	}
}

func TestEncounterReplacementMemberTails(t *testing.T) {
	r, _ := treasureCombatRun(t)
	state, frame, _, err := r.ProjectCombat("a")
	if err != nil {
		t.Fatal(err)
	}
	rooms := &roomPorts{}
	frame, err = r.adoptCombatRoom(&state, frame, rooms, func() error {
		r.Boxes = []TreasureBox{{ID: "new", Name: "黒い宝箱B", ItemID: "item-001"}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	old, next := findActor(state.Actors, "box-1"), findActor(state.Actors, "new")
	for _, box := range []*corebattle.LifetimeActor{old, next} {
		box.HP, box.MaxHP, box.MP, box.MaxMP = 500, 1000, 0, 1000
	}
	state.Fields.Default = "library"
	var field corebattle.NamedFieldContext
	field.TargetContext = frame
	rng := &queuedFloatRNG{t: t, floats: []float64{.99, 0}}
	if err := state.ApplyNamedFieldTail(&field, corebattle.NamedFieldTail{ResponseEnabled: true}, rng); err != nil {
		t.Fatal(err)
	}
	rng.done()
	if old.MP != 0 || next.MP != 27 {
		t.Errorf("library MP old=%d new=%d", old.MP, next.MP)
	}

	var tail corebattle.EquipmentTailContext
	tail.TargetContext, tail.Item195Activated, tail.Snapshot.Item206 = frame, true, true
	tail.Completion = corebattle.LifetimeCompletion{Accepted: true, ActorID: "a", EnemiesRemain: true}
	// Trigger confusion on healing, then draw the last member for both damage rolls.
	rng.floats = []float64{0, .99, 0, 0, .99, .99, 0, 0}
	if err := state.ApplyEquipmentTail(&tail, "item-206-operation-tail", rng); err != nil {
		t.Fatal(err)
	}
	rng.done()
	if old.HP != 500 || next.HP != 634 || tail.DamageCalls != 1 {
		t.Fatalf("item-206 HP old=%d new=%d damage calls=%d", old.HP, next.HP, tail.DamageCalls)
	}
}
