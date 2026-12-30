package main

import (
	"bytes"
	"errors"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"slices"
)

// A picture is drawn on one flat colour that its subject does not use.
// A pixel's key says how much of that colour it holds, from 0 to 255.
type key func(r, g, b int) int

var keys = []key{
	func(r, g, b int) int { return max(0, min(r, b)-g) }, // magenta
	func(r, g, b int) int { return max(0, g-max(r, b)) }, // green
}

const (
	flat   = 180 // the least key of a ground
	fringe = 3   // pixels around the ground that may hold some of its colour
	solid  = 128 // the alpha that counts as the subject
)

func toNRGBA(src image.Image) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, src.Bounds().Dx(), src.Bounds().Dy()))
	draw.Draw(img, img.Bounds(), src, src.Bounds().Min, draw.Src)
	return img
}

// finish makes a picture as it was drawn into the one a pack holds, no wider than width, and returns its extension.
func finish(data []byte, background bool, width int) ([]byte, string, error) {
	c, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, "", err
	}
	if c.Width <= 0 || c.Height <= 0 || c.Width > (32<<20)/c.Height {
		return nil, "", errors.New("invalid or excessive pixel count")
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, "", err
	}
	img := toNRGBA(src)
	var b bytes.Buffer
	if background {
		err = jpeg.Encode(&b, shrink(stage(img), width), &jpeg.Options{Quality: 90})
		return b.Bytes(), ".jpg", err
	}
	if img.Opaque() {
		if err := clearGround(img); err != nil {
			return nil, "", err
		}
	}
	if img, err = stand(img); err != nil {
		return nil, "", err
	}
	err = png.Encode(&b, shrink(img, width))
	return b.Bytes(), ".png", err
}

// stage cuts a scene to 3:1. Its sky is worth less than its ground, so four fifths of the cut are taken from the top.
func stage(img *image.NRGBA) *image.NRGBA {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	tall := min(w/3, h)
	x, y := (w-3*tall)/2, (h-tall)*4/5
	return toNRGBA(img.SubImage(image.Rect(x, y, x+3*tall, y+tall)))
}

// clearGround makes the flat ground transparent. Only the ground and its fringe change, so a subject may hold related colours.
func clearGround(img *image.NRGBA) error {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	at := func(x, y int) []uint8 { i := img.PixOffset(x, y); return img.Pix[i : i+4 : i+4] }
	var held key
	var ground int
	for _, k := range keys {
		var edge []int
		add := func(x, y int) { p := at(x, y); edge = append(edge, k(int(p[0]), int(p[1]), int(p[2]))) }
		for x := range w {
			add(x, 0)
			add(x, h-1)
		}
		for y := range h {
			add(0, y)
			add(w-1, y)
		}
		slices.Sort(edge)
		middle := edge[len(edge)/2]
		if middle < flat {
			continue
		}
		if edge[len(edge)/200] < middle*3/4 { // a few stray pixels are noise
			return errors.New("the subject touches the picture's edge, or the ground is uneven")
		}
		held, ground = k, middle
	}
	if held == nil {
		return errors.New("the ground is neither transparent nor flat magenta or green")
	}
	level := make([]int, w*h)
	for y := range h {
		for x := range w {
			p := at(x, y)
			level[y*w+x] = held(int(p[0]), int(p[1]), int(p[2]))
		}
	}
	near := grow(level, w, h, ground/2)
	const least = 30 // below this a pixel holds none of the ground
	most := ground * 9 / 10
	for i, n := range level {
		if !near[i] || n <= least {
			continue
		}
		p := img.Pix[4*i : 4*i+4 : 4*i+4]
		p[3] = uint8(255 - 255*(min(n, most)-least)/(most-least))
		// What the ground lent to the edge is taken back.
		r, g, b := int(p[0]), int(p[1]), int(p[2])
		if r > g || b > g {
			p[0], p[2] = uint8(max(0, r-n)), uint8(max(0, b-n))
		} else {
			p[1] = uint8(max(0, g-n))
		}
	}
	return nil
}

// grow marks every pixel within the fringe of one at the level or above it.
func grow(level []int, w, h, least int) []bool {
	wide, near := make([]bool, w*h), make([]bool, w*h)
	for i, n := range level {
		if n >= least {
			x := i % w
			for d := max(-fringe, -x); d <= min(fringe, w-1-x); d++ {
				wide[i+d] = true
			}
		}
	}
	for i, on := range wide {
		if on {
			y := i / w
			for d := max(-fringe, -y); d <= min(fringe, h-1-y); d++ {
				near[i+d*w] = true
			}
		}
	}
	return near
}

// stand puts the subject on the lower edge of a square around it.
func stand(img *image.NRGBA) (*image.NRGBA, error) {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	columns, rows, whole := make([]int, w), make([]int, h), 0
	for y := range h {
		for x := range w {
			if img.Pix[img.PixOffset(x, y)+3] >= solid {
				columns[x]++
				rows[y]++
				whole++
			}
		}
	}
	if whole*200 < w*h {
		return nil, errors.New("there is no subject, or it is very small")
	}
	enough := func(n int) bool { return n >= 3 } // a stray pixel is noise
	x0, y0 := slices.IndexFunc(columns, enough), slices.IndexFunc(rows, enough)
	x1, y1 := w, h
	for !enough(columns[x1-1]) {
		x1--
	}
	for !enough(rows[y1-1]) {
		y1--
	}
	side := max(x1-x0, y1-y0) * 33 / 32 // a little air
	square := image.NewNRGBA(image.Rect(0, 0, side, side))
	left := (side - (x1 - x0)) / 2
	draw.Draw(square, image.Rect(left, side-(y1-y0), left+x1-x0, side), img, image.Pt(x0, y0), draw.Src)
	return square, nil
}

// shrink averages the pixels that fall together, weighted by their alpha. A smaller picture stays as it is.
func shrink(img *image.NRGBA, width int) *image.NRGBA {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	if w <= width {
		return img
	}
	height := width * h / w
	out := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			// Each output pixel covers w by h parts of a grid of w*width by h*height.
			var sum [3]int
			var alpha, area int
			for sy := y * h / height; sy*height < (y+1)*h; sy++ {
				tall := min((sy+1)*height, (y+1)*h) - max(sy*height, y*h)
				for sx := x * w / width; sx*width < (x+1)*w; sx++ {
					part := tall * (min((sx+1)*width, (x+1)*w) - max(sx*width, x*w))
					p := img.Pix[img.PixOffset(sx, sy):]
					a := part * int(p[3])
					area += part
					alpha += a
					for c := range sum {
						sum[c] += a * int(p[c])
					}
				}
			}
			if alpha > 0 {
				p := out.Pix[out.PixOffset(x, y):]
				for c := range sum {
					p[c] = uint8((sum[c] + alpha/2) / alpha)
				}
				p[3] = uint8((alpha + area/2) / area)
			}
		}
	}
	return out
}
