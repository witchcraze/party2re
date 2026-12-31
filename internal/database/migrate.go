package database

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"

	"github.com/go-sql-driver/mysql"
)

// Migrate applies the files that the database has not recorded, in the order of their names.
// starting is called before each one. A lock held by the connection lets one server at a time
// apply them. MariaDB cannot undo DDL, so a failed file may leave its first statements behind.
func Migrate(ctx context.Context, cfg Config, files fs.FS, starting func(version string)) error {
	parsed, err := mysql.ParseDSN(cfg.DSN)
	if err != nil {
		return err
	}
	if parsed.DBName == "" {
		return errors.New("the database settings name no database")
	}
	parsed.MultiStatements = true
	parsed.Timeout = cmp.Or(parsed.Timeout, defaultDialTimeout)
	parsed.ReadTimeout, parsed.WriteTimeout = 0, 0 // rebuilding a large table outlasts any request
	if parsed.Params == nil {
		parsed.Params = make(map[string]string)
	}
	parsed.Params["lock_wait_timeout"] = "60" // instead of a day, when something else holds a table
	connector, err := mysql.NewConnector(parsed)
	if err != nil {
		return err
	}
	db := sql.OpenDB(connector)
	defer db.Close() // which also releases the lock
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()

	var locked sql.NullInt64
	if err := conn.QueryRowContext(ctx, "SELECT GET_LOCK(CONCAT('party2:migrate:', MD5(DATABASE())), 60)").Scan(&locked); err != nil {
		return err
	}
	if locked.Int64 != 1 {
		return errors.New("another server has been migrating the database for a minute")
	}
	if _, err := conn.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version VARCHAR(255) NOT NULL PRIMARY KEY,
		applied_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
	) COLLATE=utf8mb4_uca1400_ai_ci`); err != nil {
		return err
	}
	applied, err := appliedMigrations(ctx, conn)
	if err != nil {
		return err
	}
	names, err := fs.Glob(files, "*.sql")
	if err != nil {
		return err
	}
	var pending []string
	for _, name := range names {
		version := strings.TrimSuffix(name, ".sql")
		if i := slices.Index(applied, version); i >= 0 {
			applied = slices.Delete(applied, i, i+1)
			continue
		}
		pending = append(pending, version)
	}
	if len(applied) > 0 {
		return fmt.Errorf("the database has migrations that this server does not know (%s): start the server that applied them or a newer one", strings.Join(applied, ", "))
	}
	for _, version := range pending {
		starting(version)
		statements, err := fs.ReadFile(files, version+".sql")
		if err != nil {
			return err
		}
		if _, err := conn.ExecContext(ctx, string(statements)); err != nil {
			return fmt.Errorf("migration %s: %w", version, err)
		}
		if _, err := conn.ExecContext(ctx, "INSERT INTO schema_migrations (version) VALUES (?)", version); err != nil {
			return fmt.Errorf("record migration %s: %w", version, err)
		}
	}
	return nil
}

func appliedMigrations(ctx context.Context, conn *sql.Conn) ([]string, error) {
	rows, err := conn.QueryContext(ctx, "SELECT version FROM schema_migrations ORDER BY version")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var versions []string
	for rows.Next() {
		var version string
		if err := rows.Scan(&version); err != nil {
			return nil, err
		}
		versions = append(versions, version)
	}
	return versions, rows.Err()
}
