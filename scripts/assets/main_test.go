package main

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func TestManifest(t *testing.T) {
	t.Chdir("../..")
	m, err := catalog()
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{
		"job_0_m": "person", "job_8_f": "person", "job_13_m": "person", "job_79_m_change": "person",
		"mon_190": "small", "mon_204": "medium", "mon_712": "large", "mon_919_EX_Phantom": "large",
		"chr_038": "person", "chr_098": "person", "chr_099": "person", "item_001": "item", "item_090": "item",
		"house_028": "item", "mark_000": "mark", "mark_065": "mark", "medal_gold_medal": "mark",
		"bg_farm": "background", "bg_stage26_4": "background", "bg_map17": "background", "bg_snow": "background",
		"effect_01": "aura", "effect_902": "curse", "state_waiting": "mark", "bg_black_market": "background",
	} {
		if got := m.Images[id].Display; got != want {
			t.Errorf("%s display=%q, want %q", id, got, want)
		}
	}
	if got := m.Images["mon_006"]; got.Display != "small" || got.BossDisplay != "large" {
		t.Errorf("shared boss: %+v", got)
	}
	for _, id := range []string{"chr_039", "chr_040", "mon_005", "job_13_f", "weapon_01", "item_268", "state_poison", "guild_bg_farm", "home_bg_farm"} {
		if _, found := m.Images[id]; found {
			t.Errorf("unexpected %s", id)
		}
	}
	for id, img := range m.Images {
		if img.Name == "" || img.Kind == "" || m.Displays[img.Display].Ratio == "" {
			t.Errorf("incomplete %s: %+v", id, img)
		}
	}
	data, err := m.json()
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(file, data) {
		t.Fatal("catalog drift: run go run ./scripts/assets generate")
	}
}

// An appearance that the code names must have a place in the list, or no pack can draw it.
func TestNamedAppearancesAreListed(t *testing.T) {
	t.Chdir("../..")
	m, err := catalog()
	if err != nil {
		t.Fatal(err)
	}
	id := regexp.MustCompile(`^(mon|job|chr|item|bg|mark)_[0-9a-z]+(_[0-9a-zA-Z]+)*$`)
	seen := 0
	err = filepath.WalkDir("internal", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			text, err := strconv.Unquote(lit.Value)
			if err != nil || !id.MatchString(text) {
				return true
			}
			prefix, rest, _ := strings.Cut(text, "_")
			if prefix != "bg" && strings.Trim(rest[:1], "0123456789") != "" {
				return true // a field such as item_id
			}
			seen++
			if _, listed := m.Images[text]; !listed {
				t.Errorf("%s names %s, which the list lacks", path, text)
			}
			return true
		})
		return nil
	})
	if err != nil || seen < 50 {
		t.Fatalf("read %d appearances, %v", seen, err)
	}
	for _, form := range []string{"job_59_%s_mix", "job_60_%s_mix", "job_63_%s_mix", "job_64_%s_mix", "job_71_%s_mix", "job_79_%s_change", "job_82_%s_ex", "job_84_%s_ex", "job_0_%s"} {
		for _, gender := range []string{"m", "f"} {
			if _, listed := m.Images[strings.Replace(form, "%s", gender, 1)]; !listed {
				t.Errorf("the list lacks "+form, gender)
			}
		}
	}
}
