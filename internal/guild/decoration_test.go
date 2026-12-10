package guild_test

import (
	"context"
	"slices"
	"testing"

	"github.com/witchcraze/party2re/internal/guild"
)

func TestWinMedalPromotion(t *testing.T) {
	cleared, awarded := guild.WinMedalPromotion(map[string]int{"bronze_medal": 3, "gold_medal": 5})
	if len(cleared) != 0 || awarded != "bronze_medal" {
		t.Fatalf("promotion skipped the bronze threshold: %v -> %s", cleared, awarded)
	}
	throughCup := []string{"bronze_medal", "silver_medal", "gold_medal", "order", "trophy", "championship_cup"}
	counts := map[string]int{"champion_cup": 5}
	for _, kind := range throughCup {
		counts[kind] = 4
	}
	cleared, awarded = guild.WinMedalPromotion(counts)
	if !slices.Equal(cleared, throughCup) || awarded != "champion_cup" {
		t.Fatalf("promotion to the top tier: %v -> %s", cleared, awarded)
	}
}

func (m *mockGuildRepo) AddDecoration(context.Context, string, guild.Decoration) error {
	return nil
}

func (m *mockGuildRepo) ListDecorations(context.Context, string) ([]guild.Decoration, error) {
	return []guild.Decoration{}, nil
}
