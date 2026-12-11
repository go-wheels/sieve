package sieve

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	prng "math/rand/v2"
)

const (
	boardWidth  = 320
	boardHeight = 172
	pieceSize   = 50
)

type puzzle struct {
	ID         string `json:"id"`
	Background string `json:"background"`
	Piece      string `json:"piece"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	PieceSize  int    `json:"pieceSize"`
	PieceY     int    `json:"pieceY"`
}

func landscape(rng *prng.Rand) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, boardWidth, boardHeight))
	palettes := [][5]color.RGBA{
		{{236, 219, 182, 255}, {252, 209, 132, 255}, {143, 161, 147, 255}, {81, 124, 118, 255}, {43, 82, 82, 255}},
		{{234, 207, 185, 255}, {255, 222, 158, 255}, {192, 142, 129, 255}, {149, 98, 96, 255}, {89, 69, 85, 255}},
		{{203, 221, 229, 255}, {248, 226, 173, 255}, {153, 169, 193, 255}, {107, 132, 163, 255}, {68, 93, 124, 255}},
	}
	palette := palettes[rng.IntN(len(palettes))]
	sunX, sunY := 30+rng.IntN(boardWidth-60), 22+rng.IntN(26)
	var phases [3]float64
	for i := range phases {
		phases[i] = rng.Float64() * 2 * math.Pi
	}
	for x := 0; x < boardWidth; x++ {
		var ridgeHeights [3]int
		for i, phase := range phases {
			ridgeHeights[i] = 67 + 30*i + int(15*math.Sin(float64(x)/39+phase)+8*math.Sin(float64(x)/17+2*phase))
		}
		for y := 0; y < boardHeight; y++ {
			c := palette[0]
			if (x-sunX)*(x-sunX)+(y-sunY)*(y-sunY) < 300 {
				c = palette[1]
			}
			for i, h := range ridgeHeights {
				if y >= h {
					c = palette[i+2]
				}
			}
			grain := rng.IntN(9) - 4
			c.R, c.G, c.B = tint(c.R, grain), tint(c.G, grain), tint(c.B, grain)
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

func tint(c uint8, amount int) uint8 { return uint8(max(0, min(255, int(c)+amount))) }

func newPuzzle() (puzzle, int, error) {
	var seed [32]byte
	rand.Read(seed[:])
	rng := prng.New(prng.NewChaCha8(seed))
	backgroundImage := landscape(rng)
	targetX := 48 + rng.IntN(boardWidth-pieceSize-54)
	pieceY := 5 + rng.IntN(boardHeight-pieceSize-10)
	mirror := rng.IntN(2) == 0
	containsPixel := func(x, y int) bool {
		if mirror {
			x = pieceSize - 1 - x
		}
		core := x >= 4 && x <= 39 && y >= 10 && y <= 45
		tab := (x-22)*(x-22)+(y-10)*(y-10) <= 64
		side := (x-39)*(x-39)+(y-28)*(y-28) <= 64
		notch := (x-4)*(x-4)+(y-30)*(y-30) < 49
		return (core || tab || side) && !notch
	}
	piece := image.NewNRGBA(image.Rect(0, 0, pieceSize, pieceSize))
	for y := 0; y < pieceSize; y++ {
		for x := 0; x < pieceSize; x++ {
			if !containsPixel(x, y) {
				continue
			}
			c := backgroundImage.RGBAAt(targetX+x, pieceY+y)
			outline := !containsPixel(x-1, y) || !containsPixel(x+1, y) || !containsPixel(x, y-1) || !containsPixel(x, y+1)
			if outline {
				piece.Set(x, y, color.White)
			} else {
				piece.Set(x, y, c)
			}
			shadow := color.RGBA{c.R / 2, c.G / 2, c.B / 2, 255}
			if outline {
				shadow = color.RGBA{235, 230, 211, 255}
			}
			backgroundImage.SetRGBA(targetX+x, pieceY+y, shadow)
		}
	}
	pngDataURL := func(img draw.Image) (string, error) {
		var buf bytes.Buffer
		encoder := png.Encoder{CompressionLevel: png.BestSpeed}
		if err := encoder.Encode(&buf, img); err != nil {
			return "", err
		}
		return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
	}
	backgroundDataURL, err := pngDataURL(backgroundImage)
	if err != nil {
		return puzzle{}, 0, err
	}
	pieceDataURL, err := pngDataURL(piece)
	return puzzle{ID: rand.Text(), Background: backgroundDataURL, Piece: pieceDataURL, Width: boardWidth, Height: boardHeight, PieceSize: pieceSize, PieceY: pieceY}, targetX, err
}
