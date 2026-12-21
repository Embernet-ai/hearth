package web

import (
	"testing"
	"time"

	"github.com/Embernet-ai/hearth/internal/docs"
)

func TestAStoredFileOpensTheWayItsTypeSays(t *testing.T) {
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	cases := []struct {
		name, ctype string
		standIn     bool
		kind, prev  string
		href        string
	}{
		{"wiring.pdf", "application/pdf", false, "pdf", "pdf", "/pdf/P1?file=F1"},
		{"belt.png", "image/png", false, "image", "image", "/documents/P1/files/F1?inline=1"},
		{"run.mp4", "video/mp4", false, "video", "video", "/documents/P1/files/F1?inline=1"},
		{"notes.html", "text/html", false, "page", "", "/documents/P1/files/F1"},
		{"drawing.pdf", "text/html", true, "standin", "", "/documents/P1/files/F1"},
		{"quote.docx", "application/vnd.openxmlformats-officedocument.wordprocessingml.document", false, "other", "", "/documents/P1/files/F1"},
	}
	for _, c := range cases {
		r := attachedRow(docs.AttachedFile{FileID: "F1", Filename: c.name, ContentType: c.ctype, StandIn: c.standIn, ParentID: "P1",
			ParentTitle: "Replace the belt", UploadedBy: "U1", CreatedAt: at, Size: 10}, false)
		if r.Kind != c.kind || r.Preview != c.prev || r.Href != c.href || !r.Attached || r.ParentTitle != "Replace the belt" || r.ParentHref != "/documents/P1" {
			t.Errorf("%s: got kind %q preview %q href %q", c.name, r.Kind, r.Preview, r.Href)
		}
	}
	u := attachedRow(docs.AttachedFile{FileID: "F2", Filename: "loose.png", ContentType: "image/png"}, true)
	if u.Href != "/files/raw/F2?inline=1" || u.ParentHref != "" {
		t.Errorf("an unfiled file opens through the admin route and hangs on nothing: %+v", u)
	}
}
