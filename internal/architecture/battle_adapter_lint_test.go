package architecture_test

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Allowed packages that may define or orchestrate raw battle participant creation from characters.
var allowedBattleAdapterDirs = map[string]bool{
	"internal/core/battle":  true,
	"internal/battle":       true,
	"internal/architecture": true,
	"internal/testutil":     true,
}

type battleAdapterViolation struct {
	file    string
	line    int
	message string
}

func checkFileBattleAdapterRules(fset *token.FileSet, node *ast.File, filename string) []battleAdapterViolation {
	var violations []battleAdapterViolation

	var battlePkgIdent string
	isDotImport := false
	for _, imp := range node.Imports {
		pathVal := strings.Trim(imp.Path.Value, `"`)
		if pathVal == "github.com/witchcraze/party2re/internal/core/battle" {
			if imp.Name != nil {
				if imp.Name.Name == "." {
					isDotImport = true
				} else {
					battlePkgIdent = imp.Name.Name
				}
			} else {
				battlePkgIdent = "battle"
			}
			break
		}
	}

	isProhibitedFunc := func(name string) bool {
		return name == "NewParticipantFromCharacter" || name == "NewParticipantFromCharacterWithHP"
	}

	ast.Inspect(node, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}

		// Selector call: e.g., corebattle.NewParticipantFromCharacter(...) or builder.FromCharacter(...)
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
			if isProhibitedFunc(sel.Sel.Name) {
				if ident, ok := sel.X.(*ast.Ident); ok {
					if (battlePkgIdent != "" && ident.Name == battlePkgIdent) ||
						ident.Name == "corebattle" || ident.Name == "battle" {
						pos := fset.Position(call.Pos())
						violations = append(violations, battleAdapterViolation{
							file:    filename,
							line:    pos.Line,
							message: fmt.Sprintf("direct call to %s.%s is prohibited in feature packages; use battle.ParticipantBuilder (internal/battle) or battle.BuildParticipantFromDataWithRNG to include equipment stats, passives, and combat items (.agents/rules/03-architecture.md §11)", ident.Name, sel.Sel.Name),
						})
						return true
					}
				}
			}

			// Prohibit builder.FromCharacter(...) in non-whitelisted packages when core/battle is imported
			if (battlePkgIdent != "" || isDotImport) && sel.Sel.Name == "FromCharacter" {
				pos := fset.Position(call.Pos())
				violations = append(violations, battleAdapterViolation{
					file:    filename,
					line:    pos.Line,
					message: "direct call to FromCharacter is prohibited in feature packages; use battle.ParticipantBuilder (internal/battle) or battle.BuildParticipantFromDataWithRNG to include equipment stats, passives, and combat items (.agents/rules/03-architecture.md §11)",
				})
				return true
			}
		}

		// Dot import or direct function call: e.g., NewParticipantFromCharacter(...)
		if isDotImport {
			if ident, ok := call.Fun.(*ast.Ident); ok {
				if isProhibitedFunc(ident.Name) {
					pos := fset.Position(call.Pos())
					violations = append(violations, battleAdapterViolation{
						file:    filename,
						line:    pos.Line,
						message: fmt.Sprintf("direct call to %s is prohibited in feature packages; use battle.ParticipantBuilder (internal/battle) or battle.BuildParticipantFromDataWithRNG to include equipment stats, passives, and combat items (.agents/rules/03-architecture.md §11)", ident.Name),
					})
					return true
				}
			}
		}

		return true
	})

	return violations
}

func collectBattleAdapterViolations(repoRoot string) ([]battleAdapterViolation, error) {
	fset := token.NewFileSet()
	var allViolations []battleAdapterViolation

	err := walkRepoDir(repoRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			rel, _ := filepath.Rel(repoRoot, path)
			if allowedBattleAdapterDirs[filepath.ToSlash(rel)] {
				return filepath.SkipDir
			}
			return nil
		}

		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}

		relPath, _ := filepath.Rel(repoRoot, path)
		relPath = filepath.ToSlash(relPath)
		for allowed := range allowedBattleAdapterDirs {
			if strings.HasPrefix(relPath, allowed+"/") {
				return nil
			}
		}

		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}

		node, err := parser.ParseFile(fset, path, src, parser.ParseComments)
		if err != nil {
			return err
		}

		violations := checkFileBattleAdapterRules(fset, node, relPath)
		allViolations = append(allViolations, violations...)
		return nil
	})

	return allViolations, err
}

// TestBattleAdapterLint_NoDirectParticipantFromCharacterInFeatures scans all production Go code
// across the repository to ensure no feature package directly invokes corebattle.ParticipantBuilder.FromCharacter
// (or defensive guards for retired NewParticipantFromCharacter* helpers), enforcing .agents/rules/03-architecture.md §11.
func TestBattleAdapterLint_NoDirectParticipantFromCharacterInFeatures(t *testing.T) {
	allViolations, err := collectBattleAdapterViolations("../..")
	if err != nil {
		t.Fatalf("failed to walk repository directory: %v", err)
	}

	if len(allViolations) > 0 {
		var buf bytes.Buffer
		buf.WriteString("Found direct corebattle participant construction calls in feature packages:\n")
		for _, v := range allViolations {
			buf.WriteString(fmt.Sprintf("%s:%d: %s\n", filepath.ToSlash(v.file), v.line, v.message))
		}
		buf.WriteString("\nAccording to .agents/rules/03-architecture.md §11:\n" +
			"- Combat features MUST route character participant creation through battle.ParticipantBuilder (internal/battle) or battle.BuildParticipantFromDataWithRNG.\n" +
			"- Direct calls to corebattle.NewParticipantFromCharacter, NewParticipantFromCharacterWithHP, or FromCharacter bypass equipment calculation and passives, creating naked combatants.\n")
		t.Errorf("%s", buf.String())
	}
}

// TestBattleAdapterLint_DetectsDirectParticipantConstructionViolation verifies that synthetic code
// directly calling prohibited participant constructors is detected as a violation.
func TestBattleAdapterLint_DetectsDirectParticipantConstructionViolation(t *testing.T) {
	tests := []struct {
		name        string
		code        string
		expectCount int
	}{
		{
			name: "direct corebattle.NewParticipantFromCharacter call",
			code: `package testpkg
import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
)
func TestOp(char corecharacter.Character) corebattle.Participant {
	return corebattle.NewParticipantFromCharacter(char)
}`,
			expectCount: 1,
		},
		{
			name: "direct corebattle.NewParticipantFromCharacterWithHP call",
			code: `package testpkg
import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
)
func TestOp(char corecharacter.Character) corebattle.Participant {
	return corebattle.NewParticipantFromCharacterWithHP(char, 50)
}`,
			expectCount: 1,
		},
		{
			name: "aliased import direct call",
			code: `package testpkg
import (
	cb "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
)
func TestOp(char corecharacter.Character) cb.Participant {
	return cb.NewParticipantFromCharacter(char)
}`,
			expectCount: 1,
		},
		{
			name: "default package import direct call",
			code: `package testpkg
import (
	"github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
)
func TestOp(char corecharacter.Character) battle.Participant {
	return battle.NewParticipantFromCharacterWithHP(char, 100)
}`,
			expectCount: 1,
		},
		{
			name: "dot import direct call",
			code: `package testpkg
import (
	. "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
)
func TestOp(char corecharacter.Character) Participant {
	return NewParticipantFromCharacter(char)
}`,
			expectCount: 1,
		},
		{
			name: "chained FromCharacter builder call",
			code: `package testpkg
import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
)
func TestOp(char corecharacter.Character) (corebattle.Participant, error) {
	return corebattle.NewParticipantBuilder(char.ID).FromCharacter(char).Build()
}`,
			expectCount: 1,
		},
		{
			name: "compliant code using battle.ParticipantBuilder",
			code: `package testpkg
import (
	"context"
	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)
type Service struct {
	builder battle.ParticipantBuilder
}
func (s *Service) StartCombat(ctx context.Context, charID string) (corebattle.Participant, error) {
	return s.builder.BuildParticipant(ctx, charID)
}`,
			expectCount: 0,
		},
		{
			name: "compliant code constructing monster via NewParticipant",
			code: `package testpkg
import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)
func CreateMonster() (corebattle.Participant, error) {
	return corebattle.NewParticipant("slime", 50, 10, 5)
}`,
			expectCount: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fset := token.NewFileSet()
			node, err := parser.ParseFile(fset, "synthetic.go", tt.code, 0)
			if err != nil {
				t.Fatalf("failed to parse synthetic test code: %v", err)
			}

			violations := checkFileBattleAdapterRules(fset, node, "synthetic.go")
			if len(violations) != tt.expectCount {
				t.Errorf("expected %d violation(s), got %d: %+v", tt.expectCount, len(violations), violations)
			}
		})
	}
}

func TestBattleAdapterLint_ExcludesIgnoredDirs(t *testing.T) {
	tmpDir := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		full := filepath.Join(tmpDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	badCode := `package feature
import corebattle "github.com/witchcraze/party2re/internal/core/battle"
func bad(char any) any { return corebattle.NewParticipantBuilder("id").FromCharacter(char) }
`
	write(".gitignore", "ignored-local/\n")
	write("internal/feature/bad.go", badCode)

	for _, dir := range []string{".git", "vendor", ".cache", ".worktrees/branch", "ignored-local"} {
		write(dir+"/internal/feature/bad.go", badCode)
		if err := os.Symlink("already-removed.go", filepath.Join(tmpDir, filepath.FromSlash(dir), "dangling.go")); err != nil {
			t.Logf("symlink unsupported: %v", err)
		}
	}

	violations, err := collectBattleAdapterViolations(tmpDir)
	if err != nil {
		t.Fatalf("collectBattleAdapterViolations failed: %v", err)
	}
	if len(violations) != 1 || violations[0].file != "internal/feature/bad.go" {
		t.Fatalf("expected exactly 1 violation in internal/feature/bad.go, got %+v", violations)
	}
}
