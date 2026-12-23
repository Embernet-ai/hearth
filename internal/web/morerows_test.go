package web

import (
	"strings"
	"testing"

	"github.com/Embernet-ai/hearth/internal/docs"
)

// A long task list reads 100 rows and offers 100 more, up to the 500 a list ever reads.
func TestMoreRowsHref(t *testing.T) {
	req := listRequest{query: docs.Query{Kind: docs.KindTask}, viewKind: docs.ViewTable, base: "/tasks"}
	if got := moreRowsHref(req, TaskPageRows, TaskPageRows, 900); !strings.Contains(got, "limit=200") {
		t.Errorf("a full first page did not offer 200 rows: %q", got)
	}
	if got := moreRowsHref(req, TaskPageRows, 40, 40); got != "" {
		t.Errorf("a short list offered more: %q", got)
	}
	if got := moreRowsHref(req, 500, 500, 900); got != "" {
		t.Errorf("the 500 row ceiling offered more: %q", got)
	}
	doc := listRequest{query: docs.Query{Kind: docs.KindDoc}, base: "/documents"}
	if got := moreRowsHref(doc, TaskPageRows, TaskPageRows, 900); got != "" {
		t.Errorf("a documents list offered task paging: %q", got)
	}
}
