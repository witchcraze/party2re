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
	if _, found := l.Image("new_12", ""); found {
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
				if _, found := l.Image(id, ""); !found || credited[id] {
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

	// A pack with an hour comes first when it is asked for, and the order of priority fills its gaps.
	l, err = Open([]string{first, second}, Hour{From: 16, Pack: "second"})
	if err != nil {
		t.Fatal(err)
	}
	from := func(id, pack string) string {
		t.Helper()
		img, found := l.Image(id, pack)
		if !found {
			return ""
		}
		for name, own := range l.own {
			if own[id] == img {
				return name
			}
		}
		t.Fatalf("%s of %q is from no pack", id, pack)
		return ""
	}
	for _, c := range []struct{ id, pack, want string }{
		{"chr_012", "", "first"}, {"chr_012", "second", "second"}, {"chr_013", "first", "second"},
		{"bg_farm", "second", "fallback"}, {"chr_012", "fallback", "fallback"},
		{"chr_012", "third", ""}, {"new_12", "first", ""},
	} {
		if got := from(c.id, c.pack); got != c.want {
			t.Errorf("%s with %q is from %q, want %q", c.id, c.pack, got, c.want)
		}
	}
	// The hour shows an image that the first pack otherwise replaces, so its makers are credited too.
	if u := l.Packs()[1].Units; len(u) != 1 || !slices.Equal(u[0].Images, []string{"chr_012", "chr_013"}) {
		t.Errorf("second with an hour: %+v", u)
	}
	if len(l.Themes()) != 0 {
		t.Errorf("packs without a place to stand in are themes: %+v", l.Themes())
	}
	if _, err := Open([]string{first}, Hour{From: 4, Pack: "second"}); err == nil || !strings.Contains(err.Error(), "second") {
		t.Errorf("an hour of a pack not in use: %v", err)
	}

	// A pack that draws the square can be chosen, and then shows what an earlier pack replaces.
	wide := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 9"/>`
	third := packed("third", `"bg_park":{"file":"b.svg","unit":"pen"},"chr_012":{"file":"a.svg","unit":"pen"}`)
	if err := os.WriteFile(filepath.Join(third, "b.svg"), []byte(wide), 0600); err != nil {
		t.Fatal(err)
	}
	l, err = Open([]string{first, third})
	if err != nil {
		t.Fatal(err)
	}
	if got := l.Themes(); len(got) != 1 || got[0].ID != "third" {
		t.Errorf("themes: %+v", got)
	}
	if u := l.Packs()[1].Units; len(u) != 1 || !slices.Equal(u[0].Images, []string{"bg_park", "chr_012"}) {
		t.Errorf("credits of a theme: %+v", u)
	}

	if _, err := Open([]string{packed(strings.Repeat("a", 255), `"chr_012":{"file":"a.svg","unit":"pen"}`)}); err != nil {
		t.Errorf("the longest ID: %v", err)
	}
	broken := packed("broken", `"chr_012":{"file":"lost.svg","unit":"pen"}`)
	long := packed(strings.Repeat("a", 256), `"chr_012":{"file":"a.svg","unit":"pen"}`)
	twin := packed("first", `"chr_013":{"file":"a.svg","unit":"pen"}`) // a theme is known by its pack's ID alone
	for _, dir := range []string{"", filepath.Join(first, "missing"), t.TempDir(), broken, long, twin} {
		// The log hides quoted text, and the operator needs the reason.
		if _, err := Open([]string{first, dir}); err == nil || !strings.Contains(err.Error(), dir) || strings.ContainsAny(err.Error(), "\"'`") {
			t.Errorf("%q: %v", dir, err)
		}
	}
}
