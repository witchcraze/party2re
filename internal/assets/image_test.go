package assets

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"
	"testing"
)

const mark = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><path fill="#abc" d="M0 0L8 8Z"/></svg>`

func TestImage(t *testing.T) {
	var square, wide bytes.Buffer
	if err := png.Encode(&square, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(&wide, image.NewRGBA(image.Rect(0, 0, 6, 2)), nil); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name  string
		data  string
		ratio int
		valid bool
	}{
		{"tiny.png", square.String(), 1, true},
		{"park.jpg", wide.String(), 3, true},
		{"any.jpeg", wide.String(), 0, true},
		{"wrong.png", wide.String(), 3, false},
		{"truncated.png", square.String()[:36], 1, false},
		{"wrong.jpg", wide.String(), 1, false},
		{"unsupported.gif", "GIF89a", 0, false},
		{"mark.svg", mark, 1, true},
		{"portrait.svg", mark, 3, false},
		{"decimal.svg", `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 0.3 0.1"/>`, 3, true},
		{"off-ratio.svg", `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 0.30001 0.1"/>`, 3, false},
		{"no-size.svg", `<svg xmlns="http://www.w3.org/2000/svg"/>`, 1, false},
		{"invalid.svg", `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1">`, 1, false},
		{"script.svg", `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"><script/></svg>`, 1, false},
		{"link.svg", `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"><path fill="url(https://example.com)"/></svg>`, 1, false},
		{"event.svg", `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1" onload="alert(1)"/>`, 1, false},
		{"style.svg", `<?xml-stylesheet href="remote"?><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"/>`, 1, false},
		{"two.svg", mark + mark, 1, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if err := checkImage(c.name, []byte(c.data), c.ratio); (err == nil) != c.valid {
				t.Fatalf("valid=%t, error=%v", c.valid, err)
			}
		})
	}
}
