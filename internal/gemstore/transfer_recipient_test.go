package gemstore_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/gemstore"
	"github.com/witchcraze/party2re/internal/placelog"
)

type nameLookup func(string) (corecharacter.Character, error)

func (l nameLookup) FindByName(_ context.Context, name string) (corecharacter.Character, error) {
	return l(name)
}

func TestSendGemRefusesAnUnresolvedRecipientWithoutMovingTheGem(t *testing.T) {
	failure := errors.New("name lookup failed")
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
		"Gone":      placelog.RecipientNotFoundError{Name: "Gone"},
		"Broken":    failure,
	} {
		boxes := boxHolding("hero", "gem_atk_1")
		before := boxes.boxes["hero"]
		svc, _ := gemStoreWith(t, boxes, newMockDepotRepo(), gemstore.WithCharacterNames(names))
		if _, err := svc.SendGem(context.Background(), "hero", name, "a"); err != want {
			t.Errorf("SendGem to %q = %v, want %v", name, err, want)
		}
		if !reflect.DeepEqual(boxes.boxes, map[string]gemstore.GemBox{"hero": before}) {
			t.Errorf("refused send to %q moved the gem: %+v", name, boxes.boxes)
		}
	}
}
