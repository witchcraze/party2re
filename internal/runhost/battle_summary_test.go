package runhost_test

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	corejob "github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil/runhosttest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

type summaryRun struct {
	runhost.State
}

func (r *summaryRun) Host() *runhost.State { return &r.State }

type summaryStore struct {
	runhost.Store[summaryRun]
	runs     map[string]summaryRun
	receipts map[string]runhost.Receipt
}

func (s *summaryStore) WithRunForUpdate(ctx context.Context, _ string, _ bool, fn func(context.Context) error) error {
	return fn(ctx)
}
func (s *summaryStore) FindRun(_ context.Context, id string) (*summaryRun, error) {
	r, ok := s.runs[id]
	if !ok {
		return nil, nil
	}
	return &r, nil
}
func (s *summaryStore) SaveRun(_ context.Context, r summaryRun, _ int) error {
	s.runs[r.ID] = r
	return nil
}
func (s *summaryStore) FindRunReceipt(_ context.Context, runID, cmdID string) (*runhost.Receipt, error) {
	rec, ok := s.receipts[runID+"/"+cmdID]
	if !ok {
		return nil, nil
	}
	return &rec, nil
}
func (s *summaryStore) SaveRunReceipt(_ context.Context, rec runhost.Receipt) error {
	s.receipts[rec.Command.RunID+"/"+rec.Command.ID] = rec
	return nil
}
func (s *summaryStore) SaveRunRecipient(_ context.Context, _, _ string, _ runhost.Recipient) error {
	return nil
}
func (s *summaryStore) FindRetainedEarnings(_ context.Context, _ string) ([]runhost.RetainedEarnings, error) {
	return nil, nil
}
func (s *summaryStore) SaveRetainedRecipient(_ context.Context, _, _ string, _ runhost.Earnings, _ runhost.Recipient) error {
	return nil
}

type summaryChars struct {
	chars map[string]corecharacter.Character
}

func (c *summaryChars) FindByID(_ context.Context, id string) (corecharacter.Character, error) {
	ch, ok := c.chars[id]
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return ch, nil
}
func (c *summaryChars) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	return c.FindByID(ctx, id)
}
func (c *summaryChars) Update(_ context.Context, ch corecharacter.Character) error {
	c.chars[ch.ID] = ch
	return nil
}
func (c *summaryChars) BuildLifetimeActor(_ context.Context, id, _ string) (corebattle.LifetimeActor, error) {
	return corebattle.LifetimeActor{Participant: corebattle.Participant{ID: id}}, nil
}
func (c *summaryChars) ApplyPostBattleResult(_ context.Context, _ battle.ApplyPostBattleRequest) (battle.ApplyPostBattleResponse, error) {
	return battle.ApplyPostBattleResponse{}, nil
}

type summaryRoom struct {
	conditional bool
	exitBonus   runhost.Earnings
}

func (r summaryRoom) Prepare(*runhost.Admission) error                       { return nil }
func (r summaryRoom) AdmitMember(context.Context, *summaryRun, string) error { return nil }
func (r summaryRoom) Open(context.Context, *summaryRun) (func(context.Context) error, error) {
	return nil, nil
}
func (r summaryRoom) Actions() []string { return nil }
func (r summaryRoom) Act(context.Context, *summaryRun, runhost.Command) (runhost.Effects, error) {
	return runhost.Effects{}, nil
}
func (r summaryRoom) Exit(*summaryRun, string) (runhost.Earnings, int, error) {
	return r.exitBonus, 0, nil
}
func (r summaryRoom) Conditional(*summaryRun) bool { return r.conditional }

type fixedClock struct{ now time.Time }

func (c *fixedClock) Now() time.Time { return c.now }

type fixedRNG struct{}

func (fixedRNG) Intn(n int) int {
	if n <= 1 {
		return 0
	}
	return n - 1
}
func (fixedRNG) Float64() float64 { return 0.5 }

func newSummaryFixture(t *testing.T, enabled, conditional bool, exitBonus runhost.Earnings) (*runhost.Service[summaryRun, *summaryRun], *summaryStore, *fixedClock) {
	t.Helper()
	jobs, err := corejob.InitialCatalog()
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	clock := &fixedClock{now: start}
	chars := &summaryChars{
		chars: map[string]corecharacter.Character{
			"alice": {ID: "alice", PlayerID: "p-alice", Name: "Alice", JobID: "starter", Level: 10, Stats: corecharacter.Stats{HP: 100, MaxHP: 100, MP: 50, MaxMP: 50, Attack: 80, Defense: 20, Agility: 20}},
			"bob":   {ID: "bob", PlayerID: "p-bob", Name: "Bob", JobID: "starter", Level: 10, Stats: corecharacter.Stats{HP: 100, MaxHP: 100, MP: 50, MaxMP: 50, Attack: 60, Defense: 20, Agility: 20}},
			"watch": {ID: "watch", PlayerID: "p-watch", Name: "Watcher", JobID: "starter", Level: 10, Stats: corecharacter.Stats{HP: 100, MaxHP: 100}},
		},
	}
	run := summaryRun{
		State: runhost.State{
			ID:        "run-1",
			Encoding:  1,
			Version:   1,
			Kind:      "normal-adventure",
			LeaderID:  "alice",
			Roster:    []string{"alice", "bob"},
			Round:     1,
			Enemies:   []string{"m1", "m2"},
			StartedAt: start,
			Admission: runhost.Admission{Speed: 3, Name: "test"},
			LastActions: map[string]time.Time{
				"alice": start.Add(-10 * time.Second),
				"bob":   start.Add(-10 * time.Second),
			},
			Recipients: map[string]runhost.Recipient{
				"alice": {PlayerID: "p-alice"},
				"bob":   {PlayerID: "p-bob"},
				"watch": {PlayerID: "p-watch", Disposition: "puppet"},
			},
			Battle: corebattle.LifetimeState{
				Actors: []corebattle.LifetimeActor{
					{Participant: corebattle.Participant{ID: "alice", Name: "Alice", TeamID: "party", HP: 100, MaxHP: 100, MP: 50, MaxMP: 50, Attack: 80, Defense: 20, Agility: 20, Gear: &corebattle.BattleGearStats{}}, Hit: 100, Tension: 1, Jobs: corebattle.BattleJobs{JobID: "starter"}},
					{Participant: corebattle.Participant{ID: "bob", Name: "Bob", TeamID: "party", HP: 100, MaxHP: 100, MP: 50, MaxMP: 50, Attack: 60, Defense: 20, Agility: 20, Gear: &corebattle.BattleGearStats{}}, Hit: 100, Tension: 1, Jobs: corebattle.BattleJobs{JobID: "starter"}},
					{Participant: corebattle.Participant{ID: "m1", Name: "@スライム", TeamID: "enemy", Icon: "mon_001", HP: 60, MaxHP: 60, Defense: 0, Agility: 1, Gear: &corebattle.BattleGearStats{}, ExperienceReward: 25, GoldReward: 15}, NPC: true, Hit: 95, Tension: 1, CrystalReward: 1},
					{Participant: corebattle.Participant{ID: "m2", Name: "@ゴブリン", TeamID: "enemy", Icon: "mon_002", HP: 25, MaxHP: 25, Defense: 0, Agility: 1, Gear: &corebattle.BattleGearStats{}, ExperienceReward: 30, GoldReward: 20}, NPC: true, Hit: 95, Tension: 1},
				},
			},
		},
	}
	store := &summaryStore{
		runs:     map[string]summaryRun{"run-1": run},
		receipts: map[string]runhost.Receipt{},
	}
	svc, err := runhost.NewService[summaryRun, *summaryRun](runhost.Config[summaryRun]{CombatRoom: runhost.PlainRoom[summaryRun]{}, ObserveRoom: runhost.ObserveNothing[summaryRun],
		Common: runhosttest.WithStubs(runhost.Common{
			Characters:     chars,
			Inventories:    runhost.EmptyInventories{},
			Builder:        chars,
			Settler:        chars,
			Jobs:           jobs,
			Clock:          clock,
			RNG:            fixedRNG{},
			Penalty:        sysPenalty{},
			JobAssetRunner: txtest.NewEconomy(t, chars, runhost.EmptyInventories{}, txtest.Passthrough{}), JobAssetDepots: runhost.EmptyDepots{}, JobAssetEquipment: runhost.EmptyEquipment{},
			ExitEffects: func(context.Context, string) (*runhost.DeliveryOutcome, error) { return nil, nil },
		}),
		Kind:          "normal-adventure",
		Store:         store,
		Room:          summaryRoom{conditional: conditional, exitBonus: exitBonus},
		BattleSummary: enabled,
	})
	if err != nil {
		t.Fatal(err)
	}
	return svc, store, clock
}

func TestBattleSummaryAccumulatesAndReplaysPerMember(t *testing.T) {
	ctx := context.Background()
	svc, store, clock := newSummaryFixture(t, true, false, runhost.Earnings{EXP: 10, Gold: 5})

	// Alice hits m1 once (damages m1 without defeating), then hits m1 again to defeat it.
	r1, err := svc.Command(ctx, runhost.Command{PlayerID: "p-alice", ActorID: "alice", RunID: "run-1", ID: "c1", Version: 1, Action: "attack", TargetID: "m1"})
	if err != nil {
		t.Fatalf("alice attack 1: %v", err)
	}
	if r1.BattleSummary != nil {
		t.Fatalf("non-exit receipt must not carry battle summary: %+v", r1.BattleSummary)
	}
	clock.now = clock.now.Add(10 * time.Second)
	r2, err := svc.Command(ctx, runhost.Command{PlayerID: "p-alice", ActorID: "alice", RunID: "run-1", ID: "c2", Version: r1.Version, Action: "attack", TargetID: "m1"})
	if err != nil {
		t.Fatalf("alice attack 2: %v", err)
	}
	// Bob defeats m2.
	clock.now = clock.now.Add(10 * time.Second)
	r3, err := svc.Command(ctx, runhost.Command{PlayerID: "p-bob", ActorID: "bob", RunID: "run-1", ID: "c3", Version: r2.Version, Action: "attack", TargetID: "m2"})
	if err != nil {
		t.Fatalf("bob attack: %v", err)
	}

	// Watcher exits: spectators/watchers get no battle summary.
	watchExit, err := svc.Command(ctx, runhost.Command{PlayerID: "p-watch", ActorID: "watch", RunID: "run-1", ID: "c-watch", Version: r3.Version, Action: "exit"})
	if err != nil {
		t.Fatalf("watcher exit: %v", err)
	}
	if watchExit.BattleSummary != nil {
		t.Fatalf("watcher exit must not carry battle summary: %+v", watchExit.BattleSummary)
	}

	// Advance clock to 75s total elapsed and exit Alice.
	clock.now = clock.now.Add(55 * time.Second)
	aliceCmd := runhost.Command{PlayerID: "p-alice", ActorID: "alice", RunID: "run-1", ID: "c-exit-alice", Version: watchExit.Version, Action: "exit"}
	aliceExit, err := svc.Command(ctx, aliceCmd)
	if err != nil {
		t.Fatalf("alice exit: %v", err)
	}
	if aliceExit.BattleSummary == nil {
		t.Fatalf("alice exit missing battle summary")
	}
	s := aliceExit.BattleSummary
	if s.TotalDamage <= 0 || s.MaxDamage <= 0 || s.TotalDamage < s.MaxDamage {
		t.Fatalf("unexpected alice damage totals: %+v", s)
	}
	if s.KOCount != 1 || !slices.Equal(s.DefeatedMonsters, []runhost.DefeatedMonster{{Name: "@スライム", Icon: "mon_001"}}) {
		t.Fatalf("unexpected alice KOs: %+v", s)
	}
	// Both members shared defeat rewards from m1 (25/15/1) and m2 (30/20/0), excluding exitBonus (10/5/0).
	if s.Experience != 55 || s.Gold != 35 || s.Crystals != 1 {
		t.Fatalf("alice summary earnings = (%d,%d,%d), want (55,35,1)", s.Experience, s.Gold, s.Crystals)
	}
	if aliceExit.Recipient.Applied.EXP != 65 || aliceExit.Recipient.Applied.Gold != 40 {
		t.Fatalf("alice applied ledger should include exit bonus: %+v", aliceExit.Recipient.Applied)
	}
	if s.DurationSeconds != 75 {
		t.Fatalf("alice duration = %d, want 75", s.DurationSeconds)
	}

	// Resending the exact exit command returns the identical summary.
	replayed, err := svc.Command(ctx, aliceCmd)
	if err != nil {
		t.Fatalf("alice exit replay: %v", err)
	}
	if !reflect.DeepEqual(replayed.BattleSummary, s) {
		t.Fatalf("replayed summary mismatch: got %+v, want %+v", replayed.BattleSummary, s)
	}

	// Alice's record is pruned from run state; Bob keeps only Bob's record.
	saved := store.runs["run-1"]
	if _, exists := saved.Records["alice"]; exists {
		t.Fatalf("departed member record should be deleted from state")
	}
	clock.now = clock.now.Add(15 * time.Second)
	bobExit, err := svc.Command(ctx, runhost.Command{PlayerID: "p-bob", ActorID: "bob", RunID: "run-1", ID: "c-exit-bob", Version: aliceExit.Version, Action: "exit"})
	if err != nil {
		t.Fatalf("bob exit: %v", err)
	}
	if bobExit.BattleSummary == nil {
		t.Fatalf("bob exit missing battle summary")
	}
	if bobExit.BattleSummary.KOCount != 1 || !slices.Equal(bobExit.BattleSummary.DefeatedMonsters, []runhost.DefeatedMonster{{Name: "@ゴブリン", Icon: "mon_002"}}) {
		t.Fatalf("bob summary should contain only bob's KOs: %+v", bobExit.BattleSummary)
	}
	if bobExit.BattleSummary.DurationSeconds != 90 {
		t.Fatalf("bob duration = %d, want 90", bobExit.BattleSummary.DurationSeconds)
	}
}

func TestBattleSummaryDisabledAndConditionalModes(t *testing.T) {
	ctx := context.Background()

	// Non-summary room (e.g. PvP, GvG, boss/sealing) returns no BattleSummary.
	svcDisabled, storeDisabled, clockDisabled := newSummaryFixture(t, false, false, runhost.Earnings{})
	r1, err := svcDisabled.Command(ctx, runhost.Command{PlayerID: "p-bob", ActorID: "bob", RunID: "run-1", ID: "c1", Version: 1, Action: "attack", TargetID: "m2"})
	if err != nil {
		t.Fatalf("disabled room attack: %v", err)
	}
	clockDisabled.now = clockDisabled.now.Add(10 * time.Second)
	exitDisabled, err := svcDisabled.Command(ctx, runhost.Command{PlayerID: "p-bob", ActorID: "bob", RunID: "run-1", ID: "c2", Version: r1.Version, Action: "exit"})
	if err != nil {
		t.Fatalf("disabled room exit: %v", err)
	}
	if exitDisabled.BattleSummary != nil {
		t.Fatalf("disabled room must omit battle summary: %+v", exitDisabled.BattleSummary)
	}
	if len(storeDisabled.runs["run-1"].Records) != 0 {
		t.Fatalf("disabled room must not accumulate records: %+v", storeDisabled.runs["run-1"].Records)
	}

	// Conditional (try) mode records damage and KOs, but keeps acquired totals at 0 (_battle.cgi:211).
	svcTry, _, clockTry := newSummaryFixture(t, true, true, runhost.Earnings{})
	rTry, err := svcTry.Command(ctx, runhost.Command{PlayerID: "p-bob", ActorID: "bob", RunID: "run-1", ID: "c1", Version: 1, Action: "attack", TargetID: "m2"})
	if err != nil {
		t.Fatalf("try mode attack: %v", err)
	}
	clockTry.now = clockTry.now.Add(10 * time.Second)
	exitTry, err := svcTry.Command(ctx, runhost.Command{PlayerID: "p-bob", ActorID: "bob", RunID: "run-1", ID: "c2", Version: rTry.Version, Action: "exit"})
	if err != nil {
		t.Fatalf("try mode exit: %v", err)
	}
	if exitTry.BattleSummary == nil {
		t.Fatalf("try mode exit missing battle summary")
	}
	if exitTry.BattleSummary.TotalDamage <= 0 || exitTry.BattleSummary.KOCount != 1 {
		t.Fatalf("try mode should still record damage and KOs: %+v", exitTry.BattleSummary)
	}
	if exitTry.BattleSummary.Experience != 0 || exitTry.BattleSummary.Gold != 0 || exitTry.BattleSummary.Crystals != 0 {
		t.Fatalf("try mode must not record conditional earnings into battle summary: %+v", exitTry.BattleSummary)
	}
}

func TestBattleSummaryZeroCombatAndPerMemberStartTime(t *testing.T) {
	ctx := context.Background()
	svc, store, clock := newSummaryFixture(t, true, false, runhost.Earnings{})

	// Set Alice's per-member StartedAt earlier (as from lobby join), and clear State.StartedAt for Bob's fallback check.
	r := store.runs["run-1"]
	r.Records = map[string]runhost.BattleRecord{
		"alice": {StartedAt: clock.now.Add(-40 * time.Second)},
	}
	r.StartedAt = time.Time{}
	store.runs["run-1"] = r

	// Immediate zero-combat exit for Alice uses her per-member StartedAt (40s) and non-nil empty DefeatedMonsters.
	aliceExit, err := svc.Command(ctx, runhost.Command{PlayerID: "p-alice", ActorID: "alice", RunID: "run-1", ID: "c-zero-alice", Version: 1, Action: "exit"})
	if err != nil {
		t.Fatalf("alice immediate exit: %v", err)
	}
	if aliceExit.BattleSummary == nil {
		t.Fatalf("missing battle summary")
	}
	if aliceExit.BattleSummary.DurationSeconds != 40 {
		t.Fatalf("alice duration = %d, want 40", aliceExit.BattleSummary.DurationSeconds)
	}
	if aliceExit.BattleSummary.DefeatedMonsters == nil || len(aliceExit.BattleSummary.DefeatedMonsters) != 0 {
		t.Fatalf("expected non-nil empty DefeatedMonsters, got %#v", aliceExit.BattleSummary.DefeatedMonsters)
	}

	// Bob has no per-member StartedAt and State.StartedAt is zero: duration is safely 0 (not ~63B seconds).
	bobExit, err := svc.Command(ctx, runhost.Command{PlayerID: "p-bob", ActorID: "bob", RunID: "run-1", ID: "c-zero-bob", Version: aliceExit.Version, Action: "exit"})
	if err != nil {
		t.Fatalf("bob immediate exit: %v", err)
	}
	if bobExit.BattleSummary == nil || bobExit.BattleSummary.DurationSeconds != 0 {
		t.Fatalf("bob zero StartedAt duration = %+v, want 0", bobExit.BattleSummary)
	}
}

func TestBattleSummaryDefeatedMonsterAppearanceAndStateRoundTrip(t *testing.T) {
	ctx := context.Background()
	svc, store, clock := newSummaryFixture(t, true, false, runhost.Earnings{})

	// Simulate a transformed/summoned enemy whose appearance changed before defeat.
	r := store.runs["run-1"]
	r.Battle.Actors[2].Icon = "mon_042"
	r.Battle.Actors[3].Icon = "job_003"
	store.runs["run-1"] = r

	// Alice defeats transformed m1 (2 hits), then defeats summoned m2 (1 hit).
	r1, err := svc.Command(ctx, runhost.Command{PlayerID: "p-alice", ActorID: "alice", RunID: "run-1", ID: "c1", Version: 1, Action: "attack", TargetID: "m1"})
	if err != nil {
		t.Fatalf("alice attack 1: %v", err)
	}
	clock.now = clock.now.Add(10 * time.Second)
	r2, err := svc.Command(ctx, runhost.Command{PlayerID: "p-alice", ActorID: "alice", RunID: "run-1", ID: "c2", Version: r1.Version, Action: "attack", TargetID: "m1"})
	if err != nil {
		t.Fatalf("alice attack 2: %v", err)
	}
	clock.now = clock.now.Add(10 * time.Second)
	r3, err := svc.Command(ctx, runhost.Command{PlayerID: "p-alice", ActorID: "alice", RunID: "run-1", ID: "c3", Version: r2.Version, Action: "attack", TargetID: "m2"})
	if err != nil {
		t.Fatalf("alice attack 3: %v", err)
	}

	// Round-trip runs.state_json before exit to confirm BattleRecord persistence.
	rawState, err := json.Marshal(store.runs["run-1"])
	if err != nil {
		t.Fatalf("marshal state: %v", err)
	}
	var reloaded summaryRun
	if err := json.Unmarshal(rawState, &reloaded); err != nil {
		t.Fatalf("unmarshal state: %v", err)
	}
	store.runs["run-1"] = reloaded

	clock.now = clock.now.Add(10 * time.Second)
	exitReceipt, err := svc.Command(ctx, runhost.Command{PlayerID: "p-alice", ActorID: "alice", RunID: "run-1", ID: "c-exit", Version: r3.Version, Action: "exit"})
	if err != nil {
		t.Fatalf("alice exit: %v", err)
	}
	want := []runhost.DefeatedMonster{
		{Name: "@スライム", Icon: "mon_042"},
		{Name: "@ゴブリン", Icon: "job_003"},
	}
	if exitReceipt.BattleSummary == nil || !slices.Equal(exitReceipt.BattleSummary.DefeatedMonsters, want) {
		t.Fatalf("defeated_monsters = %+v, want %+v", exitReceipt.BattleSummary, want)
	}

	// Round-trip run_receipts.receipt_json.
	rawReceipt, err := json.Marshal(exitReceipt)
	if err != nil {
		t.Fatalf("marshal receipt: %v", err)
	}
	var decodedReceipt runhost.Receipt
	if err := json.Unmarshal(rawReceipt, &decodedReceipt); err != nil {
		t.Fatalf("unmarshal receipt: %v", err)
	}
	if decodedReceipt.BattleSummary == nil || !slices.Equal(decodedReceipt.BattleSummary.DefeatedMonsters, want) {
		t.Fatalf("reloaded receipt defeated_monsters = %+v, want %+v", decodedReceipt.BattleSummary, want)
	}

}
