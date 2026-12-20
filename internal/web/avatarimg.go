package web

// The one picture a person has is always the same thing: a 256 pixel square, cropped from the middle of what they sent, drawn again from
// its pixels. Drawing it again is what makes it safe to serve to everybody with no sign-in: nothing the sender put in the file, its
// metadata (EXIF, GPS, camera and phone details), embedded profiles, extra frames or trailing bytes, survives into what is stored or served.

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // registers the WebP decoder
)

// avatarSize is the side of the square every picture is cut to.
const avatarSize = 256

// maxAvatarPixels stops a small file that decodes to a huge image from taking the process down.
const maxAvatarPixels = 40_000_000

var errNotPicture = errors.New("that is not a picture Hearth can show; use a PNG, JPEG, GIF or WebP")

// normalizeAvatar decodes what was sent and returns it as a 256 pixel square: a PNG when it has transparency, otherwise a JPEG.
func normalizeAvatar(data []byte) (out []byte, contentType string, err error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, "", errNotPicture
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > maxAvatarPixels {
		return nil, "", errors.New("that picture is too large in pixels; crop it first")
	}
	var src image.Image
	if g, gerr := gif.DecodeAll(bytes.NewReader(data)); gerr == nil && len(g.Image) > 0 {
		src = g.Image[0] // the first frame; an animation is not a face
	} else if src, _, err = image.Decode(bytes.NewReader(data)); err != nil {
		return nil, "", errNotPicture
	}
	b := src.Bounds()
	side := min(b.Dx(), b.Dy())
	crop := image.Rect(b.Min.X+(b.Dx()-side)/2, b.Min.Y+(b.Dy()-side)/2, 0, 0)
	crop.Max = image.Pt(crop.Min.X+side, crop.Min.Y+side)

	dst := image.NewNRGBA(image.Rect(0, 0, avatarSize, avatarSize))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, crop, xdraw.Over, nil)

	opaque := true
	for i := 3; i < len(dst.Pix); i += 4 {
		if dst.Pix[i] != 0xff {
			opaque = false
			break
		}
	}
	var buf bytes.Buffer
	if opaque {
		flat := image.NewRGBA(dst.Bounds())
		draw.Draw(flat, flat.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
		draw.Draw(flat, flat.Bounds(), dst, image.Point{}, draw.Over)
		if err := jpeg.Encode(&buf, flat, &jpeg.Options{Quality: 86}); err != nil {
			return nil, "", err
		}
		return buf.Bytes(), "image/jpeg", nil
	}
	if err := png.Encode(&buf, dst); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), "image/png", nil
}
