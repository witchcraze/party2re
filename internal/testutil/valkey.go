package testutil

import (
	"context"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	valkeygo "github.com/valkey-io/valkey-go"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/valkey"
)

// OpenValkey opens an environment-configured client and closes it after test
// cleanup. It skips only when PARTY2_VALKEY_ADDR is unset; connection errors fail.
func OpenValkey(t testing.TB) valkeygo.Client {
	t.Helper()
	if os.Getenv("PARTY2_VALKEY_ADDR") == "" {
		t.Skip("PARTY2_VALKEY_ADDR is not configured")
	}
	client, err := valkey.NewClientWithConfig(valkey.ConfigFromEnvironment())
	if err != nil {
		t.Fatalf("open valkey client: %v", err)
	}
	t.Cleanup(client.Close)
	return client
}

// OpenIsolatedValkey opens a Valkey client that namespaces keys under
// <prefix><unique>: for Do, DoMulti, Dedicated, and Dedicate commands (including
// Lua KEYS arguments) and deletes touched keys during t.Cleanup.
// Pass a test-scoped prefix such as "party2:test:casino:" from *_test.go files.
// Cache, stream, pub/sub, SCAN, and FLUSHDB/FLUSHALL commands are not namespaced.
func OpenIsolatedValkey(t testing.TB, prefix string) valkeygo.Client {
	t.Helper()
	raw := OpenValkey(t)
	if !strings.HasSuffix(prefix, ":") {
		prefix += ":"
	}
	p := &prefixedValkeyClient{
		Client: raw,
		prefix: prefix + id.New() + ":",
		keys:   make(map[string]struct{}),
	}
	t.Cleanup(func() { p.cleanup(t) })
	return p
}

type prefixedValkeyClient struct {
	valkeygo.Client
	prefix string
	mu     sync.Mutex
	keys   map[string]struct{}
}

type prefixedDedicatedValkeyClient struct {
	valkeygo.DedicatedClient
	parent *prefixedValkeyClient
}

func (p *prefixedValkeyClient) Do(ctx context.Context, cmd valkeygo.Completed) valkeygo.ValkeyResult {
	return p.Client.Do(ctx, p.rewriteCommand(cmd))
}

func (p *prefixedValkeyClient) DoMulti(ctx context.Context, multi ...valkeygo.Completed) []valkeygo.ValkeyResult {
	rewritten := make([]valkeygo.Completed, len(multi))
	for i, cmd := range multi {
		rewritten[i] = p.rewriteCommand(cmd)
	}
	return p.Client.DoMulti(ctx, rewritten...)
}

func (p *prefixedValkeyClient) Dedicated(fn func(valkeygo.DedicatedClient) error) error {
	return p.Client.Dedicated(func(dc valkeygo.DedicatedClient) error {
		return fn(&prefixedDedicatedValkeyClient{DedicatedClient: dc, parent: p})
	})
}

func (p *prefixedValkeyClient) Dedicate() (valkeygo.DedicatedClient, func()) {
	dc, cancel := p.Client.Dedicate()
	return &prefixedDedicatedValkeyClient{DedicatedClient: dc, parent: p}, cancel
}

func (d *prefixedDedicatedValkeyClient) Do(ctx context.Context, cmd valkeygo.Completed) valkeygo.ValkeyResult {
	return d.DedicatedClient.Do(ctx, d.parent.rewriteCommand(cmd))
}

func (d *prefixedDedicatedValkeyClient) DoMulti(ctx context.Context, multi ...valkeygo.Completed) []valkeygo.ValkeyResult {
	rewritten := make([]valkeygo.Completed, len(multi))
	for i, cmd := range multi {
		rewritten[i] = d.parent.rewriteCommand(cmd)
	}
	return d.DedicatedClient.DoMulti(ctx, rewritten...)
}

func (p *prefixedValkeyClient) rewriteCommand(cmd valkeygo.Completed) valkeygo.Completed {
	args := cmd.Commands()
	if len(args) == 0 {
		return cmd
	}
	var keyIdx []int
	switch strings.ToUpper(args[0]) {
	case "PING", "MULTI", "EXEC", "DISCARD", "UNWATCH", "FLUSHDB", "FLUSHALL", "SCRIPT":
		return cmd
	case "EVAL", "EVALSHA", "EVAL_RO", "EVALSHA_RO":
		if len(args) >= 3 {
			if n, err := strconv.Atoi(args[2]); err == nil && n > 0 && 3+n <= len(args) {
				for i := 3; i < 3+n; i++ {
					keyIdx = append(keyIdx, i)
				}
			}
		}
	case "DEL", "UNLINK", "EXISTS", "MGET", "WATCH":
		for i := 1; i < len(args); i++ {
			keyIdx = append(keyIdx, i)
		}
	case "RENAME", "RENAMENX", "COPY":
		if len(args) >= 3 {
			keyIdx = append(keyIdx, 1, 2)
		}
	case "MSET", "MSETNX":
		for i := 1; i < len(args); i += 2 {
			keyIdx = append(keyIdx, i)
		}
	default:
		if len(args) >= 2 {
			keyIdx = append(keyIdx, 1)
		}
	}
	if len(keyIdx) == 0 {
		return cmd
	}
	cloned := slices.Clone(args)
	p.mu.Lock()
	for _, idx := range keyIdx {
		key := cloned[idx]
		if !strings.HasPrefix(key, p.prefix) {
			key = p.prefix + key
			cloned[idx] = key
		}
		p.keys[key] = struct{}{}
	}
	p.mu.Unlock()
	return p.Client.B().Arbitrary(cloned...).Build()
}

func (p *prefixedValkeyClient) cleanup(t testing.TB) {
	p.mu.Lock()
	keys := make([]string, 0, len(p.keys))
	for k := range p.keys {
		keys = append(keys, k)
	}
	p.mu.Unlock()
	if len(keys) == 0 {
		return
	}
	if err := p.Client.Do(context.Background(), p.Client.B().Del().Key(keys...).Build()).Error(); err != nil {
		t.Errorf("cleanup valkey prefix %s: %v", p.prefix, err)
	}
}
