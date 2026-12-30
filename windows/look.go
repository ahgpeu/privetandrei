// SPDX-License-Identifier: MIT

package main

// The round button of the phones' main screen, drawn here because Windows' own circles have
// jagged edges.

import (
	"image"
	"image/color"
	"math"
)

// powerButton is a disc of size×size pixels with the power sign, over the window's colour.
func powerButton(size int, back, disc, sign color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	c, r := float64(size)/2, float64(size)/2-1
	arc, thick := r*0.36, r*0.045
	for y := range size {
		for x := range size {
			dx, dy := float64(x)+0.5-c, float64(y)+0.5-c
			d := math.Hypot(dx, dy)
			p := mix(back, disc, r-d+0.5)
			ring := math.Abs(d-arc) - thick
			if dy < 0 && math.Abs(dx) < -dy*0.75 { // the gap at the top
				ring = 1
			}
			bar := max(math.Abs(dx)-thick, math.Abs(dy+arc*0.62)-arc*0.55)
			img.SetRGBA(x, y, mix(p, sign, 0.5-min(ring, bar)))
		}
	}
	return img
}

func mix(a, b color.RGBA, t float64) color.RGBA {
	t = min(max(t, 0), 1)
	f := func(x, y uint8) uint8 { return uint8(math.Round(float64(x) + (float64(y)-float64(x))*t)) }
	return color.RGBA{f(a.R, b.R), f(a.G, b.G), f(a.B, b.B), 255}
}
