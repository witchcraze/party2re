package database

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	valkey "github.com/valkey-io/valkey-go"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/costume"
	"github.com/witchcraze/party2re/internal/ranking"
)

type failingCostumeReader struct {
	err error
}

func (f failingCostumeReader) GetActiveCostume(context.Context, string) (*costume.ActiveCostume, error) {
	return nil, f.err
}

func (f failingCostumeReader) GetActiveCostumes(context.Context, []string) (map[string]*costume.ActiveCostume, error) {
	return nil, f.err
}

// countingCostumeReader records how many characters each read asks for.
type countingCostumeReader struct {
	ActiveCostumeReader
	reads []int
}

func (c *countingCostumeReader) GetActiveCostume(ctx context.Context, characterID string) (*costume.ActiveCostume, error) {
	c.reads = append(c.reads, 1)
	return c.ActiveCostumeReader.GetActiveCostume(ctx, characterID)
}

func (c *countingCostumeReader) GetActiveCostumes(ctx context.Context, characterIDs []string) (map[string]*costume.ActiveCostume, error) {
	c.reads = append(c.reads, len(characterIDs))
	return c.ActiveCostumeReader.GetActiveCostumes(ctx, characterIDs)
}

// The player list has no limit, so its costumes are read in bounded parts that lose nobody.
func TestReadWornAppearancesInParts(t *testing.T) {
	costumes := costume.NewMemoryCostumeRepository()
	reader := &countingCostumeReader{ActiveCostumeReader: costumes}
	ids := make([]string, 2*costumeReadLimit+1)
	for i := range ids {
		ids[i] = fmt.Sprint("c", i)
		if err := costumes.SaveActiveCostume(t.Context(), costume.ActiveCostume{CharacterID: ids[i], Icon: "look-" + ids[i]}); err != nil {
			t.Fatal(err)
		}
	}
	worn, err := (&RankingRepository{costumes: reader}).readWornAppearances(t.Context(), ids)
	if err != nil || len(worn) != len(ids) || !slices.Equal(reader.reads, []int{costumeReadLimit, costumeReadLimit, 1}) {
		t.Fatalf("%d appearances in reads of %v, %v", len(worn), reader.reads, err)
	}
	for _, id := range ids {
		if worn[id] != "look-"+id {
			t.Fatalf("%s wears %q", id, worn[id])
		}
	}
}

func TestRankingRepository_WornAndUnwornAppearances(t *testing.T) {
	valkeyAddr := os.Getenv("PARTY2_VALKEY_ADDR")
	if valkeyAddr == "" {
		t.Skip("PARTY2_VALKEY_ADDR is not set")
	}
	client, err := valkey.NewClient(valkey.ClientOption{InitAddress: []string{valkeyAddr}})
	if err != nil {
		t.Fatalf("valkey.NewClient: %v", err)
	}
	t.Cleanup(client.Close)

	db := CreateTestDatabase(t, "players", "characters", "character_depots", "character_alchemy",
		"weekly_job_changes", "ranking_snapshots", "legend_records", "guilds", "guild_members",
		"casino_accounts", "inventory_items", "character_activity")

	ctx := context.Background()
	costumeRepo := costume.NewValkeyCostumeRepository(client)
	reader := &countingCostumeReader{ActiveCostumeReader: costumeRepo}
	rankingRepo, err := NewRankingRepository(db, reader)
	if err != nil {
		t.Fatal(err)
	}
	charRepo, err := NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	makeChar := func(tag, jobID string, gender corecharacter.Gender, kills int) corecharacter.Character {
		t.Helper()
		p, err := CreateTestPlayer(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		name := fmt.Sprintf("%s%05d", tag, time.Now().UnixNano()%100000)
		c, err := corecharacter.NewWithOptions(name, jobID, gender, nil)
		if err != nil {
			t.Fatal(err)
		}
		c.PlayerID = p.ID
		c.Level = 30
		c.MonsterKills = kills
		if err := charRepo.Save(ctx, c); err != nil {
			t.Fatal(err)
		}
		return c
	}

	worn := makeChar("wn", "job-01", corecharacter.GenderMale, 100)
	unworn := makeChar("un", "job-02", corecharacter.GenderFemale, 50)

	t.Cleanup(func() {
		_ = costumeRepo.ClearActiveCostume(context.Background(), worn.ID)
		_ = costumeRepo.ClearActiveCostume(context.Background(), unworn.ID)
	})
	if err := costumeRepo.SaveActiveCostume(ctx, costume.ActiveCostume{
		CharacterID: worn.ID,
		Icon:        "chr_012",
		RentedAt:    time.Now().UTC(),
	}); err != nil {
		t.Fatalf("SaveActiveCostume: %v", err)
	}

	// 1. Boards (queryBoard)
	board, err := rankingRepo.GetMonsterKillsRanking(ctx, 10)
	if err != nil {
		t.Fatalf("GetMonsterKillsRanking: %v", err)
	}
	boardIcons := make(map[string]string, len(board))
	for _, e := range board {
		boardIcons[e.CharacterID] = e.Icon
	}
	if boardIcons[worn.ID] != "chr_012" || boardIcons[unworn.ID] != "job_2_f" {
		t.Fatalf("board icons = worn:%q unworn:%q, want chr_012 / job_2_f", boardIcons[worn.ID], boardIcons[unworn.ID])
	}

	// 2. Player list (GetPlayerList)
	list, err := rankingRepo.GetPlayerList(ctx)
	if err != nil {
		t.Fatalf("GetPlayerList: %v", err)
	}
	listIcons := make(map[string]string, len(list))
	for _, e := range list {
		listIcons[e.CharacterID] = e.Icon
	}
	if listIcons[worn.ID] != "chr_012" || listIcons[unworn.ID] != "job_2_f" {
		t.Fatalf("player list icons = worn:%q unworn:%q, want chr_012 / job_2_f", listIcons[worn.ID], listIcons[unworn.ID])
	}
	if !slices.Equal(reader.reads, []int{2, 2}) {
		t.Fatalf("costume reads = %v, want one for the board and one for the player list", reader.reads)
	}

	// 3. Hall of Fame (RecordLegend)
	for _, id := range []string{worn.ID, unworn.ID} {
		inducted, err := rankingRepo.RecordLegend(ctx, ranking.LegendEntry{
			Category:    ranking.LegendCategoryMonsterMastery,
			CharacterID: id,
		})
		if err != nil || !inducted {
			t.Fatalf("RecordLegend(%s) = %v, %v", id, inducted, err)
		}
	}
	inductees, err := rankingRepo.GetLegendInductees(ctx, ranking.LegendCategoryMonsterMastery)
	if err != nil {
		t.Fatalf("GetLegendInductees: %v", err)
	}
	legendIcons := make(map[string]string, len(inductees))
	for _, e := range inductees {
		legendIcons[e.CharacterID] = e.Icon
	}
	if legendIcons[worn.ID] != "chr_012" || legendIcons[unworn.ID] != "job_2_f" {
		t.Fatalf("legend icons = worn:%q unworn:%q, want chr_012 / job_2_f", legendIcons[worn.ID], legendIcons[unworn.ID])
	}

	// 4. Weekly job changes (IncrementJobChangeCount): 1st change leaves blank, 2nd records appearance.
	for _, tc := range []struct {
		id, jobID string
	}{
		{worn.ID, "job-01"},
		{unworn.ID, "job-04"},
	} {
		if err := rankingRepo.IncrementJobChangeCount(ctx, tc.id, tc.jobID); err != nil {
			t.Fatalf("first IncrementJobChangeCount(%s): %v", tc.id, err)
		}
		if err := rankingRepo.IncrementJobChangeCount(ctx, tc.id, tc.jobID); err != nil {
			t.Fatalf("second IncrementJobChangeCount(%s): %v", tc.id, err)
		}
	}
	weekly, _, err := rankingRepo.GetActiveWeeklyJobChangeRanking(ctx, 10, 0)
	if err != nil {
		t.Fatalf("GetActiveWeeklyJobChangeRanking: %v", err)
	}
	weeklyIcons := make(map[string]string, len(weekly))
	for _, e := range weekly {
		weeklyIcons[e.CharacterID] = e.Icon
	}
	if weeklyIcons[worn.ID] != "chr_012" || weeklyIcons[unworn.ID] != "job_4_f" {
		t.Fatalf("weekly icons = worn:%q unworn:%q, want chr_012 / job_4_f", weeklyIcons[worn.ID], weeklyIcons[unworn.ID])
	}

	// 5. Costume reader errors are propagated, never silently discarded.
	boom := errors.New("valkey unavailable")
	errRepo, err := NewRankingRepository(db, failingCostumeReader{err: boom})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := errRepo.GetMonsterKillsRanking(ctx, 10); !errors.Is(err, boom) {
		t.Fatalf("GetMonsterKillsRanking err = %v, want %v", err, boom)
	}
	if _, err := errRepo.GetPlayerList(ctx); !errors.Is(err, boom) {
		t.Fatalf("GetPlayerList err = %v, want %v", err, boom)
	}
	if err := errRepo.IncrementJobChangeCount(ctx, worn.ID, "job-01"); !errors.Is(err, boom) {
		t.Fatalf("IncrementJobChangeCount err = %v, want %v", err, boom)
	}
	if _, err := errRepo.RecordLegend(ctx, ranking.LegendEntry{
		Category:    ranking.LegendCategoryJobMastery,
		CharacterID: worn.ID,
	}); !errors.Is(err, boom) {
		t.Fatalf("RecordLegend err = %v, want %v", err, boom)
	}
}
