package battle_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreequipment "github.com/witchcraze/party2re/internal/core/equipment"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	corejob "github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/core/random"
	"github.com/witchcraze/party2re/internal/economy"
)

func TestLifetimeGearUsesEquippedIdentities(t *testing.T) {
	chars, inventory, equipment := newMockCharRepo(), newMockInvRepo(), newMockEquipRepo()
	char := corecharacter.Character{ID: "gear", JobID: "job-01", Stats: corecharacter.Stats{HP: 100, MaxHP: 100, Attack: 100, Defense: 100, Agility: 100}}
	chars.characters[char.ID] = char
	inv, err := coreinventory.New(char.ID)
	if err != nil {
		t.Fatal(err)
	}
	equip, err := coreequipment.New(char.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"weapon-35", "item-143"} {
		instance, err := coreitem.NewInstance(id, 1)
		if err != nil {
			t.Fatal(err)
		}
		if err := inv.Add(instance); err != nil {
			t.Fatal(err)
		}
		if id == "item-143" {
			equip.Slots[coreitem.SlotAccessory] = instance.ID
		}
	}
	if err := inventory.Save(context.Background(), inv); err != nil {
		t.Fatal(err)
	}
	if err := equipment.Save(context.Background(), equip); err != nil {
		t.Fatal(err)
	}
	svc := newService(t, battle.WithCharacterRepository(chars), battle.WithInventoryRepository(inventory), battle.WithEquipmentRepository(equipment), battle.WithJobHistoryRepository(&historyReadStub{err: corejob.ErrCharacterJobNotFound}))
	a, err := svc.BuildLifetimeActor(context.Background(), char.ID, "")
	if err != nil || !reflect.DeepEqual(a.ItemDefinitionIDs, []string{"item-143"}) || a.Gear == nil || a.Gear.WeaponID != "" || a.Gear.AccessoryID != "item-143" {
		t.Fatal(a, err)
	}
}

type historyReadStub struct {
	state corejob.CharacterJob
	err   error
}

func TestBuildLifetimeActorSnapshotsRowRewards(t *testing.T) {
	chars := newMockCharRepo()
	char := corecharacter.Character{ID: "hero", JobID: "job-01", Level: 21, JobLevel: 2, Stats: corecharacter.Stats{HP: 100, MaxHP: 100}}
	chars.characters[char.ID] = char
	svc := newService(t, battle.WithCharacterRepository(chars), battle.WithJobHistoryRepository(&historyReadStub{err: corejob.ErrCharacterJobNotFound}))
	a, err := svc.BuildLifetimeActor(t.Context(), char.ID, "")
	if err != nil || a.ExperienceReward != 23 || a.GoldReward != 10 {
		t.Fatalf("row rewards = %d EXP / %d gold, error %v; want 23 EXP / 10 gold", a.ExperienceReward, a.GoldReward, err)
	}
}

func ptr(s string) *string {
	return &s
}

func TestLifetimeHeldToolPreservesKnownAndUnknownHands(t *testing.T) {
	tests := []struct {
		name         string
		items        []string
		equipSlot    coreitem.Slot
		equipIndex   int
		wantHeld     *string
		wantWeaponID string
		wantArmorID  string
	}{
		{
			name:     "empty inventory proves empty tool hand",
			items:    nil,
			wantHeld: ptr(""),
		},
		{
			name:     "single tool proves held tool",
			items:    []string{"item-001"},
			wantHeld: ptr("item-001"),
		},
		{
			name:       "single accessory proves held accessory",
			items:      []string{"item-012"},
			equipSlot:  coreitem.SlotAccessory,
			equipIndex: 0,
			wantHeld:   ptr("item-012"),
		},
		{
			name:       "off-hand shield is a combat item",
			items:      []string{"item-161"},
			equipSlot:  coreitem.SlotOffHand,
			equipIndex: 0,
			wantHeld:   ptr("item-161"),
		},
		{
			name:     "slotless halo is a combat item",
			items:    []string{"item-188"},
			wantHeld: ptr("item-188"),
		},
		{
			name:     "slotless amulet is a combat item",
			items:    []string{"item-193"},
			wantHeld: ptr("item-193"),
		},
		{
			name:         "single equipped weapon proves an empty tool hand",
			items:        []string{"weapon-01"},
			equipSlot:    coreitem.SlotMainHand,
			equipIndex:   0,
			wantHeld:     ptr(""),
			wantWeaponID: "weapon-01",
		},
		{
			name:        "single equipped armor proves an empty tool hand",
			items:       []string{"armor-01"},
			equipSlot:   coreitem.SlotBody,
			equipIndex:  0,
			wantHeld:    ptr(""),
			wantArmorID: "armor-01",
		},
		{
			name:     "two tool-hand rows break the hand invariant and stay unknown",
			items:    []string{"item-001", "item-002"},
			wantHeld: nil,
		},
		{
			name:         "equipped weapon beside a tool proves that tool",
			items:        []string{"weapon-01", "item-001"},
			equipSlot:    coreitem.SlotMainHand,
			equipIndex:   0,
			wantHeld:     ptr("item-001"),
			wantWeaponID: "weapon-01",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			chars, invs, equips := newMockCharRepo(), newMockInvRepo(), newMockEquipRepo()
			char := corecharacter.Character{ID: "hand", JobID: "job-78", Stats: corecharacter.Stats{HP: 100, MaxHP: 100}}
			chars.characters[char.ID] = char
			inv, err := coreinventory.New(char.ID)
			if err != nil {
				t.Fatal(err)
			}
			equip, err := coreequipment.New(char.ID)
			if err != nil {
				t.Fatal(err)
			}
			for i, defID := range tt.items {
				tool, err := coreitem.NewInstance(defID, 1)
				if err != nil {
					t.Fatal(err)
				}
				inv.Items = append(inv.Items, tool)
				if tt.equipSlot != "" && i == tt.equipIndex {
					equip.Slots[tt.equipSlot] = tool.ID
				}
			}
			if err := invs.Save(context.Background(), inv); err != nil {
				t.Fatal(err)
			}
			if err := equips.Save(context.Background(), equip); err != nil {
				t.Fatal(err)
			}
			svc := newService(t,
				battle.WithCharacterRepository(chars),
				battle.WithInventoryRepository(invs),
				battle.WithEquipmentRepository(equips),
				battle.WithJobHistoryRepository(&historyReadStub{err: corejob.ErrCharacterJobNotFound}),
			)
			actor, err := svc.BuildLifetimeActor(context.Background(), char.ID, "")
			if err != nil {
				t.Fatal(err)
			}
			if tt.wantWeaponID != "" && (actor.Gear == nil || actor.Gear.WeaponID != tt.wantWeaponID) {
				t.Fatalf("Gear.WeaponID = %v, want %v", actor.Gear, tt.wantWeaponID)
			}
			if tt.wantArmorID != "" && (actor.Gear == nil || actor.Gear.ArmorID != tt.wantArmorID) {
				t.Fatalf("Gear.ArmorID = %v, want %v", actor.Gear, tt.wantArmorID)
			}
			wantAccessory := ""
			if tt.wantHeld != nil {
				wantAccessory = *tt.wantHeld
			}
			if actor.Gear == nil || actor.Gear.AccessoryID != wantAccessory ||
				(wantAccessory != "" && !slices.Contains(actor.ItemDefinitionIDs, wantAccessory)) {
				t.Fatalf("combat hand = %v, identities = %v, want %q", actor.Gear, actor.ItemDefinitionIDs, wantAccessory)
			}
			if tt.wantHeld == nil {
				if actor.HeldToolID != nil {
					t.Fatalf("HeldToolID = %v, want nil", *actor.HeldToolID)
				}
			} else {
				if actor.HeldToolID == nil || *actor.HeldToolID != *tt.wantHeld {
					t.Fatalf("HeldToolID = %v, want %v", actor.HeldToolID, *tt.wantHeld)
				}
				copy := actor.Clone()
				*copy.HeldToolID = "item-002"
				if *actor.HeldToolID != *tt.wantHeld {
					t.Fatal("clone shares held tool", actor)
				}
			}
		})
	}
}

type noDraws struct{ t *testing.T }

func (d noDraws) Intn(int) int     { d.t.Fatal("unexpected RNG call"); return 0 }
func (d noDraws) Float64() float64 { d.t.Fatal("unexpected RNG call"); return 0 }

func TestLifetimeUnknownHeldToolRejectsScavengingAdmission(t *testing.T) {
	// Two tool-hand rows break the hand-field invariant, so the hand is unknown.
	chars, invs, equips := newMockCharRepo(), newMockInvRepo(), newMockEquipRepo()
	char := corecharacter.Character{ID: "scavenger", JobID: "job-78", Stats: corecharacter.Stats{HP: 100, MaxHP: 100, Attack: 10, Defense: 10, Agility: 10}}
	chars.characters[char.ID] = char
	inv, _ := coreinventory.New(char.ID)
	for _, defID := range []string{"item-001", "item-002"} {
		itemInst, _ := coreitem.NewInstance(defID, 1)
		inv.Items = append(inv.Items, itemInst)
	}
	_ = invs.Save(context.Background(), inv)

	svc := newService(t,
		battle.WithCharacterRepository(chars),
		battle.WithInventoryRepository(invs),
		battle.WithEquipmentRepository(equips),
		battle.WithJobHistoryRepository(&historyReadStub{err: corejob.ErrCharacterJobNotFound}),
	)
	actor, err := svc.BuildLifetimeActor(context.Background(), char.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if actor.HeldToolID != nil {
		t.Fatalf("expected nil HeldToolID, got %v", *actor.HeldToolID)
	}

	target := actor.Clone()
	target.ID = "enemy"
	target.TeamID = "enemy"
	state := corebattle.LifetimeState{Actors: []corebattle.LifetimeActor{actor, target}}

	assets := corebattle.JobAssets{
		RequesterID:   char.ID,
		Wallet:        100,
		HeldToolID:    actor.HeldToolID, // nil!
		HelperToolIDs: []int{},
		AddWallet:     economy.SafeAdd,
	}
	ctx := corebattle.JobAssetContext{
		DamageContext: corebattle.DamageContext{
			EffectContext: corebattle.EffectContext{
				TargetContext: corebattle.TargetContext{
					ActorID:  char.ID,
					PartyIDs: []string{char.ID},
					EnemyIDs: []string{"enemy"},
				},
			},
			GuaranteedHit: true,
		},
		Arguments: []string{"enemy"},
		Assets:    &assets,
	}

	err = state.ApplyJobAssets(&ctx, "job-78-entry-5", noDraws{t})
	if !errors.Is(err, corebattle.ErrInternal) {
		t.Fatalf("expected ErrInternal, got %v", err)
	}
	if assets.Wallet != 100 {
		t.Fatalf("wallet modified on error: %d", assets.Wallet)
	}
	if state.Actors[0].HP != 100 {
		t.Fatalf("HP modified on error: %d", state.Actors[0].HP)
	}
}

func (r *historyReadStub) FindByCharacterID(context.Context, string) (corejob.CharacterJob, error) {
	return r.state, r.err
}

func TestBuildLifetimeActorHistoryIsReadOnly(t *testing.T) {
	chars := newMockCharRepo()
	char := corecharacter.Character{ID: "self", JobID: "job-82", SP: 111, OldJobID: "job-36", OldSP: 100, Stats: corecharacter.Stats{HP: 100, MaxHP: 100, Attack: 10, Defense: 10, Agility: 10}}
	chars.characters[char.ID] = char
	history := &historyReadStub{state: corejob.CharacterJob{CharacterID: char.ID, CurrentJobID: char.JobID, History: []corejob.Change{{FromJobID: "job-01", ToJobID: "job-02"}}, MasteredJobs: []string{"job-03"}, MasteredJobSP: map[string]int{"job-03": 80}, RecordedJobSP: map[string]int{"job-01": 17, "job-03": 20}}}
	svc := newService(t, battle.WithCharacterRepository(chars), battle.WithJobHistoryRepository(history))
	a, err := svc.BuildLifetimeActor(context.Background(), char.ID, "native.svg")
	if err != nil || a.Jobs.JobID != "job-82" || a.Jobs.SP != 111 || a.Jobs.OldSP != 100 || a.OriginalJobs != a.Jobs || a.Icon != "native.svg" || a.NPC || a.Hit != 95 || a.Tension != 1 || a.JobHistory["job-02"] != nil || *a.JobHistory["job-01"] != 17 || *a.JobHistory["job-03"] != 20 {
		t.Fatal(a, err)
	}
	s := corebattle.LifetimeState{Actors: []corebattle.LifetimeActor{a}}
	c := corebattle.TransformationContext{EffectContext: corebattle.EffectContext{TargetContext: corebattle.TargetContext{ActorID: char.ID, PartyIDs: []string{char.ID}}}, RequesterGender: "m"}
	if _, err := s.ApplyTransformation(&c, "tool-168-memory", "job-01", random.Default()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyTransformation(&c, "job-82-form", "", random.Default()); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(chars.characters[char.ID], char) || history.state.RecordedJobSP["job-01"] != 17 || history.state.CurrentJobID != "job-82" || len(history.state.History) != 1 {
		t.Fatal("temporary identity escaped to permanent state", history.state, chars.characters[char.ID])
	}
	// Snapshot pointers never alias a repository-owned map value.
	*s.Actors[0].JobHistory["job-01"] = 99
	if history.state.RecordedJobSP["job-01"] != 17 {
		t.Fatal(history.state)
	}
	history.err = errors.New("history read failure")
	if _, err := svc.BuildLifetimeActor(context.Background(), char.ID, ""); !errors.Is(err, history.err) {
		t.Fatal(err)
	}
	history.err = corejob.ErrCharacterJobNotFound
	chars.characters[char.ID] = char
	char.Stats.HP = 0
	chars.characters[char.ID] = char
	missing, err := svc.BuildLifetimeActor(context.Background(), char.ID, "")
	if err != nil || missing.JobHistory != nil || missing.HP != 0 {
		t.Fatal(missing, err)
	}
}

func TestLifetimeHistoryIgnoresMigratedPointsWithoutRecords(t *testing.T) {
	chars := newMockCharRepo()
	char := corecharacter.Character{ID: "self", JobID: "job-82", SP: 111, OldJobID: "job-36", OldSP: 100, Stats: corecharacter.Stats{HP: 100, MaxHP: 100, Attack: 10, Defense: 10, Agility: 10}}
	chars.characters[char.ID] = char
	history := &historyReadStub{state: corejob.CharacterJob{CharacterID: char.ID, CurrentJobID: char.JobID, RecordedJobSP: map[string]int{"job-82": 111, "job-36": 100, "job-01": 0}, History: []corejob.Change{{FromJobID: "job-01", ToJobID: "job-82"}, {FromJobID: "job-02", ToJobID: "job-82"}}, MasteredJobs: []string{"job-03"}}}
	svc := newService(t, battle.WithCharacterRepository(chars), battle.WithJobHistoryRepository(history))
	a, err := svc.BuildLifetimeActor(context.Background(), char.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"job-82", "job-36"} {
		if _, recorded := a.JobHistory[id]; recorded {
			t.Fatal("migrated points became history", id, a)
		}
	}
	if sp, recorded := a.JobHistory["job-01"]; !recorded || sp == nil || *sp != 0 {
		t.Fatal("recorded zero lost", a)
	}
	for _, id := range []string{"job-02", "job-03"} {
		if sp, recorded := a.JobHistory[id]; !recorded || sp != nil {
			t.Fatal("unknown recorded SP lost", id, a)
		}
	}
}

type stubAppearanceProvider struct {
	icons map[string]string
	err   error
}

func (s *stubAppearanceProvider) GetActiveAppearance(_ context.Context, characterID string) (string, error) {
	if s.err != nil {
		return "", s.err
	}
	return s.icons[characterID], nil
}

func TestBuildLifetimeActor_ResolvesWornAndJobAppearance(t *testing.T) {
	chars := newMockCharRepo()
	worn := corecharacter.Character{ID: "char-worn", JobID: "job-01", Gender: corecharacter.GenderMale, Stats: corecharacter.Stats{HP: 100, MaxHP: 100}}
	unworn := corecharacter.Character{ID: "char-unworn", JobID: "job-03", Gender: corecharacter.GenderFemale, Stats: corecharacter.Stats{HP: 100, MaxHP: 100}}
	noGender := corecharacter.Character{ID: "char-nogender", JobID: "job-01", Stats: corecharacter.Stats{HP: 100, MaxHP: 100}}
	chars.characters[worn.ID] = worn
	chars.characters[unworn.ID] = unworn
	chars.characters[noGender.ID] = noGender

	appearances := &stubAppearanceProvider{icons: map[string]string{worn.ID: "chr_012"}}
	svc := newService(t,
		battle.WithCharacterRepository(chars),
		battle.WithJobHistoryRepository(&historyReadStub{err: corejob.ErrCharacterJobNotFound}),
		battle.WithAppearanceProvider(appearances),
	)

	a, err := svc.BuildLifetimeActor(context.Background(), worn.ID, "")
	if err != nil || a.Icon != "chr_012" {
		t.Fatalf("worn actor icon = %q, err = %v; want chr_012", a.Icon, err)
	}
	a, err = svc.BuildLifetimeActor(context.Background(), unworn.ID, "")
	if err != nil || a.Icon != "job_3_f" {
		t.Fatalf("unworn actor icon = %q, err = %v; want job_3_f", a.Icon, err)
	}
	a, err = svc.BuildLifetimeActor(context.Background(), noGender.ID, "")
	if err != nil || a.Icon != battle.DefaultActorIcon {
		t.Fatalf("no-gender actor icon = %q, err = %v; want %q", a.Icon, err, battle.DefaultActorIcon)
	}
	a, err = svc.BuildLifetimeActor(context.Background(), worn.ID, "chr_050")
	if err != nil || a.Icon != "chr_050" {
		t.Fatalf("explicit actor icon = %q, err = %v; want chr_050", a.Icon, err)
	}

	appearances.err = errors.New("valkey error")
	if _, err := svc.BuildLifetimeActor(context.Background(), worn.ID, ""); !errors.Is(err, appearances.err) {
		t.Fatalf("failing appearance provider err = %v, want %v", err, appearances.err)
	}
}

func TestBuildLifetimeActorDrawsInitialCMPThreshold(t *testing.T) {
	for _, tc := range []struct {
		name     string
		rngVal   int
		wantNeed int
	}{
		{"lower bound", 0, 3},
		{"upper bound", 6, 9},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chars := newMockCharRepo()
			char := corecharacter.Character{ID: "cmp-hero", JobID: "job-01", Stats: corecharacter.Stats{HP: 100, MaxHP: 100}}
			chars.characters[char.ID] = char
			svc := newService(t,
				battle.WithCharacterRepository(chars),
				battle.WithRandomSource(mockRNG{val: tc.rngVal}),
				battle.WithJobHistoryRepository(&historyReadStub{err: corejob.ErrCharacterJobNotFound}),
			)
			a, err := svc.BuildLifetimeActor(context.Background(), char.ID, "")
			if err != nil {
				t.Fatalf("BuildLifetimeActor: %v", err)
			}
			if a.CMPCharge != 0 || a.CMPNeedCharge != tc.wantNeed {
				t.Fatalf("initial CMP charge/threshold = %d/%d, want 0/%d", a.CMPCharge, a.CMPNeedCharge, tc.wantNeed)
			}

			// Persisted row keeps its drawn threshold across reload without redrawing.
			raw, err := json.Marshal(a)
			if err != nil {
				t.Fatal(err)
			}
			var reloaded corebattle.LifetimeActor
			if err := json.Unmarshal(raw, &reloaded); err != nil {
				t.Fatal(err)
			}
			if reloaded.CMPCharge != 0 || reloaded.CMPNeedCharge != tc.wantNeed {
				t.Fatalf("reloaded CMP charge/threshold = %d/%d, want 0/%d", reloaded.CMPCharge, reloaded.CMPNeedCharge, tc.wantNeed)
			}

			// CMP does not recover before the drawn threshold is reached.
			for step := 1; step <= tc.wantNeed; step++ {
				if reloaded.AdvanceCMP(5, 9) {
					t.Fatalf("step %d/%d recharged early", step, tc.wantNeed)
				}
				if reloaded.CMPCharge != step {
					t.Fatalf("step %d charge = %d, want %d", step, reloaded.CMPCharge, step)
				}
			}
			if !reloaded.AdvanceCMP(5, 7) || reloaded.CMPCharge != 0 || reloaded.CMPNeedCharge != 7 {
				t.Fatalf("post-threshold AdvanceCMP failed: charge=%d need=%d", reloaded.CMPCharge, reloaded.CMPNeedCharge)
			}
		})
	}
}
