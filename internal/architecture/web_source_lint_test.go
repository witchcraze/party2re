package architecture_test

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const webHTMLFix = "build the nodes with web/src/dom.ts; text that players wrote must never become HTML or code"

var (
	// Searched in the whole source: nothing that looks like a comment can hide one, and a comment can do without the name.
	webHTMLString = regexp.MustCompile(`\b(innerHTML|outerHTML|insertAdjacentHTML|setHTMLUnsafe|parseHTMLUnsafe|createContextualFragment|DOMParser|srcdoc|document\.write(ln)?|eval)\b|\bFunction\s*\(`)
	// An ordinary word in comments, so these are left out.
	webAny = regexp.MustCompile(`\bany\b`)
	// Strings and escapes are matched too, so that a // or /* inside them starts no comment.
	// shortcut: a template inside a template is read as two, use a real scanner if that ever hides an any.
	webToken = regexp.MustCompile(`(?s)\\.|"(\\.|[^"\\\n])*"|'(\\.|[^'\\\n])*'|` + "`(\\\\.|[^`\\\\])*`" + `|//[^\n]*|/\*.*?\*/`)
)

// webViolations returns what is wrong in a source, each with its line.
func webViolations(source string) []string {
	code := webToken.ReplaceAllStringFunc(source, func(token string) string {
		if strings.HasPrefix(token, "//") || strings.HasPrefix(token, "/*") {
			return " " + strings.Repeat("\n", strings.Count(token, "\n"))
		}
		return token
	})
	var found []string
	report := func(text string, pattern *regexp.Regexp, fix string) {
		for _, at := range pattern.FindAllStringIndex(text, -1) {
			found = append(found, fmt.Sprintf("%d: %s: %s", strings.Count(text[:at[0]], "\n")+1, text[at[0]:at[1]], fix))
		}
	}
	report(source, webHTMLString, webHTMLFix)
	report(code, webAny, "use the real type, or unknown and a check; any turns type checking off")
	return found
}

// The compiler accepts both, and no linter is installed for the client.
func TestWebSourceAvoidsAnyAndHTMLStrings(t *testing.T) {
	const root = "../.."
	checked := 0
	err := filepath.WalkDir(filepath.Join(root, "web", "src"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".ts") || strings.HasSuffix(path, ".gen.ts") {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		checked++
		for _, v := range webViolations(string(data)) {
			t.Errorf("%s:%s", filepath.ToSlash(rel), v)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked == 0 {
		t.Error("no client source was checked")
	}
}

func TestWebViolations(t *testing.T) {
	for source, lines := range map[string][]string{
		"const a: any = 1;":                                 {"1: any"},
		"f(x as any);\nconst b: Map<string, any>;":          {"1: any", "2: any"},
		"node.innerHTML = name;":                            {"1: innerHTML"},
		`node["outerHTML"] = name;`:                         {"1: outerHTML"},
		"document.write(name);\neval(name);":                {"1: document.write", "2: eval"},
		"new Function(name);":                               {"1: Function("},
		`x["facility/*"]; const a: any = y; /* c */`:        {"1: any"},
		`const url = "https://a.example"; const b: any;`:    {"1: any"},
		`const s = " // "; node.innerHTML = a as any;`:      {"1: innerHTML", "1: any"},
		"const s = ' /* ';\nlet a: any;\n/** end */":        {"2: any"},
		"const s = ` // ${a as any}`;":                      {"1: any"},
		`const s = "\" // "; let a: any;`:                   {"1: any"},
		`x.replace(/^https:\/\//, ""); let a: any;`:         {"1: any"},
		"/* one\n two */ let a: any;":                       {"2: any"},
		"// any of them\nconst company = many;// any":       nil,
		"/** any\n * isn't any */\nf(/* any */ x);":         nil,
		"node.textContent = name; const f = function () {}": nil,
	} {
		got := webViolations(source)
		if !slices.EqualFunc(got, lines, func(g, want string) bool { return strings.HasPrefix(g, want+": ") }) {
			t.Errorf("%q: %q, want %q", source, got, lines)
		}
	}
}
