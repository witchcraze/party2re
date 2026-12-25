package architecture_test

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Allowed packages that may define or orchestrate raw database transactions.
var allowedTxInfraDirs = map[string]bool{
	"internal/database":     true,
	"internal/economy":      true,
	"internal/architecture": true,
	"internal/testutil":     true,
}

type txRunnerViolation struct {
	file    string
	line    int
	message string
}

func checkFileTxRunnerRules(fset *token.FileSet, node *ast.File, filename string) []txRunnerViolation {
	var violations []txRunnerViolation

	var dbPkgIdent string
	for _, imp := range node.Imports {
		pathVal := strings.Trim(imp.Path.Value, `"`)
		if pathVal == "github.com/witchcraze/party2re/internal/database" {
			if imp.Name != nil {
				dbPkgIdent = imp.Name.Name
			} else {
				dbPkgIdent = "database"
			}
			break
		}
	}

	ast.Inspect(node, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if sel.Sel.Name != "RunInTx" {
			return true
		}

		if ident, ok := sel.X.(*ast.Ident); ok {
			if dbPkgIdent != "" && ident.Name == dbPkgIdent {
				pos := fset.Position(call.Pos())
				violations = append(violations, txRunnerViolation{
					file:    filename,
					line:    pos.Line,
					message: fmt.Sprintf("direct call to %s.RunInTx is prohibited in feature packages; route single-character operations through economy.TransactionRunner, or inject a TransactionProvider conforming to the lock hierarchy for P2P/multi-aggregate operations (.agents/rules/03-architecture.md §10)", ident.Name),
				})
				return true
			}
			if ident.Name == "database" || ident.Name == "db" {
				pos := fset.Position(call.Pos())
				violations = append(violations, txRunnerViolation{
					file:    filename,
					line:    pos.Line,
					message: "direct call to RunInTx on raw database handle is prohibited in feature packages; route single-character operations through economy.TransactionRunner, or inject a TransactionProvider conforming to the lock hierarchy for P2P/multi-aggregate operations (.agents/rules/03-architecture.md §10)",
				})
				return true
			}
		}

		return true
	})

	return violations
}

// TestTxRunnerLint_NoDirectDatabaseRunInTx scans all feature packages in internal/
// to ensure no feature service directly invokes database.RunInTx or raw db transactions,
// enforcing .agents/rules/03-architecture.md §10.
func TestTxRunnerLint_NoDirectDatabaseRunInTx(t *testing.T) {
	repoRoot := "../.."
	internalDir := filepath.Join(repoRoot, "internal")

	fset := token.NewFileSet()
	var allViolations []txRunnerViolation

	err := filepath.Walk(internalDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			rel, _ := filepath.Rel(repoRoot, path)
			rel = filepath.ToSlash(rel)
			if allowedTxInfraDirs[rel] {
				return filepath.SkipDir
			}
			return nil
		}

		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}

		relPath, _ := filepath.Rel(repoRoot, path)
		relPath = filepath.ToSlash(relPath)
		for infra := range allowedTxInfraDirs {
			if strings.HasPrefix(relPath, infra+"/") {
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

		violations := checkFileTxRunnerRules(fset, node, relPath)
		allViolations = append(allViolations, violations...)
		return nil
	})

	if err != nil {
		t.Fatalf("failed to walk internal directory: %v", err)
	}

	if len(allViolations) > 0 {
		var buf bytes.Buffer
		buf.WriteString("Found direct database transaction calls in feature packages:\n")
		for _, v := range allViolations {
			buf.WriteString(fmt.Sprintf("%s:%d: %s\n", filepath.ToSlash(v.file), v.line, v.message))
		}
		buf.WriteString("\nAccording to .agents/rules/03-architecture.md §10:\n" +
			"- Single-character currency/inventory operations MUST route through economy.TransactionRunner (ExecuteTransaction).\n" +
			"- Peer-to-peer (P2P) and multi-aggregate operations MUST inject a TransactionProvider interface conforming to the deterministic lock hierarchy (Rank 0->9).\n" +
			"- Direct coupling via raw database.RunInTx or raw db handles in feature packages is strictly prohibited.\n")
		t.Errorf("%s", buf.String())
	}
}

// TestTxRunnerLint_DetectsDirectDatabaseRunInTxViolation verifies that synthetic code
// directly calling database.RunInTx or aliased database.RunInTx is detected as a violation.
func TestTxRunnerLint_DetectsDirectDatabaseRunInTxViolation(t *testing.T) {
	tests := []struct {
		name        string
		code        string
		expectCount int
	}{
		{
			name: "direct database.RunInTx call",
			code: `package testpkg
import (
	"context"
	"database/sql"
	"github.com/witchcraze/party2re/internal/database"
)
func TestOperation(ctx context.Context, db *sql.DB) error {
	return database.RunInTx(ctx, db, func(txCtx context.Context) error {
		return nil
	})
}`,
			expectCount: 1,
		},
		{
			name: "aliased database.RunInTx call",
			code: `package testpkg
import (
	"context"
	"database/sql"
	partydb "github.com/witchcraze/party2re/internal/database"
)
func TestOperation(ctx context.Context, db *sql.DB) error {
	return partydb.RunInTx(ctx, db, func(txCtx context.Context) error {
		return nil
	})
}`,
			expectCount: 1,
		},
		{
			name: "direct call on identifier named db",
			code: `package testpkg
import "context"
type dbHandle interface {
	RunInTx(ctx context.Context, fn func(context.Context) error) error
}
func TestOperation(ctx context.Context, db dbHandle) error {
	return db.RunInTx(ctx, func(context.Context) error {
		return nil
	})
}`,
			expectCount: 1,
		},
		{
			name: "compliant code without database.RunInTx",
			code: `package testpkg
import "context"
type Service struct{}
func (s *Service) DoSomething(ctx context.Context) error {
	return nil
}`,
			expectCount: 0,
		},
		{
			name: "compliant injected TransactionProvider in multi-aggregate/P2P service",
			code: `package testpkg
import "context"
type TransactionProvider interface {
	RunInTx(ctx context.Context, fn func(ctx context.Context) error) error
}
type Service struct {
	txProvider TransactionProvider
}
func (s *Service) ExecuteP2PTrade(ctx context.Context) error {
	return s.txProvider.RunInTx(ctx, func(txCtx context.Context) error {
		return nil
	})
}`,
			expectCount: 0,
		},
		{
			name: "compliant economy.TransactionRunner in single-character service",
			code: `package testpkg
import (
	"context"
	"github.com/witchcraze/party2re/internal/economy"
)
type Service struct {
	runner economy.TransactionRunner
}
func (s *Service) BuyItem(ctx context.Context, charID string) error {
	_, err := s.runner.ExecuteTransaction(ctx, economy.TransactionRequest{CharacterID: charID}, func(tc *economy.TxContext) error {
		return nil
	})
	return err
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

			violations := checkFileTxRunnerRules(fset, node, "synthetic.go")
			if len(violations) != tt.expectCount {
				t.Errorf("expected %d violation(s), got %d: %+v", tt.expectCount, len(violations), violations)
			}
		})
	}
}

var walletMedalMutationMethods = map[string]bool{
	"DeductMoney":       true,
	"AddMoney":          true,
	"DeductSmallMedals": true,
	"AddSmallMedals":    true,
}

// allowedWalletMutationFiles documents feature files permitted to invoke core
// wallet/medal mutation methods outside a lexically enclosing ExecuteTransaction
// callback per .agents/rules/03-architecture.md §10 (#4087).
var allowedWalletMutationFiles = map[string]string{
	// P2P, shared-aggregate (Rank-0), and multi-aggregate TransactionProvider callers:
	"internal/battle/apply_rewards.go":     "multi-character post-battle settlement fallback",
	"internal/depot/transfer.go":           "P2P gold transfer locking two characters in ascending ID order",
	"internal/fleamarket/transactions.go":  "P2P flea market purchase with Rank-0 listing lock",
	"internal/god/execution_heaven.go":     "multi-aggregate god wish dispatcher",
	"internal/pvp/settlement.go":           "multi-character PvP room bet deduction and refund",
	"internal/store/sales_transactions.go": "P2P store purchase with Rank-0 sale lock",
	"internal/store/service.go":            "BuildStore acquires Rank-0 store name and town capacity locks",
	// Domain helpers invoked exclusively from an ExecuteTransaction callback:
	"internal/depot/remittance.go": "collectRemittances runs inside depot ExecuteTransaction callbacks",
	"internal/home/item_usage.go":  "homeEffects item-023 handler runs inside home ExecuteTransaction callback",
}

func isExecuteTransactionCall(call *ast.CallExpr) bool {
	switch fun := call.Fun.(type) {
	case *ast.Ident:
		return fun.Name == "ExecuteTransaction"
	case *ast.SelectorExpr:
		return fun.Sel.Name == "ExecuteTransaction"
	default:
		return false
	}
}

// checkFileWalletMutationRules flags calls to DeductMoney, AddMoney,
// DeductSmallMedals, and AddSmallMedals outside an ExecuteTransaction callback
// unless filename is explicitly allowlisted. For allowlisted files it returns
// the count of outside-ExecuteTransaction calls so stale allowlist entries are
// detected even when all calls have been migrated inside ExecuteTransaction.
func checkFileWalletMutationRules(fset *token.FileSet, node *ast.File, filename string) (violations []txRunnerViolation, allowlistedOutside int) {
	var rawViolations []txRunnerViolation

	var walk func(n ast.Node, inExecTx bool)
	walk = func(n ast.Node, inExecTx bool) {
		if n == nil {
			return
		}
		if call, ok := n.(*ast.CallExpr); ok {
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok && walletMedalMutationMethods[sel.Sel.Name] && !inExecTx {
				pos := fset.Position(call.Pos())
				rawViolations = append(rawViolations, txRunnerViolation{
					file:    filename,
					line:    pos.Line,
					message: fmt.Sprintf("wallet/medal mutation %s outside economy.TransactionRunner.ExecuteTransaction callback; route single-character wallet/medal writes through ExecuteTransaction (.agents/rules/03-architecture.md §10)", sel.Sel.Name),
				})
			}
			if isExecuteTransactionCall(call) {
				walk(call.Fun, inExecTx)
				for _, arg := range call.Args {
					if fnLit, ok := arg.(*ast.FuncLit); ok {
						walk(fnLit.Body, true)
					} else {
						walk(arg, inExecTx)
					}
				}
				return
			}
		}

		ast.Inspect(n, func(child ast.Node) bool {
			if child == n || child == nil {
				return true
			}
			walk(child, inExecTx)
			return false
		})
	}

	walk(node, false)
	if _, allowed := allowedWalletMutationFiles[filename]; allowed {
		return nil, len(rawViolations)
	}
	return rawViolations, 0
}

// TestTxRunnerLint_WalletMutationsUseTransactionRunner enforces .agents/rules/03-architecture.md §10:
// single-character wallet and medal mutations in feature packages MUST run inside
// economy.TransactionRunner.ExecuteTransaction, except explicitly allowlisted P2P,
// shared-aggregate, multi-aggregate, or ExecuteTransaction-bound helper files.
func TestTxRunnerLint_WalletMutationsUseTransactionRunner(t *testing.T) {
	repoRoot := "../.."
	internalDir := filepath.Join(repoRoot, "internal")

	excludedDirs := map[string]bool{
		"internal/core/character": true,
		"internal/economy":        true,
		"internal/database":       true,
		"internal/architecture":   true,
		"internal/testutil":       true,
	}

	fset := token.NewFileSet()
	var allViolations []txRunnerViolation
	seenAllowlisted := make(map[string]int, len(allowedWalletMutationFiles))

	err := filepath.Walk(internalDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			rel, _ := filepath.Rel(repoRoot, path)
			rel = filepath.ToSlash(rel)
			if excludedDirs[rel] {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}

		relPath, _ := filepath.Rel(repoRoot, path)
		relPath = filepath.ToSlash(relPath)

		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		node, err := parser.ParseFile(fset, path, src, parser.ParseComments)
		if err != nil {
			return err
		}

		violations, count := checkFileWalletMutationRules(fset, node, relPath)
		allViolations = append(allViolations, violations...)
		if _, ok := allowedWalletMutationFiles[relPath]; ok {
			seenAllowlisted[relPath] = count
		}
		return nil
	})
	if err != nil {
		t.Fatalf("failed to walk internal directory: %v", err)
	}

	if len(allViolations) > 0 {
		var buf bytes.Buffer
		buf.WriteString("Found wallet/medal mutations outside economy.TransactionRunner.ExecuteTransaction:\n")
		for _, v := range allViolations {
			buf.WriteString(fmt.Sprintf("%s:%d: %s\n", filepath.ToSlash(v.file), v.line, v.message))
		}
		t.Errorf("%s", buf.String())
	}

	for file := range allowedWalletMutationFiles {
		if seenAllowlisted[file] == 0 {
			t.Errorf("allowlisted file %q has no wallet/medal mutation calls outside ExecuteTransaction; remove stale allowlist entry", file)
		}
	}
}

func TestTxRunnerLint_DetectsWalletMutationOutsideExecuteTransaction(t *testing.T) {
	tests := []struct {
		name                     string
		filename                 string
		code                     string
		expectCount              int
		expectAllowlistedOutside int
	}{
		{
			name:     "DeductMoney inside RunInTx violates rule",
			filename: "internal/example/service.go",
			code: `package example
import "context"
func (s *Service) Buy(ctx context.Context) error {
	return s.txProvider.RunInTx(ctx, func(txCtx context.Context) error {
		return char.DeductMoney(100)
	})
}`,
			expectCount: 1,
		},
		{
			name:     "AddMoney and medal methods outside ExecuteTransaction violate rule",
			filename: "internal/example/service.go",
			code: `package example
func (s *Service) Mutate() {
	_ = char.AddMoney(10)
	_ = char.DeductSmallMedals(1)
	_ = char.AddSmallMedals(2)
}`,
			expectCount: 3,
		},
		{
			name:     "wallet and medal mutations inside ExecuteTransaction callback pass",
			filename: "internal/example/service.go",
			code: `package example
import "context"
func (s *Service) Buy(ctx context.Context) error {
	_, err := s.txRunner.ExecuteTransaction(ctx, req, func(tc *TxContext) error {
		_ = tc.Character.DeductMoney(100)
		_ = tc.Character.AddMoney(50)
		_ = tc.Character.DeductSmallMedals(1)
		_ = tc.Character.AddSmallMedals(2)
		return nil
	})
	return err
}`,
			expectCount: 0,
		},
		{
			name:     "mutation after ExecuteTransaction callback still flagged",
			filename: "internal/example/service.go",
			code: `package example
import "context"
func (s *Service) Buy(ctx context.Context) error {
	_, _ = s.txRunner.ExecuteTransaction(ctx, req, func(tc *TxContext) error {
		return tc.Character.DeductMoney(100)
	})
	return char.AddMoney(50)
}`,
			expectCount: 1,
		},
		{
			name:     "explicitly allowlisted P2P file passes and counts outside call",
			filename: "internal/fleamarket/transactions.go",
			code: `package fleamarket
func (s *Service) Purchase() error {
	return buyer.DeductMoney(100)
}`,
			expectCount:              0,
			expectAllowlistedOutside: 1,
		},
		{
			name:     "allowlisted file migrated inside ExecuteTransaction reports zero outside calls (stale)",
			filename: "internal/fleamarket/transactions.go",
			code: `package fleamarket
import "context"
func (s *Service) Purchase(ctx context.Context) error {
	_, err := s.txRunner.ExecuteTransaction(ctx, req, func(tc *TxContext) error {
		return tc.Character.DeductMoney(100)
	})
	return err
}`,
			expectCount:              0,
			expectAllowlistedOutside: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fset := token.NewFileSet()
			node, err := parser.ParseFile(fset, tt.filename, tt.code, 0)
			if err != nil {
				t.Fatalf("failed to parse synthetic code: %v", err)
			}
			violations, allowlistedOutside := checkFileWalletMutationRules(fset, node, tt.filename)
			if len(violations) != tt.expectCount {
				t.Errorf("expected %d violation(s), got %d: %+v", tt.expectCount, len(violations), violations)
			}
			if allowlistedOutside != tt.expectAllowlistedOutside {
				t.Errorf("expected allowlistedOutside=%d, got %d", tt.expectAllowlistedOutside, allowlistedOutside)
			}
		})
	}
}
