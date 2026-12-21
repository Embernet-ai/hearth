package sites

import "testing"

func TestAddressesAreWebMailOrAPageOfTheSite(t *testing.T) {
	for u, want := range map[string]bool{
		"https://example.com/a?b=1": true, "http://example.com": true, "mailto:a@b.co": true, "about": true, "team-page": true,
		"javascript:alert(1)": false, "data:text/html,x": false, "//evil.example": false, "": false, "ftp://x.example": false, "https://": false,
	} {
		if SafeURL(u) != want {
			t.Errorf("SafeURL(%q) = %v, want %v", u, !want, want)
		}
	}
}

func TestBlocksAreCheckedBeforeTheyAreKept(t *testing.T) {
	good := []*Block{
		{Type: "heading", Text: "Plant 2", Level: 1},
		{Type: "text", Text: "Line one\nline two"},
		{Type: "image", File: "0b8f5a3e-1111-4222-8333-444455556666", Alt: "the line"},
		{Type: "button", Label: "Contact", URL: "mailto:ops@example.com"},
		{Type: "video", URL: "https://youtu.be/dQw4w9WgXcQ"},
		{Type: "divider"},
		{Type: "columns", Cols: [][]*Block{{{Type: "text", Text: "a"}}, {{Type: "button", Label: "Go", URL: "about"}}}},
	}
	if got, err := CleanBlocks(good); err != nil || len(got) != len(good) {
		t.Fatalf("good blocks: %v %d", err, len(got))
	}
	bad := map[string]*Block{
		"unknown type":        {Type: "script", Text: "x"},
		"heading level":       {Type: "heading", Text: "x", Level: 9},
		"image not a file id": {Type: "image", File: "../../etc/passwd"},
		"javascript button":   {Type: "button", Label: "x", URL: "javascript:alert(1)"},
		"not youtube":         {Type: "video", URL: "https://evil.example/embed/abcdefghijk"},
		"one column":          {Type: "columns", Cols: [][]*Block{{}}},
		"columns in columns":  {Type: "columns", Cols: [][]*Block{{{Type: "columns", Cols: [][]*Block{{}, {}}}}, {}}},
		"huge text":           {Type: "text", Text: string(make([]rune, MaxText+1))},
	}
	for name, b := range bad {
		if _, err := CleanBlocks([]*Block{b}); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if th := CleanTheme(Theme{Color: "red; background:url(x)", Font: "comic"}); th.Color != "#1a73e8" || th.Font != "sans" {
		t.Errorf("theme %+v", th)
	}
	if YouTubeID("https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=3") != "dQw4w9WgXcQ" {
		t.Error("YouTubeID")
	}
}
