package assets

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const example = `{
 "format":1,"id":"ink","name":"Ink","version":"1.0",
 "units":{
  "pen":{"methods":["draw"],"tools":["ink"],"models":[],"creator":"A","date":"2026-01-01","license":"CC0-1.0","credits":[],"sources":[],"record":"https://example.org/pen"},
  "mix":{"methods":["ai","adapt"],"tools":["editor"],"models":["model 1"],"creator":"B","date":"2026-02-01","license":"LicenseRef-Ink","license_text":"Permission granted.","credits":["A"],"sources":[{"ref":"pen","terms":"CC0-1.0"}],"record":"https://example.org/mix"}
 },
 "images":{"chr_012":{"file":"mark.svg","unit":"pen"},"new_12":{"file":"mark.svg","unit":"mix"}}
}`

func TestCheckPack(t *testing.T) {
	dir := t.TempDir()
	write := func(name, s string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("mark.svg", mark)
	outside := filepath.Join(t.TempDir(), "out.svg")
	if err := os.WriteFile(outside, []byte(mark), 0600); err != nil {
		t.Fatal(err)
	}
	for name, target := range map[string]string{"escape.svg": outside, "escape": filepath.Dir(outside), "link.svg": "mark.svg", "local": "."} {
		if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	shapes := map[string]Shape{"chr_012": Square, "bg_park": Scene}
	write("pack.json", example)
	warnings, err := CheckPack(dir, shapes)
	if err != nil || !slices.Equal(warnings, []string{"new_12"}) {
		t.Fatalf("warnings=%v err=%v", warnings, err)
	}
	write("pack.json", strings.ReplaceAll(example, "mark.svg", "local/link.svg"))
	if _, err := CheckPack(dir, shapes); err != nil {
		t.Fatalf("link to a regular file inside the pack: %v", err)
	}
	for _, c := range [][2]string{
		{`"format":1`, `"format":2`}, {`"format":1`, `"format":1,"format":1`},
		{`"unit":"pen"`, `"unit":"lost"`}, {`"unit":"pen"`, `"unit":""`},
		{`["draw"]`, `[]`}, {`"draw"`, `"other"`}, {`["model 1"]`, "[]"},
		{`"sources":[],`, ""}, {`"credits":[],`, ""}, {`"terms":"CC0-1.0"`, `"terms":""`},
		{`"license":"CC0-1.0",`, ""}, {"Permission granted.", " "}, {"2026-02-01", "2026-02-30"},
		{"CC0-1.0", " LicenseRef-Custom "},
		{"https://example.org/pen", "javascript:bad"}, {"chr_012", "bg_park"},
		{"mark.svg", "missing.svg"}, {"mark.svg", "escape.svg"}, {"mark.svg", "escape/out.svg"},
		{"mark.svg", "../mark.svg"}, {"mark.svg", outside}, {"mark.svg", `..\\mark.svg`},
		{"mark.svg", "."}, {"mark.svg", "bad.exe"},
	} {
		body := strings.Replace(example, c[0], c[1], 1)
		write("pack.json", body)
		if _, err := CheckPack(dir, shapes); err == nil {
			t.Errorf("accepted %q -> %q", c[0], c[1])
		}
	}
	write("pack.json", strings.ReplaceAll(example, "mark.svg", "escape.svg"))
	if _, err := CheckPack(dir, shapes); err == nil {
		t.Fatal("escaped root")
	}
}
