package player_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/valkey-io/valkey-go"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/player"
	"github.com/witchcraze/party2re/internal/testutil"
)

const benchPlayerID = "player-benchmark"

func newBenchmarkValkeySessionRepo(tb testing.TB, client valkey.Client, playerID string) (*player.ValkeySessionRepository, string, string) {
	tb.Helper()
	runID := id.New()
	sessionPrefix := "party2:test:bench:session:" + runID + ":"
	playerPrefix := "party2:test:bench:player:sessions:" + runID + ":"
	repo := player.NewValkeySessionRepository(
		client,
		player.WithSessionKeyPrefix(sessionPrefix),
		player.WithPlayerSessionsKeyPrefix(playerPrefix),
	)
	tb.Cleanup(func() {
		if err := repo.DeleteByPlayerID(context.Background(), playerID); err != nil {
			tb.Errorf("cleanup benchmark sessions: %v", err)
		}
	})
	return repo, sessionPrefix, playerPrefix
}

func BenchmarkMemorySessionSave(b *testing.B) {
	ctx := context.Background()
	repo := newMemorySessionRepository()
	now := time.Now().UTC()

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		sess := coreplayer.Session{
			ID:        fmt.Sprintf("token-%d", i),
			PlayerID:  "player-benchmark",
			CreatedAt: now,
			ExpiresAt: now.Add(player.SessionDuration),
		}
		if err := repo.Save(ctx, sess); err != nil {
			b.Fatalf("Save failed: %v", err)
		}
	}
}

func BenchmarkMemorySessionFind(b *testing.B) {
	ctx := context.Background()
	repo := newMemorySessionRepository()
	now := time.Now().UTC()
	sess := coreplayer.Session{
		ID:        "token-constant",
		PlayerID:  "player-benchmark",
		CreatedAt: now,
		ExpiresAt: now.Add(player.SessionDuration),
	}
	if err := repo.Save(ctx, sess); err != nil {
		b.Fatalf("Save failed: %v", err)
	}

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		_, err := repo.FindByID(ctx, sess.ID)
		if err != nil {
			b.Fatalf("FindByID failed: %v", err)
		}
	}
}

func BenchmarkValkeySessionSave_LiveValkey(b *testing.B) {
	client := testutil.OpenValkey(b)

	ctx := context.Background()
	repo, _, _ := newBenchmarkValkeySessionRepo(b, client, benchPlayerID)
	now := time.Now().UTC()

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		sess := coreplayer.Session{
			ID:        fmt.Sprintf("bench-token-%d", i),
			PlayerID:  benchPlayerID,
			CreatedAt: now,
			ExpiresAt: now.Add(player.SessionDuration),
		}
		if err := repo.Save(ctx, sess); err != nil {
			b.Fatalf("Save failed: %v", err)
		}
	}
	b.StopTimer()
}

func BenchmarkValkeySessionFind_LiveValkey(b *testing.B) {
	client := testutil.OpenValkey(b)

	ctx := context.Background()
	repo, _, _ := newBenchmarkValkeySessionRepo(b, client, benchPlayerID)
	now := time.Now().UTC()
	sess := coreplayer.Session{
		ID:        "bench-token-find",
		PlayerID:  benchPlayerID,
		CreatedAt: now,
		ExpiresAt: now.Add(player.SessionDuration),
	}
	if err := repo.Save(ctx, sess); err != nil {
		b.Fatalf("Save failed: %v", err)
	}

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		_, err := repo.FindByID(ctx, sess.ID)
		if err != nil {
			b.Fatalf("FindByID failed: %v", err)
		}
	}
	b.StopTimer()
}

func TestValkeySessionBenchmarks_IsolateAndCleanFixtures(t *testing.T) {
	client := testutil.OpenValkey(t)
	ctx := context.Background()

	defaultRepo := player.NewValkeySessionRepository(client)
	unrelatedToken := "unrelated-token-" + id.New()
	now := time.Now().UTC()
	unrelated := coreplayer.Session{
		ID:        unrelatedToken,
		PlayerID:  benchPlayerID,
		CreatedAt: now,
		ExpiresAt: now.Add(player.SessionDuration),
	}
	if err := defaultRepo.Save(ctx, unrelated); err != nil {
		t.Fatalf("seed unrelated session: %v", err)
	}
	t.Cleanup(func() {
		if err := defaultRepo.Revoke(ctx, unrelatedToken, time.Now().UTC()); err != nil && !errors.Is(err, coreplayer.ErrInvalidSession) {
			t.Errorf("cleanup unrelated token: %v", err)
		}
	})

	beforeBenchKeys := scanBenchKeys(t, ctx, client, "party2:test:bench:*")

	for run := range 2 {
		cmd := exec.CommandContext(t.Context(), os.Args[0],
			"-test.run=^$",
			"-test.bench=^BenchmarkValkeySession(Save|Find)_LiveValkey$",
			"-test.benchtime=2x",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("run %d: benchmarks failed: %v\n%s", run+1, err, out)
		}
		output := string(out)
		if strings.Contains(output, "SKIP") {
			t.Fatalf("run %d: benchmarks unexpectedly skipped:\n%s", run+1, output)
		}
		if !strings.Contains(output, "BenchmarkValkeySessionSave_LiveValkey") || !strings.Contains(output, "BenchmarkValkeySessionFind_LiveValkey") {
			t.Fatalf("run %d: expected both live Valkey benchmarks in output:\n%s", run+1, output)
		}
	}

	got, err := defaultRepo.FindByID(ctx, unrelatedToken)
	if err != nil || got.PlayerID != benchPlayerID {
		t.Fatalf("unrelated session affected by benchmark: got=%+v, err=%v", got, err)
	}

	for _, key := range []string{
		"party2:session:bench-token-0",
		"party2:session:bench-token-1",
		"party2:session:bench-token-find",
	} {
		exists, err := client.Do(ctx, client.B().Exists().Key(key).Build()).AsInt64()
		if err != nil {
			t.Fatalf("EXISTS %s: %v", key, err)
		}
		if exists != 0 {
			t.Errorf("benchmark leaked key %q into default session namespace", key)
		}
	}

	members, err := client.Do(ctx, client.B().Zrange().Key("party2:player:sessions:"+benchPlayerID).Min("0").Max("-1").Build()).AsStrSlice()
	if err != nil {
		t.Fatalf("ZRANGE default player index: %v", err)
	}
	if !slices.Equal(members, []string{unrelatedToken}) {
		t.Errorf("default player index polluted: got %v, want [%s]", members, unrelatedToken)
	}

	afterBenchKeys := scanBenchKeys(t, ctx, client, "party2:test:bench:*")
	for key := range afterBenchKeys {
		if !beforeBenchKeys[key] {
			t.Errorf("benchmark left behind fixture key %q", key)
		}
	}
}

func TestValkeySessionBenchmarkCleanup_OnFailure(t *testing.T) {
	if os.Getenv("PARTY2_TEST_BENCH_FAILURE_CHILD") == "1" {
		client := testutil.OpenValkey(t)
		repo, sessionPrefix, playerPrefix := newBenchmarkValkeySessionRepo(t, client, benchPlayerID)
		now := time.Now().UTC()
		sess := coreplayer.Session{
			ID:        "bench-token-fail",
			PlayerID:  benchPlayerID,
			CreatedAt: now,
			ExpiresAt: now.Add(player.SessionDuration),
		}
		if err := repo.Save(context.Background(), sess); err != nil {
			t.Fatalf("Save failed: %v", err)
		}
		fmt.Printf("BENCH_PREFIX=%s|%s\n", sessionPrefix, playerPrefix)
		t.Fatal("simulated benchmark failure")
		return
	}

	client := testutil.OpenValkey(t)
	ctx := context.Background()

	unrelatedPrefix := "party2:test:unrelated-session:" + id.New() + ":"
	unrelatedPlayerPrefix := "party2:test:unrelated-player:sessions:" + id.New() + ":"
	unrelatedRepo := player.NewValkeySessionRepository(
		client,
		player.WithSessionKeyPrefix(unrelatedPrefix),
		player.WithPlayerSessionsKeyPrefix(unrelatedPlayerPrefix),
	)
	now := time.Now().UTC()
	unrelated := coreplayer.Session{
		ID:        "unrelated-token",
		PlayerID:  benchPlayerID,
		CreatedAt: now,
		ExpiresAt: now.Add(player.SessionDuration),
	}
	if err := unrelatedRepo.Save(ctx, unrelated); err != nil {
		t.Fatalf("seed unrelated session: %v", err)
	}
	t.Cleanup(func() {
		if err := unrelatedRepo.DeleteByPlayerID(ctx, benchPlayerID); err != nil {
			t.Errorf("cleanup unrelated sessions: %v", err)
		}
	})

	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestValkeySessionBenchmarkCleanup_OnFailure$", "-test.v")
	cmd.Env = append(os.Environ(), "PARTY2_TEST_BENCH_FAILURE_CHILD=1")
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("expected child test to fail, got nil\n%s", out)
	}

	var sessionPrefix, playerPrefix string
	for _, line := range strings.Split(string(out), "\n") {
		if rest, ok := strings.CutPrefix(line, "BENCH_PREFIX="); ok {
			parts := strings.SplitN(strings.TrimSpace(rest), "|", 2)
			if len(parts) == 2 {
				sessionPrefix, playerPrefix = parts[0], parts[1]
			}
		}
	}
	if sessionPrefix == "" || playerPrefix == "" {
		t.Fatalf("missing BENCH_PREFIX in child output:\n%s", out)
	}

	for _, key := range []string{sessionPrefix + "bench-token-fail", playerPrefix + benchPlayerID} {
		exists, err := client.Do(ctx, client.B().Exists().Key(key).Build()).AsInt64()
		if err != nil {
			t.Fatalf("EXISTS %s: %v", key, err)
		}
		if exists != 0 {
			t.Errorf("failed benchmark run left behind key %q", key)
		}
	}

	if _, err := unrelatedRepo.FindByID(ctx, unrelated.ID); err != nil {
		t.Fatalf("unrelated fixture missing after cleanup: %v", err)
	}
}

func scanBenchKeys(t *testing.T, ctx context.Context, client valkey.Client, pattern string) map[string]bool {
	t.Helper()
	keys := make(map[string]bool)
	var cursor uint64
	for {
		entry, err := client.Do(ctx, client.B().Scan().Cursor(cursor).Match(pattern).Count(1000).Build()).AsScanEntry()
		if err != nil {
			t.Fatalf("SCAN %s: %v", pattern, err)
		}
		for _, k := range entry.Elements {
			keys[k] = true
		}
		cursor = entry.Cursor
		if cursor == 0 {
			break
		}
	}
	return keys
}
