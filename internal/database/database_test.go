package database

import (
	"context"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
)

func TestOpenFromEnvironmentUsesConfiguredDSN(t *testing.T) {
	const dsn = "party2:party2@tcp(example:3306)/party2?parseTime=true"
	t.Setenv("PARTY2_DB_DSN", dsn)

	// Exercise the production constructor with a synthetic DSN, without connecting.
	cfg, err := ConfigFromEnvironment()
	if err != nil {
		t.Fatalf("ConfigFromEnvironment() error = %v", err)
	}
	db, err := OpenWithConfig(cfg)
	if err != nil {
		t.Fatalf("OpenWithConfig() error = %v", err)
	}
	defer db.Close()

	if os.Getenv("PARTY2_DB_DSN") != dsn {
		t.Fatal("test environment was not configured")
	}

	stats := db.Stats()
	if stats.MaxOpenConnections != DefaultMaxOpenConns {
		t.Errorf("expected MaxOpenConnections=%d, got %d", DefaultMaxOpenConns, stats.MaxOpenConnections)
	}
}

func TestConfigFromEnvironment_Defaults(t *testing.T) {
	const dsn = "party2:party2@tcp(localhost:3306)/party2"
	t.Setenv("PARTY2_DB_DSN", dsn)
	t.Setenv("PARTY2_DB_MAX_OPEN_CONNS", "")
	t.Setenv("PARTY2_DB_MAX_IDLE_CONNS", "")
	t.Setenv("PARTY2_DB_CONN_MAX_LIFETIME", "")
	t.Setenv("PARTY2_DB_CONN_MAX_IDLE_TIME", "")

	cfg, err := ConfigFromEnvironment()
	if err != nil {
		t.Fatalf("ConfigFromEnvironment() error = %v", err)
	}

	if cfg.DSN != dsn {
		t.Errorf("cfg.DSN = %q, want %q", cfg.DSN, dsn)
	}
	if cfg.MaxOpenConns != DefaultMaxOpenConns {
		t.Errorf("cfg.MaxOpenConns = %d, want %d", cfg.MaxOpenConns, DefaultMaxOpenConns)
	}
	if cfg.MaxIdleConns != DefaultMaxIdleConns {
		t.Errorf("cfg.MaxIdleConns = %d, want %d", cfg.MaxIdleConns, DefaultMaxIdleConns)
	}
	if cfg.ConnMaxLifetime != DefaultConnMaxLifetime {
		t.Errorf("cfg.ConnMaxLifetime = %v, want %v", cfg.ConnMaxLifetime, DefaultConnMaxLifetime)
	}
	if cfg.ConnMaxIdleTime != DefaultConnMaxIdleTime {
		t.Errorf("cfg.ConnMaxIdleTime = %v, want %v", cfg.ConnMaxIdleTime, DefaultConnMaxIdleTime)
	}
}

func TestConfigFromEnvironment_CustomValid(t *testing.T) {
	const dsn = "party2:party2@tcp(localhost:3306)/party2"
	t.Setenv("PARTY2_DB_DSN", dsn)
	t.Setenv("PARTY2_DB_MAX_OPEN_CONNS", "50")
	t.Setenv("PARTY2_DB_MAX_IDLE_CONNS", "30")
	t.Setenv("PARTY2_DB_CONN_MAX_LIFETIME", "10m")
	t.Setenv("PARTY2_DB_CONN_MAX_IDLE_TIME", "2m")

	cfg, err := ConfigFromEnvironment()
	if err != nil {
		t.Fatalf("ConfigFromEnvironment() error = %v", err)
	}

	if cfg.MaxOpenConns != 50 {
		t.Errorf("cfg.MaxOpenConns = %d, want 50", cfg.MaxOpenConns)
	}
	if cfg.MaxIdleConns != 30 {
		t.Errorf("cfg.MaxIdleConns = %d, want 30", cfg.MaxIdleConns)
	}
	if cfg.ConnMaxLifetime != 10*time.Minute {
		t.Errorf("cfg.ConnMaxLifetime = %v, want 10m", cfg.ConnMaxLifetime)
	}
	if cfg.ConnMaxIdleTime != 2*time.Minute {
		t.Errorf("cfg.ConnMaxIdleTime = %v, want 2m", cfg.ConnMaxIdleTime)
	}
}

func TestConfigFromEnvironment_InvalidFallback(t *testing.T) {
	const dsn = "party2:party2@tcp(localhost:3306)/party2"
	t.Setenv("PARTY2_DB_DSN", dsn)
	t.Setenv("PARTY2_DB_MAX_OPEN_CONNS", "-5")
	t.Setenv("PARTY2_DB_MAX_IDLE_CONNS", "invalid_int")
	t.Setenv("PARTY2_DB_CONN_MAX_LIFETIME", "invalid_duration")
	t.Setenv("PARTY2_DB_CONN_MAX_IDLE_TIME", "-10s")

	cfg, err := ConfigFromEnvironment()
	if err != nil {
		t.Fatalf("ConfigFromEnvironment() error = %v", err)
	}

	if cfg.MaxOpenConns != DefaultMaxOpenConns {
		t.Errorf("cfg.MaxOpenConns = %d, want default %d", cfg.MaxOpenConns, DefaultMaxOpenConns)
	}
	if cfg.MaxIdleConns != DefaultMaxIdleConns {
		t.Errorf("cfg.MaxIdleConns = %d, want default %d", cfg.MaxIdleConns, DefaultMaxIdleConns)
	}
	if cfg.ConnMaxLifetime != DefaultConnMaxLifetime {
		t.Errorf("cfg.ConnMaxLifetime = %v, want default %v", cfg.ConnMaxLifetime, DefaultConnMaxLifetime)
	}
	if cfg.ConnMaxIdleTime != DefaultConnMaxIdleTime {
		t.Errorf("cfg.ConnMaxIdleTime = %v, want default %v", cfg.ConnMaxIdleTime, DefaultConnMaxIdleTime)
	}
}

func TestConfigFromEnvironment_IdleCappedAtOpen(t *testing.T) {
	const dsn = "party2:party2@tcp(localhost:3306)/party2"
	t.Setenv("PARTY2_DB_DSN", dsn)
	t.Setenv("PARTY2_DB_MAX_OPEN_CONNS", "10")
	t.Setenv("PARTY2_DB_MAX_IDLE_CONNS", "20")

	cfg, err := ConfigFromEnvironment()
	if err != nil {
		t.Fatalf("ConfigFromEnvironment() error = %v", err)
	}

	if cfg.MaxOpenConns != 10 {
		t.Errorf("cfg.MaxOpenConns = %d, want 10", cfg.MaxOpenConns)
	}
	if cfg.MaxIdleConns != 10 {
		t.Errorf("cfg.MaxIdleConns = %d, want capped 10", cfg.MaxIdleConns)
	}
}

func TestConfigFromEnvironment_MissingDSN(t *testing.T) {
	t.Setenv("PARTY2_DB_DSN", "")

	_, err := ConfigFromEnvironment()
	if err == nil {
		t.Fatal("expected error when PARTY2_DB_DSN is empty, got nil")
	}
}

func TestOpenWithConfig_CustomSettings(t *testing.T) {
	cfg := Config{
		DSN:             "party2:party2@tcp(example:3306)/party2",
		MaxOpenConns:    42,
		MaxIdleConns:    18,
		ConnMaxLifetime: 7 * time.Minute,
		ConnMaxIdleTime: 2 * time.Minute,
	}

	db, err := OpenWithConfig(cfg)
	if err != nil {
		t.Fatalf("OpenWithConfig() error = %v", err)
	}
	defer db.Close()

	stats := db.Stats()
	if stats.MaxOpenConnections != 42 {
		t.Errorf("stats.MaxOpenConnections = %d, want 42", stats.MaxOpenConnections)
	}
}

func TestOpenWithConfig_MissingDSN(t *testing.T) {
	_, err := OpenWithConfig(Config{})
	if err == nil {
		t.Fatal("expected error with empty DSN, got nil")
	}
}

func TestConfiguredDatabaseIsReachable(t *testing.T) {
	db := OpenTestDB(t)

	if err := PingContext(context.Background(), db); err != nil {
		t.Fatalf("PingContext() error = %v", err)
	}

	var migration string
	if err := db.QueryRow("SELECT version FROM schema_migrations WHERE version = '001_baseline'").Scan(&migration); err != nil {
		t.Fatalf("baseline was not applied: %v", err)
	}
}

func TestPing_NilDatabase(t *testing.T) {
	t.Parallel()

	if err := PingContext(context.Background(), nil); err == nil {
		t.Fatal("expected error when db is nil in PingContext, got nil")
	}
}

func TestPingContext_CanceledContext(t *testing.T) {
	db := OpenTestDB(t)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := PingContext(ctx, db); err == nil {
		t.Fatal("expected error with canceled context, got nil")
	}
}

func TestOpenWithConfig_LockWaitMustEndBeforeRead(t *testing.T) {
	const dsn = "party2:secret@tcp(example:3306)/party2"
	for params, valid := range map[string]bool{
		"":                                  true,
		"?innodb_lock_wait_timeout=3":       true,
		"?readTimeout=30s":                  true,
		"?readTimeout=5s":                   false,
		"?innodb_lock_wait_timeout=10":      false,
		"?innodb_lock_wait_timeout=forever": false,
		"?INNODB_LOCK_WAIT_TIMEOUT=3":       true,
		"?INNODB_LOCK_WAIT_TIMEOUT=50":      false,
		"?innodb_lock_wait_timeout=3&Innodb_Lock_Wait_Timeout=3": false,
		"?innodb_lock_wait_timeout=0":                            false,
		"?innodb_lock_wait_timeout=-1":                           false,
		"?innodb_lock_wait_timeout=9223372037":                   false,
		"?timeout=-1s":                                           false,
		"?readTimeout=-1s":                                       false,
		"?writeTimeout=-1s":                                      false,
	} {
		db, err := OpenWithConfig(DefaultConfig(dsn + params))
		if (err == nil) != valid {
			t.Errorf("%q: got error %v, want valid=%t", params, err, valid)
		}
		if err != nil && strings.Contains(err.Error(), "secret") {
			t.Errorf("%q: error shows the password: %v", params, err)
		}
		if db != nil {
			db.Close()
		}
	}
}

func TestOpenWithConfig_TimesAreUTC(t *testing.T) {
	for params, valid := range map[string]bool{
		"": true, "?loc=UTC": true, "?loc=Asia%2FTokyo": false,
		"?time_zone=%27%2B09%3A00%27": false, "?TIME_ZONE=%27SYSTEM%27": false,
	} {
		db, err := OpenWithConfig(DefaultConfig("party2:secret@tcp(example:3306)/party2" + params))
		if (err == nil) != valid {
			t.Errorf("%q: got error %v, want valid=%t", params, err, valid)
		}
		if db != nil {
			db.Close()
		}
	}

	// The server's own time zone must not matter, so the session names its own.
	db := OpenTestDB(t)
	var zone string
	var now time.Time
	if err := db.QueryRow("SELECT @@session.time_zone, NOW(6)").Scan(&zone, &now); err != nil {
		t.Fatal(err)
	}
	if zone != "+00:00" || time.Since(now).Abs() > time.Minute {
		t.Fatalf("session time zone %q reads NOW() as %v", zone, now)
	}
}

// stallingProxy forwards to the database until stalled, then accepts data without answering.
type stallingProxy struct {
	net.Listener
	mu      sync.Mutex
	stalled bool
}

func (p *stallingProxy) setStalled(stalled bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stalled = stalled
}

func (p *stallingProxy) forward(dst, src net.Conn) {
	defer dst.Close()
	defer src.Close()
	buf := make([]byte, 32<<10)
	for {
		n, err := src.Read(buf)
		p.mu.Lock()
		stalled := p.stalled
		p.mu.Unlock()
		if err != nil {
			return
		}
		if stalled {
			continue
		}
		if _, err := dst.Write(buf[:n]); err != nil {
			return
		}
	}
}

func TestOpenWithConfig_StalledServerFailsAndRecovers(t *testing.T) {
	t.Parallel()
	if os.Getenv("PARTY2_DB_DSN") == "" {
		t.Skip("PARTY2_DB_DSN is not set")
	}
	dsn, err := mysql.ParseDSN(os.Getenv("PARTY2_DB_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	backend := dsn.Addr
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	proxy := &stallingProxy{Listener: ln}
	defer proxy.Close()
	go func() {
		for {
			in, err := proxy.Accept()
			if err != nil {
				return
			}
			out, err := net.Dial("tcp", backend)
			if err != nil {
				in.Close()
				continue
			}
			go proxy.forward(out, in)
			go proxy.forward(in, out)
		}
	}()
	dsn.Net, dsn.Addr = "tcp", ln.Addr().String()
	dsn.ReadTimeout = 2 * time.Second
	dsn.Params = map[string]string{strings.ToUpper(lockWaitParam): "1"}
	db, err := OpenWithConfig(DefaultConfig(dsn.FormatDSN()))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	var lockWait int
	if err := db.QueryRow("SELECT @@innodb_lock_wait_timeout").Scan(&lockWait); err != nil || lockWait != 1 {
		t.Fatalf("session lock wait = %d, %v", lockWait, err)
	}
	// The commit gets no context, so only the connection's own limit can end it.
	done := make(chan error, 1)
	go func() {
		done <- RunInTx(context.Background(), db, func(context.Context) error {
			proxy.setStalled(true)
			return nil
		})
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("commit succeeded without an answer")
		}
	case <-time.After(30 * time.Second):
		t.Fatal("commit still waits for the stalled server")
	}
	proxy.setStalled(false)
	if err := db.Ping(); err != nil {
		t.Fatalf("after the stall: %v", err)
	}
}
