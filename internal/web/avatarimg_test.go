package web

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"
)

// jpegWithMetadata is a JPEG that carries an EXIF block with GPS-looking text and a comment, the way a phone photo does.
func jpegWithMetadata(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 90, 255})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	raw := b.Bytes()
	exif := append([]byte("Exif\x00\x00"), []byte("GPSLatitude=41.5N GPSLongitude=81.5W Make=PhoneCo")...)
	seg := append([]byte{0xFF, 0xE1, byte((len(exif) + 2) >> 8), byte(len(exif) + 2)}, exif...)
	com := append([]byte{0xFF, 0xFE, 0, 12}, []byte("secret-note")...)
	out := append([]byte{}, raw[:2]...)
	out = append(out, seg...)
	out = append(out, com...)
	out = append(out, raw[2:]...)
	return out
}

func TestNormalizeAvatarStripsMetadataAndCutsASquare(t *testing.T) {
	in := jpegWithMetadata(t, 600, 400)
	if !bytes.Contains(in, []byte("GPSLatitude")) {
		t.Fatal("the test picture should carry the metadata")
	}
	out, kind, err := normalizeAvatar(in)
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"GPSLatitude", "PhoneCo", "secret-note", "Exif"} {
		if bytes.Contains(out, []byte(leak)) {
			t.Fatalf("%q survived the redraw", leak)
		}
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(out))
	if err != nil || cfg.Width != avatarSize || cfg.Height != avatarSize {
		t.Fatalf("not a %d square: %v %v", avatarSize, cfg, err)
	}
	if kind != "image/jpeg" || format != "jpeg" {
		t.Fatalf("kind %s format %s", kind, format)
	}
}

func TestNormalizeAvatarKeepsTransparencyAsPNGAndRefusesNonPictures(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 40, 40))
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil { // fully transparent
		t.Fatal(err)
	}
	out, kind, err := normalizeAvatar(b.Bytes())
	if err != nil || kind != "image/png" {
		t.Fatalf("%v %s", err, kind)
	}
	if c, _, _ := image.DecodeConfig(bytes.NewReader(out)); c.Width != avatarSize {
		t.Fatalf("size %d", c.Width)
	}
	for name, in := range map[string][]byte{
		"svg":  []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`),
		"html": []byte("<html><script>1</script></html>"),
		"junk": []byte("not an image"),
	} {
		if _, _, err := normalizeAvatar(in); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

// A subject nobody holds and a person with no picture reach writePublicAvatar the same way, so they must get the same answer, byte for byte.
func TestPublicAvatarAnswersAStrangerAndAPersonWithNoPictureAlike(t *testing.T) {
	ask := func(sub string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		writePublicAvatar(rec, httptest.NewRequest(http.MethodGet, "/avatars/"+sub, nil), avatarHue(sub), nil, "")
		return rec
	}
	known, unknown := ask("0b5e7a9c-1111-4222-8333-444455556666"), ask("ffffffff-ffff-4fff-8fff-ffffffffffff")
	// Same subject asked twice is identical, which is what "depends on nothing but the address" means; two subjects differ only in the hue.
	again := ask("0b5e7a9c-1111-4222-8333-444455556666")
	if known.Code != 200 || unknown.Code != 200 || known.Code != unknown.Code {
		t.Fatalf("status %d %d", known.Code, unknown.Code)
	}
	if known.Body.String() != again.Body.String() || known.Header().Get("ETag") != again.Header().Get("ETag") {
		t.Fatal("the same address answered differently")
	}
	for _, k := range []string{"Content-Type", "Cache-Control", "X-Content-Type-Options", "Content-Security-Policy"} {
		if known.Header().Get(k) != unknown.Header().Get(k) {
			t.Errorf("%s differs: %q vs %q", k, known.Header().Get(k), unknown.Header().Get(k))
		}
	}
	if known.Header().Get("Content-Type") != "image/svg+xml" || bytes.Contains(known.Body.Bytes(), []byte("<text")) {
		t.Fatal("the stand-in must be a plain silhouette with no letters from a name")
	}
}
