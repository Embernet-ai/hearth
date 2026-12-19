package docexport

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"
)

var imgSrc = regexp.MustCompile(`(?is)(<img\b[^>]*?\bsrc\s*=\s*)(["'])(.*?)(["'])`)

// FromEPUB reads an EPUB book into one document: the chapters in reading order, a page break between them, their pictures kept. An EPUB is a zip of XHTML
// pages with a package file that lists them, so each page is read by the same reader as an HTML file.
func FromEPUB(data []byte) (*Result, error) {
	files, err := unzip(data)
	if err != nil {
		return nil, err
	}
	cont, err := parseXML(files["META-INF/container.xml"])
	if err != nil {
		return nil, fmt.Errorf("docexport: not an EPUB book")
	}
	rf := cont.deep("rootfile")
	opfPath := rf.a("full-path")
	if opfPath == "" || files[opfPath] == nil {
		return nil, fmt.Errorf("docexport: not an EPUB book")
	}
	opf, err := parseXML(files[opfPath])
	if err != nil {
		return nil, err
	}
	dir := path.Dir(opfPath)
	type item struct{ href, typ string }
	manifest := map[string]item{}
	if m := opf.find("manifest"); m != nil {
		for _, it := range m.all("item") {
			manifest[it.a("id")] = item{it.a("href"), it.a("media-type")}
		}
	}
	title := ""
	if md := opf.find("metadata"); md != nil {
		if t := md.find("title"); t != nil {
			for _, k := range t.kids {
				title += k.text
			}
		}
	}
	res := &Result{Doc: &Node{Type: "doc"}, Title: strings.TrimSpace(title)}
	sp := opf.find("spine")
	if sp == nil {
		return nil, fmt.Errorf("docexport: this EPUB lists no pages")
	}
	first := true
	for _, ref := range sp.all("itemref") {
		it, ok := manifest[ref.a("idref")]
		if !ok || !strings.Contains(it.typ, "html") {
			continue
		}
		name := path.Clean(path.Join(dir, unesc(it.href)))
		page := files[name]
		if page == nil {
			continue
		}
		cdir := path.Dir(name)
		page = imgSrc.ReplaceAllFunc(page, func(m []byte) []byte {
			g := imgSrc.FindSubmatch(m)
			src := string(g[3])
			if strings.HasPrefix(src, "data:") || strings.Contains(src, "://") {
				return m
			}
			b := files[path.Clean(path.Join(cdir, unesc(strings.SplitN(src, "#", 2)[0])))]
			if b == nil {
				return m
			}
			ct := "image/png"
			switch {
			case len(b) > 2 && b[0] == 0xff && b[1] == 0xd8:
				ct = "image/jpeg"
			case len(b) > 3 && string(b[:3]) == "GIF":
				ct = "image/gif"
			case len(b) > 4 && string(b[:4]) == "RIFF":
				ct = "image/webp"
			case len(b) > 4 && string(b[:4]) != "\x89PNG":
				return m
			}
			return []byte(string(g[1]) + string(g[2]) + "data:" + ct + ";base64," + base64.StdEncoding.EncodeToString(b) + string(g[4]))
		})
		ch, err := FromHTML(page)
		if err != nil || ch == nil || ch.Doc == nil {
			continue
		}
		off := len(res.Images)
		for _, im := range ch.Images {
			res.Images = append(res.Images, im)
		}
		if off > 0 {
			renumber(ch.Doc, off)
		}
		if !first {
			res.Doc.Content = append(res.Doc.Content, &Node{Type: "pageBreak"})
		}
		first = false
		res.Doc.Content = append(res.Doc.Content, ch.Doc.Content...)
	}
	if first {
		return nil, fmt.Errorf("docexport: this EPUB has no readable pages")
	}
	finish(res.Doc)
	return res, nil
}

func unesc(s string) string {
	if u, err := url.PathUnescape(s); err == nil {
		return u
	}
	return s
}

// renumber moves the "import:N" picture references of a chapter past the pictures that came before it.
func renumber(n *Node, off int) {
	if n.Type == "image" {
		if s, ok := n.Attrs["src"].(string); ok && strings.HasPrefix(s, "import:") {
			var i int
			fmt.Sscanf(s, "import:%d", &i)
			n.Attrs["src"] = fmt.Sprintf("import:%d", i+off)
		}
	}
	for _, c := range n.Content {
		renumber(c, off)
	}
}
