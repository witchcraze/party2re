package architecture_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	maxProductionFileLines = 500
	maxEntryFileLines      = 150
)

// countLines counts the number of lines in a byte slice matching wc -l / newline counting.
func countLines(data []byte) int {
	if len(data) == 0 {
		return 0
	}
	n := bytes.Count(data, []byte("\n"))
	if !bytes.HasSuffix(data, []byte("\n")) {
		n++
	}
	return n
}

// evaluateFileSize returns a violation message, or "" when the file is within its limit.
func evaluateFileSize(path string, lineCount int) string {
	limit := maxProductionFileLines
	// Entrypoints and the HTTP route table only wire peers together.
	if path == "internal/api/http/handler.go" || strings.HasPrefix(path, "cmd/") && filepath.Base(path) == "main.go" {
		limit = maxEntryFileLines
	}
	if lineCount > limit {
		return fmt.Sprintf("production file %s is %d lines, exceeding limit of %d lines. Decompose into peer files per .agents/rules/03-architecture.md Section 9",
			path, lineCount, limit)
	}
	return ""
}

// sizeChecked reports whether a file is hand-written production code; the client's API bindings (.gen.ts) are generated.
func sizeChecked(path string) bool {
	if strings.HasPrefix(path, "web/") {
		return strings.HasSuffix(path, ".ts") && !strings.HasSuffix(path, ".gen.ts")
	}
	return strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go")
}

func TestProductionFileSizeLimits(t *testing.T) {
	repoRoot := "../.."
	start := time.Now()

	var checkedCount int
	var violations []string

	targetDirs := []string{
		filepath.Join(repoRoot, "internal"),
		filepath.Join(repoRoot, "cmd"),
		filepath.Join(repoRoot, "web", "src"),
	}

	for _, dir := range targetDirs {
		err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if info.IsDir() {
				return nil
			}

			relPath, err := filepath.Rel(repoRoot, path)
			if err != nil {
				return err
			}
			cleanRelPath := filepath.ToSlash(relPath)
			if !sizeChecked(cleanRelPath) {
				return nil
			}

			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}

			lineCount := countLines(data)
			checkedCount++

			if violation := evaluateFileSize(cleanRelPath, lineCount); violation != "" {
				violations = append(violations, violation)
			}

			return nil
		})
		if err != nil {
			t.Fatalf("failed to walk directory %s: %v", dir, err)
		}
	}

	if len(violations) > 0 {
		t.Errorf("Detected %d file size violation(s):\n  - %s",
			len(violations), strings.Join(violations, "\n  - "))
	}

	t.Logf("Checked %d production files in %s (violations: %d)",
		checkedCount, time.Since(start), len(violations))
}

func TestEvaluateFileSizeLogic(t *testing.T) {
	for _, tc := range []struct {
		path  string
		limit int
	}{
		{"cmd/party2/main.go", 150},
		{"internal/api/http/handler.go", 150},
		{"internal/dungeon/handler.go", 500},
		{"cmd/party2/routes.go", 500},
		{"web/src/play.ts", 500},
	} {
		if got := evaluateFileSize(tc.path, tc.limit); got != "" {
			t.Errorf("%s at its limit: %s", tc.path, got)
		}
		want := fmt.Sprintf("exceeding limit of %d lines", tc.limit)
		if got := evaluateFileSize(tc.path, tc.limit+1); !strings.Contains(got, want) {
			t.Errorf("%s over its limit: got %q, want %q", tc.path, got, want)
		}
	}
}

func TestSizeChecked(t *testing.T) {
	for path, want := range map[string]bool{
		"internal/dungeon/run.go":      true,
		"internal/dungeon/run_test.go": false,
		"web/src/play.ts":              true,
		"web/src/play/box.ts":          true,
		"web/src/api/client.ts":        true,
		"web/src/api/schema.gen.ts":    false,
		"web/src/style.css":            false,
	} {
		if got := sizeChecked(path); got != want {
			t.Errorf("sizeChecked(%q) = %v, want %v", path, got, want)
		}
	}
}
