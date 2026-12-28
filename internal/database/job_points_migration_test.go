package database

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDropJobPointsIsRecordedMigrationKeepsRecordedSP(t *testing.T) {
	db := OpenTestDB(t)
	db.SetMaxOpenConns(1)
	ctx := context.Background()
	source, err := os.ReadFile(filepath.Join("..", "..", "migrations", "195_drop_job_points_is_recorded.sql"))
	if err != nil {
		t.Fatal(err)
	}
	// Connection-local shadows isolate the migration from other test packages.
	for _, sql := range append([]string{
		"CREATE TEMPORARY TABLE character_job_points (character_id CHAR(32), job_id VARCHAR(64), earned_sp INT, is_recorded BOOLEAN NOT NULL DEFAULT FALSE, PRIMARY KEY(character_id,job_id))",
		"CREATE TEMPORARY TABLE schema_migrations (version VARCHAR(255) PRIMARY KEY)",
		"INSERT INTO character_job_points VALUES ('a','job-01',20,TRUE),('a','job-02',0,TRUE),('a','job-03',99,FALSE),('b','job-01',0,FALSE)",
	}, strings.Split(string(source), ";")...) {
		if strings.TrimSpace(sql) == "" {
			continue
		}
		if _, err := db.ExecContext(ctx, sql); err != nil {
			t.Fatal(err, sql)
		}
	}
	// SELECT * also proves the flag column is gone.
	rows, err := db.QueryContext(ctx, "SELECT * FROM character_job_points ORDER BY character_id, job_id")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	got := map[string]int{}
	for rows.Next() {
		var charID, jobID string
		var sp int
		if err := rows.Scan(&charID, &jobID, &sp); err != nil {
			t.Fatal(err)
		}
		got[charID+"/"+jobID] = sp
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	zero, kept := got["a/job-02"]
	if len(got) != 2 || got["a/job-01"] != 20 || !kept || zero != 0 {
		t.Fatalf("rows after migration = %v", got)
	}
}

func TestDropMasteredSPMigrationKeepsLatestSavedSP(t *testing.T) {
	db := OpenTestDB(t)
	db.SetMaxOpenConns(1)
	ctx := context.Background()
	source, err := os.ReadFile(filepath.Join("..", "..", "migrations", "196_drop_mastered_sp.sql"))
	if err != nil {
		t.Fatal(err)
	}
	// Connection-local shadows isolate the migration from other test packages.
	for _, sql := range append([]string{
		"CREATE TEMPORARY TABLE character_job_points (character_id CHAR(32), job_id VARCHAR(64), earned_sp INT, PRIMARY KEY(character_id,job_id))",
		"CREATE TEMPORARY TABLE character_job_masteries (character_id CHAR(32), job_id VARCHAR(64), mastered_sp INT, PRIMARY KEY(character_id,job_id))",
		"CREATE TEMPORARY TABLE schema_migrations (version VARCHAR(255) PRIMARY KEY)",
		"INSERT INTO character_job_points VALUES ('a','job-01',20),('a','job-02',5)",
		"INSERT INTO character_job_masteries VALUES ('a','job-01',80),('a','job-03',90)",
	}, strings.Split(string(source), ";")...) {
		if strings.TrimSpace(sql) == "" {
			continue
		}
		if _, err := db.ExecContext(ctx, sql); err != nil {
			t.Fatal(err, sql)
		}
	}
	var points, masteries string
	if err := db.QueryRowContext(ctx, "SELECT GROUP_CONCAT(CONCAT(job_id, '=', earned_sp) ORDER BY job_id) FROM character_job_points").Scan(&points); err != nil {
		t.Fatal(err)
	}
	if points != "job-01=20,job-02=5,job-03=90" {
		t.Fatalf("saved SP after migration = %s", points)
	}
	if err := db.QueryRowContext(ctx, "SELECT GROUP_CONCAT(job_id ORDER BY job_id) FROM character_job_masteries").Scan(&masteries); err != nil {
		t.Fatal(err)
	}
	if masteries != "job-01,job-03" {
		t.Fatalf("masteries after migration = %s", masteries)
	}
}
