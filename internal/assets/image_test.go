package assets

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"
	"testing"
)

const mark = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><path fill="#abc" d="M0 0L8 8Z"/></svg>`

func jpegOf(t *testing.T, w, h int) string {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h)), nil); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestImage(t *testing.T) {
	var square bytes.Buffer
	if err := png.Encode(&square, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	wide := jpegOf(t, 6, 2)
	for _, c := range []struct {
		name  string
		data  string
		shape Shape
		valid bool
	}{
		{"tiny.png", square.String(), Square, true},
		{"park.jpg", wide, Scene, true},
		{"any.jpeg", wide, Any, true},
		{"wrong.png", wide, Scene, false},
		{"truncated.png", square.String()[:36], Square, false},
		{"wrong.jpg", wide, Square, false},
		{"unsupported.gif", "GIF89a", Any, false},
		{"mark.svg", mark, Square, true},
		{"portrait.svg", mark, Scene, false},
		{"decimal.svg", `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 0.3 0.1"/>`, Scene, true},
		{"too-wide.svg", `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 0.30001 0.1"/>`, Scene, false},
		{"off-ratio.svg", `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1.00001 1"/>`, Square, false},
		{"sixteen-nine.svg", `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1344 756"/>`, Scene, true},
		{"too-narrow.svg", `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1343 756"/>`, Scene, false},
		{"sixteen-nine.jpg", jpegOf(t, 32, 18), Scene, true},
		{"too-narrow.jpg", jpegOf(t, 31, 18), Scene, false},
		{"too-wide.jpg", jpegOf(t, 7, 2), Scene, false},
		{"square.png", square.String(), Scene, false},
		{"no-size.svg", `<svg xmlns="http://www.w3.org/2000/svg"/>`, Square, false},
		{"invalid.svg", `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1">`, Square, false},
		{"script.svg", `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"><script/></svg>`, Square, false},
		{"link.svg", `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"><path fill="url(https://example.com)"/></svg>`, Square, false},
		{"event.svg", `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1" onload="alert(1)"/>`, Square, false},
		{"style.svg", `<?xml-stylesheet href="remote"?><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"/>`, Square, false},
		{"two.svg", mark + mark, Square, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if err := checkImage(c.name, []byte(c.data), c.shape); (err == nil) != c.valid {
				t.Fatalf("valid=%t, error=%v", c.valid, err)
			}
		})
	}
}
