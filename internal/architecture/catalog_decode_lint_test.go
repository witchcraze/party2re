package architecture_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var embedsJSON = regexp.MustCompile(`(?m)^//go:embed .*\.json\b`)

// lenientCatalogDecodes returns the lines of a file that embeds JSON and
// decodes without rejecting unknown fields.
func lenientCatalogDecodes(fset *token.FileSet, file *ast.File) []int {
	embeds := false
	for _, group := range file.Comments {
		for _, c := range group.List {
			embeds = embeds || embedsJSON.MatchString(c.Text)
		}
	}
	if !embeds {
		return nil
	}
	imports := importNamesByAlias(file.Imports)
	var lines []int
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		pkg, name := selectorCall(call, imports)
		lenient := pkg == "encoding/json" && (name == "Unmarshal" || name == "NewDecoder")
		if pkg == "encoding/json/v2" && strings.HasPrefix(name, "Unmarshal") {
			lenient = true
			for _, arg := range call.Args {
				option, ok := arg.(*ast.CallExpr)
				if !ok || len(option.Args) != 1 {
					continue
				}
				value, isIdent := option.Args[0].(*ast.Ident)
				if _, optionName := selectorCall(option, imports); optionName == "RejectUnknownMembers" && isIdent && value.Name == "true" {
					lenient = false
				}
			}
		}
		if lenient {
			lines = append(lines, fset.Position(call.Pos()).Line)
		}
		return true
	})
	return lines
}

func selectorCall(call *ast.CallExpr, imports map[string]string) (pkg, name string) {
	if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
		if ident, ok := sel.X.(*ast.Ident); ok {
			return imports[ident.Name], sel.Sel.Name
		}
	}
	return "", ""
}

func TestAST_EmbeddedCatalogsRejectUnknownFields(t *testing.T) {
	fset := token.NewFileSet()
	for _, root := range []string{"../../internal", "../../cmd"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			file, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
			if err != nil {
				return err
			}
			for _, line := range lenientCatalogDecodes(fset, file) {
				t.Errorf("%s:%d: decode embedded JSON with encoding/json/v2 and RejectUnknownMembers(true) (docs/architecture/content-data.md#catalog-validation)", path, line)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestLenientCatalogDecodes(t *testing.T) {
	const embed = "//go:embed data/a.json\nvar data []byte\n"
	for _, tc := range []struct {
		name, src string
		want      int
	}{
		{"encoding/json", "import \"encoding/json\"\n" + embed + "func f() { _ = json.Unmarshal(data, nil) }", 1},
		{"v2 without the option", "import jsonv2 \"encoding/json/v2\"\n" + embed + "func f() { _ = jsonv2.Unmarshal(data, nil) }", 1},
		{"v2 with the option off", "import jsonv2 \"encoding/json/v2\"\n" + embed + "func f() { _ = jsonv2.Unmarshal(data, nil, jsonv2.RejectUnknownMembers(false)) }", 1},
		{"v2 strict", "import jsonv2 \"encoding/json/v2\"\n" + embed + "func f() { _ = jsonv2.Unmarshal(data, nil, jsonv2.RejectUnknownMembers(true)) }", 0},
		{"no embedded JSON", "import \"encoding/json\"\nfunc f() { _ = json.Unmarshal(nil, nil) }", 0},
	} {
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, "a.go", "package p\n"+tc.src, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(lenientCatalogDecodes(fset, file)); got != tc.want {
			t.Errorf("%s: %d violations, want %d", tc.name, got, tc.want)
		}
	}
}
