package theme

import (
	"context"
	"errors"
	"slices"
	"testing"
)

type memory map[string]string

func (m memory) Theme(_ context.Context, id string) (string, error) { return m[id], nil }
func (m memory) SetTheme(_ context.Context, id, theme string) error { m[id] = theme; return nil }

func TestService(t *testing.T) {
	ctx, kept := context.Background(), memory{}
	day, night := Choice{ID: "day", Name: "昼"}, Choice{ID: "night", Name: "夜"}
	both := NewService([]Choice{day, night}, true, kept)
	if want := []Choice{{ID: Default}, {ID: Hours}, day, night}; !slices.Equal(both.Choices(), want) {
		t.Fatalf("choices = %v, want %v", both.Choices(), want)
	}
	if got, err := both.Current(ctx, "a"); err != nil || got != Default {
		t.Errorf("before any choice: %q, %v", got, err)
	}
	if got, err := both.Choose(ctx, "a", "night"); err != nil || got != night {
		t.Fatalf("choose: %v, %v", got, err)
	}
	for _, id := range []string{"", "dawn", "夜"} {
		if _, err := both.Choose(ctx, "a", id); !errors.Is(err, ErrUnknown) {
			t.Errorf("choose %q: %v, want ErrUnknown", id, err)
		}
	}
	for character, want := range map[string]string{"a": "night", "b": Default} {
		if got, err := both.Current(ctx, character); err != nil || got != want {
			t.Errorf("%s has %q, %v, want %q", character, got, err, want)
		}
	}
	// A pack taken out of use shows the administrator's order; back in use, the choice holds again.
	without := NewService([]Choice{day, {ID: "dusk"}}, false, kept)
	if got, err := without.Current(ctx, "a"); err != nil || got != Default {
		t.Errorf("without the pack: %q, %v", got, err)
	}
	if _, err := without.Choose(ctx, "a", Hours); !errors.Is(err, ErrUnknown) {
		t.Errorf("hours without any set: %v", err)
	}
	if got, err := both.Current(ctx, "a"); err != nil || got != "night" {
		t.Errorf("with the pack again: %q, %v", got, err)
	}
	// One style leaves nothing to choose.
	one := NewService([]Choice{night}, false, kept)
	if got, err := one.Current(ctx, "a"); len(one.Choices()) != 0 || err != nil || got != Default {
		t.Errorf("one pack: %v, %q, %v", one.Choices(), got, err)
	}
}
