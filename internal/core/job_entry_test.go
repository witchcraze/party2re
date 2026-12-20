package core_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/witchcraze/party2re/internal/core/battle"
)

func TestUniqueJobEntryDefinitions(t *testing.T) {
	seen := map[string]string{}
	record := func(id, source string) {
		if first, ok := seen[id]; ok {
			t.Errorf("%s defined in both %s and %s", id, first, source)
		}
		seen[id] = source
	}
	// Roster entries construct IDs from the job number and command.
	for job := 1; job <= 99; job++ {
		for _, entry := range battle.RosterEntries(job) {
			record(entry.ID, "RosterEntries")
		}
	}
	jobID := regexp.MustCompile(`^job-[0-9]+-`)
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
				if !ok || key.Name != "ID" || !literal || value.Kind != token.STRING {
					continue
				}
				id, err := strconv.Unquote(value.Value)
				if err != nil {
					t.Fatal(err)
				}
				if jobID.MatchString(id) {
					record(id, fset.Position(value.Pos()).String())
				}
			}
		}
	}
}
