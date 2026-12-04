package clickup

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docs"
)

// world is a tiny Hearth: enough to run the gap import against and look at what
// it wrote. One struct plays the document store, the lookups and the writers,
// so a second Apply sees what the first one did.
type world struct {
	n        int
	docs     map[string]*wdoc
	refs     map[string]string // "document:clickupid" -> doc id
	comments map[string]bool   // "comment:<id>"
	files    map[string]string // attachment id -> file id
	filesLog []string
	times    []wtime
	totals   map[string][]string
	retired  map[string]bool
	people   map[string]string // active email/name -> principal
	all      []Person
	spaces   map[string]string
	posted   []wcomment
	updates  []string
	assigned map[string][]string
	never    map[string]bool // documents an earlier, stopped run left with no assignee
}

type wdoc struct {
	id, title, status string
	updated           time.Time
	version           int64
}

type wtime struct {
	id, doc, who, note string
	minutes            int
}
type wcomment struct{ doc, author, body string }

func newWorld() *world {
	return &world{
		docs: map[string]*wdoc{}, refs: map[string]string{}, comments: map[string]bool{},
		files: map[string]string{}, totals: map[string][]string{}, retired: map[string]bool{},
		people: map[string]string{
			"nina@x.test": "p-nina", "nina alvarez": "p-nina",
			"yara@x.test": "p-yara", "yara stone": "p-yara",
		},
		all: []Person{
			{PrincipalID: "p-nina", DisplayName: "Nina Alvarez", Email: "nina@x.test"},
			{PrincipalID: "p-yara", DisplayName: "Yara Stone", Email: "yara@x.test"},
		},
		spaces: map[string]string{}, assigned: map[string][]string{},
	}
}

func (w *world) next(p string) string { w.n++; return fmt.Sprintf("%s-%d", p, w.n) }

// --- Store ---
func (w *world) Create(_ context.Context, _ string, _ core.Subjects, p docs.CreateParams) (*docs.Document, error) {
	id := w.next("doc")
	w.docs[id] = &wdoc{id: id, title: p.Title, status: statusOf(p), updated: time.Now(), version: 1}
	return &docs.Document{ID: id, Kind: p.Kind, Title: p.Title}, nil
}
func statusOf(p docs.CreateParams) string {
	if p.Task != nil {
		return p.Task.Status
	}
	return ""
}
func (w *world) Update(_ context.Context, _ string, _ core.Subjects, id string, p docs.UpdateParams) (*docs.Document, error) {
	d := w.docs[id]
	if p.Title != nil {
		d.title = *p.Title
	}
	if p.Task != nil && p.Task.Status != nil {
		d.status = *p.Task.Status
	}
	d.version++
	if p.UpdatedAt != nil {
		d.updated = *p.UpdatedAt
	}
	w.updates = append(w.updates, id)
	return &docs.Document{ID: id}, nil
}
func (w *world) FindByExternalID(_ context.Context, _, _, ext string) (string, error) {
	return w.refs["document:"+ext], nil
}
func (w *world) RecordExternalRef(_ context.Context, _ string, ref core.Ref, e docs.ExternalRef) error {
	switch ref.Type {
	case core.EntityMessage:
		w.comments[e.ExternalID] = true
	case core.EntityFile, core.EntityType("file_link"):
		w.files[strings.TrimPrefix(e.ExternalID, attachmentRefPrefix)] = ref.ID
	default:
		w.refs["document:"+e.ExternalID] = ref.ID
	}
	return nil
}
func (w *world) Link(context.Context, string, core.Subjects, core.Ref, core.Ref, string) error {
	return nil
}
func (w *world) SetParent(context.Context, string, core.Subjects, string, string) error { return nil }
func (w *world) UpsertImportedProperty(_ context.Context, _ string, d docs.ImportedProperty) (string, error) {
	return "prop-" + d.ExternalID, nil
}
func (w *world) CreateSpace(_ context.Context, _ string, _ core.Subjects, name, _ string, _ *string) (string, error) {
	if id, ok := w.spaces[name]; ok {
		return id, nil
	}
	id := w.next("space")
	w.spaces[name] = id
	return id, nil
}
func (w *world) FindSpaceByName(_ context.Context, _, name string) (string, error) {
	return w.spaces[name], nil
}
func (w *world) People(context.Context, string) ([]Person, error) { return w.all, nil }
func (w *world) ProvisionPerson(context.Context, string, string, string, string) (string, error) {
	return "", nil
}
func (w *world) LogTime(_ context.Context, _ string, _ core.Subjects, docID string, minutes int, _ time.Time, note string) error {
	id := w.next("agg")
	w.totals[docID] = append(w.totals[docID], id)
	return nil
}
func (w *world) ClearImportedTime(context.Context, string, string, string) error { return nil }
func (w *world) SetEstimate(context.Context, string, core.Subjects, string, *int) error {
	return nil
}
func (w *world) AddChecklistItem(context.Context, string, core.Subjects, string, string) (string, error) {
	return "item", nil
}
func (w *world) SetChecklistItemDone(context.Context, string, core.Subjects, string, bool) error {
	return nil
}
func (w *world) PostComment(_ context.Context, _, principal, docID, body string, _ time.Time, _ string) (string, error) {
	w.posted = append(w.posted, wcomment{docID, principal, body})
	return w.next("msg"), nil
}
func (w *world) Watch(context.Context, string, string) error { return nil }
func (w *world) SetAssignees(context.Context, string, []string, string) error {
	return nil
}
func (w *world) SetProperties(context.Context, string, core.Subjects, string, map[string]string) error {
	return nil
}

// --- GapData ---
func (w *world) TaskDocs(context.Context) (map[string]string, error) {
	out := map[string]string{}
	for k, v := range w.refs {
		out[strings.TrimPrefix(k, "document:")] = v
	}
	return out, nil
}
func (w *world) DocUpdated(context.Context) (map[string]time.Time, error) {
	out := map[string]time.Time{}
	for id, d := range w.docs {
		out[id] = d.updated
	}
	return out, nil
}
func (w *world) DocVersions(context.Context) (map[string]int64, error) {
	out := map[string]int64{}
	for id, d := range w.docs {
		out[id] = d.version
	}
	return out, nil
}
func (w *world) KnownComments(context.Context) (map[string]bool, error) { return w.comments, nil }
func (w *world) KnownAttachments(context.Context) (map[string]string, error) {
	return w.files, nil
}
func (w *world) KnownTimeEntries(context.Context) (map[string]bool, error) {
	out := map[string]bool{}
	for _, t := range w.times {
		rest := strings.TrimPrefix(t.note, TimeEntryNotePrefix)
		if i := strings.IndexAny(rest, ": "); i > 0 {
			rest = rest[:i]
		}
		out[rest] = true
	}
	return out, nil
}
func (w *world) ImportedTotals(context.Context) (map[string][]string, error) {
	out := map[string][]string{}
	for d, ids := range w.totals {
		for _, id := range ids {
			if !w.retired[id] {
				out[d] = append(out[d], id)
			}
		}
	}
	return out, nil
}
func (w *world) ActivePeople(context.Context) (map[string]string, error) { return w.people, nil }
func (w *world) NeverAssigned(context.Context) (map[string]bool, error)  { return w.never, nil }
func (w *world) TopSpaces(context.Context) (map[string]string, error) {
	return map[string]string{}, nil
}

// --- writers ---
func (w *world) AttachNew(_ context.Context, _, _, docID, name, _ string, size int64, r io.Reader) (string, error) {
	b, _ := io.ReadAll(r)
	if int64(len(b)) != size {
		return "", fmt.Errorf("short read")
	}
	w.filesLog = append(w.filesLog, docID+":"+name)
	return w.next("file"), nil
}
func (w *world) LogFor(_ context.Context, _, who, docID string, minutes int, _ time.Time, note string) (string, error) {
	id := w.next("t")
	w.times = append(w.times, wtime{id: id, doc: docID, who: who, note: note, minutes: minutes})
	return id, nil
}
func (w *world) Retire(_ context.Context, ids []string) error {
	for _, id := range ids {
		w.retired[id] = true
	}
	return nil
}
func (w *world) Download(_ context.Context, url string) (io.ReadCloser, int64, string, error) {
	body := "bytes of " + url
	return io.NopCloser(strings.NewReader(body)), int64(len(body)), "image/jpeg", nil
}
func (w *world) AssignQuietly(_ context.Context, _, _ string, rows []docs.Reassignment) error {
	for _, r := range rows {
		w.assigned[r.DocID] = r.Assignees
	}
	return nil
}

func ts(s string) *time.Time {
	t, _ := time.Parse(time.RFC3339, s)
	return &t
}

func fixture(t *testing.T, w *world) (*Snapshot, Deps, *bytes.Buffer) {
	t.Helper()
	// Two tasks already in Hearth from the first import.
	a := w.next("doc")
	w.docs[a] = &wdoc{id: a, title: "Old title A", status: "todo", updated: ts("2026-08-20T00:00:00Z").UTC(), version: 3}
	w.refs["document:A"] = a
	b := w.next("doc")
	w.docs[b] = &wdoc{id: b, title: "Edited in Hearth B", status: "todo", updated: ts("2026-09-10T00:00:00Z").UTC(), version: 5}
	w.refs["document:B"] = b
	w.totals[a] = []string{"agg-a"}
	w.comments["comment:c-known"] = true
	w.files["att-known"] = "file-old"

	snap := &Snapshot{
		TakenAt: time.Now().UTC(), TeamID: "t1",
		Lists: []SnapList{{List: List{ID: "l1", Name: "Leads", Space: "Sales"}, Tasks: []Task{
			{ExternalID: "A", Title: "New title A", Status: "in progress", UpdatedAt: ts("2026-09-02T00:00:00Z")},
			{ExternalID: "B", Title: "ClickUp title B", Status: "done", UpdatedAt: ts("2026-09-03T00:00:00Z")},
			{ExternalID: "C", Title: "New, gone assignee", Assignees: []string{"Departed Person"}},
			{ExternalID: "D", Title: "New, nobody"},
			{ExternalID: "E", Title: "New, Nina", Assignees: []string{"Nina Alvarez"}},
		}}},
		Comments: map[string][]Comment{
			"A": {
				{ID: "c-known", Body: "already here", Author: "nina@x.test", At: ts("2026-08-10T00:00:00Z")},
				{ID: "c-new", Body: "added later", Author: "nina@x.test", At: ts("2026-09-01T00:00:00Z")},
				{ID: "c-stranger", Body: "from a stranger", Author: "stranger@x.test", At: ts("2026-09-01T01:00:00Z")},
			},
		},
		Attachments: map[string][]Attachment{
			"A": {
				{ID: "att-known", Title: "old.jpg", URL: "https://example.test/old"},
				{ID: "att-new", Title: "panel", Extension: "jpg", URL: "https://example.test/new", Size: 10},
				{ID: "att-gone", Title: "x", URL: "https://example.test/x", Deleted: true},
			},
		},
		TimeEntries: []TimeEntry{
			{ID: "te1", TaskID: "A", UserID: "9", Username: "Nina Alvarez", Email: "nina@x.test", Start: *ts("2026-08-15T14:00:00Z"), Minutes: 90, Note: "wiring"},
			{ID: "te2", TaskID: "A", UserID: "8", Username: "Departed Person", Email: "gone@x.test", Start: *ts("2026-08-16T14:00:00Z"), Minutes: 30},
			{ID: "te3", TaskID: "ZZ", UserID: "9", Username: "Nina Alvarez", Email: "nina@x.test", Start: *ts("2026-08-17T14:00:00Z"), Minutes: 5},
		},
	}
	var undo bytes.Buffer
	d := Deps{
		Store: w, Data: w, Files: w, Time: w, Download: w, Assign: w,
		OrgID: "org", Fallback: "p-yara", ActorID: "p-owner",
		Cutoff: *ts("2026-08-27T14:45:00Z"), EditedAfter: *ts("2026-08-27T15:15:00Z"),
		Undo: &undo,
	}
	return snap, d, &undo
}

func TestApplyAddsOnlyWhatIsMissingAndKeepsTheRules(t *testing.T) {
	w := newWorld()
	snap, d, undo := fixture(t, w)

	res, err := Apply(context.Background(), d, snap)
	if err != nil {
		t.Fatal(err)
	}
	if res.TasksCreated != 3 {
		t.Fatalf("created %d tasks, want C, D, E", res.TasksCreated)
	}
	// Assignment by the rule: gone and nobody go to Yara, Nina stays Nina.
	byTitle := map[string][]string{}
	for id, who := range w.assigned {
		byTitle[w.docs[id].title] = who
	}
	if got := byTitle["New, gone assignee"]; len(got) != 1 || got[0] != "p-yara" {
		t.Fatalf("gone assignee went to %v", got)
	}
	if got := byTitle["New, nobody"]; len(got) != 1 || got[0] != "p-yara" {
		t.Fatalf("no assignee went to %v", got)
	}
	if got := byTitle["New, Nina"]; len(got) != 1 || got[0] != "p-nina" {
		t.Fatalf("named active assignee went to %v", got)
	}
	if res.AssignedToFallback != 1 || res.NoAssignee != 1 {
		t.Fatalf("flags: fallback %d, none %d", res.AssignedToFallback, res.NoAssignee)
	}

	// A changed in ClickUp and untouched here: brought up to date. B was edited
	// here: left alone.
	if w.docs[w.refs["document:A"]].title != "New title A" || w.docs[w.refs["document:A"]].status != "doing" && w.docs[w.refs["document:A"]].status != "in_progress" {
		t.Fatalf("A = %+v", w.docs[w.refs["document:A"]])
	}
	if b := w.docs[w.refs["document:B"]]; b.title != "Edited in Hearth B" || b.version != 5 {
		t.Fatalf("B was overwritten: %+v", b)
	}
	if res.TasksUpdated != 1 || res.TasksSkippedEdited != 1 {
		t.Fatalf("updated %d, skipped %d", res.TasksUpdated, res.TasksSkippedEdited)
	}

	// Comments: the known one is skipped, the stranger's is credited in the text.
	if res.CommentsPosted != 2 || res.CommentsByUnknownAuthor != 1 {
		t.Fatalf("comments posted %d, unknown %d", res.CommentsPosted, res.CommentsByUnknownAuthor)
	}
	var stranger *wcomment
	for i := range w.posted {
		if strings.Contains(w.posted[i].body, "from a stranger") {
			stranger = &w.posted[i]
		}
	}
	if stranger == nil || !strings.HasPrefix(stranger.body, "From stranger@x.test in ClickUp:") || stranger.author != "p-yara" {
		t.Fatalf("stranger's comment = %+v", stranger)
	}

	// Attachments: only the new, live one.
	if res.FilesAttached != 1 || len(w.filesLog) != 1 || !strings.HasSuffix(w.filesLog[0], ":panel.jpg") {
		t.Fatalf("files: %+v %v", res, w.filesLog)
	}

	// Time: Nina's on Nina; the departed person's on Yara, flagged; the one
	// for a task Hearth does not have is counted and not invented. The task's
	// one-total entry is retired.
	if res.TimeEntries != 2 || res.TimeToFallback != 1 || res.TimeNoTask != 1 {
		t.Fatalf("time: %+v", res)
	}
	for _, e := range w.times {
		switch {
		case strings.Contains(e.note, "te1") && e.who != "p-nina":
			t.Fatalf("te1 went to %s", e.who)
		case strings.Contains(e.note, "te2") && (e.who != "p-yara" || !strings.Contains(e.note, "no active account")):
			t.Fatalf("te2 = %+v", e)
		}
	}
	if !w.retired["agg-a"] || res.TotalsRetired != 1 {
		t.Fatalf("the one-total entry was not retired: %v", w.retired)
	}

	// Every write is on the undo log.
	for _, want := range []string{"document ", "update ", "message ", "file ", "time ", "retired-time agg-a"} {
		if !strings.Contains(undo.String(), want) {
			t.Errorf("undo log lacks %q", want)
		}
	}
}

func TestASecondRunAddsNothing(t *testing.T) {
	w := newWorld()
	snap, d, _ := fixture(t, w)
	if _, err := Apply(context.Background(), d, snap); err != nil {
		t.Fatal(err)
	}
	var undo2 bytes.Buffer
	d.Undo = &undo2
	res, err := Apply(context.Background(), d, snap)
	if err != nil {
		t.Fatal(err)
	}
	if res.TasksCreated != 0 || res.CommentsPosted != 0 || res.FilesAttached != 0 || res.TimeEntries != 0 || res.TotalsRetired != 0 {
		t.Fatalf("a second run wrote again: %+v", res)
	}
	if undo2.Len() != 0 {
		t.Fatalf("a second run logged writes: %s", undo2.String())
	}
}

func TestCompareCountsWhatIsMissing(t *testing.T) {
	w := newWorld()
	snap, d, _ := fixture(t, w)
	cmp, err := Compare(context.Background(), snap, w, d.Cutoff, d.EditedAfter)
	if err != nil {
		t.Fatal(err)
	}
	s := cmp.Totals
	if s.Tasks != 5 || s.InHearth != 2 || s.Missing != 3 {
		t.Fatalf("tasks: %+v", s)
	}
	if s.ChangedAfterCutoff != 2 || s.ChangedUntouched != 1 || s.ChangedEdited != 1 {
		t.Fatalf("changed: %+v", s)
	}
	if s.Comments != 3 || s.CommentsMissing != 2 || s.Attachments != 2 || s.AttachmentsMissing != 1 || s.AttachmentsDeleted != 1 {
		t.Fatalf("comments and files: %+v", s)
	}
	if cmp.GoneAssignees["Departed Person"] != 1 {
		t.Fatalf("gone assignees: %v", cmp.GoneAssignees)
	}
	if cmp.TotalsToReplace != 1 {
		t.Fatalf("totals to replace = %d", cmp.TotalsToReplace)
	}
	md := cmp.Markdown()
	for _, want := range []string{"| Sales |", "TOTAL", "Departed Person"} {
		if !strings.Contains(md, want) {
			t.Errorf("report lacks %q", want)
		}
	}
	// Reading wrote nothing.
	if len(w.posted)+len(w.filesLog)+len(w.times) != 0 || len(w.docs) != 2 {
		t.Fatal("Compare wrote something")
	}
}

func TestAssigneeRule(t *testing.T) {
	active := map[string]string{"nina alvarez": "n", "ivan brooks": "i"}
	cases := []struct {
		names []string
		want  []string
		gone  bool
	}{
		{nil, []string{"Y"}, false},
		{[]string{"Nina Alvarez"}, []string{"n"}, false},
		{[]string{"Nobody Here"}, []string{"Y"}, true},
		{[]string{"Nina Alvarez", "Nobody Here", "Ivan Brooks"}, []string{"n", "Y", "i"}, true},
		{[]string{"Nobody Here", "Other Gone"}, []string{"Y"}, true},
	}
	for _, c := range cases {
		ids, primary, gone := AssigneeRule(c.names, active, "Y")
		if strings.Join(ids, ",") != strings.Join(c.want, ",") || gone != c.gone || primary != c.want[0] {
			t.Errorf("%v: got %v primary %s gone %v, want %v gone %v", c.names, ids, primary, gone, c.want, c.gone)
		}
	}
}

func TestOpsIsTheOperationsDepartment(t *testing.T) {
	if topLevelName("Ops") != "Operations" || topLevelName("Sales") != "Sales" {
		t.Fatal("the folded Ops space must resolve to Operations")
	}
}

func TestAttachmentFilenameKeepsItsExtension(t *testing.T) {
	cases := map[string]Attachment{
		"panel.jpg":        {ID: "1", Title: "panel", Extension: "jpg"},
		"panel.jpg ":       {ID: "1", Title: "panel.jpg", Extension: "jpg"},
		"attachment-9.pdf": {ID: "9", Title: "", Extension: "pdf"},
	}
	for want, a := range cases {
		if got := a.Filename(); got != strings.TrimSpace(want) {
			t.Errorf("Filename() = %q, want %q", got, want)
		}
	}
}

type cannedTransport struct{ body string }

func (c cannedTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(strings.NewReader(c.body)), Request: r}, nil
}

// ClickUp sends the string "0" as the task of an entry on no task. That used to
// fail the whole window, so six of a person's years were never read.
func TestTimeEntriesSurvivesAnEntryOnNoTask(t *testing.T) {
	body := `{"data":[
	 {"id":"1","task":{"id":"abc"},"user":{"id":7,"email":"A@x.io"},"start":"1700000000000","duration":"3600000"},
	 {"id":"2","task":"0","user":{"id":7},"start":"1700000000000","duration":"3600000"}]}`
	c := &Client{Token: "t", HTTP: &http.Client{Transport: cannedTransport{body}}}
	got, err := c.TimeEntries(context.Background(), "team", "7", time.Unix(0, 0), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].TaskID != "abc" || got[0].Minutes != 60 {
		t.Fatalf("got %+v", got)
	}
}

// routeTransport answers each request by "path?query" from a table, so a walk can be tested without a network.
type routeTransport map[string]string

func (rt routeTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	body, ok := rt[r.URL.Path+"?"+r.URL.RawQuery]
	code := 200
	if !ok {
		body, code = `{"err":"no route"}`, 404
	}
	return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

// ClickUp's space listing with archived=true returns archived spaces only, so an archived folder inside a live space
// (Ops/Sales Support) was never walked, and neither were archived tasks. Both are read now.
func TestArchivedFoldersOfLiveSpacesAndArchivedTasksAreRead(t *testing.T) {
	rt := routeTransport{
		"/api/v2/team?":                          `{"teams":[{"id":"T","name":"w"}]}`,
		"/api/v2/team/T/space?archived=false":    `{"spaces":[{"id":"S1","name":"Ops"}]}`,
		"/api/v2/team/T/space?archived=true":     `{"spaces":[{"id":"S2","name":"Old"}]}`,
		"/api/v2/space/S1/folder?archived=false": `{"folders":[{"id":"F1","name":"Live","lists":[{"id":"L1","name":"Live list","task_count":1}]}]}`,
		"/api/v2/space/S1/list?archived=false":   `{"lists":[]}`,
		"/api/v2/space/S1/folder?archived=true":  `{"folders":[{"id":"F2","name":"Sales Support","lists":[{"id":"L2","name":"Dayglow","task_count":1}]}]}`,
		"/api/v2/space/S1/list?archived=true":    `{"lists":[]}`,
		"/api/v2/space/S2/folder?archived=true":  `{"err":"private"}`,
		"/api/v2/space/S2/list?archived=true":    `{"err":"private"}`,
		"/api/v2/space/S2/folder?archived=false": `{"folders":[{"id":"F3","name":"Pipeline","lists":[{"id":"L3","name":"Quotes","task_count":2}]}]}`,
		// The folder's own lists array leaves a list out; its list endpoint has it.
		"/api/v2/folder/F1/list?archived=false": `{"lists":[{"id":"L1","name":"Live list","task_count":1}]}`,
		// An archived list inside a live folder shows only with archived=true on the folder's list endpoint.
		"/api/v2/folder/F1/list?archived=true": `{"lists":[{"id":"L9","name":"Troubleshooting","task_count":3}]}`,
		"/api/v2/space/S2/list?archived=false": `{"lists":[]}`,
	}
	c := &Client{Token: "t", Archived: true, HTTP: &http.Client{Transport: rt}}
	got, err := c.Lists(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, l := range got {
		names[l.Folder+"/"+l.Name] = true
	}
	// An archived space still holds its ordinary folders (Sales Pipeline, Shepherd Boy), and they are read too.
	if !names["Live/Live list"] || !names["Sales Support/Dayglow"] || !names["Pipeline/Quotes"] || !names["Live/Troubleshooting"] {
		t.Fatalf("lists = %+v", got)
	}

	rt["/api/v2/list/L2/task?include_closed=true&include_markdown_description=true&page=0&subtasks=true"] = `{"tasks":[{"id":"a","name":"live"}]}`
	rt["/api/v2/list/L2/task?archived=true&include_closed=true&include_markdown_description=true&page=0&subtasks=true"] = `{"tasks":[{"id":"a","name":"live"},{"id":"b","name":"archived"}]}`
	ts, err := c.TasksIn(context.Background(), "L2")
	if err != nil {
		t.Fatal(err)
	}
	if len(ts) != 2 {
		t.Fatalf("tasks = %+v", ts)
	}
}

// A SharePoint file is a link in ClickUp. Its bytes need a Microsoft sign-in, so the download fails; the link is kept on
// its task instead of lost, once.
type spDownloader struct{ *world }

func (spDownloader) Download(_ context.Context, url string) (io.ReadCloser, int64, string, error) {
	return nil, 0, "", fmt.Errorf("clickup: download returned 404 Not Found")
}

type linkRec struct {
	rows map[string][4]string
	n    int
}

func (l *linkRec) AddFileLink(_ context.Context, _, _, docID, provider, att, name, url string) (string, error) {
	l.n++
	id := fmt.Sprintf("link-%d", l.n)
	l.rows[att] = [4]string{docID, provider, name, url}
	return id, nil
}

func TestALinkedSharePointFileIsKeptAsALinkOnItsTask(t *testing.T) {
	w := newWorld()
	snap, d, undo := fixture(t, w)
	snap.Attachments["A"] = []Attachment{{ID: "sp1", Title: "Test Wall Rev 3.pdf",
		URL: "https://fireballindustries.sharepoint.com/sites/P/Shared%20Documents/Test%20Wall%20Rev%203.pdf"}}
	links := &linkRec{rows: map[string][4]string{}}
	d.Download, d.Links = spDownloader{w}, links
	res, err := Apply(context.Background(), d, snap)
	if err != nil {
		t.Fatal(err)
	}
	if res.LinksRecorded != 1 || res.FilesFailed != 0 || links.rows["sp1"][1] != "microsoft" || links.rows["sp1"][2] != "Test Wall Rev 3.pdf" {
		t.Fatalf("res %+v rows %+v", res, links.rows)
	}
	if !strings.Contains(undo.String(), "link link-1 clickup:attachment:sp1") {
		t.Fatalf("undo: %s", undo.String())
	}
	res, err = Apply(context.Background(), d, snap)
	if err != nil || res.LinksRecorded != 0 || links.n != 1 {
		t.Fatalf("a second run linked again: %+v %v n=%d", res, err, links.n)
	}
	if LinkProvider("https://x.test/y") != "" || LinkProvider("https://drive.google.com/f") != "google" ||
		LinkProvider("https://fireballindustries-my.sharepoint.com/p") != "microsoft" {
		t.Fatal("provider by host is wrong")
	}
}

// seqTransport answers 502 for the first n calls and then a real body.
type seqTransport struct {
	failures int
	calls    int
	code     int
}

func (s *seqTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	s.calls++
	if s.calls <= s.failures {
		code := s.code
		if code == 0 {
			code = 502
		}
		return &http.Response{StatusCode: code, Status: fmt.Sprint(code, " error"), Header: http.Header{},
			Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
	}
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(strings.NewReader(`{"teams":[{"id":"T","name":"w"}]}`)), Request: r}, nil
}

// A 502 from ClickUp's gateway is a busy moment: the same request works seconds later. It used to drop a whole list.
func TestAGatewayErrorIsTriedAgain(t *testing.T) {
	st := &seqTransport{failures: 3}
	c := &Client{Token: "t", Backoff5xx: time.Millisecond, HTTP: &http.Client{Transport: st}}
	var out struct {
		Teams []struct{ ID string } `json:"teams"`
	}
	if err := c.get(context.Background(), "/team", &out); err != nil || len(out.Teams) != 1 || st.calls != 4 {
		t.Fatalf("err %v teams %v calls %d", err, out.Teams, st.calls)
	}
	// A 500 is a busy moment too.
	st = &seqTransport{failures: 2, code: 500}
	c = &Client{Token: "t", Backoff5xx: time.Millisecond, HTTP: &http.Client{Transport: st}}
	if err := c.get(context.Background(), "/team", &out); err != nil || st.calls != 3 {
		t.Fatalf("a 500 was not tried again: err %v calls %d", err, st.calls)
	}
	st = &seqTransport{failures: 99}
	c = &Client{Token: "t", Backoff5xx: time.Millisecond, HTTP: &http.Client{Transport: st}}
	if err := c.get(context.Background(), "/team", &out); err == nil || st.calls != 6 {
		t.Fatalf("a permanent 502 must still fail after the retries: err %v calls %d", err, st.calls)
	}
}

// A read that lost a list to a 502 is filled in from a read of just that list, and nothing else in it changes.
func TestMergeReplacesOnlyTheListsItReads(t *testing.T) {
	base := &Snapshot{
		Lists: []SnapList{
			{List: List{ID: "l1", Name: "kept"}, Tasks: []Task{{ExternalID: "k1"}}},
			{List: List{ID: "l2", Name: "old"}, Tasks: []Task{{ExternalID: "o1"}}},
		},
		Comments:    map[string][]Comment{"k1": {{ID: "ck"}}, "o1": {{ID: "old"}}},
		Attachments: map[string][]Attachment{"k1": {{ID: "ak"}}},
		TimeEntries: []TimeEntry{{ID: "te"}},
	}
	part := &Snapshot{
		Lists:       []SnapList{{List: List{ID: "l2", Name: "new"}, Tasks: []Task{{ExternalID: "o1"}, {ExternalID: "o2"}}}},
		Comments:    map[string][]Comment{"o2": {{ID: "c2"}}},
		Attachments: map[string][]Attachment{"o2": {{ID: "a2"}}},
	}
	m := Merge(base, part)
	if len(m.AllTasks()) != 3 || len(m.TimeEntries) != 1 || len(m.Comments["k1"]) != 1 || len(m.Comments["o2"]) != 1 ||
		len(m.Comments["o1"]) != 0 || len(m.Attachments["k1"]) != 1 || len(m.Attachments["o2"]) != 1 {
		t.Fatalf("merged: %+v", m)
	}
	if len(base.AllTasks()) != 2 {
		t.Fatal("the base read was changed")
	}
}

// A run that stopped after making tasks and before assigning them leaves tasks with nobody on them; the next run gives
// them their people by the same rule instead of treating them as already done.
func TestTasksAnEarlierStoppedRunLeftUnassignedAreAssigned(t *testing.T) {
	w := newWorld()
	snap, d, _ := fixture(t, w)
	id := w.next("doc")
	w.docs[id] = &wdoc{id: id, title: "made earlier", status: "todo", updated: ts("2026-12-03T00:00:00Z").UTC(), version: 1}
	w.refs["document:E"] = id // task E is "New, Nina" in the fixture
	w.never = map[string]bool{id: true}
	if _, err := Apply(context.Background(), d, snap); err != nil {
		t.Fatal(err)
	}
	if got := w.assigned[id]; len(got) != 1 || got[0] != "p-nina" {
		t.Fatalf("assigned %v", got)
	}
}

// A list that belongs somewhere else in Hearth (contacts go to the CRM) is not made into tasks.
func TestSkippedListsMakeNoTasks(t *testing.T) {
	w := newWorld()
	snap, d, _ := fixture(t, w)
	snap.Lists = append(snap.Lists, SnapList{List: List{ID: "contacts", Name: "Imported Contacts", Space: "Sales"},
		Tasks: []Task{{ExternalID: "X1", Title: "a contact"}, {ExternalID: "X2", Title: "another"}}})
	d.SkipLists = map[string]bool{"contacts": true}
	if _, err := Apply(context.Background(), d, snap); err != nil {
		t.Fatal(err)
	}
	if _, made := w.refs["document:X1"]; made {
		t.Fatal("a skipped list was made into tasks")
	}
	if _, made := w.refs["document:C"]; !made {
		t.Fatal("the other lists were not made")
	}
}

// docsTransport answers the docs listing and each doc's pages from a table keyed by path.
type docsTransport map[string]struct {
	code int
	body string
}

func (d docsTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	e, ok := d[r.URL.Path]
	if !ok {
		e.code, e.body = 404, `{"err":"no route"}`
	}
	return &http.Response{StatusCode: e.code, Status: fmt.Sprint(e.code, " answer"), Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(strings.NewReader(e.body)), Request: r}, nil
}

const docsListing = `{"docs":[
 {"id":"D1","name":"PLC Manual","creator":1,"parent":{"id":"9","type":12}},
 {"id":"D2","name":"One Pager","creator":1,"parent":{"id":"9","type":12}},
 {"id":"D3","name":"Private","creator":1,"parent":{"id":"9","type":12}}],"next_cursor":""}`

// A doc's pages are a tree. The old reader kept only the top level, so an 18-page manual arrived as its first page.
func TestDocPagesReadsNestedPagesAndHeadsThemByDepth(t *testing.T) {
	ok := func(b string) struct {
		code int
		body string
	} {
		return struct {
			code int
			body string
		}{200, b}
	}
	tr := docsTransport{
		"/api/v3/workspaces/T/docs": ok(docsListing),
		"/api/v3/workspaces/T/docs/D1/pages": ok(`[{"name":"PLC Manual","content":"root text","creator_id":1,"pages":[
			{"name":"Chapter 1","content":"chapter one text","pages":[{"name":"Section 1.1","content":"section text","pages":[]}]},
			{"name":"Chapter 2","content":"chapter two text","pages":[]}]}]`),
		"/api/v3/workspaces/T/docs/D2/pages": ok(`[{"name":"One Pager","content":"just this","creator_id":1,"pages":[]}]`),
		"/api/v3/workspaces/T/docs/D3/pages": {403, `{"err":"no"}`},
	}
	c := &Client{Token: "t", HTTP: &http.Client{Transport: tr}}
	got, err := c.Docs(context.Background(), "T")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("docs: %+v", got)
	}
	d1 := got[0]
	for _, want := range []string{"root text", "chapter one text", "section text", "chapter two text", "### Section 1.1", "## Chapter 1"} {
		if !strings.Contains(d1.Content, want) {
			t.Errorf("the nested doc lost %q: %q", want, d1.Content)
		}
	}
	if d1.Pages != 4 || len(d1.PageTitles) != 4 {
		t.Errorf("pages %d titles %v", d1.Pages, d1.PageTitles)
	}
	if got[1].Content != "just this" || got[1].Pages != 1 {
		t.Errorf("a one-page doc is its text with no heading: %+v", got[1])
	}
	// Not readable with this key: kept by name, said so, never passed off as an empty doc.
	if got[2].PagesError == "" || got[2].Content != "" {
		t.Errorf("an unreadable doc must say so: %+v", got[2])
	}
}

// A failure that is not "not readable" stops the read and says which doc, instead of leaving a doc with an empty body.
func TestDocPagesErrorIsLoudNotAnEmptyBody(t *testing.T) {
	tr := docsTransport{
		"/api/v3/workspaces/T/docs":          {200, docsListing},
		"/api/v3/workspaces/T/docs/D1/pages": {500, `{"err":"boom"}`},
	}
	c := &Client{Token: "t", Backoff5xx: time.Millisecond, HTTP: &http.Client{Transport: tr}}
	got, err := c.Docs(context.Background(), "T")
	if err == nil || !strings.Contains(err.Error(), "D1") {
		t.Fatalf("err %v docs %+v", err, got)
	}
}

// The file host is a different domain from clickup.com, and without the key it answers every request with ClickUp's
// sign-in page and a 200. The key goes to it, and a web page where a file should be is refused, not stored.
type fileHostTransport struct{ sawAuth map[string]string }

func (f fileHostTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	f.sawAuth[r.URL.Path] = r.Header.Get("Authorization")
	if r.Header.Get("Authorization") == "" || strings.Contains(r.URL.Path, "/gone/") {
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/html; charset=utf-8"}},
			Body: io.NopCloser(strings.NewReader("<html>sign in</html>")), Request: r}, nil
	}
	return &http.Response{StatusCode: 200, ContentLength: 4, Header: http.Header{"Content-Type": {"image/png"}},
		Body: io.NopCloser(strings.NewReader("PNG!")), Request: r}, nil
}

func TestDownloadSendsTheKeyToTheFileHostAndRefusesAWebPage(t *testing.T) {
	saw := map[string]string{}
	c := &Client{Token: "tok", HTTP: &http.Client{Transport: fileHostTransport{saw}}}
	rc, size, ctype, err := c.Download(context.Background(), "https://t1.p.clickup-attachments.com/t1/a/image.png")
	if err != nil {
		t.Fatal(err)
	}
	rc.Close()
	if saw["/t1/a/image.png"] != "tok" || size != 4 || ctype != "image/png" {
		t.Fatalf("auth %q size %d type %q", saw["/t1/a/image.png"], size, ctype)
	}
	// A file that is not served comes back as a web page: refused.
	if _, _, _, err := c.Download(context.Background(), "https://t1.p.clickup-attachments.com/t1/gone/image.png"); err == nil {
		t.Fatal("a web page was accepted as an image")
	}
	// A real html attachment is allowed.
	c2 := &Client{Token: "tok", HTTP: &http.Client{Transport: fileHostTransport{saw}}}
	if _, _, _, err := c2.Download(context.Background(), "https://t1.p.clickup-attachments.com/t1/gone/page.html"); err != nil {
		t.Fatalf("an html attachment was refused: %v", err)
	}
}

// The authz_token ClickUp puts on a file address is good for one use. Without it the file host serves the file to the key
// every time, so the token is never sent.
type queryTransport struct{ sawQuery *string }

func (q queryTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	*q.sawQuery = r.URL.RawQuery
	return &http.Response{StatusCode: 200, ContentLength: 4, Header: http.Header{"Content-Type": {"image/png"}},
		Body: io.NopCloser(strings.NewReader("PNG!")), Request: r}, nil
}

func TestDownloadDropsTheOneUseToken(t *testing.T) {
	var saw string
	c := &Client{Token: "tok", HTTP: &http.Client{Transport: queryTransport{&saw}}}
	rc, _, _, err := c.Download(context.Background(), "https://t1.p.clickup-attachments.com/t1/a/image.png?authz_token=abc&x=1")
	if err != nil {
		t.Fatal(err)
	}
	rc.Close()
	if saw != "" {
		t.Fatalf("the one-use token was sent: %q", saw)
	}
}
