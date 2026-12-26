package http

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode"
)

// Codes whose message is not a constant, with where its text comes from.
var computedMessages = map[string]string{
	"ACTION_SLEEPING":            "sleepingStatusMessage formats remaining sleep duration",
	"CONTEST_REFUSED":            "contestRefusal formats photo and contest validation refusals",
	"GUILD_INVALID_INPUT":        "guildInputMessage maps validation errors",
	"HELPER_CONDITION_UNMET":     "formats required quest target and count",
	"HELPER_GUILD_REQUIRED":      "formats guild-only quest title",
	"MAINTENANCE_MODE":           "operator-set maintenance message",
	"NEWS_INVALID_INPUT":         "newsInputMessage maps news validation errors",
	"RUN_JOB_RECALL_UNAVAILABLE": "formats actor name and recorded job history",
	"HOME_ITEM_CANNOT_USE":       "itemRefusalMessage formats item usage refusal with item name",
}

// Codes only returned by administrator routes, which the browser client never calls.
var adminOnlyCodes = map[string]bool{
	"ADMIN_AUTH_INVALID":           true,
	"ADMIN_AUTH_REQUIRED":          true,
	"ADMIN_DISABLED":               true,
	"CHARACTER_ACTIVITY_REMAINING": true,
	"CONTEST_NOT_READY_TO_SETTLE":  true,
	"CONTEST_ROUND_NOT_FOUND":      true,
	"GUILD_INVALID_DECAY_FACTOR":   true,
	"INVALID_CHARACTER_ID":         true,
	"MAINTENANCE_INVALID_MESSAGE":  true,
	"NEWS_INVALID_INPUT":           true,
}

func TestGatewayErrorDictionaries(t *testing.T) {
	ja, en := loadLocale(t, "ja.json"), loadLocale(t, "en.json")

	fset := token.NewFileSet()
	var files []*ast.File
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, file)
	}
	errs, problems := gatewayErrors(files)
	for _, pos := range problems {
		t.Errorf("%s: give the Gateway code or message as a constant, forward it, or list it in computedMessages", fset.Position(pos))
	}

	usedComputed, usedAdmin, codes := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, e := range errs {
		if !isUpperSnakeCase(e.code) {
			t.Errorf("%s: error code %q must be UPPER_SNAKE_CASE", fset.Position(e.pos), e.code)
		}
		if adminOnlyCodes[e.code] {
			usedAdmin[e.code] = true
		} else {
			codes[e.code] = true
		}
		if e.message == "" {
			usedComputed[e.code] = true
			continue
		}
		if nonEnglish(e.message) {
			t.Errorf("%s: %s message must be plain English (#4104)", fset.Position(e.pos), e.code)
		}
	}
	for code := range adminOnlyCodes {
		if !usedAdmin[code] {
			t.Errorf("remove stale admin-only error code %s", code)
		}
	}
	for code := range computedMessages {
		if !usedComputed[code] {
			t.Errorf("remove stale computed message code %s", code)
		}
	}

	// These 500s use the browser's unknown-outcome recovery message.
	delete(codes, "ACTION_PREFLIGHT_FAILED")
	delete(codes, "EXECUTION_FAILED")
	delete(codes, "INTERNAL_SERVER_ERROR")
	for code := range codes {
		key := "error." + code
		if strings.TrimSpace(en[key]) == "" {
			t.Errorf("missing English %s", key)
		}
		if strings.TrimSpace(ja[key]) == "" {
			t.Errorf("missing Japanese %s", key)
		}
	}
}

func TestGatewayErrors_SelfTest(t *testing.T) {
	const src = `package http
const busy = "BUSY"
type row struct{ status int; code, message string }
var rows = []row{{1, "ROW", "Row."}}
func reject(code, message string) (int, ErrorDetail) {
 deny := func(code, message string) ErrorDetail { return ErrorDetail{Code: code, Message: message} }
 deny("CLOSURE", name+"閉店")
 writeAppError(w, 400, busy, fmt.Sprintf("%sは休み", name))
 for _, r := range map[error]struct{ code, message string }{ErrX: {"TABLE", "Table."}} { _ = r }
 writeAppError(w, 400, "ACTION_SLEEPING", text)
 writeAppError(w, 400, strings.ToUpper(kind), "Computed code.")
 local := "LOCAL"
 return 0, ErrorDetail{Code: local, Message: message}
}
func writeAppError(w any, status int, code, message string) {}
func reply() { const message = "日本語" }
func refuse() ErrorDetail { message := lookup(); return ErrorDetail{Code: "LOCAL", Message: message} }
func (h *Handler) answer(status int, code, message string) {}
func serve() { h.answer(400, "METHOD", "Method.") }
func other() { deny := func(message, code string) {}; _ = deny }
var keyed = map[string]row{"k": {1, "KEYED", "Keyed."}}`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "fixture.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	errs, problems := gatewayErrors([]*ast.File{file})
	var got []string
	for _, e := range errs {
		got = append(got, e.code+"="+e.message)
	}
	slices.Sort(got)
	want := []string{"ACTION_SLEEPING=", "BUSY=%sは休み", "CLOSURE=閉店", "KEYED=Keyed.", "METHOD=Method.", "ROW=Row.", "TABLE=Table."}
	if !slices.Equal(got, want) {
		t.Errorf("codes = %q, want %q", got, want)
	}
	var lines []int
	for _, pos := range problems {
		lines = append(lines, fset.Position(pos).Line)
	}
	slices.Sort(lines)
	if want := []int{11, 13, 17, 20}; !slices.Equal(lines, want) {
		t.Errorf("problem lines = %v, want %v", lines, want)
	}
	if !nonEnglish("閉店") || nonEnglish("Row.") {
		t.Error("nonEnglish misclassifies text")
	}
	if !isUpperSnakeCase("OK_1") || isUpperSnakeCase("name_taken") || isUpperSnakeCase("1_BAD") || isUpperSnakeCase("") {
		t.Error("isUpperSnakeCase misclassifies code")
	}
}

type gatewayError struct {
	pos     token.Pos
	code    string
	message string // constant text or format; "" when computed
}

// errorSlots holds the parameter or field positions of a code and its message.
type errorSlots struct{ code, message int }

// gatewayErrors follows every Gateway error code and message into ErrorDetail
// literals, helpers and tables with code and message parameters or fields.
// Forwarded parameters and fields are checked where their values are written;
// any other non-constant code or message is a problem.
func gatewayErrors(files []*ast.File) (errs []gatewayError, problems []token.Pos) {
	consts := map[string]string{}
	funcs := map[string]errorSlots{}
	types := map[string]errorSlots{}
	// Helpers share one name space; a reused name with other positions is a problem.
	register := func(name *ast.Ident, s errorSlots) {
		if old, ok := funcs[name.Name]; ok && old != s {
			problems = append(problems, name.Pos())
			return
		}
		funcs[name.Name] = s
	}
	for _, file := range files {
		// Package-level constants only: a local one is invisible to other functions.
		for _, decl := range file.Decls {
			if gen, ok := decl.(*ast.GenDecl); ok && gen.Tok == token.CONST {
				for _, spec := range gen.Specs {
					spec := spec.(*ast.ValueSpec)
					for i, name := range spec.Names {
						if i < len(spec.Values) {
							if s, ok := stringLit(spec.Values[i]); ok {
								consts[name.Name] = s
							}
						}
					}
				}
			}
		}
		for n := range ast.Preorder(file) {
			switch n := n.(type) {
			case *ast.FuncDecl:
				if s, ok := slotsOf(n.Type.Params); ok {
					register(n.Name, s)
				}
			case *ast.AssignStmt:
				for i, rhs := range n.Rhs {
					lit, ok := rhs.(*ast.FuncLit)
					name, named := n.Lhs[i].(*ast.Ident)
					if ok && named {
						if s, ok := slotsOf(lit.Type.Params); ok {
							register(name, s)
						}
					}
				}
			case *ast.TypeSpec:
				if st, ok := n.Type.(*ast.StructType); ok {
					if s, ok := slotsOf(st.Fields); ok {
						types[n.Name.Name] = s
					}
				}
			}
		}
	}
	structSlots := func(expr ast.Expr) (errorSlots, bool) {
		switch e := expr.(type) {
		case *ast.Ident:
			if e.Name == "ErrorDetail" {
				return errorSlots{0, 1}, true
			}
			s, ok := types[e.Name]
			return s, ok
		case *ast.StructType:
			return slotsOf(e.Fields)
		}
		return errorSlots{}, false
	}

	for _, file := range files {
		var params [][]string // code and message parameters of enclosing functions
		var visit func(n ast.Node) bool
		check := func(pos token.Pos, code, message ast.Expr) {
			scope := slices.Concat(params...)
			forwarded := func(e ast.Expr) bool {
				switch e := e.(type) {
				case *ast.Ident:
					return slices.Contains(scope, e.Name)
				case *ast.SelectorExpr:
					return e.Sel.Name == "code" || e.Sel.Name == "message"
				}
				return false
			}
			if forwarded(code) {
				return
			}
			value, ok := constString(code, consts)
			if !ok {
				problems = append(problems, code.Pos())
				return
			}
			text, ok := wording(message, consts)
			if !ok && computedMessages[value] == "" {
				problems = append(problems, message.Pos())
				return
			}
			errs = append(errs, gatewayError{pos, value, text})
		}
		visitLit := func(lit *ast.CompositeLit, s errorSlots) {
			var code, message ast.Expr
			for i, elt := range lit.Elts {
				if kv, ok := elt.(*ast.KeyValueExpr); ok {
					switch key := kv.Key.(*ast.Ident); {
					case key == nil:
					case key.Name == "Code" || key.Name == "code":
						code = kv.Value
					case key.Name == "Message" || key.Name == "message":
						message = kv.Value
					}
					continue
				}
				if i == s.code {
					code = elt
				} else if i == s.message {
					message = elt
				}
			}
			if code != nil && message != nil {
				check(lit.Pos(), code, message)
			}
		}
		visit = func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncDecl:
				return visitFunc(n.Type, n.Body, &params, visit)
			case *ast.FuncLit:
				return visitFunc(n.Type, n.Body, &params, visit)
			case *ast.CallExpr:
				name, ok := n.Fun.(*ast.Ident)
				if sel, isSel := n.Fun.(*ast.SelectorExpr); isSel {
					name, ok = sel.Sel, true // methods, e.g. h.reject(code, message)
				}
				if !ok {
					break
				}
				if s, known := funcs[name.Name]; known && s.code < len(n.Args) && s.message < len(n.Args) {
					check(n.Pos(), n.Args[s.code], n.Args[s.message])
				}
			case *ast.CompositeLit:
				if s, ok := structSlots(n.Type); ok {
					visitLit(n, s)
					break
				}
				var elem ast.Expr
				switch t := n.Type.(type) {
				case *ast.ArrayType:
					elem = t.Elt
				case *ast.MapType:
					elem = t.Value
				}
				s, ok := structSlots(elem)
				if !ok {
					break
				}
				for _, elt := range n.Elts {
					if kv, isKV := elt.(*ast.KeyValueExpr); isKV {
						elt = kv.Value
					}
					if lit, isLit := elt.(*ast.CompositeLit); isLit && lit.Type == nil {
						visitLit(lit, s)
					}
				}
			}
			return true
		}
		ast.Inspect(file, visit)
	}
	return errs, problems
}

// visitFunc walks a function body with its code and message parameters in scope.
func visitFunc(typ *ast.FuncType, body *ast.BlockStmt, params *[][]string, visit func(ast.Node) bool) bool {
	if body == nil {
		return false
	}
	var names []string
	for _, field := range typ.Params.List {
		for _, name := range field.Names {
			if name.Name == "code" || name.Name == "message" {
				names = append(names, name.Name)
			}
		}
	}
	*params = append(*params, names)
	ast.Inspect(body, visit)
	*params = (*params)[:len(*params)-1]
	return false
}

// slotsOf finds the code and message positions among flattened fields.
func slotsOf(fields *ast.FieldList) (errorSlots, bool) {
	s, i := errorSlots{-1, -1}, 0
	for _, field := range fields.List {
		for _, name := range field.Names {
			switch name.Name {
			case "code":
				s.code = i
			case "message":
				s.message = i
			}
			i++
		}
	}
	return s, s.code >= 0 && s.message >= 0
}

func constString(e ast.Expr, consts map[string]string) (string, bool) {
	if id, ok := e.(*ast.Ident); ok {
		s, ok := consts[id.Name]
		return s, ok
	}
	return stringLit(e)
}

func stringLit(e ast.Expr) (string, bool) {
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(lit.Value)
	return s, err == nil
}

// wording returns a message's constant text. Concatenated operands and Sprintf
// arguments are left out: they carry names and numbers, not wording.
// shortcut: a wording variable concatenated to a constant goes unchecked; list such codes in computedMessages if one appears.
func wording(e ast.Expr, consts map[string]string) (string, bool) {
	switch e := e.(type) {
	case *ast.BinaryExpr:
		x, xok := wording(e.X, consts)
		y, yok := wording(e.Y, consts)
		return x + y, e.Op == token.ADD && (xok || yok)
	case *ast.CallExpr:
		if sel, ok := e.Fun.(*ast.SelectorExpr); ok && len(e.Args) > 0 {
			if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "fmt" && sel.Sel.Name == "Sprintf" {
				return constString(e.Args[0], consts)
			}
		}
	}
	return constString(e, consts)
}

func nonEnglish(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool {
		return unicode.In(r, unicode.Hiragana, unicode.Katakana, unicode.Han) || (r >= 0xFF01 && r <= 0xFF60)
	})
}

func isUpperSnakeCase(code string) bool {
	if code == "" || code[0] < 'A' || code[0] > 'Z' {
		return false
	}
	for i := 0; i < len(code); i++ {
		c := code[i]
		if !((c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_') {
			return false
		}
	}
	return true
}
