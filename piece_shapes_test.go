package sieve

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"testing"
)

func TestDistinctPieceShapes(t *testing.T) {
	seen := make(map[[pieceSize][pieceSize]uint8]int)
	for i, shape := range pieceShapes {
		var mask [pieceSize][pieceSize]uint8
		for y := range pieceSize {
			for x := range pieceSize {
				mask[y][x] = shape(x, y)
			}
		}
		if previous, ok := seen[mask]; ok {
			t.Fatalf("shapes %d and %d have identical masks", previous, i)
		}
		seen[mask] = i
	}
	if len(seen) < 6 {
		t.Fatalf("got %d distinct shapes, want at least 6", len(seen))
	}
}

func TestDarkCutoutRim(t *testing.T) {
	luminance := func(c color.RGBA) float64 {
		linear := func(channel uint8) float64 {
			v := float64(channel) / 255
			if v <= 0.04045 {
				return v / 12.92
			}
			return math.Pow((v+0.055)/1.055, 2.4)
		}
		return 0.2126*linear(c.R) + 0.7152*linear(c.G) + 0.0722*linear(c.B)
	}
	// A square fixture isolates edge lighting from the choice of jigsaw shape.
	box := image.Rect(5, 5, pieceSize-5, pieceSize-5)
	lo, mid, hi := box.Min.X, pieceSize/2, box.Max.X-1
	mask := func(x, y int) uint8 {
		if image.Pt(x, y).In(box) {
			return 255
		}
		return 0
	}
	for _, ground := range []color.RGBA{{43, 82, 82, 255}, {87, 99, 131, 255}} {
		img := image.NewRGBA(image.Rect(0, 0, pieceSize, pieceSize))
		draw.Draw(img, img.Bounds(), image.NewUniform(ground), image.Point{}, draw.Src)
		cutPiece(img, 0, 0, mask)
		for _, p := range []image.Point{{mid, lo}, {lo, mid}, {mid, hi}, {hi, mid}} {
			contrast := (luminance(img.RGBAAt(p.X, p.Y)) + 0.05) / (luminance(ground) + 0.05)
			if contrast < 3 {
				t.Errorf("rim at %v on %v: contrast %.2f, want at least 3", p, ground, contrast)
			}
		}
		if luminance(img.RGBAAt(mid, hi)) <= luminance(img.RGBAAt(mid, lo)) {
			t.Error("lower lip lost its highlight")
		}
	}
}

func TestPieceFitsCutout(t *testing.T) {
	const left, top = 7, 3
	source := func(x, y int) color.RGBA { return color.RGBA{uint8(x + 80), uint8(y + 50), 160, 255} }
	for i, shape := range pieceShapes {
		for _, mask := range []pieceShape{shape, shape.mirrored} {
			bg := image.NewRGBA(image.Rect(0, 0, left+pieceSize+2, top+pieceSize+2))
			for y := range bg.Bounds().Dy() {
				for x := range bg.Bounds().Dx() {
					bg.SetRGBA(x, y, source(x, y))
				}
			}
			piece := cutPiece(bg, left, top, mask)
			if mask(pieceSize/2, pieceSize/2) != 255 {
				t.Fatalf("shape %d is missing its centre", i)
			}
			var softEdge bool
			for y := range bg.Bounds().Dy() {
				for x := range bg.Bounds().Dx() {
					px, py := x-left, y-top
					a := mask(px, py)
					if a > 0 && (px <= 0 || py <= 0 || px >= pieceSize-1 || py >= pieceSize-1) {
						t.Fatalf("shape %d reaches the canvas edge at (%d,%d)", i, px, py)
					}
					c := piece.NRGBAAt(px, py)
					original := source(x, y)
					if c.A != a || (bg.RGBAAt(x, y) != original) != (a > 0) {
						t.Fatalf("shape %d and cutout disagree at (%d,%d)", i, px, py)
					}
					softEdge = softEdge || (a > 0 && a < 255)
					if min(a, mask(px+1, py), mask(px-1, py), mask(px, py-1), mask(px, py+1)) == 255 && c != color.NRGBA(original) {
						t.Fatalf("shape %d lost the source texture at (%d,%d)", i, px, py)
					}
				}
			}
			if !softEdge {
				t.Fatalf("shape %d has no antialiased edge", i)
			}
		}
	}
}
