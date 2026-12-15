package core_test

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type coreViolation struct {
	file    string
	line    int
	field   string
	message string
}

// Whitelisted packages/directories where direct Core field mutations or entity mappings are permitted.
var (
	allowedProgressionPaths = map[string]bool{
		"internal/core/progression": true,
		"internal/core/character":   true,
		"internal/core/battle":      true, // battle outcome reward definitions
		"internal/database":         true, // database SQL mappers & row scanning
	}

	allowedCurrencyPaths = map[string]bool{
		"internal/core/character": true,
		"internal/core/battle":    true, // battle outcome reward definitions
		"internal/database":       true, // database SQL mappers & row scanning
	}

	allowedJobPaths = map[string]bool{
		"internal/core/job": true,
		"internal/database": true, // database SQL mappers & row scanning
	}

	allowedInventoryPaths = map[string]bool{
		"internal/core/inventory": true,
		"internal/depot":          true, // depot storage items (Depot.Items)
		"internal/gemstore":       true, // gem box storage items (GemBox.Items)
		"internal/customskill":    true, // custom skill gem box items (GemBox.Items)
		"internal/database":       true, // database SQL mappers & row scanning
	}

	allowedEquipmentPaths = map[string]bool{
		"internal/core/equipment": true,
		"internal/database":       true, // database SQL mappers & row scanning
	}
)

func isPathAllowed(relPath string, allowedMap map[string]bool) bool {
	normalized := filepath.ToSlash(relPath)
	for allowed := range allowedMap {
		if normalized == allowed || strings.HasPrefix(normalized, allowed+"/") {
			return true
		}
	}
	return false
}

func checkFileCoreRules(fset *token.FileSet, node *ast.File, filename string) []coreViolation {
	var violations []coreViolation

	isAllowedProgression := isPathAllowed(filename, allowedProgressionPaths)
	isAllowedCurrency := isPathAllowed(filename, allowedCurrencyPaths)
	isAllowedJob := isPathAllowed(filename, allowedJobPaths)
	isAllowedInventory := isPathAllowed(filename, allowedInventoryPaths)
	isAllowedEquipment := isPathAllowed(filename, allowedEquipmentPaths)

	checkInventoryItemFieldWrite := func(expr ast.Expr) {
		if isAllowedInventory {
			return
		}
		field, ok := ast.Unparen(expr).(*ast.SelectorExpr)
		if !ok {
			return
		}
		row, ok := ast.Unparen(field.X).(*ast.IndexExpr)
		if !ok {
			return
		}
		items, ok := ast.Unparen(row.X).(*ast.SelectorExpr)
		if !ok || items.Sel.Name != "Items" {
			return
		}
		violations = append(violations, coreViolation{
			file:    filename,
			line:    fset.Position(expr.Pos()).Line,
			field:   "Items",
			message: "direct field mutation of Inventory.Items is prohibited; use Inventory.Add or Consume instead",
		})
	}

	ast.Inspect(node, func(n ast.Node) bool {
		switch stmt := n.(type) {
		case *ast.IncDecStmt:
			checkInventoryItemFieldWrite(stmt.X)
			if sel, ok := stmt.X.(*ast.SelectorExpr); ok {
				fieldName := sel.Sel.Name
				pos := fset.Position(stmt.Pos())

				// Progression (Experience, Level, SP)
				if (fieldName == "Experience" || fieldName == "Level" || fieldName == "SP") && !isAllowedProgression {
					violations = append(violations, coreViolation{
						file:    filename,
						line:    pos.Line,
						field:   fieldName,
						message: "direct mutation of character progression field '" + fieldName + "' is prohibited; use progression.ApplyExperienceWithJobFull instead",
					})
				}

				// Currency (Money, SmallMedals)
				if fieldName == "Money" && !isAllowedCurrency {
					violations = append(violations, coreViolation{
						file:    filename,
						line:    pos.Line,
						field:   fieldName,
						message: "direct mutation of character currency field 'Money' is prohibited; use char.AddMoney or char.DeductMoney instead",
					})
				}
				if fieldName == "SmallMedals" && !isAllowedCurrency {
					violations = append(violations, coreViolation{
						file:    filename,
						line:    pos.Line,
						field:   fieldName,
						message: "direct mutation of character medal field 'SmallMedals' is prohibited; use char.AddSmallMedals or char.DeductSmallMedals instead",
					})
				}
				if fieldName == "Crystal" && !isAllowedCurrency {
					violations = append(violations, coreViolation{
						file:    filename,
						line:    pos.Line,
						field:   fieldName,
						message: "direct mutation of character crystal field 'Crystal' is prohibited; use char.AddCrystal or char.DeductCrystal instead",
					})
				}

				// Job (CurrentJobID, MasteredJobs)
				if (fieldName == "CurrentJobID" || fieldName == "MasteredJobs") && !isAllowedJob {
					violations = append(violations, coreViolation{
						file:    filename,
						line:    pos.Line,
						field:   fieldName,
						message: "direct mutation of job state field '" + fieldName + "' is prohibited; use CharacterJob.ChangeTo or CharacterJob.Master instead",
					})
				}
			}

		case *ast.AssignStmt:
			for _, lhs := range stmt.Lhs {
				checkInventoryItemFieldWrite(lhs)
				// 1. Direct selector assignment (e.g. c.Experience = ..., c.Money += ..., inv.Items = ...)
				if sel, ok := lhs.(*ast.SelectorExpr); ok {
					fieldName := sel.Sel.Name
					pos := fset.Position(stmt.Pos())

					// Progression
					if (fieldName == "Experience" || fieldName == "Level" || fieldName == "SP") && !isAllowedProgression {
						violations = append(violations, coreViolation{
							file:    filename,
							line:    pos.Line,
							field:   fieldName,
							message: "direct mutation of character progression field '" + fieldName + "' is prohibited; use progression.ApplyExperienceWithJobFull instead",
						})
					}

					// Currency
					if fieldName == "Money" && !isAllowedCurrency {
						violations = append(violations, coreViolation{
							file:    filename,
							line:    pos.Line,
							field:   fieldName,
							message: "direct mutation of character currency field 'Money' is prohibited; use char.AddMoney or char.DeductMoney instead",
						})
					}
					if fieldName == "SmallMedals" && !isAllowedCurrency {
						violations = append(violations, coreViolation{
							file:    filename,
							line:    pos.Line,
							field:   fieldName,
							message: "direct mutation of character medal field 'SmallMedals' is prohibited; use char.AddSmallMedals or char.DeductSmallMedals instead",
						})
					}
					if fieldName == "Crystal" && !isAllowedCurrency {
						violations = append(violations, coreViolation{
							file:    filename,
							line:    pos.Line,
							field:   fieldName,
							message: "direct mutation of character crystal field 'Crystal' is prohibited; use char.AddCrystal or char.DeductCrystal instead",
						})
					}

					// Job
					if (fieldName == "CurrentJobID" || fieldName == "MasteredJobs") && !isAllowedJob {
						violations = append(violations, coreViolation{
							file:    filename,
							line:    pos.Line,
							field:   fieldName,
							message: "direct mutation of job state field '" + fieldName + "' is prohibited; use CharacterJob.ChangeTo or CharacterJob.Master instead",
						})
					}

					// Inventory Items assignment
					if fieldName == "Items" && !isAllowedInventory {
						violations = append(violations, coreViolation{
							file:    filename,
							line:    pos.Line,
							field:   fieldName,
							message: "direct mutation or slicing of Inventory.Items is prohibited; use Inventory.Add or Consume instead",
						})
					}

					// Equipment Slots assignment
					if fieldName == "Slots" && !isAllowedEquipment {
						violations = append(violations, coreViolation{
							file:    filename,
							line:    pos.Line,
							field:   fieldName,
							message: "direct mutation of Equipment.Slots is prohibited; use Equipment.Equip or Unequip instead",
						})
					}
				}

				// 2. Index expression assignment (e.g. inv.Items[i] = ..., equip.Slots[slot] = ...)
				if indexExpr, ok := lhs.(*ast.IndexExpr); ok {
					if innerSel, ok := indexExpr.X.(*ast.SelectorExpr); ok {
						fieldName := innerSel.Sel.Name
						pos := fset.Position(stmt.Pos())

						if fieldName == "Items" && !isAllowedInventory {
							violations = append(violations, coreViolation{
								file:    filename,
								line:    pos.Line,
								field:   fieldName,
								message: "direct indexed mutation of Inventory.Items is prohibited; use Inventory.Add or Consume instead",
							})
						}

						if fieldName == "Slots" && !isAllowedEquipment {
							violations = append(violations, coreViolation{
								file:    filename,
								line:    pos.Line,
								field:   fieldName,
								message: "direct indexed mutation of Equipment.Slots is prohibited; use Equipment.Equip or Unequip instead",
							})
						}
					}
				}
			}

		case *ast.CompositeLit:
			// Check for Participant composite literals: Participant{ ID: c.Name, ... }
			isParticipant := false
			if sel, ok := stmt.Type.(*ast.SelectorExpr); ok {
				if sel.Sel.Name == "Participant" {
					isParticipant = true
				}
			} else if ident, ok := stmt.Type.(*ast.Ident); ok {
				if ident.Name == "Participant" {
					isParticipant = true
				}
			}
			if isParticipant {
				for _, elt := range stmt.Elts {
					if kve, ok := elt.(*ast.KeyValueExpr); ok {
						if keyIdent, ok := kve.Key.(*ast.Ident); ok && keyIdent.Name == "ID" {
							if valSel, ok := kve.Value.(*ast.SelectorExpr); ok {
								if valSel.Sel.Name == "Name" {
									pos := fset.Position(kve.Pos())
									violations = append(violations, coreViolation{
										file:    filename,
										line:    pos.Line,
										field:   "Participant.ID",
										message: "passing .Name as Participant.ID is prohibited; use entity unique ID (e.g. .ID) instead",
									})
								}
							}
						}
					}
				}
			}

		case *ast.CallExpr:
			// Check calls to NewParticipant, MustNewParticipant, NewParticipantBuilder
			fnName := ""
			if sel, ok := stmt.Fun.(*ast.SelectorExpr); ok {
				fnName = sel.Sel.Name
			} else if ident, ok := stmt.Fun.(*ast.Ident); ok {
				fnName = ident.Name
			}
			if fnName == "delete" && len(stmt.Args) > 0 && !isAllowedEquipment {
				if sel, ok := stmt.Args[0].(*ast.SelectorExpr); ok && sel.Sel.Name == "Slots" {
					violations = append(violations, coreViolation{
						file:    filename,
						line:    fset.Position(stmt.Pos()).Line,
						field:   "Slots",
						message: "direct deletion from Equipment.Slots is prohibited; use Equipment.Equip or Unequip instead",
					})
				}
			}
			if fnName == "NewParticipant" || fnName == "MustNewParticipant" || fnName == "NewParticipantBuilder" {
				if len(stmt.Args) > 0 {
					if valSel, ok := stmt.Args[0].(*ast.SelectorExpr); ok {
						if valSel.Sel.Name == "Name" {
							pos := fset.Position(stmt.Pos())
							violations = append(violations, coreViolation{
								file:    filename,
								line:    pos.Line,
								field:   "Participant.ID",
								message: "passing .Name as Participant ID argument is prohibited; use entity unique ID (e.g. .ID) instead",
							})
						}
					}
				}
			}
		}
		return true
	})

	return violations
}

var coreTargetKeywords = [][]byte{
	[]byte("Experience"),
	[]byte("Level"),
	[]byte("SP"),
	[]byte("Money"),
	[]byte("SmallMedals"),
	[]byte("Crystal"),
	[]byte("CurrentJobID"),
	[]byte("MasteredJobs"),
	[]byte("Items"),
	[]byte("Slots"),
	[]byte("Participant"),
}

func containsAnyCoreKeyword(src []byte) bool {
	for _, kw := range coreTargetKeywords {
		if bytes.Contains(src, kw) {
			return true
		}
	}
	return false
}

// TestCoreDomainInvariantsAST scans all production Go source files under internal/
// to mechanically verify that critical Core domain invariants (Progression, Currency,
// Job state, Inventory, Equipment, Battle Participant Identity) are never violated.
func TestCoreDomainInvariantsAST(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("failed to get working directory: %v", err)
	}
	repoRoot := filepath.Clean(filepath.Join(wd, "..", ".."))
	internalDir := filepath.Join(repoRoot, "internal")

	fset := token.NewFileSet()
	checkedFiles := 0
	parsedFiles := 0
	start := time.Now()

	err = filepath.WalkDir(internalDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if d.IsDir() {
			return nil
		}

		if !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}

		relPath, err := filepath.Rel(repoRoot, path)
		if err != nil {
			relPath = path
		}
		relPath = filepath.ToSlash(relPath)

		checkedFiles++

		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("failed to read %s: %v", path, err)
		}

		// Fast path: skip files that do not contain any candidate domain invariant keywords
		if !containsAnyCoreKeyword(src) {
			return nil
		}

		parsedFiles++
		node, err := parser.ParseFile(fset, path, src, parser.AllErrors)
		if err != nil {
			t.Fatalf("failed to parse %s: %v", path, err)
		}

		violations := checkFileCoreRules(fset, node, relPath)
		for _, v := range violations {
			t.Errorf("[%s:%d] %s", v.file, v.line, v.message)
		}

		return nil
	})

	if err != nil {
		t.Fatalf("failed to walk internal directory: %v", err)
	}

	if checkedFiles == 0 {
		t.Fatalf("no production Go files were checked under %s", internalDir)
	}

	t.Logf("Successfully verified Core domain invariant encapsulation across %d production files (%d parsed) in %s", checkedFiles, parsedFiles, time.Since(start))
}

func TestCoreDomainInvariantsAST_SPPrefilter(t *testing.T) {
	const featurePath = "internal/feature/service.go"
	src := []byte(`package feature
func mutate(char *Character) { char.SP++ }
`)
	if !containsAnyCoreKeyword(src) {
		t.Fatal("prefilter skipped a file whose only mutation is SP")
	}

	fset := token.NewFileSet()
	node, err := parser.ParseFile(fset, featurePath, src, parser.AllErrors)
	if err != nil {
		t.Fatal(err)
	}
	if violations := checkFileCoreRules(fset, node, featurePath); len(violations) != 1 || violations[0].field != "SP" {
		t.Fatalf("expected one SP violation, got %+v", violations)
	}
	if violations := checkFileCoreRules(fset, node, "internal/core/progression/progression.go"); len(violations) != 0 {
		t.Fatalf("expected progression exemption, got %+v", violations)
	}
}

// TestCoreDomainInvariantsAST_Detection verifies that the linter correctly
// catches violations on synthetic AST snippets across all invariant categories.
func TestCoreDomainInvariantsAST_Detection(t *testing.T) {
	fset := token.NewFileSet()

	testCases := []struct {
		name        string
		path        string
		code        string
		expectError bool
		field       string
		errSnippet  string
	}{
		// 1. Progression
		{
			name: "Valid Progression: ApplyExperienceWithJobFull",
			path: "internal/feature/service.go",
			code: `package feature
import "github.com/witchcraze/party2re/internal/core/progression"
func Reward(c *Character, exp int) error {
	_, err := progression.ApplyExperienceWithJobFull(c, exp, def, rng, opts)
	return err
}`,
			expectError: false,
		},
		{
			name: "Violation: Experience direct increment",
			path: "internal/feature/service.go",
			code: `package feature
func Reward(c *Character, exp int) {
	c.Experience += exp
}`,
			expectError: true,
			field:       "Experience",
			errSnippet:  "use progression.ApplyExperienceWithJobFull",
		},
		{
			name: "Violation: Experience direct assignment",
			path: "internal/feature/service.go",
			code: `package feature
func SetExp(c *Character) {
	c.Experience = 1000
}`,
			expectError: true,
			field:       "Experience",
			errSnippet:  "use progression.ApplyExperienceWithJobFull",
		},
		{
			name: "Violation: Level direct increment",
			path: "internal/feature/service.go",
			code: `package feature
func LevelUp(c *Character) {
	c.Level++
}`,
			expectError: true,
			field:       "Level",
			errSnippet:  "use progression.ApplyExperienceWithJobFull",
		},
		{
			name: "Violation: Level direct assignment",
			path: "internal/feature/service.go",
			code: `package feature
func SetLevel(c *Character) {
	c.Level = 99
}`,
			expectError: true,
			field:       "Level",
			errSnippet:  "use progression.ApplyExperienceWithJobFull",
		},

		// 2. Currency (Money & SmallMedals)
		{
			name: "Valid Currency: AddMoney and DeductMoney",
			path: "internal/feature/service.go",
			code: `package feature
func Pay(c *Character, amount int) error {
	if err := c.DeductMoney(amount); err != nil {
		return err
	}
	return c.AddMoney(amount)
}`,
			expectError: false,
		},
		{
			name: "Violation: Money direct deduction",
			path: "internal/feature/service.go",
			code: `package feature
func Pay(c *Character, amount int) {
	c.Money -= amount
}`,
			expectError: true,
			field:       "Money",
			errSnippet:  "use char.AddMoney or char.DeductMoney",
		},
		{
			name: "Violation: Money direct assignment",
			path: "internal/feature/service.go",
			code: `package feature
func ResetMoney(c *Character) {
	c.Money = 0
}`,
			expectError: true,
			field:       "Money",
			errSnippet:  "use char.AddMoney or char.DeductMoney",
		},
		{
			name: "Violation: SmallMedals direct increment",
			path: "internal/feature/service.go",
			code: `package feature
func AwardMedals(c *Character, medals int) {
	c.SmallMedals += medals
}`,
			expectError: true,
			field:       "SmallMedals",
			errSnippet:  "use char.AddSmallMedals or char.DeductSmallMedals",
		},
		{
			name: "Valid Currency: AddCrystal and DeductCrystal",
			path: "internal/feature/service.go",
			code: `package feature
func ChargeCrystal(c *Character, amount int) error {
	if err := c.DeductCrystal(amount); err != nil {
		return err
	}
	return c.AddCrystal(amount)
}`,
			expectError: false,
		},
		{
			name: "Violation: Crystal direct increment",
			path: "internal/feature/service.go",
			code: `package feature
func AwardCrystal(c *Character, amount int) {
	c.Crystal += amount
}`,
			expectError: true,
			field:       "Crystal",
			errSnippet:  "use char.AddCrystal or char.DeductCrystal",
		},
		{
			name: "Violation: Crystal direct deduction",
			path: "internal/feature/service.go",
			code: `package feature
func PayCrystal(c *Character, amount int) {
	c.Crystal -= amount
}`,
			expectError: true,
			field:       "Crystal",
			errSnippet:  "use char.AddCrystal or char.DeductCrystal",
		},
		{
			name: "Violation: Crystal direct assignment",
			path: "internal/feature/service.go",
			code: `package feature
func ResetCrystal(c *Character) {
	c.Crystal = 0
}`,
			expectError: true,
			field:       "Crystal",
			errSnippet:  "use char.AddCrystal or char.DeductCrystal",
		},

		// 3. Job State
		{
			name: "Valid Job: ChangeTo and Master",
			path: "internal/feature/service.go",
			code: `package feature
func Change(cj *CharacterJob, def Definition) error {
	cj.Master("starter")
	return cj.ChangeTo(def, 10, "male")
}`,
			expectError: false,
		},
		{
			name: "Violation: CurrentJobID direct assignment",
			path: "internal/feature/service.go",
			code: `package feature
func HackJob(cj *CharacterJob) {
	cj.CurrentJobID = "paladin"
}`,
			expectError: true,
			field:       "CurrentJobID",
			errSnippet:  "use CharacterJob.ChangeTo",
		},

		// 4. Inventory Items
		{
			name: "Valid Inventory: Add and Consume",
			path: "internal/feature/service.go",
			code: `package feature
func Manage(inv *Inventory, inst Instance) error {
	_ = inv.Add(inst)
	_ = inv.Items[0].Quantity
	return inv.Consume(inst.ID, 1)
}`,
			expectError: false,
		},
		{
			name: "Violation: Inventory.Items append",
			path: "internal/feature/service.go",
			code: `package feature
func Bypass(inv *Inventory, inst Instance) {
	inv.Items = append(inv.Items, inst)
}`,
			expectError: true,
			field:       "Items",
			errSnippet:  "use Inventory.Add or Consume",
		},
		{
			name: "Violation: Inventory.Items indexed mutation",
			path: "internal/feature/service.go",
			code: `package feature
func ModifyItem(inv *Inventory, inst Instance) {
	inv.Items[0] = inst
}`,
			expectError: true,
			field:       "Items",
			errSnippet:  "use Inventory.Add or Consume",
		},
		{
			name:        "Violation: Inventory.Items quantity assignment",
			path:        "internal/feature/service.go",
			code:        `package feature; func ModifyItem(inv *Inventory) { inv.Items[0].Quantity = 2 }`,
			expectError: true,
			field:       "Items",
			errSnippet:  "use Inventory.Add or Consume",
		},
		{
			name:        "Violation: Inventory.Items definition assignment",
			path:        "internal/feature/service.go",
			code:        `package feature; func ModifyItem(inv *Inventory) { inv.Items[0].DefinitionID = "item-001" }`,
			expectError: true,
			field:       "Items",
			errSnippet:  "use Inventory.Add or Consume",
		},
		{
			name:        "Violation: Inventory.Items compound assignment",
			path:        "internal/feature/service.go",
			code:        `package feature; func ModifyItem(inv *Inventory) { ((inv.Items)[0]).Quantity += 2 }`,
			expectError: true,
			field:       "Items",
			errSnippet:  "use Inventory.Add or Consume",
		},
		{
			name:        "Violation: Inventory.Items increment",
			path:        "internal/feature/service.go",
			code:        `package feature; func ModifyItem(inv *Inventory) { inv.Items[0].Quantity++ }`,
			expectError: true,
			field:       "Items",
			errSnippet:  "use Inventory.Add or Consume",
		},
		{
			name:        "Violation: Inventory.Items decrement",
			path:        "internal/feature/service.go",
			code:        `package feature; func ModifyItem(inv *Inventory) { inv.Items[0].Quantity-- }`,
			expectError: true,
			field:       "Items",
			errSnippet:  "use Inventory.Add or Consume",
		},
		{
			name: "Valid Depot: Indexed quantity mutation",
			path: "internal/depot/depot.go",
			code: `package depot; func Stack(d *Depot) { d.Items[0].Quantity += 2; d.Items[0].Quantity-- }`,
		},
		{
			name: "Valid Depot descendant: Indexed quantity mutation",
			path: "internal/depot/storage/stack.go",
			code: `package storage; func Stack(d *Depot) { d.Items[0].Quantity++ }`,
		},
		{
			name:        "Violation: Depot prefix does not exempt a sibling",
			path:        "internal/depottools/service.go",
			code:        `package depottools; func ModifyItem(inv *Inventory) { inv.Items[0].Quantity++ }`,
			expectError: true,
			field:       "Items",
			errSnippet:  "use Inventory.Add or Consume",
		},

		// 5. Equipment Slots
		{
			name: "Valid Equipment: Equip and Unequip",
			path: "internal/feature/service.go",
			code: `package feature
func EquipItem(eq *Equipment, owned Ownership, def Definition, instID string) error {
	_, err := eq.Equip(owned, def, instID)
	return err
}`,
			expectError: false,
		},
		{
			name: "Violation: Equipment.Slots direct indexed mutation",
			path: "internal/feature/service.go",
			code: `package feature
func ForceEquip(eq *Equipment, slot Slot, instID string) {
	eq.Slots[slot] = instID
}`,
			expectError: true,
			field:       "Slots",
			errSnippet:  "use Equipment.Equip or Unequip",
		},

		{
			name: "Violation: Equipment.Slots direct deletion",
			path: "internal/feature/service.go",
			code: `package feature
func ForceUnequip(eq *Equipment, slot Slot) {
	delete(eq.Slots, slot)
}`,
			expectError: true,
			field:       "Slots",
			errSnippet:  "use Equipment.Equip or Unequip",
		},

		// 6. Battle Participant Identity
		{
			name: "Valid Participant: NewParticipant with ID",
			path: "internal/feature/service.go",
			code: `package feature
func BuildAlly(char Character) (Participant, error) {
	return NewParticipant(char.ID, 50, 10, 5)
}`,
			expectError: false,
		},
		{
			name: "Violation: Participant composite lit assigning .Name to ID",
			path: "internal/feature/service.go",
			code: `package feature
func BuildAlly(c Character) Participant {
	return Participant{
		ID: c.Name,
		HP: 50,
	}
}`,
			expectError: true,
			field:       "Participant.ID",
			errSnippet:  "passing .Name as Participant.ID is prohibited",
		},
		{
			name: "Violation: NewParticipant call passing .Name as ID",
			path: "internal/feature/service.go",
			code: `package feature
func BuildAlly(char Character) (Participant, error) {
	return NewParticipant(char.Name, 50, 10, 5)
}`,
			expectError: true,
			field:       "Participant.ID",
			errSnippet:  "passing .Name as Participant ID argument is prohibited",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			node, err := parser.ParseFile(fset, tc.path, tc.code, parser.AllErrors)
			if err != nil {
				t.Fatalf("failed to parse test code: %v", err)
			}

			violations := checkFileCoreRules(fset, node, tc.path)
			if tc.expectError {
				if len(violations) == 0 {
					t.Fatalf("expected violation for field %q, got none", tc.field)
				}
				matched := false
				for _, v := range violations {
					if v.field == tc.field && strings.Contains(v.message, tc.errSnippet) {
						matched = true
						break
					}
				}
				if !matched {
					t.Fatalf("expected violation containing %q for field %q, got: %+v", tc.errSnippet, tc.field, violations)
				}
			} else {
				if len(violations) > 0 {
					t.Fatalf("expected 0 violations, got: %+v", violations)
				}
			}
		})
	}
}

func BenchmarkCoreDomainInvariantLinter(b *testing.B) {
	wd, err := os.Getwd()
	if err != nil {
		b.Fatalf("failed to get working directory: %v", err)
	}
	repoRoot := filepath.Clean(filepath.Join(wd, "..", ".."))
	internalDir := filepath.Join(repoRoot, "internal")

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		fset := token.NewFileSet()
		_ = filepath.WalkDir(internalDir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}

			src, err := os.ReadFile(path)
			if err != nil || !containsAnyCoreKeyword(src) {
				return nil
			}

			node, parseErr := parser.ParseFile(fset, path, src, 0)
			if parseErr != nil {
				return nil
			}

			relPath, _ := filepath.Rel(repoRoot, path)
			_ = checkFileCoreRules(fset, node, relPath)
			return nil
		})
	}
}
