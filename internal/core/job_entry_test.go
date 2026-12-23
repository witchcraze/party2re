package core_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Job entries are defined only in battle/job_entries.json; Go refers to them by ID.
func TestJobEntriesHaveNoGoDefinitions(t *testing.T) {
	jobID := regexp.MustCompile(`^"(npc-)?job-[0-9]+-`)
	fset := token.NewFileSet()
	for _, dir := range []string{"battle", "skill"} {
		files, err := filepath.Glob(dir + "/*.go")
		if err != nil || len(files) == 0 {
			t.Fatalf("%s: %v", dir, err)
		}
		for _, file := range files {
			if strings.HasSuffix(file, "_test.go") {
				continue
			}
			root, err := parser.ParseFile(fset, file, nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			for n := range ast.Preorder(root) {
				field, ok := n.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				key, ok := field.Key.(*ast.Ident)
				value, literal := field.Value.(*ast.BasicLit)
				if ok && literal && key.Name == "ID" && jobID.MatchString(value.Value) {
					t.Errorf("%s defines %s outside the catalog", fset.Position(value.Pos()), value.Value)
				}
			}
		}
	}
}
