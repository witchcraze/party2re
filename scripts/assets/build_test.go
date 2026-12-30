package main

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var (
	magenta = color.NRGBA{R: 255, B: 255, A: 255}
	green   = color.NRGBA{G: 255, A: 255}
	moss    = color.NRGBA{R: 40, G: 110, B: 70, A: 255}
	plum    = color.NRGBA{R: 110, G: 50, B: 140, A: 255}
)

func filled(w, h int, c color.Color, parts ...func(*image.NRGBA)) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
	for _, part := range parts {
		part(img)
	}
	return img
}

func box(c color.Color, x0, y0, x1, y1 int) func(*image.NRGBA) {
	return func(img *image.NRGBA) {
		draw.Draw(img, image.Rect(x0, y0, x1, y1), image.NewUniform(c), image.Point{}, draw.Src)
	}
}

// asJPEG loses detail the way generated pictures do, colour bleeding included.
func asJPEG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func asPNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

const record = "# note\n\n```json\n{\"images\":[%s],\"methods\":[\"ai\"],\"tools\":[\"agy\"],\"models\":[\"m\"],\"creator\":\"c\",\"date\":\"2026-12-31\",\"license\":\"LicenseRef-Test\",\"credits\":[],\"sources\":[]}\n```\n"

// source writes a pack folder with these pictures, all named in one record.
func source(t *testing.T, images map[string][]byte) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "packs", "p")
	var ids []string
	for name := range images {
		ids = append(ids, `"`+strings.TrimSuffix(name, filepath.Ext(name))+`"`)
	}
	files := map[string][]byte{
		"source.json":                        []byte(`{"id":"p","name":"P","version":"1","records":"https://example.org/p/1/records/","licenses":"../../LICENSES"}`),
		"records/one.md":                     []byte(strings.Replace(record, "%s", strings.Join(ids, ","), 1)),
		"../../LICENSES/LicenseRef-Test.txt": []byte("terms\n"),
		"images/.gitkeep":                    nil,
	}
	for name, data := range images {
		files["images/"+name] = data
	}
	for name, data := range files {
		file := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func testManifest(t *testing.T) manifest {
	t.Helper()
	t.Chdir("../..")
	m, err := catalog()
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func load(t *testing.T, file string) *image.NRGBA {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return toNRGBA(img)
}

func TestBuildTurnsPicturesAsMadeIntoACheckedPack(t *testing.T) {
	m := testManifest(t)
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><circle cx="8" cy="8" r="6" fill="#09c"/></svg>`)
	in := source(t, map[string][]byte{
		"mon_002.jpg":  asJPEG(t, filled(900, 700, magenta, box(moss, 300, 200, 700, 500), box(magenta, 450, 300, 550, 500))),
		"mon_050.jpg":  asJPEG(t, filled(800, 800, magenta, box(plum, 200, 100, 500, 700))),
		"job_1_m.jpg":  asJPEG(t, filled(500, 500, green, box(color.NRGBA{R: 200, G: 60, B: 120, A: 255}, 100, 100, 200, 400))),
		"chr_001.png":  asPNG(t, filled(300, 300, color.Transparent, box(moss, 100, 50, 200, 250))),
		"mark_001.svg": svg,
		"bg_park.jpg":  asJPEG(t, filled(1344, 756, moss, box(plum, 0, 700, 1344, 756), box(plum, 0, 0, 1344, 200))),
	})
	var packs [2][]byte
	for i := range packs {
		out := filepath.Join(t.TempDir(), "dist")
		if err := build(m, in, out); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"pack.json", "images/mon_002.png", "images/bg_park.jpg"} {
			data, err := os.ReadFile(filepath.Join(out, name))
			if err != nil {
				t.Fatal(err)
			}
			packs[i] = append(packs[i], data...)
		}
		if i > 0 {
			continue
		}
		jelly := load(t, filepath.Join(out, "images/mon_002.png"))
		if got := jelly.Bounds().Dx(); got != 320 { // small, and large as a boss
			t.Errorf("mon_002 is %d wide", got)
		}
		at := func(img *image.NRGBA, x, y float64) color.NRGBA {
			b := img.Bounds()
			return img.NRGBAAt(int(x*float64(b.Dx()-1)), int(y*float64(b.Dy()-1)))
		}
		if a := at(jelly, .2, .99).A; a < 250 {
			t.Errorf("the subject does not stand on the lower edge: alpha %d", a)
		}
		for _, p := range [][2]float64{{.5, .05}, {.5, .9}} { // above it, and between its legs
			if a := at(jelly, p[0], p[1]).A; a != 0 {
				t.Errorf("ground left at %v: alpha %d", p, a)
			}
		}
		for y := range 320 {
			for x := range 320 {
				if c := jelly.NRGBAAt(x, y); c.A > 40 && min(int(c.R), int(c.B))-int(c.G) > 25 {
					t.Fatalf("magenta left on the edge at %d,%d: %v", x, y, c)
				}
			}
		}
		if c := at(load(t, filepath.Join(out, "images/mon_050.png")), .5, .5); c.A != 255 || c.B < 120 {
			t.Errorf("a plum subject lost its colour: %v", c)
		}
		if b := load(t, filepath.Join(out, "images/job_1_m.png")).Bounds(); b.Dx() != 160 {
			t.Errorf("job_1_m is %v", b)
		}
		town := load(t, filepath.Join(out, "images/bg_park.jpg"))
		if b := town.Bounds(); b.Dx() != 1344 || b.Dy() != 448 {
			t.Errorf("the background is %v", b)
		}
		if c := at(town, .5, .02); c.G < 80 { // most is cut from the top, a little from below
			t.Errorf("the background keeps its top: %v", c)
		}
	}
	if !bytes.Equal(packs[0], packs[1]) {
		t.Error("the same source made two different packs")
	}
}

func TestBuildNamesThePictureItCannotUse(t *testing.T) {
	m := testManifest(t)
	good := asJPEG(t, filled(400, 400, magenta, box(moss, 100, 100, 300, 300)))
	for _, tc := range []struct {
		name   string
		images map[string][]byte
		change func(dir string) error
		want   string
	}{
		{"uneven ground", map[string][]byte{"mon_002.jpg": asJPEG(t, filled(400, 400, moss, box(magenta, 0, 0, 400, 200)))}, nil, "mon_002"},
		{"cut off", map[string][]byte{"mon_002.jpg": asJPEG(t, filled(400, 400, magenta, box(moss, 100, 100, 400, 300)))}, nil, "mon_002"},
		{"nothing drawn", map[string][]byte{"mon_002.jpg": asJPEG(t, filled(400, 400, magenta))}, nil, "mon_002"},
		{"unknown ID", map[string][]byte{"mon_x.jpg": good}, nil, "mon_x"},
		{"no record", map[string][]byte{"mon_002.jpg": good}, func(dir string) error {
			return os.WriteFile(filepath.Join(dir, "images/mon_003.jpg"), good, 0o644)
		}, "mon_003"},
		{"two pictures", map[string][]byte{"mon_002.jpg": good}, func(dir string) error {
			return os.WriteFile(filepath.Join(dir, "images/mon_002.png"), good, 0o644)
		}, "mon_002"},
		{"no picture", map[string][]byte{"mon_002.jpg": good}, func(dir string) error {
			return os.Remove(filepath.Join(dir, "images/mon_002.jpg"))
		}, "mon_002"},
		{"no licence text", map[string][]byte{"mon_002.jpg": good}, func(dir string) error {
			return os.Remove(filepath.Join(dir, "../../LICENSES/LicenseRef-Test.txt"))
		}, "LicenseRef-Test"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := source(t, tc.images)
			if tc.change != nil {
				if err := tc.change(in); err != nil {
					t.Fatal(err)
				}
			}
			parent := t.TempDir()
			err := build(m, in, filepath.Join(parent, "dist"))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %v does not name %s", err, tc.want)
			}
			if left, _ := os.ReadDir(parent); len(left) != 0 {
				t.Errorf("left %v behind", left)
			}
		})
	}
	t.Run("existing output", func(t *testing.T) {
		out := t.TempDir()
		if err := build(m, source(t, map[string][]byte{"mon_002.jpg": good}), out); err == nil {
			t.Error("overwrote an existing folder")
		}
	})
}
