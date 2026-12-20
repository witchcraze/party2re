package architecture_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"unicode"
)

// htmlTagRegex matches common HTML tags (e.g. <b>, <br>, <font>, <span>, <div>, etc.)
var htmlTagRegex = regexp.MustCompile(`(?i)</?(?:b|br|font|span|div|i|u|p|a|table|tr|td|th)\b[^>]*>`)

// TestProhibitHTMLInDomainPackages scans all production Go source files under internal/
// (excluding transport layer internal/api/http and test utilities) and asserts that
// no HTML presentation tags are hardcoded in string literals (.agents/rules/03-architecture.md §5).
func TestProhibitHTMLInDomainPackages(t *testing.T) {
	repoRoot, err := filepath.Abs("../..")
	if err != nil {
		t.Fatalf("failed to determine repository root: %v", err)
	}

	internalDir := filepath.Join(repoRoot, "internal")
	fset := token.NewFileSet()

	var violations []string

	err = filepath.Walk(internalDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}

		cleanPath := filepath.ToSlash(path)

		// Transport layer (HTTP) and test utilities are exempt
		if strings.Contains(cleanPath, "/api/http/") || strings.Contains(cleanPath, "/testutil/") {
			return nil
		}

		node, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil {
			return err
		}

		ast.Inspect(node, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}

			val, err := strconv.Unquote(lit.Value)
			if err != nil {
				val = lit.Value
			}

			if match := htmlTagRegex.FindString(val); match != "" {
				pos := fset.Position(lit.Pos())
				relPath, _ := filepath.Rel(repoRoot, path)
				violations = append(violations, relPath+":"+strconv.Itoa(pos.Line)+": contains prohibited HTML markup: "+match)
			}
			return true
		})

		return nil
	})

	if err != nil {
		t.Fatalf("failed to walk internal directory: %v", err)
	}

	if len(violations) > 0 {
		t.Errorf("found %d presentation leakage violations in domain packages:\n%s",
			len(violations), strings.Join(violations, "\n"))
	}
}

// TestProhibitPresentationFieldsInDomainModels verifies that domain service result structs
// do not declare presentation fields unless annotated as authored or persisted data.
func TestProhibitPresentationFieldsInDomainModels(t *testing.T) {
	repoRoot, err := filepath.Abs("../..")
	if err != nil {
		t.Fatalf("failed to determine repository root: %v", err)
	}
	violations, err := presentationFieldViolations(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	if len(violations) > 0 {
		t.Errorf("found %d prohibited presentation field violations:\n%s", len(violations), strings.Join(violations, "\n"))
	}
}

func presentationFieldViolations(repoRoot string) ([]string, error) {
	internalDir := filepath.Join(repoRoot, "internal")
	fset := token.NewFileSet()

	var violations []string

	err := filepath.Walk(internalDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}

		cleanPath := filepath.ToSlash(path)

		// Transport layer (HTTP), architecture linter, and test utilities are exempt
		if strings.Contains(cleanPath, "/api/http/") ||
			strings.Contains(cleanPath, "/architecture/") ||
			strings.Contains(cleanPath, "/testutil/") {
			return nil
		}

		node, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil {
			return err
		}

		pkgName := node.Name.Name
		typeNames := map[*ast.StructType]string{}

		ast.Inspect(node, func(n ast.Node) bool {
			if ts, ok := n.(*ast.TypeSpec); ok {
				if st, ok := ts.Type.(*ast.StructType); ok {
					typeNames[st] = ts.Name.Name
				}
				return true
			}
			st, ok := n.(*ast.StructType)
			if !ok || st.Fields == nil {
				return true
			}
			typeName := typeNames[st]
			if typeName == "" {
				typeName = "(anonymous)"
			}

			for _, f := range st.Fields.List {
				jsonName := ""
				if f.Tag != nil {
					jsonName = strings.Split(reflect.StructTag(stringLiteral(f.Tag)).Get("json"), ",")[0]
				}
				names := f.Names
				if len(names) == 0 {
					// Embedded fields have no Names; their field name comes from the type.
					embedded := f.Type
					if pointer, ok := embedded.(*ast.StarExpr); ok {
						embedded = pointer.X
					}
					switch generic := embedded.(type) {
					case *ast.IndexExpr:
						embedded = generic.X
					case *ast.IndexListExpr:
						embedded = generic.X
					}
					switch embedded := embedded.(type) {
					case *ast.Ident:
						names = []*ast.Ident{embedded}
					case *ast.SelectorExpr:
						names = []*ast.Ident{embedded.Sel}
					}
				}
				for _, name := range names {
					if name.Name == "NPCMessage" || name.Name == "NPCSpeech" || name.Name == "Dialogue" || name.Name == "Message" || jsonName == "message" {
						if (name.Name == "Message" || jsonName == "message") && presentationDataField(f) {
							continue
						}
						key := pkgName + "." + typeName + "." + name.Name
						pos := fset.Position(name.Pos())
						relPath, _ := filepath.Rel(repoRoot, path)
						violations = append(violations, fmt.Sprintf("%s:%d: prohibited presentation field %s; move formatting to HTTP or annotate authored/persisted data with //lint:ignore presentation <reason>",
							relPath, pos.Line, key))
					}
				}
			}
			return true
		})

		return nil
	})

	if err != nil {
		return nil, err
	}

	return violations, nil
}

func presentationDataField(field *ast.Field) bool {
	for _, group := range []*ast.CommentGroup{field.Doc, field.Comment} {
		if group != nil {
			for _, comment := range group.List {
				if hasPresentationIgnoreComment(comment.Text) {
					return true
				}
			}
		}
	}
	return false
}

const presentationIgnoreDirective = "//lint:ignore presentation "

func hasPresentationIgnoreComment(text string) bool {
	reason, ok := strings.CutPrefix(text, presentationIgnoreDirective)
	return ok && strings.TrimSpace(reason) != ""
}

func hasPresentationIgnore(comments []*ast.CommentGroup, fset *token.FileSet, lines ...int) bool {
	for _, cg := range comments {
		if cg == nil {
			continue
		}
		for _, c := range cg.List {
			if !hasPresentationIgnoreComment(c.Text) {
				continue
			}
			cLine := fset.Position(c.Pos()).Line
			cEnd := fset.Position(c.End()).Line
			for _, line := range lines {
				if (cLine <= line && cEnd >= line) || cEnd == line-1 {
					return true
				}
			}
		}
	}
	return false
}

type presentationLiteralSite struct {
	Kind    string // "error", "comparison", or "cmd"
	File    string // repo-relative slash path
	Literal string // matched Japanese text
}

type presentationLiteralFinding struct {
	site presentationLiteralSite
	line int
}

var issueRefRegex = regexp.MustCompile(`^#[0-9]+$`)

// presentationLiteralAllowlist ratchets pre-existing Japanese literals caught by
// TestProhibitJapaneseLiterals. Entries may only be removed as their linked Issues close.
// Persisted text that intentionally stays should use //lint:ignore presentation <reason>.
var presentationLiteralAllowlist = map[presentationLiteralSite]string{
	// Domain errors
	{Kind: "error", File: "internal/bank/bank.go", Literal: "これ以上お預かりできません"}:                                                      "#4036",
	{Kind: "error", File: "internal/chapel/chapel.go", Literal: "character already has an active blessing: 祈りに大事なのは、数でなく気持ちなのです"}: "#3515",
	{Kind: "error", File: "internal/god/execution_heaven.go", Literal: "%w: Lv99に到達している必要があります"}:                                  "#4056",
	{Kind: "error", File: "internal/god/execution_heaven.go", Literal: "%w: 限界突破中ではありません"}:                                        "#4056",
	{Kind: "error", File: "internal/home/sleep.go", Literal: "%w: お休み中「Zzz...」 目覚めるまで %d分%02d秒"}:                                  "#4055",
	{Kind: "error", File: "internal/job/change.go", Literal: "equipped armor-29 (炎の鎧) is required"}:                               "#4056",
	{Kind: "error", File: "internal/lottery/takarakuji.go", Literal: "今回の宝くじは完売したよー"}:                                             "#4035",
	{Kind: "error", File: "internal/lottery/takarakuji.go", Literal: "おひとりさまおひとつ！"}:                                               "#4035",

	// Domain comparisons, switch cases and map keys
	{Kind: "comparison", File: "internal/chapel/chapel.go", Literal: "お金がほしい"}:       "#4363",
	{Kind: "comparison", File: "internal/chapel/chapel.go", Literal: "強くなりたい"}:       "#4363",
	{Kind: "comparison", File: "internal/chapel/chapel.go", Literal: "モンスターと仲良くしたい"}: "#4363",
	{Kind: "comparison", File: "internal/chapel/chapel.go", Literal: "宝箱がほしい"}:       "#4363",
	{Kind: "comparison", File: "internal/chapel/chapel.go", Literal: "コインがほしい"}:      "#4363",
	{Kind: "comparison", File: "internal/guild/models.go", Literal: "参加申請中"}:         "#4093",
	{Kind: "comparison", File: "internal/guild/models.go", Literal: "ギルマス"}:          "#4093",
	{Kind: "comparison", File: "internal/guild/removal.go", Literal: "ギルマス"}:         "#4093",
}

// TestProhibitJapaneseLiterals fails on Japanese literals in domain errors,
// comparisons/switch cases/map keys outside internal/api/http, and in cmd/party2
// production files (.agents/rules/03-architecture.md §5).
func TestProhibitJapaneseLiterals(t *testing.T) {
	repoRoot, err := filepath.Abs("../..")
	if err != nil {
		t.Fatalf("failed to determine repository root: %v", err)
	}
	violations, err := evaluatePresentationLiterals(repoRoot, presentationLiteralAllowlist)
	if err != nil {
		t.Fatal(err)
	}
	if len(violations) > 0 {
		t.Errorf("found %d prohibited Japanese literal violation(s):\n%s",
			len(violations), strings.Join(violations, "\n"))
	}
}

func evaluatePresentationLiterals(repoRoot string, allowlist map[presentationLiteralSite]string) ([]string, error) {
	var violations []string
	for site, issue := range allowlist {
		if !issueRefRegex.MatchString(issue) {
			violations = append(violations, fmt.Sprintf("invalid allowlist entry (%s %s %q): issue reference %q must match #<number>",
				site.Kind, site.File, site.Literal, issue))
		}
	}

	findings, err := collectJapaneseLiteralFindings(repoRoot)
	if err != nil {
		return nil, err
	}

	used := make(map[presentationLiteralSite]int, len(allowlist))
	for _, f := range findings {
		if _, ok := allowlist[f.site]; ok && used[f.site] == 0 {
			used[f.site]++
			continue
		}
		violations = append(violations, fmt.Sprintf("%s:%d: prohibited Japanese literal in %s (%q); move display text to internal/api/http or annotate persisted text with //lint:ignore presentation <reason>",
			f.site.File, f.line, f.site.Kind, f.site.Literal))
	}

	for site, issue := range allowlist {
		if used[site] == 0 {
			violations = append(violations, fmt.Sprintf("stale allowlist entry (%s %s %q for %s): remove it from presentationLiteralAllowlist",
				site.Kind, site.File, site.Literal, issue))
		}
	}

	sort.Strings(violations)
	return violations, nil
}

func containsKanaOrKanji(s string) bool {
	for _, r := range s {
		if unicode.In(r, unicode.Hiragana, unicode.Katakana, unicode.Han) {
			return true
		}
	}
	return false
}

func collectFileStringBindings(file *ast.File) map[*ast.Object]string {
	bindings := map[*ast.Object]string{}
	for pass := 0; pass < 2; pass++ {
		for _, decl := range file.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || (gd.Tok != token.CONST && gd.Tok != token.VAR) {
				continue
			}
			for _, spec := range gd.Specs {
				vs, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for i, ident := range vs.Names {
					if i >= len(vs.Values) || ident.Obj == nil {
						continue
					}
					if val, ok := evalStringExpr(vs.Values[i], bindings); ok {
						bindings[ident.Obj] = val
					}
				}
			}
		}
	}
	return bindings
}

func evalStringExpr(expr ast.Expr, bindings map[*ast.Object]string) (string, bool) {
	switch e := expr.(type) {
	case *ast.BasicLit:
		if e.Kind == token.STRING {
			if unq, err := strconv.Unquote(e.Value); err == nil {
				return unq, true
			}
			return e.Value, true
		}
	case *ast.ParenExpr:
		return evalStringExpr(e.X, bindings)
	case *ast.BinaryExpr:
		if e.Op == token.ADD {
			x, xOK := evalStringExpr(e.X, bindings)
			y, yOK := evalStringExpr(e.Y, bindings)
			return x + y, xOK && yOK
		}
	case *ast.Ident:
		if bindings != nil && e.Obj != nil {
			val, ok := bindings[e.Obj]
			return val, ok
		}
	}
	return "", false
}

func isErrorConstructorCall(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	return (pkg.Name == "errors" && sel.Sel.Name == "New") || (pkg.Name == "fmt" && sel.Sel.Name == "Errorf")
}

func isDeleteCall(call *ast.CallExpr) bool {
	ident, ok := call.Fun.(*ast.Ident)
	return ok && ident.Name == "delete" && len(call.Args) == 2
}

func collectJapaneseLiteralFindings(repoRoot string) ([]presentationLiteralFinding, error) {
	fset := token.NewFileSet()
	var findings []presentationLiteralFinding

	walkDir := func(sub string, visit func(path, relSlash string, node *ast.File)) error {
		root := filepath.Join(repoRoot, sub)
		if _, err := os.Stat(root); os.IsNotExist(err) {
			return nil
		}
		return filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if info.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			relPath, err := filepath.Rel(repoRoot, path)
			if err != nil {
				return err
			}
			relSlash := filepath.ToSlash(relPath)
			if strings.HasPrefix(relSlash, "internal/api/http/") ||
				strings.HasPrefix(relSlash, "internal/architecture/") ||
				strings.HasPrefix(relSlash, "internal/testutil/") {
				return nil
			}
			node, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
			if err != nil {
				return err
			}
			visit(path, relSlash, node)
			return nil
		})
	}

	err := walkDir("internal", func(_ string, relSlash string, node *ast.File) {
		bindings := collectFileStringBindings(node)
		record := func(kind, literal string, lines ...int) {
			if hasPresentationIgnore(node.Comments, fset, lines...) {
				return
			}
			findings = append(findings, presentationLiteralFinding{
				site: presentationLiteralSite{Kind: kind, File: relSlash, Literal: literal},
				line: lines[0],
			})
		}

		ast.Inspect(node, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.CallExpr:
				callLine := fset.Position(x.Pos()).Line
				if isErrorConstructorCall(x) {
					for _, arg := range x.Args {
						argLine := fset.Position(arg.Pos()).Line
						if text, ok := evalStringExpr(arg, bindings); ok {
							if containsKanaOrKanji(text) {
								record("error", text, argLine, callLine)
							}
						} else {
							ast.Inspect(arg, func(inner ast.Node) bool {
								switch y := inner.(type) {
								case *ast.BasicLit:
									if y.Kind == token.STRING {
										if val, ok := evalStringExpr(y, nil); ok && containsKanaOrKanji(val) {
											record("error", val, fset.Position(y.Pos()).Line, argLine, callLine)
										}
									}
								case *ast.Ident:
									if y.Obj != nil {
										if val, ok := bindings[y.Obj]; ok && containsKanaOrKanji(val) {
											record("error", val, fset.Position(y.Pos()).Line, argLine, callLine)
										}
									}
								}
								return true
							})
						}
					}
				} else if isDeleteCall(x) {
					key := x.Args[1]
					if text, ok := evalStringExpr(key, nil); ok && containsKanaOrKanji(text) {
						record("comparison", text, fset.Position(key.Pos()).Line, callLine)
					}
				}
			case *ast.BinaryExpr:
				if x.Op == token.EQL || x.Op == token.NEQ {
					binLine := fset.Position(x.Pos()).Line
					for _, side := range []ast.Expr{x.X, x.Y} {
						if text, ok := evalStringExpr(side, nil); ok && containsKanaOrKanji(text) {
							record("comparison", text, fset.Position(side.Pos()).Line, binLine)
						}
					}
				}
			case *ast.CaseClause:
				ccLine := fset.Position(x.Pos()).Line
				for _, expr := range x.List {
					exprLine := fset.Position(expr.Pos()).Line
					if text, ok := evalStringExpr(expr, nil); ok {
						if containsKanaOrKanji(text) {
							record("comparison", text, exprLine, ccLine)
						}
						continue
					}
					skip := map[ast.Node]bool{}
					ast.Inspect(expr, func(inner ast.Node) bool {
						if skip[inner] {
							return false
						}
						switch y := inner.(type) {
						case *ast.BinaryExpr:
							if y.Op == token.EQL || y.Op == token.NEQ {
								for _, side := range []ast.Expr{y.X, y.Y} {
									if text, ok := evalStringExpr(side, nil); ok && containsKanaOrKanji(text) {
										skip[side] = true
									}
								}
							}
						case *ast.IndexExpr:
							if text, ok := evalStringExpr(y.Index, nil); ok && containsKanaOrKanji(text) {
								skip[y.Index] = true
							}
						case *ast.KeyValueExpr:
							if text, ok := evalStringExpr(y.Key, nil); ok && containsKanaOrKanji(text) {
								skip[y.Key] = true
							}
						case *ast.CallExpr:
							if isDeleteCall(y) {
								if text, ok := evalStringExpr(y.Args[1], nil); ok && containsKanaOrKanji(text) {
									skip[y.Args[1]] = true
								}
							}
						case *ast.BasicLit:
							if y.Kind == token.STRING {
								if val, ok := evalStringExpr(y, nil); ok && containsKanaOrKanji(val) {
									record("comparison", val, fset.Position(y.Pos()).Line, ccLine)
								}
							}
						}
						return true
					})
				}
			case *ast.KeyValueExpr:
				if text, ok := evalStringExpr(x.Key, nil); ok && containsKanaOrKanji(text) {
					record("comparison", text, fset.Position(x.Key.Pos()).Line, fset.Position(x.Pos()).Line)
				}
			case *ast.IndexExpr:
				if text, ok := evalStringExpr(x.Index, nil); ok && containsKanaOrKanji(text) {
					record("comparison", text, fset.Position(x.Index.Pos()).Line, fset.Position(x.Pos()).Line)
				}
			}
			return true
		})
	})
	if err != nil {
		return nil, err
	}

	err = walkDir("cmd/party2", func(_ string, relSlash string, node *ast.File) {
		ast.Inspect(node, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			val, ok := evalStringExpr(lit, nil)
			if ok && containsKanaOrKanji(val) {
				line := fset.Position(lit.Pos()).Line
				if !hasPresentationIgnore(node.Comments, fset, line) {
					findings = append(findings, presentationLiteralFinding{
						site: presentationLiteralSite{Kind: "cmd", File: relSlash, Literal: val},
						line: line,
					})
				}
			}
			return true
		})
	})
	if err != nil {
		return nil, err
	}

	return findings, nil
}
