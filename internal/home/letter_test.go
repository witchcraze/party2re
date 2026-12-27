package home

import (
	"context"
	"errors"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/placelog"
)

type nameLookup func(string) (corecharacter.Character, error)

func (l nameLookup) FindByName(_ context.Context, name string) (corecharacter.Character, error) {
	return l(name)
}

func TestSendLetterToResolvesTheNamedRecipient(t *testing.T) {
	failure := errors.New("name lookup failed")
	names := nameLookup(func(name string) (corecharacter.Character, error) {
		switch name {
		case "Hero", "Friend", "Gone": // Gone is deleted between the lookup and the send
			return corecharacter.Character{ID: name, Name: name}, nil
		case "Broken":
			return corecharacter.Character{}, failure
		}
		return corecharacter.Character{}, corecharacter.ErrNotFound
	})
	for name, want := range map[string]error{
		"Hero":      nil, // oneself
		"Friend":    nil,
		"Nobody":    placelog.RecipientNotFoundError{Name: "Nobody"},
		"bad name!": placelog.RecipientNotFoundError{Name: "bad name!"},
		"Gone":      placelog.RecipientNotFoundError{Name: "Gone"},
		"Broken":    failure,
	} {
		chars := &mockCharReader{chars: map[string]corecharacter.Character{"Hero": {ID: "Hero", Name: "Hero"}, "Friend": {ID: "Friend", Name: "Friend"}}}
		repo := newMockHomeRepo(chars.chars)
		svc, err := newHomeTestService(repo, chars, WithCharacterNames(names))
		if err != nil {
			t.Fatal(err)
		}
		letter, err := svc.SendLetterTo(context.Background(), "Hero", name, "hello")
		if err != want {
			t.Errorf("letter to %q = %v, want %v", name, err, want)
		}
		if want == nil && (len(repo.letters) != 1 || letter.RecipientCharacterID != name) || want != nil && len(repo.letters) != 0 {
			t.Errorf("letter to %q stored %+v", name, repo.letters)
		}
	}
}
