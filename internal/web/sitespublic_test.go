package web

import (
	"bytes"
	"html/template"
	"strings"
	"testing"

	"github.com/Embernet-ai/hearth/internal/sites"
)

// The public page draws every word escaped, links a button to the same site by page name, and puts a picture under the site's own address.
func TestPublicSiteDrawsBlocksEscaped(t *testing.T) {
	site := &sites.Site{Title: "Plant <b>2</b>", Slug: "plant-2", Theme: sites.Theme{Color: "#112233", Font: "serif"},
		Pages: []*sites.Page{{Slug: "home", Title: "Home"}, {Slug: "about", Title: "About"}}}
	pg := &sites.Page{Slug: "home", Title: "Home", Blocks: []*sites.Block{
		{Type: "heading", Text: "<script>alert(1)</script>", Level: 1},
		{Type: "text", Text: "a & b"},
		{Type: "image", File: "0b8f5a3e-1111-4222-8333-444455556666", Alt: `"><img src=x>`},
		{Type: "button", Label: "About us", URL: "about"},
		{Type: "columns", Cols: [][]*sites.Block{{{Type: "text", Text: "left"}}, {{Type: "text", Text: "right"}}}},
		{Type: "video", URL: "https://youtu.be/dQw4w9WgXcQ"},
	}}
	var b bytes.Buffer
	if err := publicSiteTmpl.Execute(&b, map[string]any{"Site": site, "Page": pg, "Accent": template.CSS(site.Theme.Color), "Font": template.CSS(sites.Fonts[site.Theme.Font])}); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	for _, want := range []string{"&lt;script&gt;alert(1)&lt;/script&gt;", "a &amp; b", `href="/s/plant-2/about"`, `src="/s/plant-2/img/0b8f5a3e-1111-4222-8333-444455556666"`,
		`class="cols" style="--n:2"`, "youtube-nocookie.com/embed/dQw4w9WgXcQ", `href="/s/plant-2/about"`, "Plant &lt;b&gt;2&lt;/b&gt;"} {
		if !strings.Contains(out, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	for _, bad := range []string{"<script>alert", `"><img`} {
		if strings.Contains(out, bad) {
			t.Errorf("the page carries %q unescaped", bad)
		}
	}
}
