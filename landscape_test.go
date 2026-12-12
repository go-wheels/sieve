package sieve

import (
	"bytes"
	"image"
	"image/color"
	"io/fs"
	prng "math/rand/v2"
	"strings"
	"testing"
	"testing/fstest"
)

func BenchmarkLandscape(b *testing.B) {
	if _, err := scenes(); err != nil {
		b.Fatal(err)
	}
	rng := prng.New(prng.NewPCG(11, 23))
	b.ReportAllocs()
	for b.Loop() {
		if _, err := landscape(rng); err != nil {
			b.Fatal(err)
		}
	}
}

func TestSceneCoverageAndVariation(t *testing.T) {
	files, err := fs.Glob(illustrations, "assets/landscapes/*.svg")
	if err != nil {
		t.Fatal(err)
	}
	images, err := scenes()
	if err != nil {
		t.Fatal(err)
	}
	if len(images) < 2 || len(images) != len(files) {
		t.Fatalf("loaded %d of %d illustrations", len(images), len(files))
	}
	for i, scene := range images {
		original := bytes.Clone(scene.Pix)
		var previous []byte
		for seed := range uint64(3) {
			rng := prng.New(prng.NewPCG(seed, 0))
			img := frameScene(scene, rng)
			if img.Bounds() != image.Rect(0, 0, boardWidth, boardHeight) || !img.Opaque() || bytes.Equal(previous, img.Pix) {
				t.Fatalf("%s produced an incomplete or repeated frame", files[i])
			}
			previous = bytes.Clone(img.Pix)
			tintScene(img, rng)
		}
		if !bytes.Equal(original, scene.Pix) {
			t.Fatalf("framing modified cached scene %s", files[i])
		}
	}
}

func TestFrameSceneGeometry(t *testing.T) {
	// Encode coordinates in the source so the output reveals the actual crop.
	scene := image.NewRGBA(image.Rect(0, 0, 360, 196))
	for y := range scene.Bounds().Dy() {
		for x := range scene.Bounds().Dx() {
			scene.SetRGBA(x, y, color.RGBA{R: uint8(x / 2), G: uint8(y), A: 255})
		}
	}
	rng := prng.New(prng.NewPCG(11, 23))
	var normal, mirrored, panX, panY, zoom bool
	var x0, y0, span0 int
	for i := range 32 {
		frame := frameScene(scene, rng)
		a, b := frame.RGBAAt(0, 0), frame.RGBAAt(boardWidth-1, 0)
		normal = normal || a.R < b.R
		mirrored = mirrored || a.R > b.R
		x, y := int(min(a.R, b.R)), int(a.G)
		span := int(max(a.R, b.R)) - x
		if i == 0 {
			x0, y0, span0 = x, y, span
		}
		panX = panX || x != x0
		panY = panY || y != y0
		zoom = zoom || span > span0+1 || span < span0-1
	}
	if !normal || !mirrored || !panX || !panY || !zoom {
		t.Fatalf("normal=%t mirrored=%t panX=%t panY=%t zoom=%t", normal, mirrored, panX, panY, zoom)
	}
}

func TestLoadScenesFailures(t *testing.T) {
	assets := fstest.MapFS{}
	if _, err := loadScenes(assets); err == nil {
		t.Fatal("empty collection accepted")
	}
	assets["assets/landscapes/broken.svg"] = &fstest.MapFile{Data: []byte("<svg>")}
	if _, err := loadScenes(assets); err == nil || !strings.Contains(err.Error(), "broken.svg") {
		t.Fatalf("expected error naming broken illustration, got %v", err)
	}
	assets["assets/landscapes/valid.svg"] = &fstest.MapFile{Data: []byte(`<svg viewBox="0 0 360 196"><rect width="360" height="196" fill="#abcdef"/></svg>`)}
	images, err := loadScenes(assets)
	if err != nil || len(images) != 1 || !images[0].Opaque() {
		t.Fatalf("expected one usable scene, got %d, err=%v", len(images), err)
	}
}
