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
	"ApplyAreaDamage":          "delegates to ApplyDamage",
	"ApplyDefeat":              "delegates to applyDefeat",
	"ApplyNormalAttack":        "delegates to applyNormalStrike",
	"ApplyPlayerOperation":     "delegates to the operation's effects",
	"ApplyNPCOperation":        "delegates to the response's effects",
	"ApplyEquipmentReset":      "reset_status writes no text",
	"ApplyInvocations":         "delegates to the invoked callbacks",
	"ApplyAreaStatus":          "#3462", // death narrates through ApplyStatus
	"ApplyCure":                "#3462",
	"ApplyPartyCure":           "#3462",
	"ApplyHealing":             "#3462",
	"ApplyPartyHealing":        "#3462",
	"ApplyMPHealing":           "#3462",
	"ApplyToolHealing":         "#3462",
	"ApplyToolMPHealing":       "#3462",
	"ApplyRevival":             "#3462",
	"ApplyStatUp":              "#3462",
	"ApplyStatDown":            "#3462",
	"ApplyPartyStat":           "#3462",
	"ApplyRecoil":              "#3462",
	"ApplyPartyPoison":         "#3463",
	"ApplyIncenseHealing":      "#3463",
	"ApplyNamedFieldTail":      "#3463",
	"ApplySpecialBossField":    "#3463",
	"ApplyEquipmentTail":       "#3463",
	"ApplyPlayerTail":          "#3463",
	"ApplyBook":                "#3155",
	"ApplyDamageGem":           "#3155",
	"ApplyDefenseGems":         "#3155",
	"ApplyRecoveryStatGem":     "#3155",
	"ApplyRecoveryStatGems":    "#3155",
	"ApplyTemporaryGem":        "#3155",
	"ApplyOrdinaryTool":        "#3155",
	"ApplyEquippedExtension":   "#3155",
	"ApplyExtension201":        "#3155",
	"ApplyAdvancedMagic":       "#3154",
	"ApplyArithmetic":          "#3154",
	"ApplyBaseGuard":           "#3154",
	"ApplyBasicMagic":          "#3154",
	"ApplyBeastClone":          "#3154",
	"ApplyControlClimax":       "#3154",
	"ApplyCounterReset":        "#3154",
	"ApplyDistributedAttack":   "#3154",
	"ApplyDualAgility":         "#3154",
	"ApplyDuelCrown":           "#3154",
	"ApplyGuardianHealing":     "#3154",
	"ApplyHighPower":           "#3154",
	"ApplyHybridBreath":        "#3154",
	"ApplyIncidentalJob":       "#3154",
	"ApplyInspection":          "#3154",
	"ApplyJobAssets":           "#3154",
	"ApplyJobEncounter":        "#3154",
	"ApplyLateBreathSong":      "#3154",
	"ApplyMachineFamiliar":     "#3154",
	"ApplyMartial":             "#3154",
	"ApplyNamedField":          "#3154",
	"ApplyNPCChoice":           "#3154",
	"ApplyNPCJob402":           "#3154",
	"ApplyNPCJob405":           "#3154",
	"ApplyNPCJob407":           "#3154",
	"ApplyNPCJob97":            "#3154",
	"ApplyNPCJob98":            "#3154",
	"ApplyNPCOrderedReset":     "#3154",
	"ApplyNPCStatus":           "#3154",
	"ApplyProtectiveMagic":     "#3154",
	"ApplyRanged":              "#3154",
	"ApplyRecoilDarkState":     "#3154",
	"ApplyResource":            "#3154",
	"ApplyRitualDance":         "#3154",
	"ApplyRoster":              "#3154",
	"ApplySongDanceDrain":      "#3154",
	"ApplyStatusEntry":         "#3154",
	"ApplyTimeMixedMagic":      "#3154",
	"ApplyTransformation":      "#3154",
	"ApplyTreatmentChance":     "#3154",
	"ApplyTreatmentMischief":   "#3154",
	"ApplyWeaponSeal":          "#3154",
	"ApplyWeaponWeatherStance": "#3154",
}

// TestBattleEffectsNarrate keeps quest-room narration from going silently
// partial (place-log.md#quest-rooms): every exported Apply* method in
// internal/core/battle records narration itself or is listed above, and every
// narration kind has an HTTP rendering case.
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
	var problems []string
	kinds := map[string]bool{}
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
	renderer, err := parser.ParseFile(fset, filepath.Join(root, "internal/api/http/scene_run_narration.go"), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	ast.Inspect(renderer, func(n ast.Node) bool {
		if c, ok := n.(*ast.CaseClause); ok {
			for _, e := range c.List {
				if s, ok := e.(*ast.SelectorExpr); ok {
					rendered[s.Sel.Name] = true
				}
			}
		}
		return true
	})
	for kind := range kinds {
		if !rendered[kind] {
			problems = append(problems, kind+" has no case in internal/api/http/scene_run_narration.go")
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
			if s, ok := c.Fun.(*ast.SelectorExpr); ok && s.Sel.Name == "narrate" {
				found = true
			}
		}
		return !found
	})
	return found
}
