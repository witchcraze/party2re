package assets

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// packed writes a pack with the images and returns its directory.
func packed(t *testing.T, id, images string) string {
	t.Helper()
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

func opened(t *testing.T, dirs []string, hours ...Hour) *Library {
	t.Helper()
	l, err := Open(dirs, hours...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := l.Close(); err != nil {
			t.Error(err)
		}
	})
	return l
}

func TestLibrary(t *testing.T) {
	first := packed(t, "first", `"chr_012":{"file":"a.svg","unit":"mix"},"new_12":{"file":"a.svg","unit":"pen"}`)
	second := packed(t, "second", `"chr_012":{"file":"a.svg","unit":"pen"},"chr_013":{"file":"a.svg","unit":"pen"}`)
	l := opened(t, []string{first, second})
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
	l = opened(t, []string{first, second}, Hour{From: 16, Pack: "second"})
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
	third := packed(t, "third", `"bg_park":{"file":"b.svg","unit":"pen"},"chr_012":{"file":"a.svg","unit":"pen"}`)
	if err := os.WriteFile(filepath.Join(third, "b.svg"), []byte(wide), 0600); err != nil {
		t.Fatal(err)
	}
	l = opened(t, []string{first, third})
	if got := l.Themes(); len(got) != 1 || got[0].ID != "third" {
		t.Errorf("themes: %+v", got)
	}
	if u := l.Packs()[1].Units; len(u) != 1 || !slices.Equal(u[0].Images, []string{"bg_park", "chr_012"}) {
		t.Errorf("credits of a theme: %+v", u)
	}

	opened(t, []string{packed(t, strings.Repeat("a", 255), `"chr_012":{"file":"a.svg","unit":"pen"}`)}) // the longest ID
	broken := packed(t, "broken", `"chr_012":{"file":"lost.svg","unit":"pen"}`)
	long := packed(t, strings.Repeat("a", 256), `"chr_012":{"file":"a.svg","unit":"pen"}`)
	twin := packed(t, "first", `"chr_013":{"file":"a.svg","unit":"pen"}`) // a theme is known by its pack's ID alone
	for _, dir := range []string{"", filepath.Join(first, "missing"), t.TempDir(), broken, long, twin} {
		// The log hides quoted text, and the operator needs the reason.
		if _, err := Open([]string{first, dir}); err == nil || !strings.Contains(err.Error(), dir) || strings.ContainsAny(err.Error(), "\"'`") {
			t.Errorf("%q: %v", dir, err)
		}
	}
}

func TestLibraryClose(t *testing.T) {
	const descriptors = "/proc/self/fd"
	if _, err := os.Stat(descriptors); err != nil {
		t.Skip("open directories can only be counted through /proc")
	}
	open := func(dir string) (count int) {
		t.Helper()
		want, err := os.Stat(dir)
		if err != nil {
			t.Fatal(err)
		}
		entries, err := os.ReadDir(descriptors)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if got, err := os.Stat(filepath.Join(descriptors, e.Name())); err == nil && os.SameFile(got, want) {
				count++
			}
		}
		return count
	}
	first := packed(t, "first", `"chr_012":{"file":"a.svg","unit":"pen"}`)
	replaced := packed(t, "replaced", `"chr_012":{"file":"a.svg","unit":"pen"}`)
	unlisted := packed(t, "unlisted", `"new_12":{"file":"a.svg","unit":"pen"}`)
	broken := packed(t, "broken", `"chr_012":{"file":"lost.svg","unit":"pen"}`)

	l := opened(t, []string{first, replaced, unlisted})
	// A pack that an earlier one fully replaces is still served by its name.
	for dir, want := range map[string]int{first: 1, replaced: 1, unlisted: 0} {
		if got := open(dir); got != want {
			t.Errorf("%s is open %d times, want %d", dir, got, want)
		}
	}
	for _, pack := range []string{"first", "replaced"} {
		img, _ := l.Image("chr_012", pack)
		if _, err := readFile(img.Files, img.Name); err != nil {
			t.Errorf("image of %s: %v", pack, err)
		}
	}
	for range 2 {
		if err := l.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if open(first)+open(replaced) != 0 {
		t.Error("a closed library keeps a directory open")
	}

	for _, c := range []struct {
		dirs  []string
		hours []Hour
	}{
		{dirs: []string{first, broken}},
		{dirs: []string{first, first}},
		{dirs: []string{first, filepath.Join(first, "missing")}},
		{dirs: []string{first}, hours: []Hour{{From: 4, Pack: "second"}}},
	} {
		if _, err := Open(c.dirs, c.hours...); err == nil {
			t.Fatalf("%v with %v opened", c.dirs, c.hours)
		}
		if open(first)+open(broken) != 0 {
			t.Errorf("failing on %v with %v keeps a directory open", c.dirs, c.hours)
		}
	}
}
