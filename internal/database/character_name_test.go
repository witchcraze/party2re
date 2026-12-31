package database

import (
	"errors"
	"strings"
	"testing"

	"github.com/go-sql-driver/mysql"
	"github.com/witchcraze/party2re/internal/character"
)

func TestCharacterNameError(t *testing.T) {
	for _, input := range []error{
		nil, errors.New("unrelated error"),
		&mysql.MySQLError{Number: 1062, Message: "Duplicate entry 'id' for key 'PRIMARY'"},
		&mysql.MySQLError{Number: 1048, Message: "Column 'name' cannot be null"},
		&mysql.MySQLError{Number: 1062, Message: "Duplicate entry 'Hero' for key 'uq_characters_name'"},
	} {
		got := characterNameError(input)
		if input != nil && strings.Contains(input.Error(), "'uq_characters_name'") {
			if !errors.Is(got, character.ErrNameAlreadyTaken) {
				t.Fatalf("name conflict mapping=%v", got)
			}
		} else if got != input {
			t.Fatalf("unrelated error changed: %v -> %v", input, got)
		}
	}
}

// The original compares names as bytes and stores only m or f.
func TestCharacterColumnsCompareExactly(t *testing.T) {
	db := OpenTestDB(t)
	ctx := t.Context()
	first, err := CreateTestCharacter(ctx, db, "Exact one")
	if err != nil {
		t.Fatal(err)
	}
	second, err := CreateTestCharacter(ctx, db, "Exact two")
	if err != nil {
		t.Fatal(err)
	}
	RegisterCharacterCleanup(t, db, first, second)
	set := func(column, value string) error {
		_, err := db.ExecContext(ctx, "UPDATE characters SET "+column+" = ? WHERE id = ?", value, second.ID)
		return err
	}
	for _, name := range []string{strings.ToUpper(first.Name), first.Name + " "} {
		if err := set("name", name); err != nil {
			t.Errorf("name %q beside %q: %v", name, first.Name, err)
		}
	}
	if err := set("name", first.Name); !errors.Is(characterNameError(err), character.ErrNameAlreadyTaken) {
		t.Errorf("the same name = %v, want taken", err)
	}
	for _, gender := range []string{"m", "f"} {
		if err := set("gender", gender); err != nil {
			t.Errorf("gender %q: %v", gender, err)
		}
	}
	for _, gender := range []string{"M", "f ", "male", ""} {
		if err := set("gender", gender); err == nil || !strings.Contains(err.Error(), "chk_characters_gender") {
			t.Errorf("gender %q = %v, want it refused", gender, err)
		}
	}
}
