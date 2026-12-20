package docs

import (
	"encoding/json"
	"strings"
)

// richNode is the part of a ProseMirror node that reading its words needs.
type richNode struct {
	Type    string      `json:"type"`
	Text    string      `json:"text"`
	Attrs   richAttrs   `json:"attrs"`
	Content []*richNode `json:"content"`
}

type richAttrs struct {
	Level int    `json:"level"`
	Text  string `json:"text"`
	Title string `json:"title"`
}

// RichText reads a rich document (ProseMirror JSON) as the words in it, one block to a line, so a history comparison, a
// search and a plain export all see the same text. A heading keeps its hashes so a retitled section reads as a change.
// Anything it cannot parse comes back as written, so a comparison still shows something rather than nothing.
func RichText(body string) string {
	var doc richNode
	if err := json.Unmarshal([]byte(body), &doc); err != nil {
		return body
	}
	var lines []string
	var walk func(n *richNode)
	walk = func(n *richNode) {
		switch n.Type {
		case "paragraph", "heading", "codeBlock":
			t := inlineText(n)
			if n.Type == "heading" && n.Attrs.Level > 0 {
				t = strings.Repeat("#", n.Attrs.Level) + " " + t
			}
			lines = append(lines, t)
			return
		case "horizontalRule":
			lines = append(lines, "---")
			return
		case "docTab":
			// a tab's name is part of what the document says, so a search and a comparison see where each tab begins
			lines = append(lines, "# "+n.Attrs.Title)
			return
		case "tableOfContents":
			lines = append(lines, "[table of contents]")
			return
		case "pageBreak":
			lines = append(lines, "[page break]")
			return
		case "columnBreak":
			lines = append(lines, "[column break]")
			return
		}
		for _, c := range n.Content {
			walk(c)
		}
	}
	walk(&doc)
	return strings.Join(lines, "\n")
}

func inlineText(n *richNode) string {
	var b strings.Builder
	for _, c := range n.Content {
		switch c.Type {
		case "text":
			b.WriteString(c.Text)
		case "hardBreak":
			b.WriteByte(' ')
		case "image":
			b.WriteString("[picture]")
		case "footnote":
			// the note is part of what the document says, so a comparison and a search see it where it is cited
			b.WriteString(" [note: " + c.Attrs.Text + "]")
		default:
			b.WriteString(inlineText(c))
		}
	}
	return b.String()
}
