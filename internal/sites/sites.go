// Package sites is a small website a team builds from blocks, the way Google Sites is built: pages of headings, text, pictures, buttons, columns and
// video, with a color and a font, shown to the public at /s/<address> once it is published. The blocks are JSON the server checks and the public page draws
// with every word escaped, so a block can never carry script or markup of its own.
package sites

import (
	"errors"
	"github.com/Embernet-ai/hearth/internal/platform/markdown"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var (
	ErrNotFound = errors.New("no such site")
	ErrBad      = errors.New("that is not valid")
	ErrTaken    = errors.New("that address is taken")
)

const (
	MaxBlocks   = 80
	MaxText     = 8000
	MaxPages    = 30
	MaxColumns  = 3
	maxSiteDeep = 1
)

var (
	slugRe  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,38}[a-z0-9]$`)
	pageRe  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,38}$`)
	colorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	ytRe    = regexp.MustCompile(`^(?:https?://)?(?:www\.|m\.)?(?:youtube\.com/(?:watch\?(?:.*&)?v=|embed/|shorts/)|youtu\.be/)([\w-]{11})`)
	fileRe  = regexp.MustCompile(`^[0-9a-f-]{36}$`)
)

// Fonts a site can use: families every device has, never a font fetched from somebody else's server.
var Fonts = map[string]string{"sans": "system-ui, -apple-system, 'Segoe UI', Roboto, sans-serif", "serif": "Georgia, 'Times New Roman', serif", "mono": "ui-monospace, Menlo, Consolas, monospace"}

// Theme is how a site looks.
type Theme struct {
	Color string `json:"color"` // the accent, #rrggbb
	Font  string `json:"font"`  // a key of Fonts
}

// Block is one piece of a page. Only the fields its Type uses are read.
type Block struct {
	Type  string     `json:"type"` // heading, text, image, button, columns, video, divider
	Text  string     `json:"text,omitempty"`
	Level int        `json:"level,omitempty"` // heading, 1 to 3
	File  string     `json:"file,omitempty"`  // image: a file stored in Hearth
	Alt   string     `json:"alt,omitempty"`
	Label string     `json:"label,omitempty"` // button
	URL   string     `json:"url,omitempty"`   // button, video
	Cols  [][]*Block `json:"cols,omitempty"`  // columns: each column holds heading, text, image, button, video or divider blocks
	Align string     `json:"align,omitempty"` // left, center

	// Fields of the web parts the intranet adds: richtext (Text, Markdown), hero (Title, Text, File, Label, URL), callout (Title, Text, Label, URL, Tone),
	// quicklinks (Title, Links), library (Title, Ref a folder or department, Limit), list (Title, Ref a saved view or a folder, Kind, Limit), news
	// (Title, Scope, Limit), events, people and recent (Title, Limit), gallery (Title, Files), countdown (Title, Until), spacer (Size).
	Title string   `json:"title,omitempty"`
	Links []Link   `json:"links,omitempty"`
	Ref   string   `json:"ref,omitempty"`
	Kind  string   `json:"kind,omitempty"`
	Scope string   `json:"scope,omitempty"` // news: site, hub or org
	Limit int      `json:"limit,omitempty"`
	Files []string `json:"files,omitempty"`
	Until string   `json:"until,omitempty"` // countdown: 2026-12-31T09:00
	Tone  string   `json:"tone,omitempty"`  // callout: info, good, warn
	Size  int      `json:"size,omitempty"`  // spacer, in rem
	// HTML is a richtext block's Text drawn by the server, never stored and never read back: the browser shows it, and every word of it is escaped.
	HTML string `json:"html,omitempty"`
}

// Link is one entry of a quick links web part or of a site's navigation: a label and where it goes, with an optional group of links under it.
type Link struct {
	Label    string `json:"label"`
	URL      string `json:"url"`
	Children []Link `json:"children,omitempty"`
}

// CleanBlocks checks a page's blocks and returns them in the shape the server keeps, or ErrBad. Every address must be http, https or mailto, or a page of
// the same site written as a bare page name; nothing else (no javascript: or data: address) gets through.
func CleanBlocks(in []*Block) ([]*Block, error) {
	if len(in) > MaxBlocks {
		return nil, ErrBad
	}
	out := make([]*Block, 0, len(in))
	for _, b := range in {
		c, err := cleanBlock(b, 0)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// SafeURL says whether an address may be linked: web and mail addresses, or the name of another page of the site.
func SafeURL(u string) bool {
	u = strings.TrimSpace(u)
	if u == "" || len(u) > 1000 {
		return false
	}
	if pageRe.MatchString(u) {
		return true
	}
	// A path in Hearth itself (a folder in Files, a task list, the calendar) is an address of the intranet.
	if strings.HasPrefix(u, "/") && !strings.HasPrefix(u, "//") && !strings.ContainsAny(u, "\\\r\n\t ") {
		return true
	}
	p, err := url.Parse(u)
	if err != nil {
		return false
	}
	switch strings.ToLower(p.Scheme) {
	case "http", "https":
		return p.Host != ""
	case "mailto":
		return p.Opaque != ""
	}
	return false
}

func cleanBlock(b *Block, depth int) (*Block, error) {
	if b == nil {
		return nil, ErrBad
	}
	text := func(s string, max int) (string, bool) {
		s = strings.ReplaceAll(s, "\r", "")
		return s, len([]rune(s)) <= max
	}
	c := &Block{Type: b.Type}
	switch b.Type {
	case "heading":
		t, ok := text(strings.TrimSpace(b.Text), 200)
		if !ok || b.Level < 1 || b.Level > 3 {
			return nil, ErrBad
		}
		c.Text, c.Level = t, b.Level
	case "text":
		t, ok := text(b.Text, MaxText)
		if !ok {
			return nil, ErrBad
		}
		c.Text = t
	case "image":
		if !fileRe.MatchString(b.File) {
			return nil, ErrBad
		}
		a, ok := text(strings.TrimSpace(b.Alt), 300)
		if !ok {
			return nil, ErrBad
		}
		c.File, c.Alt = b.File, a
	case "button":
		l, ok := text(strings.TrimSpace(b.Label), 80)
		if !ok || l == "" || !SafeURL(b.URL) {
			return nil, ErrBad
		}
		c.Label, c.URL = l, strings.TrimSpace(b.URL)
	case "video":
		if !ytRe.MatchString(strings.TrimSpace(b.URL)) {
			return nil, ErrBad
		}
		c.URL = strings.TrimSpace(b.URL)
	case "divider":
	case "richtext":
		t, ok := text(b.Text, MaxText)
		if !ok {
			return nil, ErrBad
		}
		c.Text = t
	case "hero":
		t, ok := text(strings.TrimSpace(b.Title), 200)
		s2, ok2 := text(b.Text, 600)
		if !ok || !ok2 || (b.File != "" && !fileRe.MatchString(b.File)) {
			return nil, ErrBad
		}
		l, ok3 := text(strings.TrimSpace(b.Label), 80)
		if !ok3 || (b.URL != "" && !SafeURL(b.URL)) {
			return nil, ErrBad
		}
		c.Title, c.Text, c.File, c.Label, c.URL = t, s2, b.File, l, strings.TrimSpace(b.URL)
	case "callout":
		t, ok := text(strings.TrimSpace(b.Title), 200)
		s2, ok2 := text(b.Text, 1200)
		l, ok3 := text(strings.TrimSpace(b.Label), 80)
		if !ok || !ok2 || !ok3 || (b.URL != "" && !SafeURL(b.URL)) {
			return nil, ErrBad
		}
		c.Title, c.Text, c.Label, c.URL = t, s2, l, strings.TrimSpace(b.URL)
		if b.Tone == "good" || b.Tone == "warn" {
			c.Tone = b.Tone
		}
	case "quicklinks":
		t, ok := text(strings.TrimSpace(b.Title), 120)
		links, ok2 := cleanLinks(b.Links, 24, 0)
		if !ok || !ok2 {
			return nil, ErrBad
		}
		c.Title, c.Links = t, links
	case "library", "list", "news", "events", "people", "recent":
		t, ok := text(strings.TrimSpace(b.Title), 120)
		if !ok || (b.Ref != "" && !fileRe.MatchString(b.Ref)) {
			return nil, ErrBad
		}
		c.Title, c.Ref = t, b.Ref
		c.Limit = b.Limit
		if c.Limit < 1 || c.Limit > 25 {
			c.Limit = 5
		}
		if b.Type == "list" && (b.Kind == "task" || b.Kind == "doc" || b.Kind == "wiki") {
			c.Kind = b.Kind
		}
		if b.Type == "news" {
			c.Scope = "site"
			if b.Scope == "hub" || b.Scope == "org" {
				c.Scope = b.Scope
			}
		}
	case "gallery":
		t, ok := text(strings.TrimSpace(b.Title), 120)
		if !ok || len(b.Files) > 24 {
			return nil, ErrBad
		}
		for _, f := range b.Files {
			if !fileRe.MatchString(f) {
				return nil, ErrBad
			}
		}
		c.Title, c.Files = t, b.Files
	case "countdown":
		t, ok := text(strings.TrimSpace(b.Title), 120)
		if !ok {
			return nil, ErrBad
		}
		if _, err := time.Parse("2006-01-02T15:04", b.Until); err != nil {
			return nil, ErrBad
		}
		c.Title, c.Until = t, b.Until
	case "spacer":
		c.Size = b.Size
		if c.Size < 1 || c.Size > 12 {
			c.Size = 2
		}
	case "columns":
		if depth >= maxSiteDeep || len(b.Cols) < 2 || len(b.Cols) > MaxColumns {
			return nil, ErrBad
		}
		for _, col := range b.Cols {
			if len(col) > 20 {
				return nil, ErrBad
			}
			var cc []*Block
			for _, x := range col {
				k, err := cleanBlock(x, depth+1)
				if err != nil {
					return nil, err
				}
				cc = append(cc, k)
			}
			if cc == nil {
				cc = []*Block{}
			}
			c.Cols = append(c.Cols, cc)
		}
	default:
		return nil, ErrBad
	}
	if b.Align == "center" {
		c.Align = "center"
	}
	return c, nil
}

// cleanLinks checks a list of links: each has a label and a safe address, and a group holds plain links one level down.
func cleanLinks(in []Link, max, depth int) ([]Link, bool) {
	if len(in) > max {
		return nil, false
	}
	out := make([]Link, 0, len(in))
	for _, l := range in {
		l.Label = strings.TrimSpace(strings.ReplaceAll(l.Label, "\r", ""))
		l.URL = strings.TrimSpace(l.URL)
		if l.Label == "" || len([]rune(l.Label)) > 80 || (l.URL != "" && !SafeURL(l.URL)) || (l.URL == "" && len(l.Children) == 0) {
			return nil, false
		}
		if len(l.Children) > 0 {
			if depth >= 1 {
				return nil, false
			}
			ch, ok := cleanLinks(l.Children, 12, depth+1)
			if !ok {
				return nil, false
			}
			l.Children = ch
		}
		out = append(out, l)
	}
	return out, true
}

// CleanLinks is cleanLinks for the navigation a site keeps.
func CleanLinks(in []Link) ([]Link, error) {
	out, ok := cleanLinks(in, 20, 0)
	if !ok {
		return nil, ErrBad
	}
	return out, nil
}

// YouTubeID is the video id in a YouTube address.
func YouTubeID(u string) string {
	if m := ytRe.FindStringSubmatch(strings.TrimSpace(u)); m != nil {
		return m[1]
	}
	return ""
}

// CleanTheme keeps a theme to a color and a font the server knows.
func CleanTheme(t Theme) Theme {
	if !colorRe.MatchString(t.Color) {
		t.Color = "#1a73e8"
	}
	if _, ok := Fonts[t.Font]; !ok {
		t.Font = "sans"
	}
	return t
}

// Render is a Markdown text drawn as HTML, every word escaped.
func Render(src string) string { return markdown.Render(src, markdown.Options{}) }

// FillHTML draws each rich text block of a page for the browser, columns included.
func FillHTML(bl []*Block) {
	for _, b := range bl {
		if b == nil {
			continue
		}
		if b.Type == "richtext" {
			b.HTML = Render(b.Text)
		}
		for _, c := range b.Cols {
			FillHTML(c)
		}
	}
}
