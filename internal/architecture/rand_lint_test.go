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
	// Remove each exception with its migration (#4390).
	remaining := map[string]string{
		"internal/plantation/service.go":       "math/rand/v2",
		"internal/core/character/character.go": "crypto/rand",
		"internal/helperquest/helper.go":       "crypto/rand",
		"internal/gemstore/types.go":           "crypto/rand",
		"internal/casino/casino.go":            "crypto/rand",
		"internal/casino/doppel.go":            "crypto/rand",
		"internal/casino/room_round.go":        "crypto/rand",
		"internal/casino/slot.go":              "crypto/rand",
		"internal/lottery/lottery.go":          "crypto/rand",
		"internal/lottery/takarakuji.go":       "crypto/rand",
		"internal/lottery/takarakuji_draw.go":  "crypto/rand",
	}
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
				if remaining[path] == pkg {
					delete(remaining, path)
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
	for path := range remaining {
		t.Errorf("remove stale RNG exception for %s", path)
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
