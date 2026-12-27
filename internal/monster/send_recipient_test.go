package monster_test

import (
	"context"
	"errors"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/monster"
	"github.com/witchcraze/party2re/internal/placelog"
)

type nameLookup func(string) (corecharacter.Character, error)

func (l nameLookup) FindByName(_ context.Context, name string) (corecharacter.Character, error) {
	return l(name)
}

func TestSendMonsterRefusesAnUnresolvedRecipientWithoutMovingIt(t *testing.T) {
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
	chars, monsters := newMockCharacterRepo(), newMockMonsterRepo()
	chars.characters["hero"] = corecharacter.Character{ID: "hero", Name: "Hero"}
	gift := monster.MonsterInstance{ID: "gift", CharacterID: "hero", MonsterID: "slime", CustomName: "gift", Location: monster.LocationBox}
	monsters.monsters["gift"] = gift
	svc, err := monster.NewService(chars, monsters, monster.WithTransactionProvider(&mockTxProvider{}), monster.WithCharacterNames(names))
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]error{
		"Nobody":    placelog.RecipientNotFoundError{Name: "Nobody"},
		"bad name!": placelog.RecipientNotFoundError{Name: "bad name!"},
		"Gone":      placelog.RecipientNotFoundError{Name: "Gone"},
		"Broken":    failure,
	} {
		if _, _, err := svc.SendMonster(context.Background(), "hero", name, "gift"); err != want {
			t.Errorf("SendMonster to %q = %v, want %v", name, err, want)
		}
		if monsters.monsters["gift"] != gift {
			t.Fatalf("refused gift to %q moved it: %+v", name, monsters.monsters["gift"])
		}
	}
}
