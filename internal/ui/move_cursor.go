package ui

import (
	"image"
	"image/color"
)

type imageCursor struct {
	image    image.Image
	hotspotX int
	hotspotY int
}

func (c *imageCursor) Image() (image.Image, int, int) {
	return c.image, c.hotspotX, c.hotspotY
}

var sessionMoveCursor = &imageCursor{
	image:    newMoveCursorImage(),
	hotspotX: 12,
	hotspotY: 12,
}

func newMoveCursorImage() image.Image {
	const (
		size        = 24
		samples     = 4
		outlineSize = 0.8
	)
	result := image.NewNRGBA(image.Rect(0, 0, size, size))
	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			insideSamples := 0
			outlineSamples := 0
			for sy := 0; sy < samples; sy++ {
				for sx := 0; sx < samples; sx++ {
					x := float64(px) + (float64(sx)+0.5)/samples
					y := float64(py) + (float64(sy)+0.5)/samples
					inside := insideMoveCursor(x, y)
					if inside {
						insideSamples++
					}
					if inside || nearMoveCursor(x, y, outlineSize) {
						outlineSamples++
					}
				}
			}
			fillAlpha := float64(insideSamples) / (samples * samples)
			outlineAlpha := float64(outlineSamples) / (samples * samples)
			alpha := fillAlpha + outlineAlpha*(1-fillAlpha)
			if alpha == 0 {
				continue
			}
			// A black arrow with a white edge stays visible on both light and dark rows.
			white := outlineAlpha * (1 - fillAlpha)
			channel := uint8(255 * white / alpha)
			result.SetNRGBA(px, py, color.NRGBA{R: channel, G: channel, B: channel, A: uint8(255 * alpha)})
		}
	}
	return result
}

func nearMoveCursor(x, y, radius float64) bool {
	for _, offset := range [][2]float64{
		{-radius, 0}, {radius, 0}, {0, -radius}, {0, radius},
		{-radius, -radius}, {-radius, radius}, {radius, -radius}, {radius, radius},
	} {
		if insideMoveCursor(x+offset[0], y+offset[1]) {
			return true
		}
	}
	return false
}

func insideMoveCursor(x, y float64) bool {
	if x >= 7.5 && x <= 16.5 && y >= 10.5 && y <= 13.5 {
		return true
	}
	if x >= 10.5 && x <= 13.5 && y >= 7.5 && y <= 16.5 {
		return true
	}
	return insideTriangle(x, y, 2.5, 12, 8.5, 8.5, 8.5, 15.5) ||
		insideTriangle(x, y, 21.5, 12, 15.5, 8.5, 15.5, 15.5) ||
		insideTriangle(x, y, 12, 2.5, 8.5, 8.5, 15.5, 8.5) ||
		insideTriangle(x, y, 12, 21.5, 8.5, 15.5, 15.5, 15.5)
}

func insideTriangle(px, py, ax, ay, bx, by, cx, cy float64) bool {
	d1 := (px-bx)*(ay-by) - (ax-bx)*(py-by)
	d2 := (px-cx)*(by-cy) - (bx-cx)*(py-cy)
	d3 := (px-ax)*(cy-ay) - (cx-ax)*(py-ay)
	hasNegative := d1 < 0 || d2 < 0 || d3 < 0
	hasPositive := d1 > 0 || d2 > 0 || d3 > 0
	return !(hasNegative && hasPositive)
}
