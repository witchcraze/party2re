package monster_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/monster"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/testutil/socialtest"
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
	svc, err := monster.NewService(chars, monsters, socialtest.Monster(), monster.WithTransactionProvider(&mockTxProvider{}), monster.WithCharacterNames(names))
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

// A recipient renamed between the lookup and the lock is reported by the current name.
func TestSendMonsterReportsTheLockedRecipientName(t *testing.T) {
	for _, recipientID := range []string{"a-peer", "z-peer", "hero"} { // locked before, after and as the sender
		names := nameLookup(func(string) (corecharacter.Character, error) {
			return corecharacter.Character{ID: recipientID, Name: "Old"}, nil
		})
		chars, monsters := newMockCharacterRepo(), newMockMonsterRepo()
		chars.characters["hero"] = corecharacter.Character{ID: "hero", Name: "Hero"}
		chars.characters[recipientID] = corecharacter.Character{ID: recipientID, Name: "New"}
		for i := range monster.BaseBoxCapacity - 1 {
			id := fmt.Sprintf("m%d", i)
			monsters.monsters[id] = monster.MonsterInstance{ID: id, CharacterID: recipientID, Location: monster.LocationBox}
		}
		for _, id := range []string{"gift", "extra"} {
			monsters.monsters[id] = monster.MonsterInstance{ID: id, CharacterID: "hero", Location: monster.LocationBox}
		}
		if recipientID == "hero" {
			delete(monsters.monsters, "m0")
			delete(monsters.monsters, "m1")
		}
		svc, err := monster.NewService(chars, monsters, socialtest.Monster(), monster.WithTransactionProvider(&mockTxProvider{}), monster.WithCharacterNames(names))
		if err != nil {
			t.Fatal(err)
		}
		if _, name, err := svc.SendMonster(context.Background(), "hero", "Old", "gift"); err != nil || name != "New" {
			t.Fatalf("gift to %s = %q, %v; want New", recipientID, name, err)
		}
		monsters.monsters["filler"] = monster.MonsterInstance{ID: "filler", CharacterID: recipientID, Location: monster.LocationBox}
		if _, _, err := svc.SendMonster(context.Background(), "hero", "Old", "extra"); err != (monster.RecipientBoxFullError{Name: "New"}) {
			t.Fatalf("full gift to %s = %v", recipientID, err)
		}
	}
}
