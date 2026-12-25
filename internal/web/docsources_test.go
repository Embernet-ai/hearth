package web

import (
	"strings"
	"testing"
)

func TestPageTextKeepsTheWordsAndDropsTheFrame(t *testing.T) {
	title, text := pageText([]byte(`<html><head><title>Belt wear guide</title><style>p{color:red}</style></head><body><nav>Home Products</nav><h1>Belt wear</h1><p>Check the belt weekly.</p><script>alert(1)</script><p>Replace it at 3 mm.</p><footer>Copyright</footer></body></html>`))
	if title != "Belt wear guide" {
		t.Errorf("title %q", title)
	}
	for _, want := range []string{"Belt wear", "Check the belt weekly.", "Replace it at 3 mm."} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in %q", want, text)
		}
	}
	for _, bad := range []string{"alert", "color:red", "Home Products", "Copyright"} {
		if strings.Contains(text, bad) {
			t.Errorf("should not carry %q: %q", bad, text)
		}
	}
}

func TestSearchExtractsComeInRankOrder(t *testing.T) {
	got := searchExtracts([]byte(`{"query":{"pages":{"2":{"title":"Second","index":2,"extract":"b words"},"1":{"title":"First","index":1,"extract":"a words"},"3":{"title":"Empty","index":3,"extract":" "}}}}`))
	if len(got) != 2 || got[0].Title != "Wikipedia: First" || got[1].Text != "b words" {
		t.Fatalf("%+v", got)
	}
	if searchExtracts([]byte(`not json`)) != nil {
		t.Error("a broken answer is nothing")
	}
}

func TestOpenversePicturesKeepOnlyItsOwnCopiesWithTheirCredit(t *testing.T) {
	got := openversePictures([]byte(`{"results":[
	 {"title":" Conveyor belt ","creator":"avlxyz","license":"by-sa","license_version":"2.0","thumbnail":"https://api.openverse.org/v1/images/891e/thumb/","attribution":"\"Conveyor belt\" by avlxyz is licensed under CC BY-SA 2.0."},
	 {"title":"Free","creator":"","license":"cc0","license_version":"1.0","thumbnail":"https://api.openverse.org/v1/images/aaaa/thumb/"},
	 {"title":"Elsewhere","thumbnail":"https://evil.example/x.jpg"}]}`))
	if len(got) != 2 {
		t.Fatalf("only Openverse's own copies: %+v", got)
	}
	if got[0]["title"] != "Conveyor belt" || got[0]["by"] != "avlxyz" || got[0]["license"] != "CC BY-SA 2.0" || !strings.Contains(got[0]["credit"], "avlxyz") {
		t.Errorf("credit wrong: %+v", got[0])
	}
	if got[1]["license"] != "CC0" {
		t.Errorf("a public dedication has no version: %+v", got[1])
	}
	if openversePictures([]byte(`not json`)) != nil {
		t.Error("a broken answer is nothing")
	}
}
