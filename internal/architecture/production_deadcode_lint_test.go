package architecture_test

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type unreachableFunction struct {
	Name     string
	Position struct {
		File string
		Line int
	}
}

func exportedProductionDeadCode(t *testing.T, pattern string) []unreachableFunction {
	t.Helper()
	const repoRoot = "../.."
	// Keep the analysis tool's dependencies outside the application module graph.
	cmd := exec.CommandContext(t.Context(), "go", "run", "golang.org/x/tools/cmd/deadcode@v0.53.0", "-json", "-generated", "-test=false",
		"-filter=^github[.]com/witchcraze/party2re/(internal|cmd)(/|$)", pattern)
	cmd.Dir = repoRoot
	output, err := cmd.Output()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			t.Fatalf("run deadcode: %v\n%s", err, exitErr.Stderr)
		}
		t.Fatalf("run deadcode: %v", err)
	}

	var packages []struct {
		Funcs []unreachableFunction
	}
	if err := json.Unmarshal(output, &packages); err != nil {
		t.Fatalf("decode deadcode output: %v", err)
	}

	var unreachable []unreachableFunction
	ignoredByFile := make(map[string]map[int]bool)
	for _, pkg := range packages {
		for _, fn := range pkg.Funcs {
			name := fn.Name[strings.LastIndexByte(fn.Name, '.')+1:]
			path := filepath.ToSlash(fn.Position.File)
			if !ast.IsExported(name) || strings.HasSuffix(path, "_test.go") ||
				strings.HasPrefix(path, "internal/testutil/") || strings.HasPrefix(path, "internal/database/testutil/") {
				continue
			}
			ignored, ok := ignoredByFile[path]
			if !ok {
				ignored = productionDeadCodeIgnores(t, filepath.Join(repoRoot, path))
				ignoredByFile[path] = ignored
			}
			if !ignored[fn.Position.Line] {
				unreachable = append(unreachable, fn)
			}
		}
	}
	return unreachable
}

func productionDeadCodeIgnores(t *testing.T, path string) map[int]bool {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, nil, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}

	ignored := make(map[int]bool)
	const prefix = "//lint:ignore production-deadcode "
	for _, group := range file.Comments {
		for _, comment := range group.List {
			if reason, ok := strings.CutPrefix(comment.Text, prefix); ok && strings.TrimSpace(reason) != "" {
				ignored[fset.Position(comment.Pos()).Line] = true
			}
		}
	}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Doc == nil {
			continue
		}
		for _, comment := range fn.Doc.List {
			if ignored[fset.Position(comment.Pos()).Line] {
				ignored[fset.Position(fn.Name.Pos()).Line] = true
			}
		}
	}
	return ignored
}

func TestExportedProductionDeadCode(t *testing.T) {
	for _, fn := range exportedProductionDeadCode(t, "./...") {
		t.Errorf("%s:%d: %s is unreachable from production entry points; remove it or document the reason with //lint:ignore production-deadcode <reason>",
			fn.Position.File, fn.Position.Line, fn.Name)
	}
}

func TestExportedProductionDeadCodeDistinguishesCallersAndExceptions(t *testing.T) {
	var got []string
	for _, fn := range exportedProductionDeadCode(t, "./internal/architecture/testdata/production_deadcode") {
		got = append(got, fn.Name)
	}
	want := []string{"TestOnly", "testReceiver.Run"}
	if !slices.Equal(got, want) {
		t.Errorf("unreachable exported functions = %v, want %v", got, want)
	}
}
