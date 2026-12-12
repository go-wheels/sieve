package sieve

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	prng "math/rand/v2"
)

const (
	boardWidth  = 320
	boardHeight = 172
	pieceSize   = 60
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

func newPuzzle() (puzzle, int, error) {
	var seed [32]byte
	rand.Read(seed[:])
	rng := prng.New(prng.NewChaCha8(seed))
	backgroundImage, err := landscape(rng)
	if err != nil {
		return puzzle{}, 0, err
	}
	// Keep the cutout clear of the piece at its starting position.
	targetX := pieceSize + rng.IntN(boardWidth-2*pieceSize-6)
	pieceY := 5 + rng.IntN(boardHeight-pieceSize-10)
	shape := pieceShapes[rng.IntN(len(pieceShapes))]
	if rng.IntN(2) == 0 {
		shape = shape.mirrored
	}
	piece := cutPiece(backgroundImage, targetX, pieceY, shape)
	backgroundDataURL, err := pngDataURL(backgroundImage)
	if err != nil {
		return puzzle{}, 0, err
	}
	pieceDataURL, err := pngDataURL(piece)
	return puzzle{ID: rand.Text(), Background: backgroundDataURL, Piece: pieceDataURL, Width: boardWidth, Height: boardHeight, PieceSize: pieceSize, PieceY: pieceY}, targetX, err
}

func cutPiece(backgroundImage *image.RGBA, targetX, pieceY int, mask pieceShape) *image.NRGBA {
	piece := image.NewNRGBA(image.Rect(0, 0, pieceSize, pieceSize))
	paper := color.RGBA{250, 247, 236, 255}
	ink := color.RGBA{18, 27, 32, 255}
	for y := 0; y < pieceSize; y++ {
		for x := 0; x < pieceSize; x++ {
			a := mask(x, y)
			if a == 0 {
				continue
			}
			c := backgroundImage.RGBAAt(targetX+x, pieceY+y)
			lowerRight := min(a, mask(x+1, y), mask(x, y+1))
			interior := min(lowerRight, mask(x-1, y), mask(x, y-1))
			face := mix(c, paper, 215*int(a-interior)/int(a))
			piece.SetNRGBA(x, y, color.NRGBA{face.R, face.G, face.B, a})

			// Outline the whole recess and give its lower lip a brighter highlight.
			slot := mix(c, ink, 145)
			rim := (180*int(a-interior) + 32*int(a-lowerRight)) / int(a)
			slot = mix(slot, paper, rim)
			backgroundImage.SetRGBA(targetX+x, pieceY+y, mix(c, slot, int(a)))
		}
	}
	return piece
}

func mix(a, b color.RGBA, amount int) color.RGBA {
	channel := func(from, to uint8) uint8 {
		return uint8((int(from)*(255-amount) + int(to)*amount + 127) / 255)
	}
	return color.RGBA{channel(a.R, b.R), channel(a.G, b.G), channel(a.B, b.B), 255}
}

func pngDataURL(img image.Image) (string, error) {
	var buf bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := encoder.Encode(&buf, img); err != nil {
		return "", err
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}
