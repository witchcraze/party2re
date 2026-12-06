package architecture_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

type jsonDecodeViolation struct {
	file string
	line int
	desc string
}

func TestAST_NoIgnoredJSONDecodingInHTTPHandlers(t *testing.T) {
	files, err := filepath.Glob("../api/http/*.go")
	if err != nil {
		t.Fatalf("failed to glob go files: %v", err)
	}

	var violations []jsonDecodeViolation
	fset := token.NewFileSet()

	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}

		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("failed to read file %s: %v", file, err)
		}

		node, err := parser.ParseFile(fset, file, src, 0)
		if err != nil {
			t.Fatalf("failed to parse file %s: %v", file, err)
		}

		ast.Inspect(node, func(n ast.Node) bool {
			// 1. Detect assignments to blank identifier: `_ = ...`
			if assign, ok := n.(*ast.AssignStmt); ok {
				for _, lhs := range assign.Lhs {
					if ident, ok := lhs.(*ast.Ident); ok && ident.Name == "_" {
						for _, rhs := range assign.Rhs {
							if isDecoderCall(rhs) {
								pos := fset.Position(assign.Pos())
								violations = append(violations, jsonDecodeViolation{
									file: file,
									line: pos.Line,
									desc: "ignored JSON decoder result using blank identifier `_ =`",
								})
							}
						}
					}
				}
			}

			// 2. Detect bare expression statements discarding decodeJSON / decodeOptionalJSON / decoder results
			if exprStmt, ok := n.(*ast.ExprStmt); ok {
				if isDecoderCall(exprStmt.X) {
					pos := fset.Position(exprStmt.Pos())
					violations = append(violations, jsonDecodeViolation{
						file: file,
						line: pos.Line,
						desc: "discarded JSON decoder return value without checking result",
					})
				}
			}

			return true
		})
	}

	if len(violations) > 0 {
		var sb strings.Builder
		sb.WriteString(fmt.Sprintf("found %d unhandled/ignored JSON decode violation(s) in internal/api/http:\n", len(violations)))
		for _, v := range violations {
			sb.WriteString(fmt.Sprintf("  %s:%d: %s\n", v.file, v.line, v.desc))
		}
		t.Fatal(sb.String())
	}
}

func TestAST_NoRawJSONNewDecoderInHTTPHandlers(t *testing.T) {
	files, err := filepath.Glob("../api/http/*.go")
	if err != nil {
		t.Fatalf("failed to glob go files: %v", err)
	}

	var violations []jsonDecodeViolation
	fset := token.NewFileSet()

	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") || filepath.Base(file) == "json.go" {
			continue
		}

		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("failed to read file %s: %v", file, err)
		}

		node, err := parser.ParseFile(fset, file, src, 0)
		if err != nil {
			t.Fatalf("failed to parse file %s: %v", file, err)
		}

		imports := importNamesByAlias(node.Imports)

		ast.Inspect(node, func(n ast.Node) bool {
			if desc, bad := rawJSONDecoderViolation(n, imports); bad {
				pos := fset.Position(n.Pos())
				violations = append(violations, jsonDecodeViolation{
					file: file,
					line: pos.Line,
					desc: desc,
				})
			}
			return true
		})
	}

	if len(violations) > 0 {
		var sb strings.Builder
		sb.WriteString(fmt.Sprintf("found %d raw JSON decoder violation(s) in internal/api/http:\n", len(violations)))
		for _, v := range violations {
			sb.WriteString(fmt.Sprintf("  %s:%d: %s\n", v.file, v.line, v.desc))
		}
		t.Fatal(sb.String())
	}
}

func importNamesByAlias(specs []*ast.ImportSpec) map[string]string {
	aliases := make(map[string]string, len(specs))
	for _, imp := range specs {
		pkgPath, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		name := path.Base(pkgPath)
		if imp.Name != nil {
			name = imp.Name.Name
		}
		if name == "_" || name == "." {
			continue
		}
		aliases[name] = pkgPath
	}
	return aliases
}

func rawJSONDecoderViolation(n ast.Node, imports map[string]string) (string, bool) {
	call, ok := n.(*ast.CallExpr)
	if !ok {
		return "", false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return "", false
	}
	ident, ok := sel.X.(*ast.Ident)
	if !ok {
		return "", false
	}
	pkgPath := imports[ident.Name]
	switch pkgPath {
	case "encoding/json":
		if sel.Sel.Name == "NewDecoder" {
			return "raw json.NewDecoder call is prohibited in HTTP handlers; use decodeJSON or decodeOptionalJSON", true
		}
	case "encoding/json/v2":
		if sel.Sel.Name == "UnmarshalRead" || sel.Sel.Name == "UnmarshalDecode" {
			return fmt.Sprintf("raw encoding/json/v2.%s call is prohibited in HTTP handlers; use decodeJSON or decodeOptionalJSON", sel.Sel.Name), true
		}
	case "encoding/json/jsontext":
		if sel.Sel.Name == "NewDecoder" {
			return "raw jsontext.NewDecoder call is prohibited in HTTP handlers; use decodeJSON or decodeOptionalJSON", true
		}
	}
	return "", false
}

// isDecoderCall checks if an expression is a call to decodeJSON, decodeOptionalJSON,
// (*json.Decoder).Decode, (*jsontext.Decoder).Decode, or jsonv2.UnmarshalRead/UnmarshalDecode.
func isDecoderCall(expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}

	// Case A: call to `decodeJSON(...)` or `decodeOptionalJSON(...)`
	if ident, ok := call.Fun.(*ast.Ident); ok {
		if ident.Name == "decodeJSON" || ident.Name == "decodeOptionalJSON" {
			return true
		}
	}

	// Case B: call to `dec.Decode(...)`, `UnmarshalRead(...)`, or `UnmarshalDecode(...)`
	if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
		switch sel.Sel.Name {
		case "Decode", "UnmarshalRead", "UnmarshalDecode":
			return true
		}
	}

	return false
}
