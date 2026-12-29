package assets

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"path"
	"regexp"
	"strconv"
	"strings"
)

// A zero ratio means the ID is newer than this manifest.
func checkImage(name string, data []byte, ratio int) error {
	ext := path.Ext(name)
	if ext == ".svg" {
		return checkSVG(data, ratio)
	}
	if ext == ".jpg" {
		ext = ".jpeg"
	}
	if ext != ".png" && ext != ".jpeg" {
		return fmt.Errorf("unsupported extension %q", ext)
	}
	c, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return err
	}
	if "."+format != ext {
		return fmt.Errorf("extension does not match %s", format)
	}
	if c.Height <= 0 || c.Width <= 0 || c.Width > (16<<20)/c.Height {
		return fmt.Errorf("invalid or excessive pixel count")
	}
	if ratio != 0 && c.Width != ratio*c.Height {
		return fmt.Errorf("expected %d:1, got %dx%d", ratio, c.Width, c.Height)
	}
	_, _, err = image.Decode(bytes.NewReader(data))
	return err
}

var paint = regexp.MustCompile(`^(none|[a-zA-Z]+|#[0-9a-fA-F]{3,8})$`)

// Accept a small drawing vocabulary. Never interpret CSS, links or active content.
func checkSVG(data []byte, ratio int) error {
	d := xml.NewDecoder(bytes.NewReader(data))
	depth := 0
	seen := false
	for {
		token, err := d.Token()
		if err == io.EOF && seen && depth == 0 {
			return nil
		}
		if err != nil {
			return fmt.Errorf("invalid SVG: %w", err)
		}
		switch t := token.(type) {
		case xml.StartElement:
			if t.Name.Space != "http://www.w3.org/2000/svg" {
				return fmt.Errorf("expected SVG namespace")
			}
			if depth == 0 {
				if seen || t.Name.Local != "svg" {
					return fmt.Errorf("expected a single svg root")
				}
				seen = true
			} else {
				switch t.Name.Local {
				case "g", "path", "circle", "ellipse", "rect", "line", "polyline", "polygon":
				default:
					return fmt.Errorf("unsupported SVG element %q", t.Name.Local)
				}
			}
			var box string
			for _, a := range t.Attr {
				if a.Name.Space != "" {
					return fmt.Errorf("namespaced SVG attribute")
				}
				switch a.Name.Local {
				case "xmlns":
				case "viewBox":
					box = a.Value
				case "fill", "stroke":
					if !paint.MatchString(a.Value) {
						return fmt.Errorf("unsupported SVG paint")
					}
				case "x", "y", "x1", "y1", "x2", "y2", "cx", "cy", "r", "rx", "ry", "width", "height", "d", "points", "transform",
					"fill-rule", "stroke-width", "stroke-linecap", "stroke-linejoin", "stroke-opacity", "fill-opacity", "opacity":
				default:
					return fmt.Errorf("unsupported SVG attribute %q", a.Name.Local)
				}
			}
			if depth == 0 {
				parts := strings.Fields(box)
				if len(parts) != 4 {
					return fmt.Errorf("expected SVG viewBox")
				}
				var v [4]float64
				for i, p := range parts {
					n, err := strconv.ParseFloat(p, 64)
					if err != nil || math.IsInf(n, 0) || math.IsNaN(n) {
						return fmt.Errorf("invalid SVG viewBox")
					}
					v[i] = n
				}
				if v[2] <= 0 || v[3] <= 0 || ratio != 0 && math.Abs(v[2]-float64(ratio)*v[3]) > 1e-9*v[2] {
					return fmt.Errorf("invalid SVG viewBox dimensions")
				}
			}
			depth++
		case xml.EndElement:
			depth--
		case xml.Comment:
		case xml.CharData:
			if len(bytes.TrimSpace(t)) != 0 {
				return fmt.Errorf("unexpected SVG text")
			}
		case xml.ProcInst:
			if t.Target != "xml" || seen {
				return fmt.Errorf("unexpected SVG processing instruction")
			}
		default:
			return fmt.Errorf("unsupported SVG directive")
		}
	}
}
