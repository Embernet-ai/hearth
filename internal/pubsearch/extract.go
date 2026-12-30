package pubsearch

import (
	"bytes"
	"net/url"
	"strings"

	"golang.org/x/net/html"
)

// Page is what the crawler keeps of one public page.
type Page struct {
	URL         string
	Site        string
	Lang        string
	Title       string
	Description string
	Headings    string
	Body        string
	Canonical   string
	NoIndex     bool
}

const maxBody = 20000

var skipTags = map[string]bool{"script": true, "style": true, "noscript": true, "template": true, "svg": true, "nav": true, "footer": true, "header": true, "form": true, "iframe": true, "dialog": true}

// Extract reads one HTML page: its title, description, headings, the text of its main content and what it says about being indexed.
func Extract(pageURL string, raw []byte) (*Page, error) {
	doc, err := html.Parse(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	p := &Page{URL: pageURL}
	var main *html.Node
	var find func(n *html.Node)
	find = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "html":
				p.Lang = attr(n, "lang")
			case "title":
				if p.Title == "" {
					p.Title = clean(text(n))
				}
			case "meta":
				switch strings.ToLower(attr(n, "name")) {
				case "description":
					p.Description = clean(attr(n, "content"))
				case "robots", "googlebot":
					if strings.Contains(strings.ToLower(attr(n, "content")), "noindex") {
						p.NoIndex = true
					}
				}
			case "link":
				if strings.EqualFold(attr(n, "rel"), "canonical") {
					p.Canonical = attr(n, "href")
				}
			case "main":
				if main == nil {
					main = n
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			find(c)
		}
	}
	find(doc)
	root := main
	if root == nil {
		root = doc
	}
	var heads []string
	var b strings.Builder
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			if skipTags[n.Data] && n != root {
				return
			}
			switch n.Data {
			case "h1", "h2", "h3":
				if t := clean(text(n)); t != "" {
					heads = append(heads, t)
				}
			case "head":
				return
			}
		}
		if n.Type == html.TextNode && b.Len() < maxBody {
			if t := clean(n.Data); t != "" {
				b.WriteString(t)
				b.WriteByte(' ')
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	p.Headings = strings.Join(heads, " ")
	p.Body = strings.TrimSpace(b.String())
	if p.Title == "" && len(heads) > 0 {
		p.Title = heads[0]
	}
	if p.Lang == "" {
		p.Lang = "en"
	}
	if u, err := url.Parse(pageURL); err == nil {
		p.Site = u.Host
	}
	return p, nil
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return a.Val
		}
	}
	return ""
}

func text(n *html.Node) string {
	var b strings.Builder
	var f func(*html.Node)
	f = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
			b.WriteByte(' ')
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			f(c)
		}
	}
	f(n)
	return b.String()
}

func clean(s string) string { return strings.Join(strings.Fields(s), " ") }
