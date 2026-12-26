//go:build !(js && wasm)

package sheets

import (
	"bytes"
	"encoding/base64"
	"testing"
)

// OFFICEFIDELITY: a picture of a kind a page cannot draw is not dropped. An svg is drawn by the page; an EMF or a WMF rides in the sheet untouched and
// is written back byte for byte.

func metaURL(mime string, b []byte) string {
	return "data:image/" + mime + ";base64," + base64.StdEncoding.EncodeToString(b)
}

func TestXLSXKeepsSvgEmfAndWmfPictures(t *testing.T) {
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="40" height="20"><rect width="40" height="20" fill="#c00"/></svg>`)
	// an EMF starts with a header record (type 1) and the signature " EMF" at byte 40; a WMF starts with 0xD7CDC69A
	emf := append([]byte{1, 0, 0, 0, 88, 0, 0, 0}, make([]byte, 120)...)
	copy(emf[40:], " EMF")
	wmf := append([]byte{0xD7, 0xCD, 0xC6, 0x9A, 0, 0, 0, 0, 0, 0, 100, 0, 100, 0, 0, 0}, make([]byte, 60)...)
	g := grid(map[string]string{"A1": "x"})
	want := []string{metaURL("svg+xml", svg), metaURL("x-emf", emf), metaURL("x-wmf", wmf)}
	for i, u := range want {
		g.Pics = append(g.Pics, Pic{R: i + 1, C: 2, CX: 120 * EMUPerPixel, CY: 60 * EMUPerPixel, U: u})
	}
	out, err := g.XLSX()
	if err != nil {
		t.Fatal(err)
	}
	back, err := FromXLSX(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if len(back.Pics) != 3 {
		t.Fatalf("want 3 pictures back, got %d: %+v", len(back.Pics), back.Pics)
	}
	got := map[string]bool{}
	for _, p := range back.Pics {
		got[p.U] = true
	}
	for _, u := range want {
		if !got[u] {
			t.Errorf("a picture changed or was lost: %.40s", u)
		}
	}
}
