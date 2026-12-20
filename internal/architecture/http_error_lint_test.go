package architecture_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

func TestHTTPErrorText(t *testing.T) {
	paths, err := filepath.Glob("../api/http/*.go")
	if err != nil || len(paths) == 0 {
		t.Fatalf("find HTTP sources: %v", err)
	}
	fset := token.NewFileSet()
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, pos := range httpErrorText(file) {
			t.Errorf("%s: map client messages in HTTP instead of forwarding error text (rule 03 §5)", fset.Position(pos))
		}
	}
}

func TestHTTPErrorText_SelfTest(t *testing.T) {
	const src = `package http
func reject(err error) {
 writeError(w, 400, err.Error())
 detail := ErrorDetail{Message: wrapped.Error()}
 msg := err.Error()
 writeAppError(w, 400, code, msg)
 slog.String("error", err.Error())
 if strings.Contains(strings.ToLower(err.Error()), "not found") { return }
}
func redactBearerError(err error, credential string) {
 if strings.Contains(err.Error(), credential) { return }
}
func (e refusal) Error() string { return e.err.Error() }`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "fixture.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	got := httpErrorText(file)
	want := []int{3, 4, 5, 8}
	if len(got) != len(want) {
		t.Fatalf("want violations on lines %v, got %v", want, got)
	}
	for i, pos := range got {
		if line := fset.Position(pos).Line; line != want[i] {
			t.Errorf("unexpected violation on line %d", line)
		}
	}
}

// Check extraction, so assigning the text before constructing a response is covered too.
func httpErrorText(file *ast.File) []token.Pos {
	var violations []token.Pos
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncDecl:
			if n.Recv == nil && n.Name.Name == "redactBearerError" {
				return false
			}
			if n.Recv != nil && n.Name.Name == "Error" {
				return false
			}
		case *ast.CallExpr:
			sel, ok := n.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "slog" && sel.Sel.Name == "String" {
				return false
			}
			if sel.Sel.Name == "Error" && len(n.Args) == 0 {
				violations = append(violations, n.Pos())
			}
		}
		return true
	})
	return violations
}
