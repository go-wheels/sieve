package sieve

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	prng "math/rand/v2"
)

var scenes = [...]func(*image.RGBA, *prng.Rand){mountains, pineForest, sailingBay, waterfront}

func landscape(rng *prng.Rand) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, boardWidth, boardHeight))
	scenes[rng.IntN(len(scenes))](img, rng)
	for i := 0; i < len(img.Pix); i += 4 {
		grain := rng.IntN(9) - 4
		for ch := range 3 {
			img.Pix[i+ch] = uint8(max(0, min(255, int(img.Pix[i+ch])+grain)))
		}
	}
	return img
}

func brush(hex uint32) *image.Uniform {
	return image.NewUniform(color.RGBA{uint8(hex >> 16), uint8(hex >> 8), uint8(hex), 255})
}

func rect(img *image.RGBA, x, y, w, h int, c *image.Uniform) {
	draw.Draw(img, image.Rect(x, y, x+w, y+h), c, image.Point{}, draw.Src)
}

func disc(img *image.RGBA, x, y, r int, c *image.Uniform) {
	for dy := -r; dy <= r; dy++ {
		dx := int(math.Sqrt(float64(r*r - dy*dy)))
		rect(img, x-dx, y+dy, 2*dx+1, 1, c)
	}
}

func triangle(img *image.RGBA, tipX, tipY, left, right, baseY int, c *image.Uniform) {
	for y := tipY; y <= baseY; y++ {
		from := tipX + (left-tipX)*(y-tipY)/(baseY-tipY)
		to := tipX + (right-tipX)*(y-tipY)/(baseY-tipY)
		rect(img, from, y, to-from+1, 1, c)
	}
}

func mountains(img *image.RGBA, rng *prng.Rand) {
	palettes := [...][5]uint32{
		{0xecdbb6, 0xfcd184, 0x8fa193, 0x517c76, 0x2b5252},
		{0xeacfb9, 0xffde9e, 0xc08e81, 0x956260, 0x594555},
		{0xcbdde5, 0xf8e2ad, 0x99a9c1, 0x6b84a3, 0x445d7c},
	}
	p := palettes[rng.IntN(len(palettes))]
	rect(img, 0, 0, boardWidth, boardHeight, brush(p[0]))
	disc(img, 30+rng.IntN(boardWidth-60), 22+rng.IntN(26), 17, brush(p[1]))
	for i, ink := range p[2:] {
		c := brush(ink)
		phase := rng.Float64() * 2 * math.Pi
		for x := range boardWidth {
			y := 67 + 30*i + int(15*math.Sin(float64(x)/39+phase)+8*math.Sin(float64(x)/17+2*phase))
			rect(img, x, y, 1, boardHeight-y, c)
		}
	}
}

func pineForest(img *image.RGBA, rng *prng.Rand) {
	sky, moon := brush(0x576383), brush(0xffe9b7)
	rect(img, 0, 0, boardWidth, boardHeight, sky)
	for range 50 {
		x, y := rng.IntN(boardWidth), rng.IntN(89)
		rect(img, x, y, 1+rng.IntN(2), 1, moon)
	}
	x, y := 26+rng.IntN(boardWidth-52), 27+rng.IntN(17)
	disc(img, x, y, 15, moon)
	disc(img, x+7, y-5, 14, sky)
	for layer, ink := range [...]uint32{0x8696a4, 0x526f79, 0x294d57} {
		c := brush(ink)
		phase := rng.Float64() * 2 * math.Pi
		ground := func(x int) int {
			return 97 + 31*layer + int(10*math.Sin(float64(x)/54+phase))
		}
		for x := range boardWidth {
			y := ground(x)
			rect(img, x, y, 1, boardHeight-y, c)
		}
		for x := -20; x < boardWidth+20; {
			base := ground(x) + 2
			height := 13 + rng.IntN(18) + layer*(8+rng.IntN(17))
			width := height / 4
			rect(img, x-1, base-height/4, 3, height/4+1, c)
			triangle(img, x, base-height, x-width/2, x+width/2, base-height/2, c)
			triangle(img, x, base-height*4/5, x-width*3/4, x+width*3/4, base-height/3, c)
			triangle(img, x, base-height*3/5, x-width, x+width, base-height/9, c)
			x += width + rng.IntN(10+9*layer)
		}
	}
}

func sailingBay(img *image.RGBA, rng *prng.Rand) {
	sky, foam := brush(0xbadbd5), brush(0xf9ecd2)
	rect(img, 0, 0, boardWidth, boardHeight, sky)
	for i := range 4 {
		x, y := i*85+rng.IntN(32)-10, 17+rng.IntN(41)
		rect(img, x, y, 22+rng.IntN(27), 2, foam)
		rect(img, x+9, y-3, 10+rng.IntN(14), 3, foam)
	}
	horizon := 84 + rng.IntN(12)
	phase := rng.Float64() * 2 * math.Pi
	shore := brush(0x88aaa7)
	for x := range boardWidth {
		h := 9 + int(6*math.Sin(float64(x)/35+phase)+3*math.Sin(float64(x)/13))
		rect(img, x, horizon-h, 1, h+1, shore)
	}
	rect(img, 0, horizon, boardWidth, boardHeight-horizon, brush(0x448b94))
	ripple := brush(0x8dbfb7)
	for range 115 {
		x, y := rng.IntN(boardWidth), horizon+rng.IntN(boardHeight-horizon)
		rect(img, x, y, 2+rng.IntN(12), 1, ripple)
	}
	mast := 50 + rng.IntN(57)
	if rng.IntN(2) == 0 {
		mast = boardWidth - mast
	}
	sailboat(img, boardWidth-mast+rng.IntN(25)-12, horizon+14, 24+rng.IntN(7))
	sailboat(img, mast, horizon+46+rng.IntN(12), 57+rng.IntN(16))
}

func sailboat(img *image.RGBA, mast, deck, height int) {
	hull := brush(0x375461)
	rect(img, mast, deck-height, 1, height, hull)
	triangle(img, mast-2, deck-height, mast-height/2, mast-2, deck-4, brush(0xffefca))
	triangle(img, mast+3, deck-height*3/4, mast+3, mast+height/3, deck-4, brush(0xd6805e))
	for y := range max(3, height/10) {
		rect(img, mast-height/2+y, deck+y, height-2*y, 1, hull)
	}
	rect(img, mast-height/3, deck+height/10+3, height/2, 1, brush(0x98c9be))
}

func waterfront(img *image.RGBA, rng *prng.Rand) {
	sky, glow := brush(0xeab5a1), brush(0xffdfa1)
	rect(img, 0, 0, boardWidth, boardHeight, sky)
	x, y := 35+rng.IntN(boardWidth-70), 40+rng.IntN(22)
	disc(img, x, y, 24, glow)
	rect(img, x-24, y+9, 49, 2, sky)
	rect(img, x-24, y+16, 49, 3, sky)
	quay := 121 + rng.IntN(9)
	for layer, ink := range [...]uint32{0xb18792, 0x62596f} {
		c := brush(ink)
		for x := -8; x < boardWidth; {
			w := 12 + rng.IntN(17) + layer*5
			roof := 37 + 25*layer + rng.IntN(43)
			rect(img, x, roof, w, quay-roof, c)
			if rng.IntN(3) == 0 {
				rect(img, x+w/4, roof-5, w/2, 6, c)
				rect(img, x+w/2, roof-12, 1, 8, c)
			}
			if layer == 1 {
				for wy := roof + 6; wy < quay-4; wy += 8 {
					for wx := x + 4; wx < x+w-3; wx += 7 {
						if rng.IntN(3) == 0 {
							rect(img, wx, wy, 3, 3, glow)
						}
					}
				}
			}
			x += w + 2 + rng.IntN(5)
		}
	}
	rect(img, 0, quay-3, boardWidth, 4, brush(0x574f63))
	rect(img, 0, quay+1, boardWidth, boardHeight-quay-1, brush(0x867989))
	reflection := brush(0xd0a69b)
	for range 21 {
		x := rng.IntN(boardWidth)
		for y := quay + 4; y < boardHeight; y += 4 + rng.IntN(8) {
			rect(img, x+rng.IntN(9)-4, y, 3+rng.IntN(11), 1, reflection)
		}
	}
}
