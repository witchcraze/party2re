package architecture_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// narrationPending lists the exported battle effect applications that record
// no narration themselves. Each names the open quest-room narration Issue that
// owns its text, or why it needs none of its own. A unit that adds facts
// removes its entries; a new effect application starts here only with its
// owning Issue (place-log.md#quest-rooms).
var narrationPending = map[string]string{
	// Orchestrators and wrappers: their callees narrate.
	"ApplyAreaDamage":       "delegates to ApplyDamage",
	"ApplyDefeat":           "delegates to applyDefeat",
	"ApplyNormalAttack":     "delegates to applyNormalStrike",
	"ApplyPlayerOperation":  "delegates to the operation's effects",
	"ApplyNPCOperation":     "delegates to the response's effects",
	"ApplyEquipmentReset":   "delegates the accessory notice to breakBracelet",
	"ApplyInvocations":      "delegates to the invoked callbacks",
	"ApplyAreaStatus":       "delegates to ApplyStatus",
	"ApplyStatus":           "delegates to applyReachedStatus",
	"ApplyPartyCure":        "delegates to ApplyCure",
	"ApplyPartyHealing":     "delegates to ApplyHealing",
	"ApplyToolHealing":      "delegates to applyToolRecovery",
	"ApplyToolMPHealing":    "delegates to applyToolRecovery",
	"ApplyPartyStat":        "delegates to ApplyStatUp and ApplyStatDown",
	"ApplyPartyPoison":      "delegates to poison",
	"ApplyIncenseHealing":   "delegates to ApplyPartyHealing",
	"ApplySpecialBossField": "createExBossField writes no text",
	"ApplyDefenseGem":       "delegates to DefenseGemEntry.write",
	"ApplyRecoveryStatGem":  "delegates to applyRecoveryStatGem",
	"ApplyTemporaryGem":     "delegates to DefenseGemEntry.write",
	"ApplyBasicMagic":       "skill_5 and skill_6 write their own text only in revival5.7, a revival callback",
	"ApplySongDanceDrain":   "delegates to applyExactSongDanceDrain and its shared effects",
	"ApplyWeaponSeal":       "delegates to ApplyAreaDamage",
	"ApplyHybridBreath":     "skill_39–41 and skill_44 write no text of their own",
	"ApplyMachineFamiliar":  "skill_79, skill_81 and skill_82 write no text of their own here",
	"ApplyNPCChoice":        "delegates to ApplyNormalAttack or the position's invocations",
	"ApplyResource":         "delegates to its shared effects",
}

// TestBattleEffectsNarrate keeps quest-room narration from going silently
// partial (place-log.md#quest-rooms): every exported Apply* method in
// internal/core/battle records narration itself or is listed above, and every
// narration kind there and in internal/dungeon has an HTTP template or
// rendering case, and a place in runPartKind.
func TestBattleEffectsNarrate(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, filepath.Join(root, "internal/core/battle"), func(fi fs.FileInfo) bool {
		return !strings.HasSuffix(fi.Name(), "_test.go")
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	maps, err := parser.ParseDir(fset, filepath.Join(root, "internal/dungeon"), func(fi fs.FileInfo) bool {
		return fi.Name() == "narration.go"
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	var problems []string
	kinds := map[string]bool{}
	for name := range maps["dungeon"].Files {
		for _, obj := range maps["dungeon"].Files[name].Scope.Objects {
			if strings.HasPrefix(obj.Name, "Narrate") {
				kinds[obj.Name] = true
			}
		}
	}
	seen := map[string]bool{}
	for _, file := range pkgs["battle"].Files {
		for _, decl := range file.Decls {
			switch d := decl.(type) {
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					if v, ok := spec.(*ast.ValueSpec); ok {
						for _, name := range v.Names {
							if strings.HasPrefix(name.Name, "Narrate") {
								kinds[name.Name] = true
							}
						}
					}
				}
			case *ast.FuncDecl:
				if d.Recv == nil || !d.Name.IsExported() || !strings.HasPrefix(d.Name.Name, "Apply") || !lifetimeStateReceiver(d) {
					continue
				}
				seen[d.Name.Name] = true
				narrates := callsNarrate(d.Body)
				reason, listed := narrationPending[d.Name.Name]
				switch {
				case narrates && listed:
					problems = append(problems, d.Name.Name+" narrates: remove it from narrationPending ("+reason+")")
				case !narrates && !listed:
					problems = append(problems, d.Name.Name+" records no narration: add facts or list it under its owning narration Issue")
				}
			}
		}
	}
	for name := range narrationPending {
		if !seen[name] {
			problems = append(problems, name+" no longer exists: remove it from narrationPending")
		}
	}
	rendered := map[string]bool{}
	renderers, err := parser.ParseDir(fset, filepath.Join(root, "internal/api/http"), func(fi fs.FileInfo) bool {
		return strings.HasPrefix(fi.Name(), "scene_run_narration") && !strings.HasSuffix(fi.Name(), "_test.go")
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range renderers["http"].Files {
		ast.Inspect(file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CaseClause:
				for _, e := range n.List {
					if s, ok := e.(*ast.SelectorExpr); ok {
						rendered[s.Sel.Name] = true
					}
				}
			case *ast.KeyValueExpr: // a runNarrationTemplates entry
				if s, ok := n.Key.(*ast.SelectorExpr); ok {
					rendered[s.Sel.Name] = true
				}
			}
			return true
		})
	}
	parts, err := parser.ParseFile(fset, filepath.Join(root, "internal/api/http/scene_run_log_parts.go"), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	sorted := map[string]bool{}
	ast.Inspect(parts, func(n ast.Node) bool {
		if c, ok := n.(*ast.CaseClause); ok {
			for _, e := range c.List {
				if s, ok := e.(*ast.SelectorExpr); ok {
					sorted[s.Sel.Name] = true
				}
			}
		}
		return true
	})
	for kind := range kinds {
		if !sorted[kind] {
			problems = append(problems, kind+" is not listed in runPartKind")
		}
		if !rendered[kind] {
			problems = append(problems, kind+" has no template or case in internal/api/http/scene_run_narration*.go")
		}
	}
	sort.Strings(problems)
	for _, p := range problems {
		t.Error(p)
	}
}

func lifetimeStateReceiver(d *ast.FuncDecl) bool {
	star, ok := d.Recv.List[0].Type.(*ast.StarExpr)
	if !ok {
		return false
	}
	id, ok := star.X.(*ast.Ident)
	return ok && id.Name == "LifetimeState"
}

func callsNarrate(body *ast.BlockStmt) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok {
			if s, ok := c.Fun.(*ast.SelectorExpr); ok && s.Sel.Name == "Narrate" {
				found = true
			}
		}
		return !found
	})
	return found
}
