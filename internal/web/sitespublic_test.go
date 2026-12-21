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

// The public page draws the parts that carry no company data and nothing else: rich text escaped, a banner, a call-out and quick links draw; a library, a
// list, the news, events and people never do, and a link to a place in Hearth is left as it is.
func TestPublicSiteLeavesOutCompanyData(t *testing.T) {
	site := &sites.Site{Title: "Plant", Slug: "plant", Theme: sites.Theme{Color: "#112233", Font: "sans"}, Pages: []*sites.Page{{Slug: "home", Title: "Home"}}}
	pg := &sites.Page{Slug: "home", Title: "Home", Blocks: []*sites.Block{
		{Type: "richtext", Text: "Hello <script>x</script> **team**"},
		{Type: "hero", Title: "Welcome", Text: "To the plant", Label: "Read", URL: "about"},
		{Type: "callout", Title: "Heads up", Text: "Friday"},
		{Type: "quicklinks", Title: "Links", Links: []sites.Link{{Label: "Files", URL: "/files"}, {Label: "Web", URL: "https://example.com"}}},
		{Type: "library", Title: "SECRET-LIBRARY"}, {Type: "list", Title: "SECRET-LIST"}, {Type: "news", Title: "SECRET-NEWS"}, {Type: "people", Title: "SECRET-PEOPLE"}, {Type: "events", Title: "SECRET-EVENTS"},
	}}
	var b bytes.Buffer
	if err := publicSiteTmpl.Execute(&b, map[string]any{"Site": site, "Page": pg, "Accent": template.CSS(site.Theme.Color), "Font": template.CSS(sites.Fonts[site.Theme.Font])}); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	for _, want := range []string{"<strong>team</strong>", "&lt;script&gt;", "Welcome", "Heads up", `href="/files"`, `href="https://example.com"`} {
		if !strings.Contains(out, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	if strings.Contains(out, "SECRET-") || strings.Contains(out, "<script>x") {
		t.Errorf("the public page carries company data or script: %s", out)
	}
}
