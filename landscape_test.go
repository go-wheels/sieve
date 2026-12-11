package sieve

import (
	"bytes"
	"image"
	prng "math/rand/v2"
	"testing"
)

func BenchmarkPineForest(b *testing.B) {
	img := image.NewRGBA(image.Rect(0, 0, boardWidth, boardHeight))
	rng := prng.New(prng.NewPCG(11, 23))
	b.ReportAllocs()
	for b.Loop() {
		pineForest(img, rng)
	}
}

func TestSceneCoverageAndVariation(t *testing.T) {
	for i, scene := range scenes {
		var previous []byte
		for seed := range uint64(3) {
			img := image.NewRGBA(image.Rect(0, 0, boardWidth, boardHeight))
			scene(img, prng.New(prng.NewPCG(seed, 0)))
			for alpha := 3; alpha < len(img.Pix); alpha += 4 {
				if img.Pix[alpha] != 255 {
					t.Fatalf("scene %d left a transparent pixel at %v", i, image.Pt((alpha/4)%boardWidth, alpha/img.Stride))
				}
			}
			if bytes.Equal(previous, img.Pix) {
				t.Fatalf("scene %d repeated the same drawing for consecutive seeds", i)
			}
			previous = img.Pix
		}
	}
}
