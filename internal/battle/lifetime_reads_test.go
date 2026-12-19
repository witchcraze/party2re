package battle_test

import (
	"context"
	"errors"
	"testing"

	"github.com/witchcraze/party2re/internal/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	corejob "github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/customskill"
)

// sequenceInvRepo returns its inventories in order, simulating a bag that
// changes between reads, and counts every read.
type sequenceInvRepo struct {
	*mockInvRepo
	reads []coreinventory.Inventory
	err   error
	count int
}

func (r *sequenceInvRepo) FindByCharacterID(context.Context, string) (coreinventory.Inventory, error) {
	r.count++
	if r.err != nil {
		return coreinventory.Inventory{}, r.err
	}
	return r.reads[min(r.count, len(r.reads))-1], nil
}

type countingCustomRepo struct {
	skills mockCustomSkillRepo
	count  int
}

func (r *countingCustomRepo) FindCustomSkill(ctx context.Context, id string) (*customskill.CustomSkill, error) {
	r.count++
	return r.skills.FindCustomSkill(ctx, id)
}

func inventoryHolding(t *testing.T, charID, defID string) coreinventory.Inventory {
	t.Helper()
	inv, err := coreinventory.New(charID)
	if err != nil {
		t.Fatal(err)
	}
	instance, err := coreitem.NewInstance(defID, 1)
	if err != nil {
		t.Fatal(err)
	}
	inv.Items = append(inv.Items, instance)
	return inv
}

func TestLifetimeActorReadsInventoryAndCustomSkillOnce(t *testing.T) {
	chars := newMockCharRepo()
	char := corecharacter.Character{ID: "once", JobID: "job-78", Stats: corecharacter.Stats{HP: 100, MaxHP: 100}}
	chars.characters[char.ID] = char
	// A slotless halo is both the combat hand and the held tool; the second
	// read would report a different tool if the builder read the bag again.
	invs := &sequenceInvRepo{mockInvRepo: newMockInvRepo(), reads: []coreinventory.Inventory{
		inventoryHolding(t, char.ID, "item-188"),
		inventoryHolding(t, char.ID, "item-001"),
	}}
	customs := &countingCustomRepo{skills: mockCustomSkillRepo{char.ID: {Name: "custom", CMP: 1}}}
	svc := battle.NewService(
		battle.WithCharacterRepository(chars),
		battle.WithInventoryRepository(invs),
		battle.WithCustomSkillRepository(customs),
		battle.WithJobHistoryRepository(&historyReadStub{err: corejob.ErrCharacterJobNotFound}),
	)
	actor, err := svc.BuildLifetimeActor(context.Background(), char.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if invs.count != 1 || customs.count != 1 {
		t.Fatalf("inventory reads = %d, custom-skill reads = %d; want 1 each", invs.count, customs.count)
	}
	if actor.Gear == nil || actor.Gear.AccessoryID != "item-188" || actor.HeldToolID == nil || *actor.HeldToolID != "item-188" || actor.Custom == nil {
		t.Fatalf("gear = %v, held = %v, custom = %v; want both hands from the one read", actor.Gear, actor.HeldToolID, actor.Custom)
	}

	readErr := errors.New("inventory read failed")
	invs.err, invs.count, customs.count = readErr, 0, 0
	if _, err := svc.BuildLifetimeActor(context.Background(), char.ID, ""); !errors.Is(err, readErr) || invs.count != 1 || customs.count != 0 {
		t.Fatalf("error = %v, inventory reads = %d, custom-skill reads = %d", err, invs.count, customs.count)
	}
}

func TestParticipantReadsInventoryOnceWithoutCustomSkill(t *testing.T) {
	chars := newMockCharRepo()
	char := corecharacter.Character{ID: "solo", JobID: "job-78", Stats: corecharacter.Stats{HP: 100, MaxHP: 100}}
	chars.characters[char.ID] = char
	invs := &sequenceInvRepo{mockInvRepo: newMockInvRepo(), reads: []coreinventory.Inventory{inventoryHolding(t, char.ID, "item-188")}}
	customs := &countingCustomRepo{}
	svc := battle.NewService(battle.WithCharacterRepository(chars), battle.WithInventoryRepository(invs), battle.WithCustomSkillRepository(customs))
	if _, err := svc.BuildParticipant(context.Background(), char.ID); err != nil || invs.count != 1 || customs.count != 0 {
		t.Fatalf("error = %v, inventory reads = %d, custom-skill reads = %d", err, invs.count, customs.count)
	}
	readErr := errors.New("inventory read failed")
	invs.err = readErr
	if _, err := svc.BuildParticipant(context.Background(), char.ID); !errors.Is(err, readErr) {
		t.Fatalf("error = %v, want %v", err, readErr)
	}
}
