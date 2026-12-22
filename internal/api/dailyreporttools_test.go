package api

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Embernet-ai/hearth/internal/agents"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docs"
)

// fakeReports holds one person's reports in memory and enforces the same one-a-day rule the database does.
type fakeReports struct {
	Spine
	byDay   map[string]*docs.Document
	created []docs.CreateParams
}

func (f *fakeReports) DefaultReportSpace(context.Context, string, string) (string, error) {
	return "space-1", nil
}
func (f *fakeReports) ReportOn(_ context.Context, _, _, day string) (string, error) {
	if d, ok := f.byDay[day]; ok {
		return d.ID, nil
	}
	return "", nil
}
func (f *fakeReports) Reports(_ context.Context, _ string, _ core.Subjects, fl docs.ReportFilter) ([]*docs.ReportEntry, error) {
	var out []*docs.ReportEntry
	for day, d := range f.byDay {
		out = append(out, &docs.ReportEntry{ID: d.ID, Day: day, Body: d.Body, SpacePath: "Engineering"})
	}
	return out, nil
}
func (f *fakeReports) Create(_ context.Context, _ string, _ core.Subjects, p docs.CreateParams) (*docs.Document, error) {
	f.created = append(f.created, p)
	day := docs.ReportDay(time.Now())
	if _, ok := f.byDay[day]; ok {
		return nil, docs.ErrReportExists
	}
	d := &docs.Document{ID: "doc-1", Body: p.Body, Version: 1}
	f.byDay[day] = d
	return d, nil
}
func (f *fakeReports) Get(_ context.Context, _ string, _ core.Subjects, id string) (*docs.Document, error) {
	for _, d := range f.byDay {
		if d.ID == id {
			return d, nil
		}
	}
	return nil, docs.ErrNotFound
}
func (f *fakeReports) Update(_ context.Context, _ string, _ core.Subjects, id string, p docs.UpdateParams) (*docs.Document, error) {
	d, _ := f.Get(context.Background(), "", core.Subjects{}, id)
	d.Body = *p.Body
	d.Version++
	return d, nil
}

func TestDailyReportToolFilesAppendsAndReads(t *testing.T) {
	f := &fakeReports{byDay: map[string]*docs.Document{}}
	s := &Service{docs: f}
	ts := s.AppTools()
	me := &agents.Caller{OrgID: "o", AgentID: "p", Person: true}
	call := func(c *agents.Caller, name string, a map[string]any) (string, bool) {
		r, ok := ts.Call(context.Background(), c, name, a, true)
		if !ok {
			t.Fatalf("%s is not a tool", name)
		}
		var b strings.Builder
		for _, x := range r.Content {
			b.WriteString(x.Text)
		}
		return b.String(), r.IsError
	}

	if out, _ := call(me, "list_daily_reports", nil); !strings.Contains(out, "not filed yet") {
		t.Fatalf("before filing: %s", out)
	}
	if out, bad := call(me, "daily_report", map[string]any{"body": "  "}); !bad {
		t.Fatalf("an empty report was accepted: %s", out)
	}
	if out, bad := call(me, "daily_report", map[string]any{"body": "Fixed the belt.", "append": true}); !bad {
		t.Fatalf("append with nothing filed: %s", out)
	}
	out, bad := call(me, "daily_report", map[string]any{"body": "Fixed the belt."})
	if bad || !strings.Contains(out, "Filed today's report") {
		t.Fatalf("file: %s", out)
	}
	if p := f.created[0]; p.Kind != docs.KindDailyReport || p.SpaceID == nil || *p.SpaceID != "space-1" || p.ReportDate != nil {
		t.Fatalf("not the web form's call: %+v", p)
	}
	if out, bad := call(me, "daily_report", map[string]any{"body": "Again."}); !bad || !strings.Contains(out, "append") {
		t.Fatalf("a second report a day: %s", out)
	}
	if out, bad := call(me, "daily_report", map[string]any{"body": "Ordered a belt.", "append": true}); bad || !strings.Contains(out, "Added") {
		t.Fatalf("append: %s", out)
	}
	if got := f.byDay[docs.ReportDay(time.Now())].Body; !strings.Contains(got, "Fixed the belt.") || !strings.Contains(got, "Ordered a belt.") {
		t.Fatalf("body: %q", got)
	}
	if out, _ := call(me, "list_daily_reports", nil); !strings.Contains(out, "is filed") || !strings.Contains(out, "Ordered a belt.") {
		t.Fatalf("after filing: %s", out)
	}
	if _, bad := call(&agents.Caller{OrgID: "o", AgentID: "a"}, "daily_report", map[string]any{"body": "x"}); !bad {
		t.Fatal("an agent token filed a person's report")
	}
}
