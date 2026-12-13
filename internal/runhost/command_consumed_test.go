package runhost

import (
	"context"
	"errors"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/item"
)

type stubConsumedInventories struct {
	byChar map[string]coreinventory.Inventory
	err    error
}

func (s stubConsumedInventories) FindByCharacterID(_ context.Context, id string) (coreinventory.Inventory, error) {
	if s.err != nil {
		return coreinventory.Inventory{}, s.err
	}
	return s.byChar[id], nil
}

func (s stubConsumedInventories) FindByCharacterIDForUpdate(ctx context.Context, id string) (coreinventory.Inventory, error) {
	return s.FindByCharacterID(ctx, id)
}

func (s stubConsumedInventories) Save(context.Context, coreinventory.Inventory) error {
	return nil
}

func TestResolveConsumed(t *testing.T) {
	ctx := context.Background()
	r := &State{Roster: []string{"member"}}
	amulet := item.Instance{ID: "inst-193", DefinitionID: "item-193", Quantity: 1}
	weapon := item.Instance{ID: "inst-wea", DefinitionID: "weapon-01", Quantity: 1}
	herb := item.Instance{ID: "inst-herb", DefinitionID: "item-001", Quantity: 1}
	repoErr := errors.New("inventory read failed")

	t.Run("resolves definition-only held item beside non-hand gear", func(t *testing.T) {
		svc := &Service[testRun, *testRun]{cfg: Config[testRun]{Common: Common{Inventories: stubConsumedInventories{
			byChar: map[string]coreinventory.Inventory{
				"member": {CharacterID: "member", Items: []item.Instance{weapon, amulet}},
			},
		}}}}
		consumed := map[string][]corebattle.ConsumedItem{
			"member": {{ID: "item-193", Quantity: 1}},
		}
		if err := svc.resolveConsumed(ctx, r, "actor", consumed); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got := consumed["member"][0].InstanceID; got != "inst-193" {
			t.Fatalf("InstanceID = %q, want %q", got, "inst-193")
		}
	})

	t.Run("preserves concrete entry without reading inventory", func(t *testing.T) {
		svc := &Service[testRun, *testRun]{}
		consumed := map[string][]corebattle.ConsumedItem{
			"actor": {{ID: "item-001", InstanceID: "inst-herb", Quantity: 1}},
		}
		if err := svc.resolveConsumed(ctx, r, "actor", consumed); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got := consumed["actor"][0].InstanceID; got != "inst-herb" {
			t.Fatalf("InstanceID = %q, want %q", got, "inst-herb")
		}
	})

	cases := []struct {
		name     string
		invs     Inventories
		consumed map[string][]corebattle.ConsumedItem
		wantErr  error
	}{
		{
			name:     "outsider forbidden",
			invs:     stubConsumedInventories{},
			consumed: map[string][]corebattle.ConsumedItem{"outsider": {{ID: "item-193", Quantity: 1}}},
			wantErr:  ErrForbidden,
		},
		{
			name:     "non-positive quantity rejected",
			invs:     stubConsumedInventories{},
			consumed: map[string][]corebattle.ConsumedItem{"member": {{ID: "item-193", InstanceID: "inst-193", Quantity: 0}}},
			wantErr:  ErrConflict,
		},
		{
			name:     "definition-only quantity over one rejected",
			invs:     stubConsumedInventories{},
			consumed: map[string][]corebattle.ConsumedItem{"member": {{ID: "item-193", Quantity: 2}}},
			wantErr:  ErrConflict,
		},
		{
			name:     "definition-only empty id rejected",
			invs:     stubConsumedInventories{},
			consumed: map[string][]corebattle.ConsumedItem{"member": {{ID: "", Quantity: 1}}},
			wantErr:  ErrConflict,
		},
		{
			name:     "missing inventory config unavailable",
			invs:     nil,
			consumed: map[string][]corebattle.ConsumedItem{"member": {{ID: "item-193", Quantity: 1}}},
			wantErr:  ErrUnavailable,
		},
		{
			name:     "empty inventory rejects",
			invs:     stubConsumedInventories{byChar: map[string]coreinventory.Inventory{"member": {CharacterID: "member"}}},
			consumed: map[string][]corebattle.ConsumedItem{"member": {{ID: "item-193", Quantity: 1}}},
			wantErr:  ErrConflict,
		},
		{
			name:     "mismatched held tool rejects",
			invs:     stubConsumedInventories{byChar: map[string]coreinventory.Inventory{"member": {CharacterID: "member", Items: []item.Instance{herb}}}},
			consumed: map[string][]corebattle.ConsumedItem{"member": {{ID: "item-193", Quantity: 1}}},
			wantErr:  ErrConflict,
		},
		{
			name:     "ambiguous kind-3 hand rejects",
			invs:     stubConsumedInventories{byChar: map[string]coreinventory.Inventory{"member": {CharacterID: "member", Items: []item.Instance{amulet, herb}}}},
			consumed: map[string][]corebattle.ConsumedItem{"member": {{ID: "item-193", Quantity: 1}}},
			wantErr:  ErrConflict,
		},
		{
			name:     "duplicate definition-only entries reject",
			invs:     stubConsumedInventories{byChar: map[string]coreinventory.Inventory{"member": {CharacterID: "member", Items: []item.Instance{amulet}}}},
			consumed: map[string][]corebattle.ConsumedItem{"member": {{ID: "item-193", Quantity: 1}, {ID: "item-193", Quantity: 1}}},
			wantErr:  ErrConflict,
		},
		{
			name:     "colliding concrete and definition-only entries reject",
			invs:     stubConsumedInventories{byChar: map[string]coreinventory.Inventory{"member": {CharacterID: "member", Items: []item.Instance{amulet}}}},
			consumed: map[string][]corebattle.ConsumedItem{"member": {{ID: "item-193", InstanceID: "inst-193", Quantity: 1}, {ID: "item-193", Quantity: 1}}},
			wantErr:  ErrConflict,
		},
		{
			name:     "repository error propagates",
			invs:     stubConsumedInventories{err: repoErr},
			consumed: map[string][]corebattle.ConsumedItem{"member": {{ID: "item-193", Quantity: 1}}},
			wantErr:  repoErr,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := &Service[testRun, *testRun]{cfg: Config[testRun]{Common: Common{Inventories: tc.invs}}}
			if err := svc.resolveConsumed(ctx, r, "actor", tc.consumed); !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
		})
	}
}
