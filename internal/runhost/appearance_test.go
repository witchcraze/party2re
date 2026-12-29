package runhost_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	corejob "github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil/battletest"
	"github.com/witchcraze/party2re/internal/testutil/runhosttest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

type stubAppearanceProvider struct {
	icons map[string]string
	err   error
}

func (s *stubAppearanceProvider) GetActiveAppearance(_ context.Context, characterID string) (string, error) {
	if s.err != nil {
		return "", s.err
	}
	return s.icons[characterID], nil
}

type appearanceJobHistory struct{}

func (appearanceJobHistory) FindByCharacterID(_ context.Context, characterID string) (corejob.CharacterJob, error) {
	return corejob.NewCharacterJob(characterID, "job-79")
}

type appearancePenalty struct{}

func (appearancePenalty) ExtendLockUntil(context.Context, string, string, time.Time) error {
	return nil
}

type appearanceStore struct {
	summaryStore
	admissions map[string]runhost.Admission
}

func (s *appearanceStore) WithSoloStartForUpdate(ctx context.Context, _, newRunID string, fn func(context.Context, string) error) error {
	return fn(ctx, newRunID)
}
func (s *appearanceStore) FindAdmission(_ context.Context, gen string) (*runhost.Admission, error) {
	a, ok := s.admissions[gen]
	if !ok {
		return nil, nil
	}
	return &a, nil
}
func (s *appearanceStore) EnrollRun(_ context.Context, st *runhost.State) error {
	s.runs[st.ID] = summaryRun{State: *st}
	s.admissions[st.Admission.Generation] = st.Admission
	return nil
}
func (s *appearanceStore) FindActorRun(_ context.Context, actor string) (*summaryRun, error) {
	for _, r := range s.runs {
		for _, id := range r.Roster {
			if id == actor {
				cp := r
				return &cp, nil
			}
		}
	}
	return nil, nil
}
func (s *appearanceStore) FindPenalty(context.Context, string) (*runhost.ActorRun, error) {
	return nil, nil
}

type appearanceLobby struct{}

func (appearanceLobby) WithRoster(context.Context, string, string, func(context.Context, runhost.Admission) error) error {
	return nil
}
func (appearanceLobby) CleanupLobby(context.Context, runhost.Admission) error { return nil }
func (appearanceLobby) CheckSoloAdmission(context.Context, string) error      { return nil }

type appearanceRoom struct {
	summaryRoom
	enemy corebattle.LifetimeActor
}

func (r appearanceRoom) Open(_ context.Context, run *summaryRun) (func(context.Context) error, error) {
	run.Round = 1
	run.Enemies = []string{r.enemy.ID}
	run.Battle.Actors = append(run.Battle.Actors, r.enemy)
	return nil, nil
}

type appearanceCombatRoom struct{}

func (appearanceCombatRoom) Combat(context.Context, *summaryRun, string, *corebattle.EquipmentResetContext, bool) (runhost.RoomCombat, error) {
	return runhost.RoomCombat{}, nil
}
func (appearanceCombatRoom) Choices(*summaryRun, string) []runhost.Choice { return nil }
func (appearanceCombatRoom) Responds(*summaryRun) bool                    { return false }

func TestRunHost_WornAndUnwornAppearanceAndJob79Form(t *testing.T) {
	ctx := context.Background()
	jobs, err := corejob.InitialCatalog()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)

	wornChar := corecharacter.Character{
		ID:       "char-worn",
		PlayerID: "player-worn",
		Name:     "WornDragon",
		JobID:    "job-79",
		Gender:   corecharacter.GenderMale,
		Level:    50,
		SP:       150,
		Stats:    corecharacter.Stats{HP: 500, MaxHP: 500, MP: 200, MaxMP: 200, Attack: 150, Defense: 100, Agility: 100},
	}
	unwornChar := corecharacter.Character{
		ID:       "char-unworn",
		PlayerID: "player-unworn",
		Name:     "PlainDragon",
		JobID:    "job-79",
		Gender:   corecharacter.GenderFemale,
		Level:    50,
		SP:       150,
		Stats:    corecharacter.Stats{HP: 500, MaxHP: 500, MP: 200, MaxMP: 200, Attack: 150, Defense: 100, Agility: 100},
	}

	chars := &summaryChars{chars: map[string]corecharacter.Character{
		wornChar.ID:   wornChar,
		unwornChar.ID: unwornChar,
	}}
	appearances := &stubAppearanceProvider{icons: map[string]string{
		wornChar.ID: "chr_012",
	}}
	battleSvc, err := battle.NewService(
		battletest.WithStubs(),
		battle.WithCharacterRepository(chars),
		battle.WithJobDefinitionProvider(jobs),
		battle.WithJobHistoryRepository(appearanceJobHistory{}),
		battle.WithAppearanceProvider(appearances),
		battle.WithInventoryRepository(runhost.EmptyInventories{}),
		battle.WithTransactionProvider(txtest.Passthrough{}),
		battle.WithTransactionRunner(txtest.UnusedRunner{}),
	)
	if err != nil {
		t.Fatal(err)
	}
	store := &appearanceStore{
		summaryStore: summaryStore{
			runs:     make(map[string]summaryRun),
			receipts: make(map[string]runhost.Receipt),
		},
		admissions: make(map[string]runhost.Admission),
	}
	enemy := corebattle.LifetimeActor{
		Participant: corebattle.Participant{
			ID:      "slime-1",
			Name:    "Slime",
			TeamID:  "enemies",
			HP:      9999,
			MaxHP:   9999,
			Defense: 10,
			Agility: 10,
			Gear:    &corebattle.BattleGearStats{},
		},
		Tension: 1,
		Hit:     95,
		NPC:     true,
	}
	clock := &fixedClock{now: now}
	svc, err := runhost.NewService[summaryRun](runhost.Config[summaryRun]{ObserveRoom: runhost.ObserveNothing[summaryRun],
		Common: runhosttest.WithStubs(runhost.Common{
			Characters:     chars,
			Inventories:    runhost.EmptyInventories{},
			Builder:        battleSvc,
			Settler:        chars,
			Jobs:           jobs,
			Penalty:        appearancePenalty{},
			Clock:          clock,
			Appearances:    appearances,
			JobAssetRunner: txtest.NewEconomy(t, chars, runhost.EmptyInventories{}, txtest.Passthrough{}), JobAssetDepots: runhost.EmptyDepots{}, JobAssetEquipment: runhost.EmptyEquipment{},
			ExitEffects: func(context.Context, string) (*runhost.DeliveryOutcome, error) { return nil, nil },
		}),
		Kind:       "appearance-test",
		Store:      store,
		Lobby:      appearanceLobby{},
		Room:       appearanceRoom{enemy: enemy},
		CombatRoom: appearanceCombatRoom{},
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Unworn player starts run with job appearance asset ID ("job_79_f").
	unwornReceipt, err := svc.Enroll(ctx, unwornChar.PlayerID, "key-unworn", runhost.Admission{
		ActorID: unwornChar.ID,
		Name:    "appearance",
		StageID: "stage-1",
		Speed:   3,
	})
	if err != nil {
		t.Fatalf("Enroll unworn: %v", err)
	}
	if got := store.runs[unwornReceipt.Command.RunID].Battle.Actors[0].Icon; got != "job_79_f" {
		t.Fatalf("unworn start icon = %q, want %q", got, "job_79_f")
	}

	// 2. Worn player starts run with worn appearance asset ID ("chr_012").
	wornReceipt, err := svc.Enroll(ctx, wornChar.PlayerID, "key-worn", runhost.Admission{
		ActorID: wornChar.ID,
		Name:    "appearance",
		StageID: "stage-1",
		Speed:   3,
	})
	if err != nil {
		t.Fatalf("Enroll worn: %v", err)
	}
	if got := store.runs[wornReceipt.Command.RunID].Battle.Actors[0].Icon; got != "chr_012" {
		t.Fatalf("worn start icon = %q, want %q", got, "chr_012")
	}

	// 3. job79 wing-shift ("翼形変化") compares actor icon against requester's worn appearance
	//    and transforms into the winged form.
	clock.now = clock.now.Add(4 * time.Second)
	shiftReceipt, err := svc.Command(ctx, runhost.Command{
		PlayerID: wornChar.PlayerID,
		ActorID:  wornChar.ID,
		RunID:    wornReceipt.Command.RunID,
		ID:       "cmd-shift",
		Version:  wornReceipt.Version,
		Action:   "job-79-breath",
	})
	if err != nil {
		t.Fatalf("Command job-79-breath: %v", err)
	}
	wingedIcon := store.runs[wornReceipt.Command.RunID].Battle.Actors[0].Icon
	if wingedIcon == "chr_012" || wingedIcon == battle.DefaultActorIcon || wingedIcon == "" {
		t.Fatalf("expected winged form icon after job-79-breath, got %q", wingedIcon)
	}

	// 4. job79 wing-release ("翼形解除") restores the requester's worn appearance ("chr_012").
	clock.now = clock.now.Add(4 * time.Second)
	if _, err := svc.Command(ctx, runhost.Command{
		PlayerID: wornChar.PlayerID,
		ActorID:  wornChar.ID,
		RunID:    wornReceipt.Command.RunID,
		ID:       "cmd-release",
		Version:  shiftReceipt.Version,
		Action:   "job-79-speed",
	}); err != nil {
		t.Fatalf("Command job-79-speed: %v", err)
	}
	if got := store.runs[wornReceipt.Command.RunID].Battle.Actors[0].Icon; got != "chr_012" {
		t.Fatalf("after job-79-speed icon = %q (winged was %q), want %q", got, wingedIcon, "chr_012")
	}

	// 5. Appearance provider error during setupTurn is propagated.
	appearances.err = errors.New("appearance lookup failed")
	if _, err := svc.ObserveRun(ctx, wornChar.PlayerID, wornChar.ID); !errors.Is(err, appearances.err) {
		t.Fatalf("ObserveRun with failing appearances err = %v, want %v", err, appearances.err)
	}
}
