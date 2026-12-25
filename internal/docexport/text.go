package docexport

import (
	"encoding/base64"
	"fmt"
	"html"
	"strings"
)

// Text writes the document as plain text, one block to a line, with the lists and tables laid out in characters.
func Text(doc *Node) string {
	var b strings.Builder
	var block func(n *Node, indent string)
	block = func(n *Node, indent string) {
		switch n.Type {
		case "paragraph", "heading", "codeBlock":
			b.WriteString(indent + plain(n) + "\n")
			if n.Type != "codeBlock" {
				b.WriteString("\n")
			}
		case "horizontalRule":
			b.WriteString(indent + "----------\n\n")
		case "bulletList", "orderedList", "taskList":
			for i, li := range n.Content {
				mark := "- "
				switch n.Type {
				case "orderedList":
					mark = fmt.Sprintf("%d. ", int(n.num("start", 1))+i)
				case "taskList":
					mark = "[ ] "
					if li.flag("checked") {
						mark = "[x] "
					}
				}
				for j, c := range li.Content {
					if j == 0 && (c.Type == "paragraph") {
						b.WriteString(indent + mark + plain(c) + "\n")
						continue
					}
					block(c, indent+"  ")
				}
			}
			b.WriteString("\n")
		case "table":
			for _, row := range n.Content {
				var cells []string
				for _, c := range row.Content {
					cells = append(cells, strings.ReplaceAll(strings.TrimSpace(plain(c)), "\n", " "))
				}
				b.WriteString(indent + strings.Join(cells, "\t") + "\n")
			}
			b.WriteString("\n")
		case "tableOfContents":
			for _, h := range tocHeadings(doc, n) {
				b.WriteString(indent + strings.Repeat("  ", h.level-1) + h.text + "\n")
			}
			b.WriteString("\n")
		case "pageBreak", "columnBreak":
			b.WriteString("\f")
		default:
			for _, c := range n.Content {
				block(c, indent)
			}
		}
	}
	for _, c := range doc.Content {
		block(c, "")
	}
	if fns := footnotes(doc); len(fns) > 0 {
		b.WriteString("Notes\n")
		for i, f := range fns {
			fmt.Fprintf(&b, "%d. %s\n", i+1, f)
		}
	}
	return strings.TrimRight(b.String(), "\n") + "\n"
}

type heading struct {
	level int
	text  string
	n     int // its place among all the headings, which is the number its anchor carries
}

// tocHeadings is what a table of contents lists: only the levels the contents asks for (from and to, 1 to 6), the shallowest of them written
// at the left edge, and the kind "plain" or "links" or "pages" left to the caller.
func tocHeadings(doc, toc *Node) []heading {
	from, to := int(toc.num("from", 1)), int(toc.num("to", 6))
	if from < 1 || from > 6 {
		from = 1
	}
	if to < from || to > 6 {
		to = 6
	}
	var out []heading
	for _, h := range headingsOf(doc) {
		if h.level >= from && h.level <= to {
			h.level = h.level - from + 1
			out = append(out, h)
		}
	}
	return out
}

func headingsOf(doc *Node) []heading {
	var out []heading
	var walk func(n *Node)
	walk = func(n *Node) {
		if n.Type == "heading" {
			if t := strings.TrimSpace(plain(n)); t != "" {
				out = append(out, heading{level: int(n.num("level", 1)), text: t, n: len(out) + 1})
			}
			return
		}
		for _, c := range n.Content {
			walk(c)
		}
	}
	walk(doc)
	return out
}

// ---- Markdown ----

func mdEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, "*", `\*`, "_", `\_`, "`", "\\`", "[", `\[`, "]", `\]`, "~~", `\~~`, "++", `\++`).Replace(s)
}

func mdInline(n *Node, fnCount *int) string {
	var b strings.Builder
	for _, c := range n.Content {
		switch c.Type {
		case "text":
			if !visible(c) {
				continue
			}
			t := c.Text
			if _, ok := c.hasMark("code"); ok {
				t = "`" + t + "`"
			} else {
				t = mdEscape(t)
			}
			lead, trail := len(t)-len(strings.TrimLeft(t, " ")), len(t)-len(strings.TrimRight(t, " "))
			core := strings.TrimSpace(t)
			if core != "" {
				if _, ok := c.hasMark("bold"); ok {
					core = "**" + core + "**"
				}
				if _, ok := c.hasMark("italic"); ok {
					core = "*" + core + "*"
				}
				if _, ok := c.hasMark("underline"); ok {
					core = "++" + core + "++"
				}
				if _, ok := c.hasMark("strike"); ok {
					core = "~~" + core + "~~"
				}
				if m, ok := c.hasMark("link"); ok && m.str("href") != "" {
					core = "[" + core + "](" + strings.NewReplacer("(", "%28", ")", "%29", " ", "%20").Replace(m.str("href")) + ")"
				}
			}
			b.WriteString(t[:lead] + core + t[len(t)-trail:])
		case "hardBreak":
			b.WriteString("  \n")
		case "image":
			b.WriteString("![" + c.str("alt") + "](" + c.str("src") + ")")
		case "footnote":
			*fnCount++
			b.WriteString(" ^[" + strings.NewReplacer("[", " ", "]", " ", "\n", " ").Replace(c.str("text")) + "]")
		default:
			b.WriteString(mdInline(c, fnCount))
		}
	}
	return b.String()
}

// Markdown writes the document as the Markdown Hearth reads: pages, columns and the table of contents have no Markdown, so the words
// come out in order, and a footnote is written where it is cited.
func Markdown(doc *Node) string {
	n := 0
	var b strings.Builder
	for _, c := range doc.Content {
		b.WriteString(mdBlock(c, "", &n))
	}
	return strings.TrimRight(b.String(), "\n") + "\n"
}

func mdBlock(x *Node, indent string, n *int) string {
	var b strings.Builder
	switch x.Type {
	case "paragraph":
		b.WriteString(indent + mdInline(x, n) + "\n\n")
	case "heading":
		lv := int(x.num("level", 1))
		b.WriteString(indent + strings.Repeat("#", lv) + " " + mdInline(x, n) + "\n\n")
	case "codeBlock":
		b.WriteString(indent + "```\n")
		for _, l := range strings.Split(plain(x), "\n") {
			b.WriteString(indent + l + "\n")
		}
		b.WriteString(indent + "```\n\n")
	case "blockquote":
		var inner strings.Builder
		for _, c := range x.Content {
			inner.WriteString(mdBlock(c, "", n))
		}
		for _, l := range strings.Split(strings.TrimRight(inner.String(), "\n"), "\n") {
			b.WriteString(indent + "> " + l + "\n")
		}
		b.WriteString("\n")
	case "horizontalRule":
		b.WriteString(indent + "---\n\n")
	case "bulletList", "orderedList", "taskList":
		for i, li := range x.Content {
			mark := "- "
			switch x.Type {
			case "orderedList":
				mark = fmt.Sprintf("%d. ", int(x.num("start", 1))+i)
			case "taskList":
				mark = "- [ ] "
				if li.flag("checked") {
					mark = "- [x] "
				}
			}
			pad := strings.Repeat(" ", len(mark))
			for j, c := range li.Content {
				if j == 0 && c.Type == "paragraph" {
					b.WriteString(indent + mark + mdInline(c, n) + "\n")
					continue
				}
				b.WriteString(mdBlock(c, indent+pad, n))
			}
		}
		b.WriteString("\n")
	case "table":
		for i, row := range x.Content {
			var cells []string
			for _, c := range row.Content {
				cells = append(cells, strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(mdInlineBlocks(c, n)), "|", `\|`), "\n", " "))
			}
			b.WriteString(indent + "| " + strings.Join(cells, " | ") + " |\n")
			if i == 0 {
				b.WriteString(indent + "|" + strings.Repeat(" --- |", len(cells)) + "\n")
			}
		}
		b.WriteString("\n")
	case "pageBreak", "columnBreak", "tableOfContents":
	default:
		for _, c := range x.Content {
			b.WriteString(mdBlock(c, indent, n))
		}
	}
	return b.String()
}

func mdInlineBlocks(cell *Node, n *int) string {
	var parts []string
	for _, c := range cell.Content {
		parts = append(parts, mdInline(c, n))
	}
	return strings.Join(parts, " ")
}

// ---- HTML ----

type htmlOut struct {
	b       strings.Builder
	imgs    Images
	embed   bool          // pictures go inside the page as data addresses; otherwise they are files the caller packs (epub)
	files   []packedImage // pictures to pack beside the page
	fnCount int
	toc     []heading
	hid     int
}

type packedImage struct {
	Name, Type string
	Data       []byte
}

func (h *htmlOut) style(n *Node) string {
	var s []string
	if a := n.str("textAlign"); a != "" && a != "left" {
		s = append(s, "text-align:"+a)
	}
	if len(s) == 0 {
		return ""
	}
	return ` style="` + html.EscapeString(strings.Join(s, ";")) + `"`
}

func safeColor(c string) bool {
	if len(c) == 7 && c[0] == '#' {
		return true
	}
	return false
}

func (h *htmlOut) inline(n *Node) {
	for _, c := range n.Content {
		switch c.Type {
		case "text":
			if !visible(c) {
				continue
			}
			open, closeT := "", ""
			add := func(tag string) {
				open += "<" + tag + ">"
				closeT = "</" + tag + ">" + closeT
			}
			for _, m := range c.Marks {
				switch m.Type {
				case "bold":
					add("strong")
				case "italic":
					add("em")
				case "underline":
					add("u")
				case "strike":
					add("s")
				case "superscript":
					add("sup")
				case "subscript":
					add("sub")
				case "code":
					add("code")
				case "link":
					if href := m.str("href"); href != "" {
						open += `<a href="` + html.EscapeString(href) + `">`
						closeT = "</a>" + closeT
					}
				case "smallCaps":
					open += `<span style="font-variant-caps:small-caps">`
					closeT = "</span>" + closeT
				case "fontWeight":
					if w, ok := m.Attrs["w"].(float64); ok && w >= 100 && w <= 900 {
						open += fmt.Sprintf(`<span style="font-weight:%d">`, int(w))
						closeT = "</span>" + closeT
					}
				case "highlight":
					bg := "#ffff00"
					if cc := m.str("color"); safeColor(cc) {
						bg = cc
					}
					open += `<mark style="background:` + bg + `">`
					closeT = "</mark>" + closeT
				case "textStyle":
					var st []string
					if cc := m.str("color"); safeColor(cc) {
						st = append(st, "color:"+cc)
					}
					if fs := m.str("fontSize"); fs != "" && len(fs) < 8 {
						st = append(st, "font-size:"+html.EscapeString(fs))
					}
					if ff := m.str("fontFamily"); ff != "" && !strings.ContainsAny(ff, `;"<>{}`) {
						st = append(st, "font-family:"+html.EscapeString(ff))
					}
					if len(st) > 0 {
						open += `<span style="` + strings.Join(st, ";") + `">`
						closeT = "</span>" + closeT
					}
				}
			}
			h.b.WriteString(open + html.EscapeString(c.Text) + closeT)
		case "hardBreak":
			h.b.WriteString("<br>")
		case "image":
			h.image(c)
		case "footnote":
			h.fnCount++
			fmt.Fprintf(&h.b, `<sup><a id="fnref%d" href="#fn%d">%d</a></sup>`, h.fnCount, h.fnCount, h.fnCount)
		default:
			h.inline(c)
		}
	}
}

func (h *htmlOut) image(n *Node) {
	src := n.str("src")
	alt := html.EscapeString(n.str("alt"))
	style := ""
	if w := n.str("width"); w != "" && !strings.ContainsAny(w, `;"<>`) {
		style = ` style="width:` + html.EscapeString(w) + `;max-width:100%"`
	} else {
		style = ` style="max-width:100%"`
	}
	if h.imgs != nil {
		if data, ct, ok := h.imgs.Fetch(src); ok {
			if h.embed {
				fmt.Fprintf(&h.b, `<img src="data:%s;base64,%s" alt="%s"%s>`, ct, base64.StdEncoding.EncodeToString(data), alt, style)
				return
			}
			name := fmt.Sprintf("image%d%s", len(h.files)+1, extFor(ct))
			h.files = append(h.files, packedImage{Name: name, Type: ct, Data: data})
			fmt.Fprintf(&h.b, `<img src="images/%s" alt="%s"%s>`, name, alt, style)
			return
		}
	}
	h.b.WriteString("[picture]")
}

func extFor(ct string) string {
	switch ct {
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	}
	return ".bin"
}

func (h *htmlOut) block(n *Node, doc *Node) {
	switch n.Type {
	case "paragraph":
		h.b.WriteString("<p" + h.style(n) + ">")
		h.inline(n)
		h.b.WriteString("</p>\n")
	case "heading":
		lv := int(n.num("level", 1))
		if lv < 1 || lv > 6 {
			lv = 1
		}
		h.hid++
		fmt.Fprintf(&h.b, `<h%d id="h%d"%s>`, lv, h.hid, h.style(n))
		h.inline(n)
		fmt.Fprintf(&h.b, "</h%d>\n", lv)
	case "codeBlock":
		h.b.WriteString("<pre><code>" + html.EscapeString(plain(n)) + "</code></pre>\n")
	case "blockquote":
		h.b.WriteString("<blockquote>\n")
		for _, c := range n.Content {
			h.block(c, doc)
		}
		h.b.WriteString("</blockquote>\n")
	case "horizontalRule":
		h.b.WriteString("<hr>\n")
	case "bulletList", "taskList":
		h.b.WriteString("<ul>\n")
		for _, li := range n.Content {
			h.b.WriteString("<li>")
			if n.Type == "taskList" {
				box := "&#9744; "
				if li.flag("checked") {
					box = "&#9745; "
				}
				h.b.WriteString(box)
			}
			h.listItem(li, doc)
			h.b.WriteString("</li>\n")
		}
		h.b.WriteString("</ul>\n")
	case "orderedList":
		start := int(n.num("start", 1))
		if start != 1 {
			fmt.Fprintf(&h.b, "<ol start=\"%d\">\n", start)
		} else {
			h.b.WriteString("<ol>\n")
		}
		for _, li := range n.Content {
			h.b.WriteString("<li>")
			h.listItem(li, doc)
			h.b.WriteString("</li>\n")
		}
		h.b.WriteString("</ol>\n")
	case "table":
		h.b.WriteString(`<table style="border-collapse:collapse">` + "\n")
		for _, row := range n.Content {
			h.b.WriteString("<tr>")
			for _, c := range row.Content {
				tag := "td"
				if c.Type == "tableHeader" {
					tag = "th"
				}
				attrs := ` style="border:1px solid #888;padding:4px 8px;vertical-align:top"`
				if cs := int(c.num("colspan", 1)); cs > 1 {
					attrs += fmt.Sprintf(` colspan="%d"`, cs)
				}
				if rs := int(c.num("rowspan", 1)); rs > 1 {
					attrs += fmt.Sprintf(` rowspan="%d"`, rs)
				}
				h.b.WriteString("<" + tag + attrs + ">")
				for _, p := range c.Content {
					h.block(p, doc)
				}
				h.b.WriteString("</" + tag + ">")
			}
			h.b.WriteString("</tr>\n")
		}
		h.b.WriteString("</table>\n")
	case "tableOfContents":
		h.b.WriteString("<nav>\n")
		for _, hd := range tocHeadings(doc, n) {
			fmt.Fprintf(&h.b, `<div style="margin-left:%gem"><a href="#h%d">%s</a></div>`+"\n", float64(hd.level-1)*n.num("indent", 1), hd.n, html.EscapeString(hd.text))
		}
		h.b.WriteString("</nav>\n")
	case "pageBreak":
		h.b.WriteString(`<div style="page-break-after:always"></div>` + "\n")
	case "columnBreak":
		h.b.WriteString(`<div style="break-after:column"></div>` + "\n")
	case "columns":
		fmt.Fprintf(&h.b, `<div style="column-count:%d;column-gap:%gin">`+"\n", int(n.num("count", 2)), n.num("gap", 0.5))
		for _, c := range n.Content {
			h.block(c, doc)
		}
		h.b.WriteString("</div>\n")
	default:
		for _, c := range n.Content {
			h.block(c, doc)
		}
	}
}

// a list item's first paragraph reads in line with its marker
func (h *htmlOut) listItem(li, doc *Node) {
	for i, c := range li.Content {
		if i == 0 && c.Type == "paragraph" {
			h.inline(c)
			continue
		}
		h.b.WriteString("\n")
		h.block(c, doc)
	}
}

func (h *htmlOut) notes(doc *Node) {
	fns := footnotes(doc)
	if len(fns) == 0 {
		return
	}
	h.b.WriteString(`<hr><ol class="notes" style="font-size:.85em">` + "\n")
	for i, f := range fns {
		fmt.Fprintf(&h.b, `<li id="fn%d">%s <a href="#fnref%d">&#8617;</a></li>`+"\n", i+1, html.EscapeString(f), i+1)
	}
	h.b.WriteString("</ol>\n")
}

func (h *htmlOut) body(doc *Node) {
	for _, c := range doc.Content {
		h.block(c, doc)
	}
	h.notes(doc)
}

// HTML writes the document as one web page with its pictures inside it.
func HTML(doc *Node, title string, imgs Images) []byte {
	h := &htmlOut{imgs: imgs, embed: true}
	p := PageOf(doc)
	bg := ""
	if p.Color != "" {
		bg = "background:" + p.Color + ";"
	}
	fmt.Fprintf(&h.b, "<!doctype html>\n<html><head><meta charset=\"utf-8\"><title>%s</title><style>body{%smax-width:%.1fin;margin:1em auto;font-family:Arial,sans-serif;line-height:1.5}</style></head><body>\n", html.EscapeString(title), bg, p.W-p.ML-p.MR)
	h.body(doc)
	h.b.WriteString("</body></html>\n")
	return []byte(h.b.String())
}

// HTMLBody is the document's markup with no page around it, for a page that sets it in its own layout (the eSignature signing page).
func HTMLBody(doc *Node, imgs Images) []byte {
	h := &htmlOut{imgs: imgs, embed: true}
	h.body(doc)
	return []byte(h.b.String())
}
