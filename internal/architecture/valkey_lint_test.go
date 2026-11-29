package architecture_test

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Registered production Valkey namespaces
var validProdNamespaces = []string{
	"party2:playercontext:",
	"party2:session:",
	"party2:player:",
	"party2:maintenance:",
	"party2:scheduled:",
	"party2:ratelimit:",
	"party2:ranking:",
	"party2:party:",
	"party2:dungeon:",
	"party2:challenge:",
	"party2:boss:",
	"party2:timer:",
	"party2:daily:",
	"party2:pvp:",
	"party2:gvg:",
	"party2:eventplaza:",
	"party2:casino:",
	"party2:placelog:",
	"party2:placemember:",
}

// Required keys documented in SSOT docs/architecture/valkey-keyspace.md
var requiredDocumentedKeys = []string{
	"party2:playercontext:navigation:",
	"party2:session:",
	"party2:player:sessions:",
	"party2:maintenance:status",
	"party2:scheduled:pending",
	"party2:scheduled:action:",
	"party2:scheduled:lock:",
	"party2:scheduled:actor:",
	"party2:ratelimit:",
	"party2:placelog:",
	"party2:placemember:",
	"party2:ranking:snapshot:",
	"party2:ranking:refresh",
	"party2:party:lobby:",
	"party2:party:lobbies",
	"party2:party:character:",
	"party2:boss:",
	"party2:timer:",
	"party2:daily:",
	"party2:pvp:room:",
	"party2:pvp:character:",
	"party2:pvp:rooms:active",
	"party2:gvg:room:",
	"party2:gvg:character:",
	"party2:gvg:rooms:active",
	"party2:eventplaza:presence",
	"party2:casino:room:",
	"party2:casino:rooms:active",
	"party2:casino:character:",
}

func TestValkeyKeyspaceDocExistsAndCoversKeys(t *testing.T) {
	repoRoot := "../.."
	docPath := filepath.Join(repoRoot, "docs", "architecture", "valkey-keyspace.md")

	data, err := os.ReadFile(docPath)
	if err != nil {
		t.Fatalf("docs/architecture/valkey-keyspace.md does not exist: %v", err)
	}

	content := string(data)
	if len(strings.TrimSpace(content)) == 0 {
		t.Fatalf("docs/architecture/valkey-keyspace.md is empty")
	}
	if !strings.Contains(content, "Hash Tag") {
		t.Error("docs/architecture/valkey-keyspace.md does not document the cluster hash tag constraint")
	}

	for _, key := range requiredDocumentedKeys {
		if !strings.Contains(content, key) {
			t.Errorf("docs/architecture/valkey-keyspace.md does not document required key pattern %q", key)
		}
	}
}

func bannedValkeyKeysLines(fset *token.FileSet, path string, src []byte) ([]int, error) {
	node, err := parser.ParseFile(fset, path, src, 0)
	if err != nil {
		return nil, err
	}

	var mapsImports []string
	for _, imp := range node.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil || path != "maps" {
			continue
		}
		name := "maps"
		if imp.Name != nil {
			name = imp.Name.Name
		}
		mapsImports = append(mapsImports, name)
	}

	var lines []int
	ast.Inspect(node, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Keys" {
			return true
		}
		// The parser binds local variables but leaves imported package names unresolved.
		if ident, ok := sel.X.(*ast.Ident); ok && ident.Obj == nil && slices.Contains(mapsImports, ident.Name) {
			return true
		}
		lines = append(lines, fset.Position(call.Pos()).Line)
		return true
	})
	return lines, nil
}

func TestValkeyNoBannedKeysCommandInProd(t *testing.T) {
	repoRoot := "../.."
	internalDir := filepath.Join(repoRoot, "internal")

	fset := token.NewFileSet()
	checkedFiles := 0
	parsedFiles := 0
	start := time.Now()

	err := filepath.Walk(internalDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}

		checkedFiles++

		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}

		// Fast path: files without "Keys" cannot invoke banned .Keys() calls
		if !bytes.Contains(src, []byte("Keys")) {
			return nil
		}

		parsedFiles++
		lines, parseErr := bannedValkeyKeysLines(fset, path, src)
		if parseErr != nil {
			t.Fatalf("failed to parse %s: %v", path, parseErr)
		}

		for _, line := range lines {
			t.Errorf("banned Valkey KEYS command call detected at %s:%d (use Set indexing instead of KEYS *)", path, line)
		}

		return nil
	})

	if err != nil {
		t.Fatalf("failed to walk internal directory: %v", err)
	}

	t.Logf("Valkey banned KEYS linter verified %d production files (%d parsed) in %s", checkedFiles, parsedFiles, time.Since(start))
}

func TestValkeyNoBannedKeysCommandInProd_SelfTest(t *testing.T) {
	for _, tc := range []struct {
		name  string
		src   string
		lines []int
	}{
		{
			name: "standard library",
			src: `package example
import "maps"
var _ = maps.Keys(map[string]int{})
`,
		},
		{
			name: "aliased import and Valkey builders",
			src: `package example
import (
	goMaps "maps"
	"github.com/valkey-io/valkey-go"
)
var _ = goMaps.Keys(map[string]int{})
func run(client valkey.Client, goMaps valkey.Builder) {
	_ = client.B().Keys()
	_ = goMaps.Keys()
}
`,
			lines: []int{8, 9},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lines, err := bannedValkeyKeysLines(token.NewFileSet(), "example.go", []byte(tc.src))
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(lines, tc.lines) {
				t.Errorf("violations on lines %v, want %v", lines, tc.lines)
			}
		})
	}
}

func TestValkeyKeyPrefixTaxonomy(t *testing.T) {
	repoRoot := "../.."
	internalDir := filepath.Join(repoRoot, "internal")

	fset := token.NewFileSet()
	checkedFiles := 0
	parsedFiles := 0
	start := time.Now()

	err := filepath.Walk(internalDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}

		checkedFiles++
		isTestFile := strings.HasSuffix(path, "_test.go")

		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}

		// Fast path: files without "party2:" cannot contain Valkey keyspace string literals
		if !bytes.Contains(src, []byte("party2:")) {
			return nil
		}

		parsedFiles++
		node, parseErr := parser.ParseFile(fset, path, src, 0)
		if parseErr != nil {
			t.Fatalf("failed to parse %s: %v", path, parseErr)
		}

		ast.Inspect(node, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}

			val := strings.Trim(lit.Value, "\"")
			if !strings.HasPrefix(val, "party2:") || val == "party2:" {
				return true
			}

			// Ignore MariaDB DSN strings like "party2:party2@tcp..."
			if strings.Contains(val, "@tcp(") {
				return true
			}

			// Test files may use "party2:test:"
			if isTestFile && strings.HasPrefix(val, "party2:test:") {
				return true
			}

			// Verify against registered production namespaces
			matched := false
			for _, prefix := range validProdNamespaces {
				if strings.HasPrefix(val, prefix) {
					matched = true
					break
				}
			}

			if !matched {
				pos := fset.Position(lit.Pos())
				t.Errorf("unregistered Valkey key prefix %q at %s:%d (must conform to taxonomy in docs/architecture/valkey-keyspace.md)", val, path, pos.Line)
			}

			return true
		})

		return nil
	})

	if err != nil {
		t.Fatalf("failed to walk internal directory: %v", err)
	}

	t.Logf("Valkey key taxonomy linter verified %d Go files (%d parsed) in %s", checkedFiles, parsedFiles, time.Since(start))
}

func TestValkeyNoBannedCommandsInLua(t *testing.T) {
	repoRoot := "../.."
	internalDir := filepath.Join(repoRoot, "internal")

	fset := token.NewFileSet()
	checkedFiles := 0
	parsedFiles := 0
	start := time.Now()

	bannedLuaCommands := []string{"KEYS", "SCAN", "FLUSHDB", "FLUSHALL"}

	err := filepath.Walk(internalDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		if !strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, ".lua") {
			return nil
		}

		checkedFiles++

		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}

		// Fast path: files without "redis.call" cannot contain Valkey Lua command executions
		if !bytes.Contains(src, []byte("redis.call")) {
			return nil
		}

		parsedFiles++

		if strings.HasSuffix(path, ".lua") {
			upper := strings.ToUpper(string(src))
			for _, cmd := range bannedLuaCommands {
				if strings.Contains(upper, "REDIS.CALL('"+cmd+"'") ||
					strings.Contains(upper, "REDIS.CALL(\""+cmd+"\"") ||
					strings.Contains(upper, "REDIS.CALL('"+cmd+" ") ||
					strings.Contains(upper, "REDIS.CALL(\""+cmd+" ") {
					t.Errorf("banned Valkey command %s in Lua script detected at %s (see .agents/rules/05-database-and-caching.md#4-valkey-usage)", cmd, path)
				}
			}
			return nil
		}

		node, parseErr := parser.ParseFile(fset, path, src, 0)
		if parseErr != nil {
			t.Fatalf("failed to parse %s: %v", path, parseErr)
		}

		ast.Inspect(node, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}

			strVal := lit.Value
			if !strings.Contains(strVal, "redis.call") {
				return true
			}

			upper := strings.ToUpper(strVal)
			for _, cmd := range bannedLuaCommands {
				// Detect patterns like redis.call('KEYS' or redis.call("KEYS" or redis.call('SCAN'
				if strings.Contains(upper, "REDIS.CALL('"+cmd+"'") ||
					strings.Contains(upper, "REDIS.CALL(\""+cmd+"\"") ||
					strings.Contains(upper, "REDIS.CALL('"+cmd+" ") ||
					strings.Contains(upper, "REDIS.CALL(\""+cmd+" ") {
					pos := fset.Position(lit.Pos())
					t.Errorf("banned Valkey command %s in Lua script detected at %s:%d (see .agents/rules/05-database-and-caching.md#4-valkey-usage)", cmd, path, pos.Line)
				}
			}
			return true
		})

		return nil
	})

	if err != nil {
		t.Fatalf("failed to walk internal directory: %v", err)
	}

	t.Logf("Valkey Lua banned command linter verified %d files (%d parsed) in %s", checkedFiles, parsedFiles, time.Since(start))
}

func TestValkeyLuaScriptsAreEmbedded(t *testing.T) {
	repoRoot := "../.."
	internalDir := filepath.Join(repoRoot, "internal")

	fset := token.NewFileSet()
	checkedFiles := 0
	start := time.Now()

	err := filepath.Walk(internalDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}

		// Verify that any .lua file resides in a "lua" subdirectory
		if strings.HasSuffix(path, ".lua") {
			parentDir := filepath.Base(filepath.Dir(path))
			if parentDir != "lua" {
				t.Errorf(".lua file %s must reside in a dedicated 'lua/' subdirectory (see .agents/rules/05-database-and-caching.md#4-valkey-usage)", path)
			}
			return nil
		}

		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}

		checkedFiles++

		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}

		// Fast path
		if !bytes.Contains(src, []byte("redis.call")) {
			return nil
		}

		node, parseErr := parser.ParseFile(fset, path, src, 0)
		if parseErr != nil {
			t.Fatalf("failed to parse %s: %v", path, parseErr)
		}

		ast.Inspect(node, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			if strings.Contains(lit.Value, "redis.call") {
				pos := fset.Position(lit.Pos())
				t.Errorf("inline Lua script detected at %s:%d; Lua scripts must reside in dedicated lua/*.lua files and be embedded via //go:embed (see .agents/rules/05-database-and-caching.md#4-valkey-usage)", path, pos.Line)
			}
			return true
		})

		return nil
	})

	if err != nil {
		t.Fatalf("failed to walk internal directory: %v", err)
	}

	t.Logf("Valkey Lua embedding linter verified %d production Go files in %s", checkedFiles, time.Since(start))
}

func TestValkeyKeyspaceDocCoversTTLScoredZSetPattern(t *testing.T) {
	repoRoot := "../.."
	docPath := filepath.Join(repoRoot, "docs", "architecture", "valkey-keyspace.md")

	data, err := os.ReadFile(docPath)
	if err != nil {
		t.Fatalf("docs/architecture/valkey-keyspace.md does not exist: %v", err)
	}

	content := string(data)

	requiredTerms := []string{
		"TTL-Scored Sorted Set with Lazy Purging",
		"ZREMRANGEBYSCORE",
		"WRONGTYPE",
		"Candidate D: In-Progress Run Buffers",
	}

	for _, term := range requiredTerms {
		if !strings.Contains(content, term) {
			t.Errorf("docs/architecture/valkey-keyspace.md does not contain required TTL-scored ZSet pattern term %q", term)
		}
	}
}

func TestTransientRunStateDocCoversLuaAndPersistenceBoundaries(t *testing.T) {
	repoRoot := "../.."
	docPath := filepath.Join(repoRoot, "docs", "architecture", "transient-run-state.md")

	data, err := os.ReadFile(docPath)
	if err != nil {
		t.Fatalf("docs/architecture/transient-run-state.md does not exist: %v", err)
	}

	content := string(data)
	if len(strings.TrimSpace(content)) == 0 {
		t.Fatalf("docs/architecture/transient-run-state.md is empty")
	}

	requiredTerms := []string{
		"Candidate D",
		"dungeon_step",
		"SQL coordination",
		"participant claims",
		"command receipts",
		"run-keyed",
		"ErrRecoveryRequired",
		"Two-Phase Settlement",
		"Crash Recovery",
	}

	for _, term := range requiredTerms {
		if !strings.Contains(content, term) {
			t.Errorf("docs/architecture/transient-run-state.md does not contain required architectural term %q", term)
		}
	}
}

func TestTransientRunStateDocCoversCandidateC(t *testing.T) {
	repoRoot := "../.."
	docPath := filepath.Join(repoRoot, "docs", "architecture", "transient-run-state.md")

	data, err := os.ReadFile(docPath)
	if err != nil {
		t.Fatalf("docs/architecture/transient-run-state.md does not exist: %v", err)
	}

	content := string(data)
	if len(strings.TrimSpace(content)) == 0 {
		t.Fatalf("docs/architecture/transient-run-state.md is empty")
	}

	requiredTerms := []string{
		"Candidate C",
		"Ephemeral Turn & Session Lobby",
		"Two-Phase Settlement",
		"valkey-keyspace.md#current-key-inventory",
		"casino_accounts",
	}

	for _, term := range requiredTerms {
		if !strings.Contains(content, term) {
			t.Errorf("docs/architecture/transient-run-state.md does not contain required Candidate C architectural term %q", term)
		}
	}
}

func TestTransientBossHPDocCoversLuaAndPersistenceBoundaries(t *testing.T) {
	repoRoot := "../.."
	docPath := filepath.Join(repoRoot, "docs", "architecture", "transient-boss-hp.md")

	data, err := os.ReadFile(docPath)
	if err != nil {
		t.Fatalf("docs/architecture/transient-boss-hp.md does not exist: %v", err)
	}

	content := string(data)
	if len(strings.TrimSpace(content)) == 0 {
		t.Fatalf("docs/architecture/transient-boss-hp.md is empty")
	}

	requiredTerms := []string{
		"Candidate E",
		"boss_damage",
		"Cluster Hash Tag",
		"Two-Phase Settlement",
		"Crash Recovery",
		"In-Memory Fallback Parity",
		"party2:boss:{boss:<boss_id>}:hp",
		"party2:boss:{boss:<boss_id>}:status",
		"party2:boss:{boss:<boss_id>}:contributors",
		"party2:boss:{boss:<boss_id>}:killer",
		"party2:boss:{boss:<boss_id>}:run_id",
	}

	for _, term := range requiredTerms {
		if !strings.Contains(content, term) {
			t.Errorf("docs/architecture/transient-boss-hp.md does not contain required architectural term %q", term)
		}
	}
}
