package testutil_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"

	valkeygo "github.com/valkey-io/valkey-go"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/testutil"
)

func TestOpenValkeyUnconfigured(t *testing.T) {
	t.Setenv("PARTY2_VALKEY_ADDR", "")
	// The production loader's fallback must not enable an unconfigured test.
	t.Setenv("VALKEY_ADDR", "127.0.0.1:1")
	var skipped bool
	if !t.Run("unconfigured", func(t *testing.T) {
		defer func() { skipped = t.Skipped() }()
		testutil.OpenValkey(t)
		t.Error("returned from an unconfigured fixture")
	}) || !skipped {
		t.Fatal("unconfigured fixture must skip")
	}
}

func TestOpenValkeyUnreachable(t *testing.T) {
	if os.Getenv("PARTY2_TEST_VALKEY_FAILURE_CHILD") == "1" {
		testutil.OpenValkey(t)
		return
	}
	t.Setenv("PARTY2_TEST_VALKEY_FAILURE_CHILD", "1")
	t.Setenv("PARTY2_VALKEY_ADDR", "127.0.0.1:1")
	t.Setenv("PARTY2_VALKEY_DIAL_TIMEOUT", "50ms")
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestOpenValkeyUnreachable$", "-test.v")
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "open valkey client:") || strings.Contains(string(out), "--- SKIP:") {
		t.Fatalf("configured connection failure must fail, not skip: err=%v\n%s", err, out)
	}
}

func TestOpenValkeyLifecycle(t *testing.T) {
	var client valkeygo.Client
	if !t.Run("connected", func(t *testing.T) {
		client = testutil.OpenValkey(t)
		t.Cleanup(func() {
			if err := client.Do(context.Background(), client.B().Ping().Build()).Error(); err != nil {
				t.Errorf("client closed before fixture cleanup: %v", err)
			}
		})
		if err := client.Do(t.Context(), client.B().Ping().Build()).Error(); err != nil {
			t.Fatal(err)
		}
	}) {
		return
	}
	if client == nil {
		t.Skip("Valkey integration environment is not configured")
	}
	if err := client.Do(t.Context(), client.B().Ping().Build()).Error(); !errors.Is(err, valkeygo.ErrClosing) {
		t.Fatalf("client not closed after test cleanup: %v", err)
	}
}

func TestOpenIsolatedValkeyIsolationAndCleanup(t *testing.T) {
	if os.Getenv("PARTY2_VALKEY_ADDR") == "" {
		t.Skip("PARTY2_VALKEY_ADDR is not configured")
	}
	ctx := context.Background()
	raw := testutil.OpenValkey(t)
	runPrefix := "party2:test:iso:" + id.New() + ":"
	sharedKey := "party2:test:shared-key"
	multiKey := "party2:test:multi-key"
	dedicatedKey := "party2:test:dedicated-key"

	t.Run("isolated clients do not collide", func(t *testing.T) {
		c1 := testutil.OpenIsolatedValkey(t, runPrefix)
		c2 := testutil.OpenIsolatedValkey(t, runPrefix)

		if err := c1.Do(ctx, c1.B().Set().Key(sharedKey).Value("v1").Build()).Error(); err != nil {
			t.Fatal(err)
		}
		if err := c2.Do(ctx, c2.B().Set().Key(sharedKey).Value("v2").Build()).Error(); err != nil {
			t.Fatal(err)
		}
		// Lua EVAL key rewriting stays isolated and returns the client's own value.
		evalVal, err := c1.Do(ctx, c1.B().Eval().Script(`return redis.call("GET", KEYS[1])`).Numkeys(1).Key(sharedKey).Build()).ToString()
		if err != nil || evalVal != "v1" {
			t.Fatalf("c1 EVAL got %q, err=%v; want v1", evalVal, err)
		}
		// DoMulti rewrites each command's keys.
		multiRes := c1.DoMulti(ctx,
			c1.B().Set().Key(multiKey).Value("m1").Build(),
			c1.B().Get().Key(multiKey).Build(),
		)
		if got, err := multiRes[1].ToString(); err != nil || got != "m1" {
			t.Fatalf("c1 DoMulti got %q, err=%v; want m1", got, err)
		}
		// Dedicated client also rewrites keys and tracks them for cleanup.
		if err := c1.Dedicated(func(dc valkeygo.DedicatedClient) error {
			return dc.Do(ctx, dc.B().Set().Key(dedicatedKey).Value("d1").Build()).Error()
		}); err != nil {
			t.Fatal(err)
		}

		v1, err := c1.Do(ctx, c1.B().Get().Key(sharedKey).Build()).ToString()
		if err != nil || v1 != "v1" {
			t.Fatalf("c1 got %q, err=%v; want v1", v1, err)
		}
		v2, err := c2.Do(ctx, c2.B().Get().Key(sharedKey).Build()).ToString()
		if err != nil || v2 != "v2" {
			t.Fatalf("c2 got %q, err=%v; want v2", v2, err)
		}
		if err := raw.Do(ctx, raw.B().Get().Key(sharedKey).Build()).Error(); !valkeygo.IsValkeyNil(err) {
			t.Fatalf("unprefixed key unexpectedly exists: %v", err)
		}
	})

	// After the subtest returns, t.Cleanup must have deleted every key under runPrefix.
	var cursor uint64
	var leaked []string
	for {
		entry, err := raw.Do(ctx, raw.B().Scan().Cursor(cursor).Match(runPrefix+"*").Count(100).Build()).AsScanEntry()
		if err != nil {
			t.Fatalf("SCAN %s*: %v", runPrefix, err)
		}
		leaked = append(leaked, entry.Elements...)
		cursor = entry.Cursor
		if cursor == 0 {
			break
		}
	}
	if len(leaked) != 0 {
		t.Fatalf("OpenIsolatedValkey leaked keys after subtest cleanup: %v", leaked)
	}
}
