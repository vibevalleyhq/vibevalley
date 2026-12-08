package components

import (
	"errors"
	"image"
	"image/color"
	"image/draw"

	myui "github.com/egoist/mygo/ui"
	"rsc.io/qr"
)

// EncodeQRBitmap renders text into a crisp pixelated QR code bitmap with a white quiet zone.
func EncodeQRBitmap(text string, quietZone, modulePx int) (*myui.Bitmap, error) {
	if text == "" {
		return nil, errors.New("qr text is empty")
	}
	if quietZone < 0 {
		quietZone = 2
	}
	if modulePx <= 0 {
		modulePx = 6
	}
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		code, err = qr.Encode(text, qr.L)
		if err != nil {
			return nil, err
		}
	}
	totalPx := (code.Size + 2*quietZone) * modulePx
	img := image.NewRGBA(image.Rect(0, 0, totalPx, totalPx))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}), image.Point{}, draw.Src)

	black := color.RGBA{R: 0x00, G: 0x00, B: 0x00, A: 0xFF}
	for y := range code.Size {
		py0 := (y + quietZone) * modulePx
		for x := range code.Size {
			if !code.Black(x, y) {
				continue
			}
			px0 := (x + quietZone) * modulePx
			for dy := range modulePx {
				for dx := range modulePx {
					img.SetRGBA(px0+dx, py0+dy, black)
				}
			}
		}
	}
	return myui.NewBitmap(img).Pixelated(), nil
}
