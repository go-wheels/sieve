package sieve

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"image"
	"io/fs"
	prng "math/rand/v2"
	"sync"

	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
	"golang.org/x/image/draw"
)

//go:embed assets/landscapes/*.svg
var illustrations embed.FS

// Render the embedded artwork once. Leave a margin for random framing.
var scenes = sync.OnceValues(func() ([]*image.RGBA, error) {
	return loadScenes(illustrations)
})

func loadScenes(assets fs.FS) ([]*image.RGBA, error) {
	files, err := fs.Glob(assets, "assets/landscapes/*.svg")
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, errors.New("sieve: no landscape SVGs found")
	}
	var images []*image.RGBA
	var failures []error
	for _, file := range files {
		img, err := renderScene(assets, file)
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", file, err))
			continue
		}
		images = append(images, img)
	}
	// A broken illustration shouldn't prevent the others from being used.
	if len(images) == 0 {
		return nil, errors.Join(failures...)
	}
	return images, nil
}

func renderScene(assets fs.FS, file string) (img *image.RGBA, err error) {
	data, err := fs.ReadFile(assets, file)
	if err != nil {
		return nil, err
	}
	// Keep parser or rasterizer panics local to this illustration.
	defer func() {
		if r := recover(); r != nil {
			img, err = nil, fmt.Errorf("SVG renderer: %v", r)
		}
	}()
	icon, err := oksvg.ReadIconStream(bytes.NewReader(data), oksvg.StrictErrorMode)
	if err != nil {
		return nil, err
	}
	if icon.ViewBox.W <= 0 || icon.ViewBox.H <= 0 {
		return nil, errors.New("invalid SVG dimensions")
	}
	const w, h = boardWidth + 40, boardHeight + 24
	img = image.NewRGBA(image.Rect(0, 0, w, h))
	icon.SetTarget(0, 0, w, h)
	icon.Draw(rasterx.NewDasher(w, h, rasterx.NewScannerGV(w, h, img, img.Bounds())), 1)
	if !img.Opaque() {
		return nil, errors.New("incomplete SVG background")
	}
	return img, nil
}

func landscape(rng *prng.Rand) (*image.RGBA, error) {
	images, err := scenes()
	if err != nil {
		return nil, err
	}
	img := frameScene(images[rng.IntN(len(images))], rng)
	tintScene(img, rng)
	return img, nil
}

func frameScene(scene *image.RGBA, rng *prng.Rand) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, boardWidth, boardHeight))
	crop := sceneCrop(scene.Bounds(), rng)
	draw.ApproxBiLinear.Scale(img, img.Bounds(), scene, crop, draw.Src, nil)
	if rng.IntN(2) == 1 {
		for y := range boardHeight {
			row := img.Pix[y*img.Stride:][:boardWidth*4]
			for l, r := 0, len(row)-4; l < r; l, r = l+4, r-4 {
				left, right := (*[4]byte)(row[l:]), (*[4]byte)(row[r:])
				*left, *right = *right, *left
			}
		}
	}
	return img
}

func sceneCrop(bounds image.Rectangle, rng *prng.Rand) image.Rectangle {
	// Keep some room to pan even at the widest zoom.
	w := boardWidth + rng.IntN(25)
	h := (w*boardHeight + boardWidth/2) / boardWidth
	x := rng.IntN(bounds.Dx() - w + 1)
	y := rng.IntN(bounds.Dy() - h + 1)
	return image.Rect(x, y, x+w, y+h).Add(bounds.Min)
}

func tintScene(img *image.RGBA, rng *prng.Rand) {
	warmth := rng.IntN(33) - 16
	tint := [3]int{warmth, rng.IntN(17) - 8, -warmth}
	for i := 0; i < len(img.Pix); i += 4 {
		grain := rng.IntN(9) - 4
		for ch := range 3 {
			img.Pix[i+ch] = uint8(max(0, min(255, int(img.Pix[i+ch])+tint[ch]+grain)))
		}
	}
}
