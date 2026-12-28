package home

import (
	"context"
	"errors"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/placelog"
)

type nameLookup func(string) (corecharacter.Character, error)

func (l nameLookup) FindByName(_ context.Context, name string) (corecharacter.Character, error) {
	return l(name)
}

func TestSendLetterToResolvesTheNamedRecipient(t *testing.T) {
	t.Parallel()
	bannedAt := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	failure := errors.New("name lookup failed")
	names := nameLookup(func(name string) (corecharacter.Character, error) {
		switch name {
		case "Hero", "Friend", "Gone", "Banned", "Orphan": // Gone/Banned/Orphan become unavailable after the lookup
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
		"Banned":    placelog.RecipientNotFoundError{Name: "Banned"},
		"Orphan":    placelog.RecipientNotFoundError{Name: "Orphan"},
		"Broken":    failure,
	} {
		chars := &mockCharReader{chars: map[string]corecharacter.Character{
			"Hero":   {ID: "Hero", PlayerID: "p-hero", Name: "Hero"},
			"Friend": {ID: "Friend", PlayerID: "p-friend", Name: "Friend"},
			"Banned": {ID: "Banned", PlayerID: "p-banned", Name: "Banned"},
			"Orphan": {ID: "Orphan", PlayerID: "p-orphan", Name: "Orphan"},
		}}
		players := &stubHomePlayerReader{players: map[string]coreplayer.Player{
			"p-hero":   {ID: "p-hero"},
			"p-friend": {ID: "p-friend"},
			"p-banned": {ID: "p-banned", BannedAt: &bannedAt},
		}}
		repo := newMockHomeRepo(chars.chars)
		svc, err := newHomeTestService(repo, chars, WithCharacterNames(names), WithPlayerReader(players))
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

func TestSendLetterToReturnsCharacterNotFoundForMissingSender(t *testing.T) {
	t.Parallel()
	names := nameLookup(func(name string) (corecharacter.Character, error) {
		switch name {
		case "Friend", "Gone":
			return corecharacter.Character{ID: name, Name: name}, nil
		}
		return corecharacter.Character{}, corecharacter.ErrNotFound
	})
	chars := &mockCharReader{chars: map[string]corecharacter.Character{
		"Friend": {ID: "Friend", PlayerID: "p-friend", Name: "Friend"},
	}}
	players := &stubHomePlayerReader{players: map[string]coreplayer.Player{
		"p-friend": {ID: "p-friend"},
	}}
	repo := newMockHomeRepo(chars.chars)
	svc, err := newHomeTestService(repo, chars, WithCharacterNames(names), WithPlayerReader(players))
	if err != nil {
		t.Fatal(err)
	}

	for _, recipient := range []string{"Friend", "Gone"} {
		_, err := svc.SendLetterTo(context.Background(), "DeletedSender", recipient, "hello")
		if !errors.Is(err, ErrCharacterNotFound) {
			t.Errorf("missing sender to %q = %v, want ErrCharacterNotFound", recipient, err)
		}
		var missing placelog.RecipientNotFoundError
		if errors.As(err, &missing) {
			t.Errorf("missing sender to %q returned RecipientNotFoundError %+v", recipient, missing)
		}
	}
	if len(repo.letters) != 0 {
		t.Fatalf("missing sender stored letters: %+v", repo.letters)
	}
}

func TestSendLetterToPropagatesOwnerLookupError(t *testing.T) {
	t.Parallel()
	storageErr := errors.New("player db unavailable")
	names := nameLookup(func(name string) (corecharacter.Character, error) {
		if name == "Friend" {
			return corecharacter.Character{ID: "Friend", Name: "Friend"}, nil
		}
		return corecharacter.Character{}, corecharacter.ErrNotFound
	})
	chars := &mockCharReader{chars: map[string]corecharacter.Character{
		"Hero":   {ID: "Hero", PlayerID: "p-hero", Name: "Hero"},
		"Friend": {ID: "Friend", PlayerID: "p-friend", Name: "Friend"},
	}}
	players := &stubHomePlayerReader{err: storageErr}
	repo := newMockHomeRepo(chars.chars)
	svc, err := newHomeTestService(repo, chars, WithCharacterNames(names), WithPlayerReader(players))
	if err != nil {
		t.Fatal(err)
	}

	_, err = svc.SendLetterTo(context.Background(), "Hero", "Friend", "hello")
	if !errors.Is(err, storageErr) {
		t.Fatalf("SendLetterTo with player storage error = %v, want %v", err, storageErr)
	}
}
