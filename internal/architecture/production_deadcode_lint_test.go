package architecture_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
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

type staticcheckDiagnostic struct {
	Code     string `json:"code"`
	Location struct {
		File string `json:"file"`
		Line int    `json:"line"`
	} `json:"location"`
	Message string `json:"message"`
}

func productionDeadCode(t *testing.T, pattern string) []unreachableFunction {
	t.Helper()
	const repoRoot = "../.."
	// Keep the analysis tool's dependencies outside the application module graph.
	cmd := exec.CommandContext(t.Context(), "go", "run", "-modfile=tools/go.mod", "golang.org/x/tools/cmd/deadcode", "-json", "-generated", "-test=false",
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

	type fileIgnores struct {
		lines map[int]bool
		file  bool
	}
	var unreachable []unreachableFunction
	ignoredByFile := make(map[string]fileIgnores)
	for _, pkg := range packages {
		for _, fn := range pkg.Funcs {
			path := filepath.ToSlash(fn.Position.File)
			if strings.HasSuffix(path, "_test.go") ||
				strings.HasPrefix(path, "internal/testutil/") || strings.HasPrefix(path, "internal/database/testutil/") {
				continue
			}
			ignored, ok := ignoredByFile[path]
			if !ok {
				lines, file := productionDeadCodeIgnores(t, filepath.Join(repoRoot, path))
				ignored = fileIgnores{lines: lines, file: file}
				ignoredByFile[path] = ignored
			}
			if !ignored.file && !ignored.lines[fn.Position.Line] {
				unreachable = append(unreachable, fn)
			}
		}
	}
	return unreachable
}

func productionDeadCodeIgnores(t *testing.T, path string) (map[int]bool, bool) {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, nil, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}

	ignored := make(map[int]bool)
	fileIgnored := false
	const prefix = "//lint:ignore production-deadcode "
	const filePrefix = "//lint:file-ignore production-deadcode "
	for _, group := range file.Comments {
		for _, comment := range group.List {
			if reason, ok := strings.CutPrefix(comment.Text, filePrefix); ok && strings.TrimSpace(reason) != "" {
				fileIgnored = true
			}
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
	return ignored, fileIgnored
}

func unusedUnexportedDefinitions(t *testing.T, patterns ...string) []staticcheckDiagnostic {
	t.Helper()
	const repoRoot = "../.."
	absRoot, err := filepath.Abs(repoRoot)
	if err != nil {
		t.Fatal(err)
	}

	args := append([]string{"run", "-modfile=tools/go.mod", "honnef.co/go/tools/cmd/staticcheck", "-checks", "U1000", "-tests=false", "-f", "json"}, patterns...)
	cmd := exec.CommandContext(t.Context(), "go", args...)
	cmd.Dir = repoRoot
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 || len(bytes.TrimSpace(stdout.Bytes())) == 0 {
			t.Fatalf("run staticcheck: %v\n%s", err, stderr.String())
		}
	}

	var diags []staticcheckDiagnostic
	dec := json.NewDecoder(&stdout)
	for {
		var d staticcheckDiagnostic
		if err := dec.Decode(&d); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			t.Fatalf("decode staticcheck output: %v\n%s", err, stderr.String())
		}
		if rel, err := filepath.Rel(absRoot, d.Location.File); err == nil {
			d.Location.File = filepath.ToSlash(rel)
		}
		diags = append(diags, d)
	}
	return diags
}

func TestProductionDeadCode(t *testing.T) {
	for _, fn := range productionDeadCode(t, "./...") {
		t.Errorf("%s:%d: %s is unreachable from production entry points; remove it or document the reason with //lint:ignore production-deadcode <reason>",
			fn.Position.File, fn.Position.Line, fn.Name)
	}
}

func TestProductionDeadCodeDistinguishesCallersAndExceptions(t *testing.T) {
	var got []string
	for _, fn := range productionDeadCode(t, "./internal/architecture/testdata/production_deadcode") {
		got = append(got, fn.Name)
	}
	want := []string{"TestOnly", "unexported", "testReceiver.Run"}
	if !slices.Equal(got, want) {
		t.Errorf("unreachable functions = %v, want %v", got, want)
	}
}

func TestUnusedUnexportedProductionDefinitions(t *testing.T) {
	for _, d := range unusedUnexportedDefinitions(t, "./internal/...", "./cmd/...") {
		t.Errorf("%s:%d: %s (%s); remove it or document the reason with //lint:ignore U1000 <reason>",
			d.Location.File, d.Location.Line, d.Message, d.Code)
	}
}

func TestUnusedUnexportedProductionDefinitionsDistinguishesCallersAndExceptions(t *testing.T) {
	var got []string
	for _, d := range unusedUnexportedDefinitions(t, "./internal/architecture/testdata/production_deadcode") {
		got = append(got, d.Message)
	}
	slices.Sort(got)
	want := []string{
		"const testOnlyConst is unused",
		"func testReceiver.Run is unused",
		"func unexported is unused",
		"type testOnlyType is unused",
		"type testReceiver is unused",
		"var testOnlyVar is unused",
	}
	if !slices.Equal(got, want) {
		t.Errorf("unused unexported definitions = %v, want %v", got, want)
	}
}
