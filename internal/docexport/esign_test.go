package docexport

import (
	"strings"
	"testing"
)

// A document with signature fields still exports: each unfilled field reads as its own label, so a Word file or a PDF shows where it sits.
func TestSignatureFieldsExportAsTheirLabels(t *testing.T) {
	body := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Sign here: "},{"type":"signField","attrs":{"id":"a","kind":"signature","signer":"2"}},{"type":"signField","attrs":{"id":"b","kind":"text","signer":"1","hint":"Job title"}}]}]}`
	doc, err := Parse(body)
	if err != nil {
		t.Fatal(err)
	}
	got := Text(doc)
	if !strings.Contains(got, "[Signature: signer 2]") || !strings.Contains(got, "[Job title: signer 1]") {
		t.Fatalf("fields did not export as labels: %q", got)
	}
	if out, err := PDF(doc, "x", nil); err != nil || len(out) < 100 {
		t.Fatalf("pdf: %v", err)
	}
}

// ParseWith lets the eSignature code put values where the fields were, before anything else reads the tree.
func TestParseWithChangesTheTreeFirst(t *testing.T) {
	body := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"signField","attrs":{"id":"a","kind":"signature"}}]}]}`
	doc, err := ParseWith(body, func(n *Node) { n.Content[0].Content[0] = &Node{Type: "text", Text: "Ada"} })
	if err != nil || !strings.Contains(Text(doc), "Ada") {
		t.Fatalf("%v %q", err, Text(doc))
	}
}
