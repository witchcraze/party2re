package party

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/adventure"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

type testAdventureStages struct {
	*adventure.StageCatalog
	unlocks map[string]adventure.RecordUnlocks
}

func (s testAdventureStages) GetRecordUnlocks(_ context.Context, id string) (adventure.RecordUnlocks, error) {
	return s.unlocks[id], nil
}

func (s testAdventureStages) AdmitMode(ctx context.Context, creatorID, mode string) (string, error) {
	return adventure.AdmitCrawlMode(ctx, s, creatorID, mode)
}

func (s testAdventureStages) FindLobbyStage(id string) (LobbyStage, error) {
	stage, err := s.FindByID(id)
	lobbyStage := LobbyStage{ID: stage.ID, Name: stage.Name, DailyOnce: stage.DailyOnce}
	if len(stage.Seasons) > 0 {
		lobbyStage.SelectSeason = func(rng func(int) int) string { return stage.SelectSeason(rng).Season }
	}
	return lobbyStage, err
}

func setupPartyAdventureTestService(t *testing.T, opts ...Option) (*Service, *mockPartyRepository, *mockCharacterRepository) {
	t.Helper()
	partyRepo := newMockPartyRepository()
	charRepo := newMockCharacterRepository()
	stages, err := adventure.InitialStageCatalog()
	if err != nil {
		t.Fatal(err)
	}
	svc, err := NewService(partyRepo, charRepo, testAdventureStages{StageCatalog: stages}, adventure.CalculateExitFatigue, append([]Option{WithStubs(), WithTransactionProvider(&mockTransactionProvider{})}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	return svc, partyRepo, charRepo
}

// quest.cgi:311-316 offers try, calm and hard only to a creator who unlocked them.
func TestCreateParty_AdmitsOnlyUnlockedModes(t *testing.T) {
	all := adventure.RecordUnlocks{Try: true, Calm: true, Hard: true}
	for _, tc := range []struct {
		mode, want string
		unlocks    adventure.RecordUnlocks
		err        error
	}{
		{mode: "", want: "normal"},
		{mode: "normal", want: "normal"},
		{mode: "try", want: "try", unlocks: adventure.RecordUnlocks{Try: true}},
		{mode: "calm", want: "calm", unlocks: adventure.RecordUnlocks{Calm: true}},
		{mode: "hard", want: "hard", unlocks: adventure.RecordUnlocks{Hard: true}},
		{mode: "try", unlocks: adventure.RecordUnlocks{Calm: true, Hard: true}, err: adventure.ErrCrawlModeLocked},
		{mode: "calm", unlocks: adventure.RecordUnlocks{Try: true, Hard: true}, err: adventure.ErrCrawlModeLocked},
		{mode: "hard", unlocks: adventure.RecordUnlocks{Try: true, Calm: true}, err: adventure.ErrCrawlModeLocked},
		{mode: "easy", unlocks: all, err: adventure.ErrInvalidCrawlMode},
	} {
		t.Run(fmt.Sprintf("%q unlocks %+v", tc.mode, tc.unlocks), func(t *testing.T) {
			ctx := t.Context()
			timers := timertest.NewMemoryService()
			svc, repo, chars := setupPartyAdventureTestService(t, WithOnceQuota(timer.NewOnceQuota(timers)))
			stages := svc.stages.(testAdventureStages)
			stages.unlocks = map[string]adventure.RecordUnlocks{"leader": tc.unlocks}
			svc.stages = stages
			for _, id := range []string{"leader", "joiner"} {
				chars.chars[id] = corecharacter.Character{ID: id, Name: id, Level: 99, Stats: corecharacter.Stats{HP: 100, MaxHP: 100}}
			}

			detail, err := svc.CreateParty(ctx, "leader", CreatePartyRequest{Speed: 18, Name: "Modes", StageID: "stage-26", Mode: tc.mode})
			if !errors.Is(err, tc.err) {
				t.Fatalf("CreateParty error = %v, want %v", err, tc.err)
			}
			used, lockErr := timers.IsLocked(ctx, timer.CategoryDungeonOnce, "leader")
			if lockErr != nil || used != (tc.err == nil) {
				t.Fatalf("daily quota used = %v, %v", used, lockErr)
			}
			if tc.err != nil {
				if len(repo.parties) != 0 {
					t.Fatalf("rejected mode created a room: %+v", repo.parties)
				}
				return
			}
			saved, err := repo.GetParty(ctx, detail.Party.ID)
			if err != nil || saved.Mode != tc.want {
				t.Fatalf("saved mode = %q, %v, want %q", saved.Mode, err, tc.want)
			}
			// The joiner holds no unlock.
			if _, err := svc.JoinParty(ctx, detail.Party.ID, "joiner", ""); err != nil {
				t.Fatalf("joiner without the unlock: %v", err)
			}
			page, err := svc.ListParties(ctx, StatusRecruiting, 20, 0)
			if err != nil || len(page.Items) != 1 || page.Items[0].Mode != tc.want {
				t.Fatalf("quest list = %+v, %v, want mode %q", page, err, tc.want)
			}
		})
	}
}

func TestPartyAdmission_MatchesStageCatalogAndAvailableStages(t *testing.T) {
	ctx := context.Background()
	stages, err := adventure.InitialStageCatalog()
	if err != nil {
		t.Fatal(err)
	}
	partyRepo := newMockPartyRepository()
	charRepo := newMockCharacterRepository()
	svc, err := NewService(partyRepo, charRepo, testAdventureStages{StageCatalog: stages}, adventure.CalculateExitFatigue, WithStubs(), WithTransactionProvider(&mockTransactionProvider{}))
	if err != nil {
		t.Fatal(err)
	}

	jst := time.FixedZone("JST", 9*60*60)

	testCases := []struct {
		name     string
		level    int
		jobLevel int
		time     time.Time
		stageID  string
	}{
		{"stage-02 with Level 1 JobLevel 0 (accepted)", 1, 0, time.Date(2026, 5, 1, 12, 0, 0, 0, jst), "stage-02"},
		{"stage-02 with JobLevel 0", 20, 0, time.Date(2026, 5, 1, 12, 0, 0, 0, jst), "stage-02"},
		{"stage-03 with JobLevel 0 (rejected)", 20, 0, time.Date(2026, 5, 1, 12, 0, 0, 0, jst), "stage-03"},
		{"stage-03 with JobLevel 1 (accepted)", 20, 1, time.Date(2026, 5, 1, 12, 0, 0, 0, jst), "stage-03"},
		{"stage-23 outside winter (rejected)", 99, 10, time.Date(2026, 5, 1, 12, 0, 0, 0, jst), "stage-23"},
		{"stage-23 in winter (accepted)", 99, 10, time.Date(2026, 12, 15, 12, 0, 0, 0, jst), "stage-23"},
		{"stage-25 in winter with JobLevel 9 (rejected)", 99, 9, time.Date(2026, 12, 15, 12, 0, 0, 0, jst), "stage-25"},
		{"stage-25 in winter with JobLevel 10 (accepted)", 99, 10, time.Date(2026, 12, 15, 12, 0, 0, 0, jst), "stage-25"},
		{"stage-27 outside halloween (rejected)", 99, 0, time.Date(2026, 5, 1, 12, 0, 0, 0, jst), "stage-27"},
		{"stage-27 in halloween (accepted)", 99, 0, time.Date(2026, 10, 15, 12, 0, 0, 0, jst), "stage-27"},
	}

	for i, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			charID := fmt.Sprintf("char-%d-%s", i, tc.stageID)
			char := corecharacter.Character{
				ID:       charID,
				Name:     "Leader",
				Level:    tc.level,
				JobLevel: tc.jobLevel,
				Stats: corecharacter.Stats{
					HP:    100,
					MaxHP: 100,
				},
			}
			charRepo.chars[char.ID] = char

			stages.SetNowFunc(func() time.Time { return tc.time })

			available := stages.AvailableStagesAt(char, tc.time)
			isAvailable := false
			for _, st := range available {
				if st.ID == tc.stageID {
					isAvailable = true
					break
				}
			}

			accessErr := stages.CanAccessStageAt(char, tc.stageID, tc.time)
			if (accessErr == nil) != isAvailable {
				t.Fatalf("AvailableStages and CanAccessStageAt mismatch: available=%v, accessErr=%v", isAvailable, accessErr)
			}

			_, createErr := svc.CreateParty(ctx, char.ID, CreatePartyRequest{
				Speed:      18,
				Name:       fmt.Sprintf("Party-%d-%s", i, tc.stageID),
				StageID:    tc.stageID,
				MaxMembers: 4,
			})

			if isAvailable {
				if createErr != nil {
					t.Fatalf("CreateParty unexpectedly failed for available stage %s: %v", tc.stageID, createErr)
				}
			} else {
				if !errors.Is(createErr, accessErr) {
					t.Fatalf("CreateParty error %v does not match expected access error %v", createErr, accessErr)
				}
			}
		})
	}
}
