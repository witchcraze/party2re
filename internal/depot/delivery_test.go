package depot_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/depot"
)

type mockDepotRepo struct {
	depot   depot.Depot
	findErr error
	saveErr error
	saves   int
}

func (m *mockDepotRepo) FindByCharacterIDForUpdate(context.Context, string) (depot.Depot, error) {
	return m.depot, m.findErr
}

func (m *mockDepotRepo) Save(_ context.Context, dep depot.Depot) error {
	if m.saveErr != nil {
		return m.saveErr
	}
	m.depot = dep
	m.saves++
	return nil
}

func treasure(t *testing.T, ids ...string) []item.Instance {
	t.Helper()
	out := make([]item.Instance, len(ids))
	for i, id := range ids {
		inst, err := item.NewInstance(id, 1)
		if err != nil {
			t.Fatal(err)
		}
		out[i] = inst
	}
	return out
}

func definitionIDs(items []item.Instance) string {
	ids := []string{}
	for _, inst := range items {
		ids = append(ids, inst.DefinitionID)
	}
	return fmt.Sprint(ids)
}

// Treasure fills the Depot at the capacity of the current job level and is lost
// after that, without joining an equal item (_npc_action.cgi:73–75).
func TestStoreTreasure(t *testing.T) {
	for _, tc := range []struct {
		name         string
		jobLevel     int
		used         int // rows of item-001 and four other items, saved at capacity 5
		found        []string
		stored, lost string
		saves, rows  int
	}{
		{"space left", 0, 4, []string{"weapon-01"}, "[weapon-01]", "[]", 1, 5},
		{"last space, then lost", 0, 4, []string{"weapon-01", "armor-01"}, "[weapon-01]", "[armor-01]", 1, 5},
		{"full", 0, 5, []string{"weapon-01"}, "[]", "[weapon-01]", 0, 5},
		{"full with the same item", 0, 5, []string{"item-001"}, "[]", "[item-001]", 0, 5},
		{"capacity grown since the last save", 10, 5, []string{"weapon-01"}, "[weapon-01]", "[]", 1, 6},
		{"nothing found", 0, 0, nil, "[]", "[]", 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dep, err := depot.NewDepotWithCapacity("char-1", 0, 0, 0)
			if err != nil {
				t.Fatal(err)
			}
			for i := range tc.used {
				dep.AppendDelivery(item.Instance{ID: fmt.Sprintf("row-%d", i), DefinitionID: fmt.Sprintf("item-00%d", i+1), Quantity: 1})
			}
			repo := &mockDepotRepo{depot: dep}
			stored, lost, err := depot.StoreTreasure(t.Context(), repo, corecharacter.Character{ID: "char-1", JobLevel: tc.jobLevel}, treasure(t, tc.found...))
			if err != nil || definitionIDs(stored) != tc.stored || definitionIDs(lost) != tc.lost {
				t.Fatalf("stored %s, lost %s, %v; want %s and %s", definitionIDs(stored), definitionIDs(lost), err, tc.stored, tc.lost)
			}
			if repo.saves != tc.saves || len(repo.depot.Items) != tc.rows {
				t.Fatalf("%d saves and %d rows, want %d and %d", repo.saves, len(repo.depot.Items), tc.saves, tc.rows)
			}
		})
	}

	t.Run("first Depot", func(t *testing.T) {
		repo := &mockDepotRepo{findErr: depot.ErrNotFound}
		stored, _, err := depot.StoreTreasure(t.Context(), repo, corecharacter.Character{ID: "char-1", JobLevel: 2}, treasure(t, "weapon-01"))
		if err != nil || len(stored) != 1 || repo.depot.Capacity != 15 {
			t.Fatalf("stored %+v at capacity %d, %v", stored, repo.depot.Capacity, err)
		}
	})
	t.Run("storage failures", func(t *testing.T) {
		down := errors.New("depot down")
		for _, repo := range []*mockDepotRepo{{findErr: down}, {findErr: depot.ErrNotFound, saveErr: down}} {
			if stored, lost, err := depot.StoreTreasure(t.Context(), repo, corecharacter.Character{ID: "char-1"}, treasure(t, "weapon-01")); !errors.Is(err, down) || stored != nil || lost != nil {
				t.Fatalf("%v, %v, %v", stored, lost, err)
			}
		}
	})
}

// Only a tool enters the hand, and only an empty tool hand (_npc_action.cgi:66–72).
func TestAcceptsTreasure(t *testing.T) {
	for _, tc := range []struct {
		name, held, found string
		want              bool
	}{
		{"tool, empty hands", "", "item-001", true},
		{"tool, weapon held", "weapon-02", "item-001", true},
		{"tool, other tool held", "item-002", "item-001", false},
		{"tool, same tool held", "item-001", "item-001", false},
		{"weapon, empty hands", "", "weapon-01", false},
		{"armor, tool held", "item-001", "armor-01", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inv, err := coreinventory.New("char-1")
			if err != nil {
				t.Fatal(err)
			}
			if tc.held != "" {
				if err := inv.Add(treasure(t, tc.held)[0]); err != nil {
					t.Fatal(err)
				}
			}
			if got := depot.AcceptsTreasure(&inv, tc.found); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}
