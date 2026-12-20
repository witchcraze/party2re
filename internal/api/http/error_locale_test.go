package http

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func TestGatewayErrorDictionaries(t *testing.T) {
	ja, en := loadLocale(t, "ja.json"), loadLocale(t, "en.json")
	// Existing Japanese server fallbacks only. Remove each with its translation.
	raw, err := os.ReadFile("testdata/japanese_error_fallbacks.txt")
	if err != nil {
		t.Fatal(err)
	}
	fallback := map[string]bool{}
	for code := range strings.FieldsSeq(string(raw)) {
		fallback[code] = true
	}

	// shortcut: literal Gateway codes include table and helper arguments, extend for computed codes in #4100.
	pattern := regexp.MustCompile("^[A-Z][A-Z0-9_]+$")
	codes := map[string]bool{}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for lit := range ast.Preorder(file) {
			s, ok := lit.(*ast.BasicLit)
			if !ok || s.Kind != token.STRING {
				continue
			}
			code, err := strconv.Unquote(s.Value)
			if err != nil {
				t.Fatal(err)
			}
			if pattern.MatchString(code) {
				codes[code] = true
			}
		}
	}
	// Header and stat literals.
	delete(codes, "DENY")
	delete(codes, "SP")
	// These 500s use the browser's unknown-outcome recovery message.
	delete(codes, "ACTION_PREFLIGHT_FAILED")
	delete(codes, "EXECUTION_FAILED")
	for code := range codes {
		key := "error." + code
		if strings.TrimSpace(en[key]) == "" {
			t.Errorf("missing English %s", key)
		}
		if strings.TrimSpace(ja[key]) == "" {
			if !fallback[code] {
				t.Errorf("missing Japanese %s", key)
			}
			delete(fallback, code)
		}
	}
	for code := range fallback {
		t.Errorf("remove stale Japanese fallback %s", code)
	}
}
