package architecture_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func allowedRandomImport(path, pkg string) bool {
	dir := filepath.ToSlash(filepath.Dir(path))
	switch pkg {
	case "math/rand":
		return false
	case "math/rand/v2":
		return dir == "internal/core/random"
	case "crypto/rand":
		return dir == "internal/core/random" || dir == "internal/id" || dir == "internal/core/player"
	}
	return true
}

func TestProhibitDirectMathRand(t *testing.T) {
	fset := token.NewFileSet()
	for _, root := range []string{"internal", "cmd"} {
		err := fs.WalkDir(os.DirFS("../.."), root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() && entry.Name() == "testutil" {
				return fs.SkipDir
			}
			if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			file, err := parser.ParseFile(fset, filepath.Join("../..", path), nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			for _, imp := range file.Imports {
				pkg, err := strconv.Unquote(imp.Path.Value)
				if err != nil {
					return err
				}
				if allowedRandomImport(path, pkg) {
					continue
				}
				t.Errorf("%s: use internal/core/random instead of %s", fset.Position(imp.Pos()), pkg)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestGameRandomImports(t *testing.T) {
	for _, tc := range []struct {
		path, pkg string
		want      bool
	}{
		{"cmd/party2/main.go", "crypto/rand", false},
		{"internal/casino/new.go", "math/rand/v2", false},
		{"internal/id/id.go", "math/rand", false},
		{"internal/id/id.go", "crypto/rand", true},
		{"internal/core/player/token.go", "crypto/rand", true},
		{"internal/core/random/random.go", "math/rand/v2", true},
		{"internal/core/random/random.go", "crypto/rand", true},
	} {
		if allowedRandomImport(tc.path, tc.pkg) != tc.want {
			t.Errorf("%s importing %s: want allowed=%t", tc.path, tc.pkg, tc.want)
		}
	}
}
