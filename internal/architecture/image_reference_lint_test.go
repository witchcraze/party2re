package architecture_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// imageFile is a name or path that only the asset layer may turn an asset ID into
// (docs/architecture/content-data.md#appearance-references).
var imageFile = regexp.MustCompile(`(?i)\.(gif|png|jpe?g|svg|webp)\b|assets/images/`)

// imageFileOwners name files for a reason of their own.
var imageFileOwners = map[string]string{
	"internal/assets/image.go":        "checks the files of a pack",
	"internal/character/image.go":     "stores imgur avatars",
	"internal/character/models.go":    "stores imgur avatars",
	"internal/api/http/assets.go":     "serves the images",
	"internal/api/http/handler.go":    "serves the share page's preview",
	"internal/api/http/share_card.go": "serves the share page's preview",
}

func imageFileLiterals(filename string, src any) ([]string, error) {
	file, err := parser.ParseFile(token.NewFileSet(), filename, src, 0)
	if err != nil {
		return nil, err
	}
	var found []string
	ast.Inspect(file, func(n ast.Node) bool {
		if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
			if text, err := strconv.Unquote(lit.Value); err == nil && imageFile.MatchString(text) {
				found = append(found, text)
			}
		}
		return true
	})
	return found, nil
}

func TestImagesAreNamedByAssetID(t *testing.T) {
	root := filepath.Join("..", "..")
	used := map[string]bool{}
	for _, dir := range []string{"internal", "cmd"} {
		err := walkRepoDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			found, err := imageFileLiterals(path, nil)
			if err != nil || len(found) == 0 {
				return err
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			if imageFileOwners[rel] == "" {
				t.Errorf("%s names image files %q; use an asset ID such as bg_farm", rel, found)
			}
			used[rel] = true
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for file := range imageFileOwners {
		if !used[file] {
			t.Errorf("%s no longer names image files; remove it from imageFileOwners", file)
		}
	}
}

func TestImageFileLiteralsFindsPaths(t *testing.T) {
	found, err := imageFileLiterals("x.go", "package x\nvar a = []string{\"farm.gif\", \"assets/images/x#1\", \"bg_farm\", `mon/1.PNG`, \"giffy\"}")
	if err != nil || len(found) != 3 {
		t.Fatalf("found %q, %v", found, err)
	}
}
