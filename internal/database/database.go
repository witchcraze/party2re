package database

import (
	"cmp"
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
)

// Default connection pool configuration baseline values.
const (
	DefaultMaxOpenConns    = 25
	DefaultMaxIdleConns    = 25
	DefaultConnMaxLifetime = 5 * time.Minute
	DefaultConnMaxIdleTime = 1 * time.Minute
)

// Limits applied when the DSN does not set them, so an unresponsive server fails a statement or a
// commit, which a context cannot interrupt.
const (
	defaultDialTimeout     = 5 * time.Second
	defaultIOTimeout       = 10 * time.Second
	defaultLockWaitSeconds = 8
	lockWaitParam          = "innodb_lock_wait_timeout"
)

// Config holds database connection and connection pool parameters.
type Config struct {
	DSN             string
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
	ConnMaxIdleTime time.Duration
}

// DefaultConfig returns a Config initialized with sensible baseline pool defaults.
func DefaultConfig(dsn string) Config {
	return Config{
		DSN:             dsn,
		MaxOpenConns:    DefaultMaxOpenConns,
		MaxIdleConns:    DefaultMaxIdleConns,
		ConnMaxLifetime: DefaultConnMaxLifetime,
		ConnMaxIdleTime: DefaultConnMaxIdleTime,
	}
}

// ConfigFromEnvironment loads database configuration from environment variables.
// Supported environment variables:
//   - PARTY2_DB_DSN: Connection DSN (required)
//   - PARTY2_DB_MAX_OPEN_CONNS: Maximum open connections (integer, default: 25)
//   - PARTY2_DB_MAX_IDLE_CONNS: Maximum idle connections in pool (integer, default: 25)
//   - PARTY2_DB_CONN_MAX_LIFETIME: Maximum connection lifetime (duration, e.g. "5m", default: 5m)
//   - PARTY2_DB_CONN_MAX_IDLE_TIME: Maximum connection idle duration (duration, e.g. "1m", default: 1m)
//
// If invalid values or negative numbers are provided, it falls back to safe defaults gracefully.
func ConfigFromEnvironment() (Config, error) {
	dsn := strings.TrimSpace(os.Getenv("PARTY2_DB_DSN"))
	if dsn == "" {
		return Config{}, errors.New("PARTY2_DB_DSN environment variable is required")
	}

	cfg := DefaultConfig(dsn)

	if val := strings.TrimSpace(os.Getenv("PARTY2_DB_MAX_OPEN_CONNS")); val != "" {
		if n, err := strconv.Atoi(val); err == nil && n > 0 {
			cfg.MaxOpenConns = n
		}
	}

	if val := strings.TrimSpace(os.Getenv("PARTY2_DB_MAX_IDLE_CONNS")); val != "" {
		if n, err := strconv.Atoi(val); err == nil && n > 0 {
			cfg.MaxIdleConns = n
		}
	}

	if val := strings.TrimSpace(os.Getenv("PARTY2_DB_CONN_MAX_LIFETIME")); val != "" {
		if d, err := time.ParseDuration(val); err == nil && d > 0 {
			cfg.ConnMaxLifetime = d
		}
	}

	if val := strings.TrimSpace(os.Getenv("PARTY2_DB_CONN_MAX_IDLE_TIME")); val != "" {
		if d, err := time.ParseDuration(val); err == nil && d > 0 {
			cfg.ConnMaxIdleTime = d
		}
	}

	// Ensure MaxIdleConns does not exceed MaxOpenConns if MaxOpenConns is positive.
	if cfg.MaxOpenConns > 0 && cfg.MaxIdleConns > cfg.MaxOpenConns {
		cfg.MaxIdleConns = cfg.MaxOpenConns
	}

	return cfg, nil
}

// useUTC makes the database's clock agree with the driver, which reads and writes every
// time as UTC: NOW() and a column's default would else be off by the server's time zone.
func useUTC(cfg *mysql.Config) error {
	if cfg.Loc != time.UTC {
		return errors.New("loc in the database settings must be UTC or left out: times are kept in UTC")
	}
	for name := range cfg.Params {
		if strings.EqualFold(name, "time_zone") {
			return errors.New("time_zone in the database settings must be left out: times are kept in UTC")
		}
	}
	if cfg.Params == nil {
		cfg.Params = make(map[string]string)
	}
	cfg.Params["time_zone"] = "'+00:00'"
	return nil
}

func boundedConnector(dsn string) (driver.Connector, error) {
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		return nil, err
	}
	// The driver treats a negative limit as none.
	if cfg.Timeout < 0 || cfg.ReadTimeout < 0 || cfg.WriteTimeout < 0 {
		return nil, errors.New("timeouts in the database settings must not be negative")
	}
	cfg.Timeout = cmp.Or(cfg.Timeout, defaultDialTimeout)
	cfg.ReadTimeout = cmp.Or(cfg.ReadTimeout, defaultIOTimeout)
	cfg.WriteTimeout = cmp.Or(cfg.WriteTimeout, defaultIOTimeout)

	// Variable names ignore case on the server, but not in Params.
	lockWaitText, set := strconv.Itoa(defaultLockWaitSeconds), false
	for name, value := range cfg.Params {
		if !strings.EqualFold(name, lockWaitParam) {
			continue
		}
		if set {
			return nil, fmt.Errorf("%s is set twice in the database settings", lockWaitParam)
		}
		lockWaitText, set = value, true
		delete(cfg.Params, name)
	}
	lockWait, err := strconv.ParseUint(lockWaitText, 10, 32)
	if err != nil || lockWait == 0 {
		return nil, fmt.Errorf("%s in the database settings must be a positive number of seconds", lockWaitParam)
	}
	// The server still applies a statement whose lock wait outlasts the client's read.
	if time.Duration(lockWait)*time.Second >= cfg.ReadTimeout {
		return nil, fmt.Errorf("%s (%ds) in the database settings must be shorter than readTimeout (%s)", lockWaitParam, lockWait, cfg.ReadTimeout)
	}
	if err := useUTC(cfg); err != nil {
		return nil, err
	}
	cfg.Params[lockWaitParam] = strconv.FormatUint(lockWait, 10)
	return mysql.NewConnector(cfg)
}

// OpenWithConfig opens a database connection using the provided configuration.
func OpenWithConfig(cfg Config) (*sql.DB, error) {
	if strings.TrimSpace(cfg.DSN) == "" {
		return nil, errors.New("database DSN is required")
	}

	// Apply safe defaults for zero or negative values
	if cfg.MaxOpenConns <= 0 {
		cfg.MaxOpenConns = DefaultMaxOpenConns
	}
	if cfg.MaxIdleConns <= 0 {
		cfg.MaxIdleConns = DefaultMaxIdleConns
	}
	if cfg.ConnMaxLifetime <= 0 {
		cfg.ConnMaxLifetime = DefaultConnMaxLifetime
	}
	if cfg.ConnMaxIdleTime <= 0 {
		cfg.ConnMaxIdleTime = DefaultConnMaxIdleTime
	}
	if cfg.MaxOpenConns > 0 && cfg.MaxIdleConns > cfg.MaxOpenConns {
		cfg.MaxIdleConns = cfg.MaxOpenConns
	}

	connector, err := boundedConnector(cfg.DSN)
	if err != nil {
		return nil, err
	}
	db := sql.OpenDB(connector)

	db.SetMaxOpenConns(cfg.MaxOpenConns)
	db.SetMaxIdleConns(cfg.MaxIdleConns)
	db.SetConnMaxLifetime(cfg.ConnMaxLifetime)
	db.SetConnMaxIdleTime(cfg.ConnMaxIdleTime)

	return db, nil
}

// PingContext verifies connectivity to the database within the provided context.
func PingContext(ctx context.Context, db *sql.DB) error {
	if db == nil {
		return errors.New("database is nil")
	}
	return db.PingContext(ctx)
}
