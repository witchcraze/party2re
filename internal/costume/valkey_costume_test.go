package costume_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/valkey-io/valkey-go"
	"github.com/witchcraze/party2re/internal/costume"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/valkeytest"
)

func TestValkeyCostumeRepository_NilClient(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Fatal("expected panic on nil Valkey client")
		}
	}()
	costume.NewValkeyCostumeRepository(nil)
}

func TestValkeyCostumeRepository_GetActiveCostume(t *testing.T) {
	ctx := context.Background()

	// 1. Key not found (Nil)
	client := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(ctx context.Context, cmd valkey.Completed) valkey.ValkeyResult {
		return valkeytest.MakeNilResult()
	}))
	repo := costume.NewValkeyCostumeRepository(client)
	c, err := repo.GetActiveCostume(ctx, "c1")
	if err != nil || c != nil {
		t.Fatalf("expected nil, nil for missing key, got: %v, %v", c, err)
	}

	// 2. Client error
	clientErr := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(ctx context.Context, cmd valkey.Completed) valkey.ValkeyResult {
		return valkeytest.MakeErrorResult(errors.New("valkey connection broken"))
	}))
	repoErr := costume.NewValkeyCostumeRepository(clientErr)
	_, err = repoErr.GetActiveCostume(ctx, "c1")
	if err == nil {
		t.Fatal("expected error from broken valkey connection")
	}

	// 3. Valid JSON active costume
	active := costume.ActiveCostume{
		CharacterID: "c1",
		Icon:        "chr_012",
		RentedAt:    time.Now().Add(-48 * time.Hour).UTC(),
	}
	raw, _ := json.Marshal(active)
	clientOK := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(ctx context.Context, cmd valkey.Completed) valkey.ValkeyResult {
		return valkeytest.MakeStringResult(string(raw))
	}))
	repoOK := costume.NewValkeyCostumeRepository(clientOK)
	got, err := repoOK.GetActiveCostume(ctx, "c1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got == nil || got.CharacterID != "c1" || got.Icon != "chr_012" {
		t.Fatalf("unexpected costume returned: %+v", got)
	}

	// 4. Legacy payload with past expires_at still loads as active (no time-based expiry)
	rawLegacy := `{"character_id":"c1","item_no":44,"item_name":"ピンクスカート","icon":"chr_001","rented_at":"2026-01-01T00:00:00Z","expires_at":"2026-01-01T15:00:00Z"}`
	clientLegacy := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(ctx context.Context, cmd valkey.Completed) valkey.ValkeyResult {
		return valkeytest.MakeStringResult(rawLegacy)
	}))
	repoLegacy := costume.NewValkeyCostumeRepository(clientLegacy)
	gotLegacy, err := repoLegacy.GetActiveCostume(ctx, "c1")
	if err != nil || gotLegacy == nil || gotLegacy.Icon != "chr_001" {
		t.Fatalf("expected legacy payload without time expiry to stay active, got: %+v, %v", gotLegacy, err)
	}

	// 5. Corrupt JSON
	clientBadJSON := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(ctx context.Context, cmd valkey.Completed) valkey.ValkeyResult {
		return valkeytest.MakeStringResult("invalid json{")
	}))
	repoBadJSON := costume.NewValkeyCostumeRepository(clientBadJSON)
	_, err = repoBadJSON.GetActiveCostume(ctx, "c1")
	if err == nil {
		t.Fatal("expected unmarshal error on corrupt JSON")
	}
}

func TestValkeyCostumeRepository_GetActiveCostumes(t *testing.T) {
	for name, tc := range map[string]struct {
		ids    []string
		result valkey.ValkeyResult
		ok     bool
		want   [][]string
	}{
		"no characters": {nil, valkeytest.MakeErrorResult(errors.New("must not be read")), true, nil},
		"one read for all": {[]string{"c1", "c2"}, valkeytest.MakeStringSliceResult([]string{`{"icon":"a"}`, `{"icon":"b"}`}), true,
			[][]string{{"MGET", "party2:costume:active:c1", "party2:costume:active:c2"}}},
		"store down": {[]string{"c1"}, valkeytest.MakeErrorResult(errors.New("store down")), false,
			[][]string{{"MGET", "party2:costume:active:c1"}}},
		"malformed": {[]string{"c1"}, valkeytest.MakeStringSliceResult([]string{"{"}), false,
			[][]string{{"MGET", "party2:costume:active:c1"}}},
		"missing value": {[]string{"c1", "c2"}, valkeytest.MakeStringSliceResult([]string{`{"icon":"a"}`}), false,
			[][]string{{"MGET", "party2:costume:active:c1", "party2:costume:active:c2"}}},
	} {
		t.Run(name, func(t *testing.T) {
			client := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(context.Context, valkey.Completed) valkey.ValkeyResult { return tc.result }))
			got, err := costume.NewValkeyCostumeRepository(client).GetActiveCostumes(t.Context(), tc.ids)
			if (err == nil) != tc.ok || (tc.ok && len(got) != len(tc.ids)) {
				t.Fatalf("got %v, %v", got, err)
			}
			if commands := client.RecordedCommandStrings(); len(commands) != len(tc.want) || (len(tc.want) > 0 && !reflect.DeepEqual(commands, tc.want)) {
				t.Fatalf("commands %v, want %v", commands, tc.want)
			}
		})
	}
}

// Whoever wears no costume is left out, in either store.
func TestGetActiveCostumesMixed(t *testing.T) {
	check := func(t *testing.T, repo costume.Repository) {
		for id, icon := range map[string]string{"c1": "chr_012", "c3": "chr_001"} {
			if err := repo.SaveActiveCostume(t.Context(), costume.ActiveCostume{CharacterID: id, Icon: icon}); err != nil {
				t.Fatal(err)
			}
		}
		got, err := repo.GetActiveCostumes(t.Context(), []string{"c1", "c2", "c3"})
		if err != nil || len(got) != 2 || got["c1"] == nil || got["c1"].Icon != "chr_012" || got["c3"] == nil || got["c3"].Icon != "chr_001" {
			t.Fatalf("got %v, %v", got, err)
		}
	}
	t.Run("memory", func(t *testing.T) { check(t, costume.NewMemoryCostumeRepository()) })
	t.Run("valkey", func(t *testing.T) {
		check(t, costume.NewValkeyCostumeRepository(testutil.OpenIsolatedValkey(t, "party2:test:costume:")))
	})
}

func TestValkeyCostumeRepository_SaveActiveCostume(t *testing.T) {
	ctx := context.Background()

	var recordedCmd []string
	client := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(ctx context.Context, cmd valkey.Completed) valkey.ValkeyResult {
		recordedCmd = cmd.Commands()
		return valkeytest.MakeOKResult()
	}))
	repo := costume.NewValkeyCostumeRepository(client)

	active := costume.ActiveCostume{
		CharacterID: "char-123",
		Icon:        "m55.gif",
	}
	err := repo.SaveActiveCostume(ctx, active)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	expectedPrefix := []string{"SET", "party2:costume:active:char-123"}
	if len(recordedCmd) != 3 || !reflect.DeepEqual(recordedCmd[:2], expectedPrefix) {
		t.Fatalf("unexpected commands recorded (expected persistent SET without TTL): %v", recordedCmd)
	}
}

func TestValkeyCostumeRepository_ClearActiveCostume(t *testing.T) {
	ctx := context.Background()

	var recordedCmd []string
	client := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(ctx context.Context, cmd valkey.Completed) valkey.ValkeyResult {
		recordedCmd = cmd.Commands()
		return valkeytest.MakeOKResult()
	}))
	repo := costume.NewValkeyCostumeRepository(client)

	err := repo.ClearActiveCostume(ctx, "char-123")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	expectedCmd := []string{"DEL", "party2:costume:active:char-123"}
	if !reflect.DeepEqual(recordedCmd, expectedCmd) {
		t.Fatalf("expected %v, got %v", expectedCmd, recordedCmd)
	}
}

func TestValkeyCostumeRepository_ClearActiveCostumeWithClaim(t *testing.T) {
	ctx := context.Background()

	// 1. Empty token/character/category validation
	client := valkeytest.NewMockClient()
	repo := costume.NewValkeyCostumeRepository(client)
	if _, err := repo.ClearActiveCostumeWithClaim(ctx, "c1", "waking", ""); err == nil {
		t.Error("expected error on empty token")
	}
	if _, err := repo.ClearActiveCostumeWithClaim(ctx, "", "waking", "tok"); err == nil {
		t.Error("expected error on empty characterID")
	}
	if _, err := repo.ClearActiveCostumeWithClaim(ctx, "c1", "", "tok"); err == nil {
		t.Error("expected error on empty category")
	}

	// 2. Successful atomic deletion (Lua returns 1)
	var recordedCmd []string
	clientOK := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(ctx context.Context, cmd valkey.Completed) valkey.ValkeyResult {
		recordedCmd = cmd.Commands()
		return valkeytest.MakeIntResult(1)
	}))
	repoOK := costume.NewValkeyCostumeRepository(clientOK)
	reset, err := repoOK.ClearActiveCostumeWithClaim(ctx, "char-123", "waking", "token-match")
	if err != nil || !reset {
		t.Fatalf("expected true, nil on token match, got: %v, %v", reset, err)
	}
	if !slices.Contains(recordedCmd, "party2:timer:waking:char-123") || !slices.Contains(recordedCmd, "party2:costume:active:char-123") {
		t.Fatalf("unexpected Lua keys in command: %v", recordedCmd)
	}

	// 3. Token mismatch (Lua returns 0)
	clientMismatch := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(ctx context.Context, cmd valkey.Completed) valkey.ValkeyResult {
		return valkeytest.MakeIntResult(0)
	}))
	repoMismatch := costume.NewValkeyCostumeRepository(clientMismatch)
	reset, err = repoMismatch.ClearActiveCostumeWithClaim(ctx, "char-123", "waking", "wrong-token")
	if err != nil || reset {
		t.Fatalf("expected false, nil on token mismatch, got: %v, %v", reset, err)
	}
}

func TestValkeyCostumeRepository_RestoreActiveCostume_NativeCommands(t *testing.T) {
	ctx := context.Background()
	key := "party2:costume:active:char-1"
	now := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	prev := costume.ActiveCostume{CharacterID: "char-1", Icon: "a", RentedAt: now}
	applied := costume.ActiveCostume{CharacterID: "char-1", Icon: "b", RentedAt: now}
	cleared := costume.ActiveCostume{CharacterID: "char-1"}
	prevRaw, _ := json.Marshal(prev)
	appliedRaw, _ := json.Marshal(applied)

	t.Run("applied and previous uses SET IFEQ", func(t *testing.T) {
		var got []string
		client := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(_ context.Context, cmd valkey.Completed) valkey.ValkeyResult {
			got = cmd.Commands()
			return valkeytest.MakeOKResult()
		}))
		ok, err := costume.NewValkeyCostumeRepository(client).RestoreActiveCostume(ctx, applied, &prev)
		if err != nil || !ok {
			t.Fatalf("got %v, %v; want true, nil", ok, err)
		}
		want := []string{"SET", key, string(prevRaw), "IFEQ", string(appliedRaw)}
		if !slices.Equal(got, want) {
			t.Fatalf("cmd = %v, want %v", got, want)
		}
	})

	t.Run("applied and nil previous uses DELIFEQ", func(t *testing.T) {
		var got []string
		client := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(_ context.Context, cmd valkey.Completed) valkey.ValkeyResult {
			got = cmd.Commands()
			return valkeytest.MakeIntResult(1)
		}))
		ok, err := costume.NewValkeyCostumeRepository(client).RestoreActiveCostume(ctx, applied, nil)
		if err != nil || !ok {
			t.Fatalf("got %v, %v; want true, nil", ok, err)
		}
		want := []string{"DELIFEQ", key, string(appliedRaw)}
		if !slices.Equal(got, want) {
			t.Fatalf("cmd = %v, want %v", got, want)
		}
	})

	t.Run("cleared and previous uses SET NX", func(t *testing.T) {
		var got []string
		client := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(_ context.Context, cmd valkey.Completed) valkey.ValkeyResult {
			got = cmd.Commands()
			return valkeytest.MakeOKResult()
		}))
		ok, err := costume.NewValkeyCostumeRepository(client).RestoreActiveCostume(ctx, cleared, &prev)
		if err != nil || !ok {
			t.Fatalf("got %v, %v; want true, nil", ok, err)
		}
		want := []string{"SET", key, string(prevRaw), "NX"}
		if !slices.Equal(got, want) {
			t.Fatalf("cmd = %v, want %v", got, want)
		}
	})

	t.Run("cleared and nil previous uses EXISTS", func(t *testing.T) {
		var got []string
		client := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(_ context.Context, cmd valkey.Completed) valkey.ValkeyResult {
			got = cmd.Commands()
			return valkeytest.MakeIntResult(0)
		}))
		ok, err := costume.NewValkeyCostumeRepository(client).RestoreActiveCostume(ctx, cleared, nil)
		if err != nil || !ok {
			t.Fatalf("got %v, %v; want true, nil", ok, err)
		}
		want := []string{"EXISTS", key}
		if !slices.Equal(got, want) {
			t.Fatalf("cmd = %v, want %v", got, want)
		}
	})
}
