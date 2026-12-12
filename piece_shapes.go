package sieve

import (
	"image"
	"image/color"
)

// A shape returns pixel coverage from transparent (0) to solid (255).
type pieceShape func(x, y int) uint8

func (s pieceShape) mirrored(x, y int) uint8 { return s(pieceSize-1-x, y) }

type edge int

const (
	socket edge = -1
	flat   edge = 0
	tab    edge = 1
)

// Edges run clockwise from the top.
var pieceShapes = [...]pieceShape{
	jigsaw(tab, socket, flat, flat),
	jigsaw(flat, tab, socket, socket),
	jigsaw(socket, tab, tab, flat),
	jigsaw(tab, socket, tab, socket),
	jigsaw(socket, socket, tab, tab),
	jigsaw(flat, flat, tab, tab),
}

// Half-widths of a connector at successive depths, from shoulder to crown.
// Interpolating squared widths keeps the tip of the lobe round.
var lobeWidths = [...]float64{7.0, 3.8, 3.2, 3.6, 4.6, 5.2, 5.3, 4.9, 3.9, 0}

func inConnector(e edge, along, outward float64) bool {
	depth := outward * float64(e)
	if e == flat || depth < 0 || depth >= float64(len(lobeWidths)-1) {
		return false
	}
	i := int(depth)
	a, b := lobeWidths[i], lobeWidths[i+1]
	return along*along <= a*a+(b*b-a*a)*(depth-float64(i))
}

func jigsaw(top, right, bottom, left edge) pieceShape {
	// Sample the original 50-unit design so tabs, sockets and corners scale together.
	const designSize = 50.0
	const scale = designSize / pieceSize
	margin := func(e edge) float64 {
		if e == tab {
			return 12
		}
		return 5
	}
	x0, x1 := margin(left), designSize-margin(right)
	y0, y1 := margin(top), designSize-margin(bottom)
	cx, cy := (x0+x1)/2, (y0+y1)/2
	contains := func(x, y float64) bool {
		x, y = x*scale, y*scale
		switch {
		case inConnector(top, x-cx+1.5, y0-y):
			return top == tab
		case inConnector(right, y-cy-1, x-x1):
			return right == tab
		case inConnector(bottom, x-cx-1.5, y-y1):
			return bottom == tab
		case inConnector(left, y-cy+1, x0-x):
			return left == tab
		}
		const radius = 3.5
		dx := max(x0+radius-x, 0, x-(x1-radius))
		dy := max(y0+radius-y, 0, y-(y1-radius))
		return dx*dx+dy*dy <= radius*radius
	}

	// Rasterize each design once. Both images then use the same soft edge.
	const samples = 4
	mask := image.NewAlpha(image.Rect(0, 0, pieceSize, pieceSize))
	for y := range pieceSize {
		for x := range pieceSize {
			covered := 0
			for sy := range samples {
				for sx := range samples {
					if contains(float64(x)+(float64(sx)+0.5)/samples, float64(y)+(float64(sy)+0.5)/samples) {
						covered++
					}
				}
			}
			mask.SetAlpha(x, y, color.Alpha{A: uint8((covered*255 + samples*samples/2) / (samples * samples))})
		}
	}
	return func(x, y int) uint8 { return mask.AlphaAt(x, y).A }
}
