package http_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/adventure"
	gamehttp "github.com/witchcraze/party2re/internal/api/http"
	"github.com/witchcraze/party2re/internal/challenge"
	"github.com/witchcraze/party2re/internal/character"
	"github.com/witchcraze/party2re/internal/collection"
	"github.com/witchcraze/party2re/internal/contest"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/eventplaza"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/maintenance"
	"github.com/witchcraze/party2re/internal/pagination"
	"github.com/witchcraze/party2re/internal/ranking"
	"github.com/witchcraze/party2re/internal/replay"
)

func newRESTContractRouter(t *testing.T) http.Handler {
	t.Helper()

	now := time.Date(2026, time.November, 1, 12, 0, 0, 0, time.UTC)
	expires := now.Add(time.Hour)
	player := coreplayer.Player{ID: "p1", Username: "alice", CreatedAt: now, UpdatedAt: now, LastIP: "192.0.2.1"}
	token := coreplayer.APIToken{ID: "token-1", PlayerID: player.ID, Name: "Contract test", CreatedAt: now, LastUsedAt: &now, ExpiresAt: &expires}
	char := corecharacter.Character{ID: "c1", PlayerID: player.ID, Name: "Hero", Level: 10, Gender: "m"}

	players := &stubPlayerService{
		authenticateFn: alwaysAuthPlayer(player),
		registerFn:     func(context.Context, string, string) (coreplayer.Player, error) { return player, nil },
		loginFn: func(context.Context, string, string) (coreplayer.Session, error) {
			return coreplayer.Session{ID: "s1", PlayerID: player.ID, CreatedAt: now, ExpiresAt: expires}, nil
		},
		logoutFn: func(context.Context, string) error { return nil },
		createAPITokenFn: func(context.Context, string, string, *time.Time) (coreplayer.APIToken, string, error) {
			return token, "p2_sk_test", nil
		},
		listAPITokensFn: func(context.Context, string) ([]coreplayer.APIToken, error) { return []coreplayer.APIToken{token}, nil },
		listPlayersFn: func(context.Context, string) ([]coreplayer.Player, error) {
			banned := coreplayer.Player{ID: "p2", Username: "bob", CreatedAt: now, UpdatedAt: now, BannedAt: &now}
			return []coreplayer.Player{player, banned}, nil
		},
	}
	chars := &stubCharacterService{
		createFn: func(context.Context, string, string) (corecharacter.Character, error) { return char, nil },
		getFn:    func(context.Context, string) (corecharacter.Character, error) { return char, nil },
		changeNameFn: func(_ context.Context, _ string, name string) (corecharacter.Character, error) {
			updated := char
			updated.Name = name
			return updated, nil
		},
		changeGenderFn: func(_ context.Context, _ string, gender string) (corecharacter.Character, error) {
			updated := char
			updated.Gender = gender
			return updated, nil
		},
		getProfileFn: func(context.Context, string) (character.ProfileView, error) {
			return character.ProfileView{Character: char, Profile: character.Profile{
				CharacterID: char.ID, BioData: map[string]string{"hobby": "Walking"}, UpdatedAt: now,
			}}, nil
		},
		getNamingHallDialogueFn: func() character.NamingHallDialogue {
			return character.NamingHallDialogue{NPCName: "@マリナン", LocationTitle: "命名の館", Phrases: []string{"こんにちは"}}
		},
		trajectoryFn: func(context.Context, string) ([]character.Memory, error) {
			return []character.Memory{{Kind: corecharacter.MemoryBirth, Name: char.Name, Gender: char.Gender, CreatedAt: now}}, nil
		},
	}
	history := []adventure.AdventureHistoryEntry{{
		ID: "adventure-1", CharacterID: char.ID, StageID: "stage-1", PartySize: 1, Outcome: corebattle.OutcomeWin, StartedAt: now,
	}}
	adventures := &stubAdventureService{
		listHistoryFn: func(_ context.Context, _ string, limit, offset int) (adventure.PaginatedAdventures, error) {
			return pagination.NewPage(history, len(history), limit, offset), nil
		},
		listHistoryByCursorFn: func(_ context.Context, _ string, limit int, _ string) (pagination.CursorPage[adventure.AdventureHistoryEntry], error) {
			return pagination.NewCursorPage(history, "", "", limit, false), nil
		},
		getChronicleFn: func(_ context.Context, id string) (adventure.AdventureChronicle, error) {
			return adventure.AdventureChronicle{CharacterID: id, Stages: []adventure.StageClearStat{{StageID: "stage-1", TotalAttempts: 1}}}, nil
		},
	}

	progress := collection.CompletionProgress{CompletionPercentage: 50}
	gearCollection := func(context.Context, string) ([]collection.ItemCollectionEntry, collection.CompletionProgress, error) {
		return nil, progress, nil
	}
	collections := &stubCollectionService{
		getItemCollectionFn: func(context.Context, string, string) ([]collection.ItemCollectionEntry, collection.CompletionProgress, error) {
			return nil, progress, nil
		},
		getWeaponCollectionFn: gearCollection,
		getArmorCollectionFn:  gearCollection,
	}

	capture := contest.ScreenshotCapture{
		Title:   "交流広場",
		Members: []contest.ScreenshotMember{{Kind: "character", Name: char.Name, Color: "#FFFFFF"}},
		Logs:    []contest.ScreenshotLogEntry{{OccurredAt: now, SpeakerKind: "character", Name: char.Name, Color: "#FFFFFF", Text: "Hello"}},
	}
	entry := contest.ContestEntry{ID: "entry-1", Round: 1, CharacterID: char.ID, CharacterName: char.Name, Title: "Photo", PhotoID: "photo-1", Capture: capture, Ranking: 1}
	legend := contest.ContestLegend{Round: entry.Round, EntryID: entry.ID, Title: entry.Title, CharacterID: char.ID, CharacterName: char.Name, Capture: capture, SettledAt: now}
	contests := &stubContestService{
		getOverviewFn: func(context.Context) (contest.ContestOverview, error) {
			return contest.ContestOverview{
				ActiveRound:   &contest.ContestRound{Round: 2, Status: "active", StartTime: now, EndTime: expires},
				ActiveEntries: []contest.ContestEntry{entry}, EntryCount: 1, MinEntries: 3,
			}, nil
		},
		listScreenshotFeedFn: func(_ context.Context, limit, offset int) (pagination.Page[contest.ScreenshotFeedEntry], error) {
			return pagination.NewPage([]contest.ScreenshotFeedEntry{{ID: "shot-1", Capture: capture, CreatedAt: now}}, 1, limit, offset), nil
		},
		getCurrentEntriesFn: func(context.Context) ([]contest.ContestEntry, error) {
			return []contest.ContestEntry{entry}, nil
		},
		getPastResultsFn: func(context.Context) (*contest.ContestRound, []contest.ContestEntry, error) {
			return &contest.ContestRound{Round: 1, Status: "settled", EndTime: now}, []contest.ContestEntry{entry}, nil
		},
		getLegendsFn: func(_ context.Context, limit, offset int) (pagination.Page[contest.ContestLegend], error) {
			return pagination.NewPage([]contest.ContestLegend{legend}, 1, limit, offset), nil
		},
		settleContestFn: func(_ context.Context, force bool) (contest.SettlementResult, error) {
			result := contest.SettlementResult{
				Round: 1, Rankings: []contest.ContestEntry{entry}, WinnerLegend: &legend,
				EntryCount: 1, PrizesDistributed: true, NextRound: 2, NextRoundEndTime: expires,
			}
			if force {
				return result, contest.ErrScheduleFailed
			}
			return result, nil
		},
	}
	item := eventplaza.BazaarItem{ID: "item-1", Name: "Potion", Category: "item", Price: 10, ItemDefinitionID: "item-1"}
	plaza := &mockEventPlazaService{
		getPlazaStatusFn: func(context.Context) (eventplaza.PlazaStatus, error) {
			return eventplaza.PlazaStatus{ActiveParticipants: 1, MerchantTier: 1, MerchantTierName: "Bazaar"}, nil
		},
		listAvailableBazaarItemsFn: func(context.Context) ([]eventplaza.BazaarItem, int, error) {
			return []eventplaza.BazaarItem{item}, 1, nil
		},
		purchaseBazaarItemFn: func(context.Context, string, string) (eventplaza.BazaarPurchaseResult, error) {
			return eventplaza.BazaarPurchaseResult{
				CharacterID: char.ID, Item: item, TotalPrice: item.Price, InventoryInstanceID: "inventory-1",
			}, nil
		},
	}

	hallOfFame := challenge.HallOfFameEntry{TierID: "0", HighestRound: 1, PartyName: "Heroes", ClearedAt: now,
		Members: []challenge.HallOfFameMember{{CharacterID: char.ID, CharacterName: char.Name, JobID: "job-01", JobName: "Warrior"}},
	}
	challenges := &stubChallengeService{
		hallOfFameFn: func(context.Context, string) (*challenge.HallOfFameEntry, error) { return &hallOfFame, nil },
		listHallOfFameFn: func(context.Context) ([]challenge.HallOfFameEntry, error) {
			return []challenge.HallOfFameEntry{hallOfFame}, nil
		},
	}
	guilds := &stubGuildService{listing: guild.Listing{
		GeneratedAt: &now,
		Guilds:      []guild.ListingEntry{{Name: "Knights", Members: []guild.ListingMember{{Name: char.Name, Title: "Leader"}}}},
	}}

	h, err := gamehttp.NewHandler(players, chars, adventures, &stubShopService{},
		gamehttp.WithAdminAPIKey(contractAdminKey),
		gamehttp.WithMaintenance(&stubMaintenanceService{status: maintenance.Status{UpdatedAt: now}}),
		gamehttp.WithRescue(&mockRescueService{}),
		gamehttp.WithCollection(collections, nil),
		gamehttp.WithAlchemy(trajectoryAlchemy{percent: 50}),
		gamehttp.WithChallenge(challenges),
		gamehttp.WithContest(contests),
		gamehttp.WithDungeon(&stubDungeonService{}),
		gamehttp.WithEventPlaza(plaza),
		gamehttp.WithGuild(guilds),
		gamehttp.WithGvG(&stubGvGService{}),
		gamehttp.WithHome(&mockHomeService{}),
		gamehttp.WithNotification(&mockNotificationService{}),
		gamehttp.WithPvP(&stubColosseumPvPService{}),
		gamehttp.WithRanking(restContractRankings(now)),
		gamehttp.WithReplay(restContractReplays(now)),
	)
	if err != nil {
		t.Fatal(err)
	}
	return h.Router()
}

func restContractRankings(now time.Time) *mockHTTPRankingService {
	page := func(kind ranking.RankingType) ranking.RankingPage[ranking.CharacterRankingEntry] {
		return ranking.RankingPage[ranking.CharacterRankingEntry]{
			RankingType: kind, Total: 1, Limit: 20, CalculatedAt: now, IsSnapshot: true,
			Entries: []ranking.CharacterRankingEntry{{
				Rank: 1, CharacterID: "c1", CharacterName: "Hero", PlayerID: "p1",
				PlayerUsername: "alice", Gender: "m", Level: 10, Score: 12, SecondaryScore: 4,
			}},
		}
	}
	category := ranking.LegendCategoryJobMastery
	return &mockHTTPRankingService{
		monsterKillsPage: page(ranking.RankingTypeMonsterKills),
		maoCountPage:     page(ranking.RankingTypeMaoCount),
		heroCountPage:    page(ranking.RankingTypeHeroCount),
		pvpVictoryPage:   page(ranking.RankingTypePvPVictory),
		helperPage:       page(ranking.RankingTypeHelper),
		casinoWinsPage:   page(ranking.RankingTypeCasinoWins),
		alchemyPage:      page(ranking.RankingTypeAlchemy),
		weeklyJobPage:    page(ranking.RankingTypeWeeklyJobChange),
		jobPopularityPage: ranking.RankingPage[ranking.JobPopularityEntry]{
			RankingType: ranking.RankingTypeJobPopularity, Total: 1, Limit: 20, CalculatedAt: now,
			Entries: []ranking.JobPopularityEntry{{Rank: 1, JobID: "job-01", TotalCount: 1, MaleCount: 1, Percentage: 100}},
		},
		legends: []ranking.LegendCategoryInfo{{Category: category, TotalCount: 1}},
		legendPages: map[ranking.LegendCategory]ranking.LegendCategoryPage{
			category: {Category: category, Total: 1, Entries: []ranking.LegendEntry{
				{ID: 1, Category: category, CharacterID: "c1", CharacterName: "Hero", InductedAt: now},
			}},
		},
	}
}

func restContractReplays(now time.Time) *stubReplayService {
	header := replay.ReplayHeader{
		ID: "replay-1", CombatType: replay.CombatTypePvP, InitiatorID: "c1", InitiatorName: "Hero",
		OpponentID: "c2", OpponentName: "Rival", Outcome: corebattle.OutcomeWin, WinnerID: "c1", TotalTurns: 1, CreatedAt: now,
	}
	return &stubReplayService{
		getReplayFn: func(_ context.Context, _, id string) (*replay.BattleReplay, error) {
			logs := json.RawMessage(replay.EncodeJSON([]corebattle.TurnLog{
				{Turn: 1, Kind: "damage", ActorID: "c1", TargetID: "c2", ActionName: "こうげき", DamageDealt: 80, RemainingHP: map[string]int{"c1": 100, "c2": 0}},
			}))
			if id == "historical" {
				logs = json.RawMessage(`[{"turn":1,"message":"保存された戦闘記録"}]`)
			}
			return &replay.BattleReplay{
				ID: id, CombatType: header.CombatType, InitiatorID: header.InitiatorID, InitiatorName: header.InitiatorName,
				OpponentID: header.OpponentID, OpponentName: header.OpponentName, Outcome: header.Outcome,
				WinnerID: header.WinnerID, TotalTurns: header.TotalTurns, CreatedAt: header.CreatedAt,
				InitialParticipants: []replay.ParticipantSnapshot{{ID: "c1", Name: "Hero", MaxHP: 100}, {ID: "c2", Name: "Rival", MaxHP: 80}},
				TurnLogs:            logs,
			}, nil
		},
		getCharacterHistoryFn: func(context.Context, string, string, int) ([]replay.ReplayHeader, error) {
			return []replay.ReplayHeader{header}, nil
		},
		getCharacterHistoryByCursorFn: func(_ context.Context, _, _ string, limit int, _ string) (pagination.CursorPage[replay.ReplayHeader], error) {
			return pagination.NewCursorPage([]replay.ReplayHeader{header}, "", "", limit, false), nil
		},
		getRecentReplaysByCursorFn: func(_ context.Context, _ string, limit int, _ string) (pagination.CursorPage[replay.ReplayHeader], error) {
			return pagination.NewCursorPage([]replay.ReplayHeader{}, "", "", limit, false), nil
		},
	}
}
