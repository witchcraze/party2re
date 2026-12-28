package character_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

type stubPlayerReader struct {
	players map[string]coreplayer.Player
	err     error
}

func (r stubPlayerReader) FindByID(_ context.Context, id string) (coreplayer.Player, error) {
	if r.err != nil {
		return coreplayer.Player{}, r.err
	}
	p, ok := r.players[id]
	if !ok {
		return coreplayer.Player{}, coreplayer.ErrPlayerNotFound
	}
	return p, nil
}

type stubMemoryRepo struct {
	entries []character.Memory
}

func (r *stubMemoryRepo) AppendMemory(_ context.Context, _ string, kind corecharacter.MemoryKind, content string) error {
	r.entries = append(r.entries, character.Memory{Kind: kind, Content: content})
	return nil
}

func (r *stubMemoryRepo) ListMemories(_ context.Context, _ string, _ int) ([]character.Memory, error) {
	return r.entries, nil
}

func TestService_SoftBannedExcludedFromProfileTrajectoryAndReferral(t *testing.T) {
	ctx := context.Background()
	bannedAt := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	repo := &inspectFakes{chars: map[string]corecharacter.Character{}}
	players := stubPlayerReader{players: map[string]coreplayer.Player{
		"player-active": {ID: "player-active"},
		"player-banned": {ID: "player-banned", BannedAt: &bannedAt},
	}}
	memories := &stubMemoryRepo{}
	var deliveries []string
	svc, err := character.NewService(
		&bannedCharRepo{chars: repo.chars}, character.WithStubs,
		character.WithTransactionProvider(txtest.Passthrough{}),
		character.WithTransactionRunner(txtest.UnusedRunner{}),
		character.WithMemoryRepository(memories),
		character.WithPlayerReader(players),
		character.WithReferralDelivery(func(_ context.Context, referrerID string, _ corecharacter.Character) error {
			deliveries = append(deliveries, referrerID)
			return nil
		}),
	)
	if err != nil {
		t.Fatal(err)
	}

	active, err := svc.Create(ctx, "player-active", "Active")
	if err != nil {
		t.Fatal(err)
	}
	banned, err := svc.Create(ctx, "player-banned", "Banned")
	if err != nil {
		t.Fatal(err)
	}

	// Active character reads succeed.
	if _, err := svc.GetProfile(ctx, active.ID); err != nil {
		t.Fatalf("active GetProfile: %v", err)
	}
	if _, err := svc.Trajectory(ctx, active.ID); err != nil {
		t.Fatalf("active Trajectory: %v", err)
	}

	// Soft-banned character reads behave as absent.
	if _, err := svc.GetProfile(ctx, banned.ID); !errors.Is(err, corecharacter.ErrNotFound) {
		t.Fatalf("banned GetProfile err = %v, want ErrNotFound", err)
	}
	if _, err := svc.Trajectory(ctx, banned.ID); !errors.Is(err, corecharacter.ErrNotFound) {
		t.Fatalf("banned Trajectory err = %v, want ErrNotFound", err)
	}

	// Referral to a soft-banned referrer succeeds without delivering item-023.
	if _, err := svc.CreateWithOptions(ctx, "player-new-1", "Newbie1", corecharacter.CreationOptions{
		JobID: "job-01", Gender: "m", ReferrerCharacterID: banned.ID,
	}); err != nil {
		t.Fatalf("CreateWithOptions banned referrer: %v", err)
	}
	if len(deliveries) != 0 {
		t.Fatalf("referral deliveries = %v, want none for banned referrer", deliveries)
	}

	// Referral to an active referrer delivers normally.
	if _, err := svc.CreateWithOptions(ctx, "player-new-2", "Newbie2", corecharacter.CreationOptions{
		JobID: "job-01", Gender: "m", ReferrerCharacterID: active.ID,
	}); err != nil {
		t.Fatalf("CreateWithOptions active referrer: %v", err)
	}
	if len(deliveries) != 1 || deliveries[0] != active.ID {
		t.Fatalf("referral deliveries = %v, want [%s]", deliveries, active.ID)
	}

	// Player lookup storage errors propagate rather than masquerading as absent.
	storageErr := errors.New("player store down")
	failingSvc, err := character.NewService(
		&bannedCharRepo{chars: repo.chars}, character.WithStubs,
		character.WithTransactionProvider(txtest.Passthrough{}),
		character.WithTransactionRunner(txtest.UnusedRunner{}),
		character.WithMemoryRepository(memories),
		character.WithPlayerReader(stubPlayerReader{err: storageErr}),
		character.WithReferralDelivery(func(context.Context, string, corecharacter.Character) error {
			t.Fatal("referral delivery should not run when player lookup fails")
			return nil
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := failingSvc.GetProfile(ctx, active.ID); !errors.Is(err, storageErr) {
		t.Fatalf("GetProfile storage err = %v, want %v", err, storageErr)
	}
	if _, err := failingSvc.Trajectory(ctx, active.ID); !errors.Is(err, storageErr) {
		t.Fatalf("Trajectory storage err = %v, want %v", err, storageErr)
	}
	if _, err := failingSvc.CreateWithOptions(ctx, "player-new-3", "Newbie3", corecharacter.CreationOptions{
		JobID: "job-01", Gender: "m", ReferrerCharacterID: active.ID,
	}); !errors.Is(err, storageErr) {
		t.Fatalf("CreateWithOptions storage err = %v, want %v", err, storageErr)
	}
}

func TestInspect_SoftBannedTargetTreatedAsAbsent(t *testing.T) {
	ctx := context.Background()
	bannedAt := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	f := &inspectFakes{
		chars: map[string]corecharacter.Character{
			"char-1": {ID: "char-1", PlayerID: "p1", Name: "Alice"},
			"char-2": {ID: "char-2", PlayerID: "p2", Name: "BannedBob"},
		},
		invs: map[string]coreinventory.Inventory{},
	}
	players := stubPlayerReader{players: map[string]coreplayer.Player{
		"p1": {ID: "p1"},
		"p2": {ID: "p2", BannedAt: &bannedAt},
	}}
	svc := newInspector(f)
	svc.Players = players

	for _, target := range [][2]string{{"char-2", ""}, {"", "BannedBob"}} {
		res, err := svc.Inspect(ctx, "char-1", target[0], target[1])
		if err != nil || res.CharacterID != "char-1" || !res.Self {
			t.Fatalf("target=%v: got %+v err=%v, want self fallback", target, res, err)
		}
	}

	// Player read failure propagates instead of falling back to self.
	storageErr := errors.New("player db down")
	svc.Players = stubPlayerReader{err: storageErr}
	if _, err := svc.Inspect(ctx, "char-1", "", "BannedBob"); !errors.Is(err, storageErr) {
		t.Fatalf("storage error = %v, want %v", err, storageErr)
	}
}

type bannedCharRepo struct {
	character.Repository
	chars map[string]corecharacter.Character
}

func (r *bannedCharRepo) Save(_ context.Context, value corecharacter.Character) error {
	r.chars[value.ID] = value
	return nil
}

func (r *bannedCharRepo) RecordFirstSave(context.Context, string) error { return nil }

func (r *bannedCharRepo) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	return r.FindByID(ctx, id)
}
func (*bannedCharRepo) GetProfile(context.Context, string) (character.Profile, error) {
	return character.Profile{}, character.ErrNotFound
}
func (r *bannedCharRepo) FindByID(_ context.Context, id string) (corecharacter.Character, error) {
	c, ok := r.chars[id]
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return c, nil
}

func (r *bannedCharRepo) FindByPlayerID(_ context.Context, playerID string) (corecharacter.Character, error) {
	for _, c := range r.chars {
		if c.PlayerID == playerID {
			return c, nil
		}
	}
	return corecharacter.Character{}, corecharacter.ErrNotFound
}

func (r *bannedCharRepo) Update(_ context.Context, value corecharacter.Character) error {
	r.chars[value.ID] = value
	return nil
}

func (r *bannedCharRepo) DeleteIf(context.Context, string, func(context.Context) error) error {
	return nil
}
func (r *bannedCharRepo) DeleteSharedRows(context.Context, string) error       { return nil }
func (r *bannedCharRepo) LockDeletionLetters(context.Context, ...string) error { return nil }
