package architecture_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// A comment starts a line or follows a space; the /* of a scene key such as "facility/*" does not.
var webComment = regexp.MustCompile(`(?ms)(^|\s)(//[^\n]*|/\*.*?\*/)`)

var webBans = []struct {
	pattern *regexp.Regexp
	fix     string
}{
	{regexp.MustCompile(`\bany\b`), "use the real type, or unknown and a check; any turns type checking off"},
	{regexp.MustCompile(`\b(innerHTML|outerHTML|insertAdjacentHTML|setHTMLUnsafe|parseHTMLUnsafe|createContextualFragment|DOMParser|srcdoc|document\.write(ln)?|eval)\b`),
		"build the nodes with web/src/dom.ts; text that players wrote must never become HTML or code"},
}

func webViolations(source string) []string {
	var found []string
	code := webComment.ReplaceAllString(source, "$1")
	for _, ban := range webBans {
		for _, word := range ban.pattern.FindAllString(code, -1) {
			found = append(found, word+": "+ban.fix)
		}
	}
	return found
}

// The compiler accepts both, and no linter is installed for the client.
func TestWebSourceAvoidsAnyAndHTMLStrings(t *testing.T) {
	checked := 0
	err := filepath.WalkDir("../../web/src", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".ts") || strings.HasSuffix(path, ".gen.ts") {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		checked++
		for _, v := range webViolations(string(data)) {
			t.Errorf("%s: %s", path, v)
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
	for source, want := range map[string]int{
		"const a: any = 1;":                                 1,
		"f(x as any); const b: Map<string, any>;":           2,
		"node.innerHTML = name;":                            1,
		`node["outerHTML"] = name;`:                         1,
		"document.write(name); eval(name);":                 2,
		`x["facility/*"]; const a: any = y; /* c */`:        1,
		`const url = "https://a.example"; const b: any;`:    1,
		"// any of innerHTML\nconst company = many; // any": 0,
		"/** any\n * innerHTML */\nconst a = 1;":            0,
		"node.textContent = name;":                          0,
	} {
		if got := webViolations(source); len(got) != want {
			t.Errorf("%q: %q, want %d", source, got, want)
		}
	}
}
