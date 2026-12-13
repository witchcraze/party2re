package guild_test

import (
	"context"
	"slices"
	"testing"

	"github.com/witchcraze/party2re/internal/guild"
)

func TestWinMedalPromotion(t *testing.T) {
	cleared, awarded, ordinal := guild.WinMedalPromotion(map[string]int{})
	if len(cleared) != 0 || awarded != "bronze_medal" || ordinal != 1 {
		t.Fatalf("first win: %v -> %s#%d", cleared, awarded, ordinal)
	}
	cleared, awarded, ordinal = guild.WinMedalPromotion(map[string]int{"bronze_medal": 3, "gold_medal": 5})
	if len(cleared) != 0 || awarded != "bronze_medal" || ordinal != 4 {
		t.Fatalf("promotion skipped the bronze threshold: %v -> %s#%d", cleared, awarded, ordinal)
	}
	cleared, awarded, ordinal = guild.WinMedalPromotion(map[string]int{"bronze_medal": 4, "silver_medal": 4, "gold_medal": 2})
	if !slices.Equal(cleared, []string{"bronze_medal", "silver_medal"}) || awarded != guild.GoldMedal || ordinal != 3 {
		t.Fatalf("promotion into nonempty tier: %v -> %s#%d", cleared, awarded, ordinal)
	}
	throughCup := []string{"bronze_medal", "silver_medal", "gold_medal", "order", "trophy", "championship_cup"}
	counts := map[string]int{"champion_cup": 5}
	for _, kind := range throughCup {
		counts[kind] = 4
	}
	cleared, awarded, ordinal = guild.WinMedalPromotion(counts)
	if !slices.Equal(cleared, throughCup) || awarded != "champion_cup" || ordinal != 6 {
		t.Fatalf("promotion to the top tier: %v -> %s#%d", cleared, awarded, ordinal)
	}
}

func (m *mockGuildRepo) AddDecoration(context.Context, string, guild.Decoration) error {
	return nil
}

func (m *mockGuildRepo) ListDecorations(context.Context, string) ([]guild.Decoration, error) {
	return []guild.Decoration{}, nil
}
