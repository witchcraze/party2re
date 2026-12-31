package assets

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestLibrary(t *testing.T) {
	packed := func(id string, images string) string {
		dir := t.TempDir()
		body := example[:strings.Index(example, `"images"`)] + `"images":{` + images + `}}`
		body = strings.Replace(body, `"id":"ink"`, `"id":"`+id+`"`, 1)
		for name, data := range map[string]string{"pack.json": body, "a.svg": mark} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	first := packed("first", `"chr_012":{"file":"a.svg","unit":"mix"},"new_12":{"file":"a.svg","unit":"pen"}`)
	second := packed("second", `"chr_012":{"file":"a.svg","unit":"pen"},"chr_013":{"file":"a.svg","unit":"pen"}`)
	l, err := Open([]string{first, second})
	if err != nil {
		t.Fatal(err)
	}
	if _, found := l.Image("new_12"); found {
		t.Error("an unknown ID has an image")
	}
	packs := l.Packs()
	if len(packs) != 3 || packs[0].ID != "first" || packs[1].ID != "second" || !slices.Equal(packs[0].Unknown, []string{"new_12"}) {
		t.Fatalf("packs: %+v", packs)
	}
	// Units without an image in use need no credit.
	if u := packs[0].Units; len(u) != 1 || u[0].ID != "mix" || u[0].LicenseText == "" || !slices.Equal(u[0].Images, []string{"chr_012"}) {
		t.Errorf("first: %+v", u)
	}
	if u := packs[1].Units; len(u) != 1 || u[0].ID != "pen" || !slices.Equal(u[0].Images, []string{"chr_013"}) {
		t.Errorf("second: %+v", u)
	}
	credited := map[string]bool{}
	for _, p := range packs {
		for _, u := range p.Units {
			for _, id := range u.Images {
				if _, found := l.Image(id); !found || credited[id] {
					t.Errorf("%s: found=%v credited twice=%v", id, found, credited[id])
				}
				credited[id] = true
			}
		}
	}
	list, err := readManifest()
	if err != nil || len(credited) != len(list.Images) {
		t.Errorf("%d of %d images are credited, err=%v", len(credited), len(list.Images), err)
	}

	broken := packed("broken", `"chr_012":{"file":"lost.svg","unit":"pen"}`)
	for _, dir := range []string{"", filepath.Join(first, "missing"), t.TempDir(), broken} {
		// The log hides quoted text, and the operator needs the reason.
		if _, err := Open([]string{first, dir}); err == nil || !strings.Contains(err.Error(), dir) || strings.ContainsAny(err.Error(), "\"'`") {
			t.Errorf("%q: %v", dir, err)
		}
	}
}
