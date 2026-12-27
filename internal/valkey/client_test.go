package valkey

import (
	"context"
	"io"
	"net"
	"os"
	"testing"
	"time"
)

func TestDefaultConfig(t *testing.T) {
	t.Parallel()

	t.Run("empty address defaults to localhost:6379", func(t *testing.T) {
		t.Parallel()
		cfg := DefaultConfig("")
		if cfg.Address != DefaultAddress {
			t.Errorf("expected %s, got %s", DefaultAddress, cfg.Address)
		}
		if cfg.Password != "" {
			t.Errorf("expected empty password, got %s", cfg.Password)
		}
		if cfg.DB != 0 {
			t.Errorf("expected DB 0, got %d", cfg.DB)
		}
		if cfg.DialTimeout != DefaultDialTimeout {
			t.Errorf("expected %v, got %v", DefaultDialTimeout, cfg.DialTimeout)
		}
	})

	t.Run("custom address is preserved", func(t *testing.T) {
		t.Parallel()
		cfg := DefaultConfig("valkey.internal:6380")
		if cfg.Address != "valkey.internal:6380" {
			t.Errorf("expected valkey.internal:6380, got %s", cfg.Address)
		}
	})
}

func TestConfig_ToClientOption(t *testing.T) {
	t.Parallel()

	cfg := Config{
		Address:     "cache.prod:6379",
		Password:    "secret",
		DB:          2,
		DialTimeout: 10 * time.Second,
	}

	opts := cfg.ToClientOption()
	if len(opts.InitAddress) != 1 || opts.InitAddress[0] != "cache.prod:6379" {
		t.Errorf("expected InitAddress cache.prod:6379, got %v", opts.InitAddress)
	}
	if opts.Password != "secret" {
		t.Errorf("expected password secret, got %s", opts.Password)
	}
	if opts.SelectDB != 2 {
		t.Errorf("expected SelectDB 2, got %d", opts.SelectDB)
	}
	if opts.Dialer.Timeout != 10*time.Second {
		t.Errorf("expected Dialer.Timeout 10s, got %v", opts.Dialer.Timeout)
	}
	if !opts.DisableRetry {
		t.Error("expected DisableRetry, got unbounded read retries")
	}
}

func TestConfigFromEnvironment(t *testing.T) {
	// Not parallel because it mutates process environment variables
	origAddr := os.Getenv("PARTY2_VALKEY_ADDR")
	origPass := os.Getenv("PARTY2_VALKEY_PASSWORD")
	origDB := os.Getenv("PARTY2_VALKEY_DB")
	origTimeout := os.Getenv("PARTY2_VALKEY_DIAL_TIMEOUT")

	defer func() {
		restoreEnv("PARTY2_VALKEY_ADDR", origAddr)
		restoreEnv("PARTY2_VALKEY_PASSWORD", origPass)
		restoreEnv("PARTY2_VALKEY_DB", origDB)
		restoreEnv("PARTY2_VALKEY_DIAL_TIMEOUT", origTimeout)
	}()

	t.Run("defaults when unconfigured", func(t *testing.T) {
		_ = os.Unsetenv("PARTY2_VALKEY_ADDR")
		_ = os.Unsetenv("VALKEY_ADDR")
		_ = os.Unsetenv("PARTY2_VALKEY_PASSWORD")
		_ = os.Unsetenv("PARTY2_VALKEY_DB")
		_ = os.Unsetenv("PARTY2_VALKEY_DIAL_TIMEOUT")

		cfg := ConfigFromEnvironment()
		if cfg.Address != DefaultAddress {
			t.Errorf("expected default address %s, got %s", DefaultAddress, cfg.Address)
		}
		if cfg.Password != "" {
			t.Errorf("expected empty password, got %s", cfg.Password)
		}
		if cfg.DB != 0 {
			t.Errorf("expected DB 0, got %d", cfg.DB)
		}
		if cfg.DialTimeout != DefaultDialTimeout {
			t.Errorf("expected timeout %v, got %v", DefaultDialTimeout, cfg.DialTimeout)
		}
	})

	t.Run("reads custom env values", func(t *testing.T) {
		_ = os.Setenv("PARTY2_VALKEY_ADDR", "valkey-cluster:6380")
		_ = os.Setenv("PARTY2_VALKEY_PASSWORD", "supersecret")
		_ = os.Setenv("PARTY2_VALKEY_DB", "3")
		_ = os.Setenv("PARTY2_VALKEY_DIAL_TIMEOUT", "2s")

		cfg := ConfigFromEnvironment()
		if cfg.Address != "valkey-cluster:6380" {
			t.Errorf("expected address valkey-cluster:6380, got %s", cfg.Address)
		}
		if cfg.Password != "supersecret" {
			t.Errorf("expected password supersecret, got %s", cfg.Password)
		}
		if cfg.DB != 3 {
			t.Errorf("expected DB 3, got %d", cfg.DB)
		}
		if cfg.DialTimeout != 2*time.Second {
			t.Errorf("expected timeout 2s, got %v", cfg.DialTimeout)
		}
	})

	t.Run("falls back gracefully on invalid DB and timeout", func(t *testing.T) {
		_ = os.Setenv("PARTY2_VALKEY_ADDR", "localhost:6379")
		_ = os.Setenv("PARTY2_VALKEY_DB", "invalid-int")
		_ = os.Setenv("PARTY2_VALKEY_DIAL_TIMEOUT", "invalid-duration")

		cfg := ConfigFromEnvironment()
		if cfg.DB != 0 {
			t.Errorf("expected fallback DB 0, got %d", cfg.DB)
		}
		if cfg.DialTimeout != DefaultDialTimeout {
			t.Errorf("expected fallback timeout %v, got %v", DefaultDialTimeout, cfg.DialTimeout)
		}
	})
}

func TestNewClientWithConfig_Unreachable(t *testing.T) {
	t.Parallel()

	cfg := Config{
		Address:     "127.0.0.1:1", // guaranteed unreachable port
		DialTimeout: 50 * time.Millisecond,
	}

	client, err := NewClientWithConfig(cfg)
	if err == nil {
		if client != nil {
			client.Close()
		}
		t.Fatal("expected error connecting to unreachable address, got nil")
	}
}

func TestNewClientWithConfig_Reachable(t *testing.T) {
	t.Parallel()

	addr := os.Getenv("PARTY2_VALKEY_ADDR")
	if addr == "" {
		addr = "127.0.0.1:6379"
	}

	cfg := DefaultConfig(addr)
	cfg.DialTimeout = 500 * time.Millisecond

	client, err := NewClientWithConfig(cfg)
	if err != nil {
		t.Skipf("Valkey not reachable at %s, skipping live connection test: %v", addr, err)
	}
	defer client.Close()
}

func restoreEnv(key, val string) {
	if val != "" {
		_ = os.Setenv(key, val)
	} else {
		_ = os.Unsetenv(key)
	}
}

func TestPing_NilClientReturnsError(t *testing.T) {
	t.Parallel()

	if err := Ping(context.Background(), nil); err == nil {
		t.Fatal("expected error for nil valkey client, got nil")
	}
}

func TestPing_LiveClientOrSkip(t *testing.T) {
	t.Parallel()

	addr := os.Getenv("PARTY2_VALKEY_ADDR")
	if addr == "" {
		addr = "127.0.0.1:6379"
	}

	cfg := DefaultConfig(addr)
	cfg.DialTimeout = 500 * time.Millisecond

	client, err := NewClientWithConfig(cfg)
	if err != nil {
		t.Skipf("Valkey not reachable at %s, skipping live ping test: %v", addr, err)
	}
	defer client.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	if err := Ping(ctx, client); err != nil {
		t.Skipf("Valkey ping failed at %s, skipping: %v", addr, err)
	}

	// Canceled context should fail
	canceledCtx, cancelImmediate := context.WithCancel(context.Background())
	cancelImmediate()

	if err := Ping(canceledCtx, client); err == nil {
		t.Fatal("expected error with canceled context, got nil")
	}
}

// Worker reads can carry no deadline, so a read must fail by itself while Valkey is unreachable.
func TestClient_ReadFailsWhileUnreachableAndRecovers(t *testing.T) {
	if os.Getenv("PARTY2_VALKEY_ADDR") == "" {
		t.Skip("PARTY2_VALKEY_ADDR is not configured")
	}
	cfg := ConfigFromEnvironment()
	backend := cfg.Address
	stop := func() {}
	start := func(addr string) string {
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		conns := make(chan net.Conn, 64)
		go func() {
			for {
				in, err := ln.Accept()
				if err != nil {
					close(conns)
					return
				}
				out, err := net.Dial("tcp", backend)
				if err != nil {
					in.Close()
					continue
				}
				conns <- in
				go func() { io.Copy(out, in); out.Close() }()
				go func() { io.Copy(in, out); in.Close() }()
			}
		}()
		stop = func() {
			ln.Close()
			for c := range conns {
				c.Close()
			}
		}
		return ln.Addr().String()
	}
	cfg.Address = start("127.0.0.1:0")
	defer func() { stop() }()

	client, err := NewClientWithConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	read := func() error {
		done := make(chan error, 1)
		go func() {
			done <- client.Do(context.Background(), client.B().Exists().Key("party2:test:unreachable").Build()).Error()
		}()
		select {
		case err := <-done:
			return err
		case <-time.After(5 * time.Second):
			t.Fatal("read did not return")
			return nil
		}
	}
	if err := read(); err != nil {
		t.Fatalf("read before the outage: %v", err)
	}
	stop()
	stop = func() {}
	for range 2 { // the broken connection, then a refused dial
		if err := read(); err == nil {
			t.Fatal("read succeeded while Valkey was unreachable")
		}
	}
	start(cfg.Address)
	// The client spreads reads over several connections, and each one broken by the outage fails once.
	deadline := time.Now().Add(5 * time.Second)
	for err := read(); err != nil; err = read() {
		if time.Now().After(deadline) {
			t.Fatalf("read after the outage: %v", err)
		}
	}
}
