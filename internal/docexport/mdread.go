package docexport

import (
	"regexp"
	"strings"
)

// FromMarkdown reads Hearth's own Markdown documents (and plain text, which is Markdown with nothing in it) into a rich document, so a Markdown
// document can become rich on the server without anybody opening the editor first. It reads what the editor's Markdown writes back out: headings,
// paragraphs, bullet and numbered lists, block quotes, code blocks, rules, bold, italic, code and links. Anything else stays as the text it was.
func FromMarkdown(data []byte) *Result {
	s := strings.ToValidUTF8(string(data), "\uFFFD")
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	lines := strings.Split(s, "\n")
	doc := &Node{Type: "doc"}
	var para []string
	flush := func() {
		if len(para) == 0 {
			return
		}
		doc.Content = append(doc.Content, &Node{Type: "paragraph", Content: readMDInline(strings.Join(para, " "))})
		para = nil
	}
	heading := regexp.MustCompile(`^(#{1,6})\s+(.*?)\s*#*\s*$`)
	bullet := regexp.MustCompile(`^\s*[-*+]\s+(.*)$`)
	number := regexp.MustCompile(`^\s*\d+[.)]\s+(.*)$`)
	rule := regexp.MustCompile(`^\s*(?:(?:-\s*){3,}|(?:\*\s*){3,}|(?:_\s*){3,})$`)
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		switch {
		case strings.TrimSpace(l) == "":
			flush()
		case strings.HasPrefix(strings.TrimSpace(l), "```"):
			flush()
			var code []string
			for i++; i < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[i]), "```"); i++ {
				code = append(code, lines[i])
			}
			n := &Node{Type: "codeBlock"}
			if len(code) > 0 {
				n.Content = []*Node{textNode(strings.Join(code, "\n"), nil)}
			}
			doc.Content = append(doc.Content, n)
		case heading.MatchString(l):
			flush()
			m := heading.FindStringSubmatch(l)
			doc.Content = append(doc.Content, &Node{Type: "heading", Attrs: map[string]any{"level": float64(len(m[1]))}, Content: readMDInline(m[2])})
		case rule.MatchString(l):
			flush()
			doc.Content = append(doc.Content, &Node{Type: "horizontalRule"})
		case bullet.MatchString(l) || number.MatchString(l):
			flush()
			kind, re := "bulletList", bullet
			if number.MatchString(l) {
				kind, re = "orderedList", number
			}
			list := &Node{Type: kind}
			for ; i < len(lines) && re.MatchString(lines[i]); i++ {
				list.Content = append(list.Content, &Node{Type: "listItem", Content: []*Node{{Type: "paragraph", Content: readMDInline(re.FindStringSubmatch(lines[i])[1])}}})
			}
			i--
			doc.Content = append(doc.Content, list)
		case strings.HasPrefix(strings.TrimSpace(l), ">"):
			flush()
			var q []string
			for ; i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), ">"); i++ {
				q = append(q, strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(lines[i]), ">")))
			}
			i--
			doc.Content = append(doc.Content, &Node{Type: "blockquote", Content: []*Node{{Type: "paragraph", Content: readMDInline(strings.Join(q, " "))}}})
		default:
			para = append(para, strings.TrimSpace(l))
		}
	}
	flush()
	return &Result{Doc: finish(doc)}
}

var readMDSpan = regexp.MustCompile("`([^`]+)`|\\*\\*([^*]+)\\*\\*|__([^_]+)__|\\*([^*\\s][^*]*)\\*|_([^_\\s][^_]*)_|\\[([^\\]]+)\\]\\((https?://[^)\\s]+|mailto:[^)\\s]+)\\)")

// readMDInline reads the spans inside one block into text nodes with marks.
func readMDInline(s string) []*Node {
	var out []*Node
	for s != "" {
		m := readMDSpan.FindStringSubmatchIndex(s)
		if m == nil {
			out = append(out, textNode(s, nil))
			break
		}
		if m[0] > 0 {
			out = append(out, textNode(s[:m[0]], nil))
		}
		sub := func(g int) string {
			if m[2*g] < 0 {
				return ""
			}
			return s[m[2*g]:m[2*g+1]]
		}
		switch {
		case sub(1) != "":
			out = append(out, textNode(sub(1), []Mark{{Type: "code"}}))
		case sub(2) != "" || sub(3) != "":
			t := sub(2)
			if t == "" {
				t = sub(3)
			}
			out = append(out, textNode(t, []Mark{{Type: "bold"}}))
		case sub(4) != "" || sub(5) != "":
			t := sub(4)
			if t == "" {
				t = sub(5)
			}
			out = append(out, textNode(t, []Mark{{Type: "italic"}}))
		default:
			out = append(out, textNode(sub(6), []Mark{{Type: "link", Attrs: map[string]any{"href": sub(7)}}}))
		}
		s = s[m[1]:]
	}
	return out
}
