package web

import (
	"testing"

	"github.com/Embernet-ai/hearth/internal/docs"
)

// A document opens on the white-page editor, not the card around it. Patrick opened new documents and never saw the paper.
func TestADocumentOpensInTheEditor(t *testing.T) {
	if !docOpensInEditor(docs.KindDoc, false) {
		t.Error("a document should open in the editor")
	}
	if docOpensInEditor(docs.KindDoc, true) {
		t.Error("?card=1 should keep the card reachable")
	}
	if docOpensInEditor(docs.KindTask, false) {
		t.Error("a task keeps its page")
	}
	if got := fileRow(&docs.Document{ID: "D1", Kind: docs.KindDoc, Title: "Plan"}).Href; got != "/write/D1" {
		t.Errorf("Files links a document to %q, want /write/D1", got)
	}
	if got := fileRow(&docs.Document{ID: "T1", Kind: docs.KindTask, Title: "Job"}).Href; got != "/documents/T1" {
		t.Errorf("Files links a task to %q", got)
	}
}
