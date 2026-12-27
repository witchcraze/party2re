package depot

import (
	"context"
	"errors"
	"reflect"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/placelog"
)

type nameLookup func(string) (corecharacter.Character, error)

func (l nameLookup) FindByName(_ context.Context, name string) (corecharacter.Character, error) {
	return l(name)
}

func TestSendsRefuseAnUnresolvedRecipientWithoutMovingAssets(t *testing.T) {
	ctx, failure := context.Background(), errors.New("name lookup failed")
	names := nameLookup(func(name string) (corecharacter.Character, error) {
		switch name {
		case "Gone": // deleted between the lookup and the lock
			return corecharacter.Character{ID: "gone", Name: name}, nil
		case "Broken":
			return corecharacter.Character{}, failure
		}
		return corecharacter.Character{}, corecharacter.ErrNotFound
	})
	for name, want := range map[string]error{
		"Nobody":    placelog.RecipientNotFoundError{Name: "Nobody"},
		"bad name!": placelog.RecipientNotFoundError{Name: "bad name!"},
		"":          placelog.RecipientNotFoundError{},
		"Gone":      placelog.RecipientNotFoundError{Name: "Gone"},
		"Broken":    failure,
	} {
		depots, chars, invs := newMemoryDepotRepo(), newMemoryCharRepo(), newMemoryInvRepo()
		chars.characters["hero"] = corecharacter.Character{ID: "hero", Name: "Hero", Money: 1000}
		inv := coreinventory.Inventory{CharacterID: "hero", Items: []item.Instance{{ID: "sword", DefinitionID: "wea-01", Quantity: 1}}}
		invs.inventories["hero"] = inv
		svc, err := newDepotTestService(depots, chars, invs, &memoryTxProvider{}, WithRemittanceRepository(depots), WithCharacterNames(names))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.SendMoney(ctx, "hero", name, 100); err != want {
			t.Errorf("SendMoney to %q = %v, want %v", name, err, want)
		}
		if _, err := svc.SendItem(ctx, "hero", name, "sword"); err != want {
			t.Errorf("SendItem to %q = %v, want %v", name, err, want)
		}
		held, _ := svc.PendingRemittances(ctx, "gone")
		if chars.characters["hero"].Money != 1000 || !reflect.DeepEqual(invs.inventories["hero"], inv) || len(depots.depots) != 0 || len(held) != 0 {
			t.Errorf("refused send to %q moved assets", name)
		}
	}
}

func TestSendsDoNotBlameTheRecipientForAMissingSender(t *testing.T) {
	ctx := context.Background()
	for _, senderID := range []string{"a-gone", "z-gone"} { // locked before and after the recipient
		depots, chars, invs := newMemoryDepotRepo(), newMemoryCharRepo(), newMemoryInvRepo()
		chars.characters["friend"] = corecharacter.Character{ID: "friend", Name: "Friend"}
		svc, err := newDepotTestService(depots, chars, invs, &memoryTxProvider{}, WithRemittanceRepository(depots))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.SendMoney(ctx, senderID, "Friend", 100); !errors.Is(err, corecharacter.ErrNotFound) {
			t.Errorf("SendMoney from %s = %v, want ErrNotFound", senderID, err)
		}
		if _, err := svc.SendItem(ctx, senderID, "Friend", "sword"); !errors.Is(err, corecharacter.ErrNotFound) {
			t.Errorf("SendItem from %s = %v, want ErrNotFound", senderID, err)
		}
	}
}
