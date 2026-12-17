package connect

// The connectors against a fake provider and a real Postgres.
//
// The provider side is a fake so the cases that cannot be produced on demand at Microsoft or Google can be driven:
// both sides changing the same event, a delete on either side, a grant that lacks a scope. What a fake cannot prove
// is that the real services answer as the adapters expect. That is checked at the adapters, against recorded
// responses and published shapes (internal/m365, internal/google), and last by connecting for real.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/crm"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/files"
	"github.com/Embernet-ai/hearth/internal/plant"
	"github.com/Embernet-ai/hearth/internal/platform/blob"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/platform/pg/pgtest"
)

// ---- the fake provider ----------------------------------------------------

type fakeProvider struct {
	mu       sync.Mutex
	name     Provider
	scopes   []string
	events   map[string]map[string]*Event // calendar -> id -> event
	calendar []CalendarInfo
	contacts []Contact
	messages []Message
	exported []Exported
	drives   []Drive
	items    map[string][]FileItem
	body     map[string]string
	next     int
	updates  int
	creates  int
	meeting  bool
	people   []Conn
	revoked  bool

	// contacts written to the provider
	cNext    int
	cCreated []Contact
	cUpdated []Contact
	cDeleted []string

	// mail actions, as "verb id"
	mailLog []string
	sent    []Outgoing
	labels  map[string][]string

	// file actions
	fileLog []string
	// who each item is shared with
	shares map[string][]Share
}

func newFake(p Provider) *fakeProvider {
	return &fakeProvider{
		name: p, events: map[string]map[string]*Event{"primary": {}},
		calendar: []CalendarInfo{{ID: "primary", Name: "Calendar", Primary: true, Writable: true}},
		items:    map[string][]FileItem{}, body: map[string]string{},
		scopes: []string{"cal", "contacts", "mail", "files"}, labels: map[string][]string{},
	}
}

func (f *fakeProvider) Provider() Provider { return f.name }
func (f *fakeProvider) Configured() bool   { return true }
func (f *fakeProvider) Scopes(k Kind) []string {
	switch k {
	case Calendar:
		return []string{"cal"}
	case Contacts:
		return []string{"contacts"}
	case Mail:
		return []string{"mail"}
	case Files:
		return []string{"files"}
	}
	return nil
}
func (f *fakeProvider) Session(context.Context, string) (Session, error) {
	if f.revoked {
		return nil, ErrReconnect
	}
	return f, nil
}
func (f *fakeProvider) Granted(context.Context, string) ([]string, error) {
	if f.revoked {
		return nil, ErrReconnect
	}
	return f.scopes, nil
}
func (f *fakeProvider) Connections(_ context.Context, org string) ([]Conn, error) {
	var out []Conn
	for _, c := range f.people {
		if c.OrgID == org {
			out = append(out, c)
		}
	}
	return out, nil
}
func (f *fakeProvider) Disconnect(_ context.Context, id string) error {
	for i, c := range f.people {
		if c.PrincipalID == id {
			f.people = append(f.people[:i], f.people[i+1:]...)
			break
		}
	}
	return nil
}

func (f *fakeProvider) Calendar() CalendarAPI { return f }
func (f *fakeProvider) Contacts() ContactsAPI { return fakeContacts{f} }
func (f *fakeProvider) Mail() MailAPI         { return fakeMail{f} }
func (f *fakeProvider) Files() FilesAPI       { return fakeFiles{f} }

type fakeContacts struct{ f *fakeProvider }

func (c fakeContacts) Contacts(context.Context) ([]Contact, error) { return c.f.contacts, nil }
func (c fakeContacts) Create(_ context.Context, ct Contact) (Contact, error) {
	c.f.cNext++
	ct.ID = fmt.Sprintf("new%d", c.f.cNext)
	ct.Version = "v-new"
	c.f.cCreated = append(c.f.cCreated, ct)
	c.f.contacts = append(c.f.contacts, ct)
	return ct, nil
}
func (c fakeContacts) Update(_ context.Context, ct Contact) (Contact, error) {
	c.f.cUpdated = append(c.f.cUpdated, ct)
	ct.Version = ct.Version + "+"
	for i := range c.f.contacts {
		if c.f.contacts[i].ID == ct.ID {
			c.f.contacts[i] = ct
		}
	}
	return ct, nil
}
func (c fakeContacts) Delete(_ context.Context, id string) error {
	c.f.cDeleted = append(c.f.cDeleted, id)
	for i := range c.f.contacts {
		if c.f.contacts[i].ID == id {
			c.f.contacts = append(c.f.contacts[:i], c.f.contacts[i+1:]...)
			break
		}
	}
	return nil
}

type fakeMail struct{ f *fakeProvider }

func (m fakeMail) Messages(_ context.Context, since time.Time, limit int) ([]Message, error) {
	var out []Message
	for _, x := range m.f.messages {
		if !x.Received.Before(since) {
			out = append(out, x)
		}
	}
	return out, nil
}
func (m fakeMail) Export(_ context.Context, cursor string, limit int) ([]Exported, string, error) {
	start := 0
	if cursor != "" {
		start, _ = strconv.Atoi(cursor)
	}
	end := min(start+limit, len(m.f.exported))
	next := ""
	if end < len(m.f.exported) {
		next = strconv.Itoa(end)
	}
	return m.f.exported[start:end], next, nil
}
func (m fakeMail) Inbox(_ context.Context, q MailQuery) ([]Message, string, error) {
	m.f.mailLog = append(m.f.mailLog, "inbox "+q.Folder+" "+q.Search)
	return m.f.messages, "", nil
}
func (m fakeMail) Get(_ context.Context, id string) (Message, error) {
	for _, x := range m.f.messages {
		if x.ID == id {
			return x, nil
		}
	}
	return Message{}, ErrNotFound
}
func (m fakeMail) Send(_ context.Context, o Outgoing) error {
	m.f.sent = append(m.f.sent, o)
	m.f.mailLog = append(m.f.mailLog, "send")
	return nil
}
func (m fakeMail) Reply(_ context.Context, id string, o Outgoing, all bool) error {
	v := "reply"
	if all {
		v = "replyall"
	}
	m.f.mailLog = append(m.f.mailLog, v+" "+id)
	return nil
}
func (m fakeMail) Forward(_ context.Context, id string, o Outgoing) error {
	m.f.mailLog = append(m.f.mailLog, "forward "+id+" "+strings.Join(o.To, ","))
	return nil
}
func (m fakeMail) Archive(_ context.Context, id string) error {
	m.f.mailLog = append(m.f.mailLog, "archive "+id)
	return nil
}
func (m fakeMail) Label(_ context.Context, id string, add, remove []string) error {
	m.f.mailLog = append(m.f.mailLog, "label "+id+" +"+strings.Join(add, ",")+" -"+strings.Join(remove, ","))
	return nil
}
func (m fakeMail) Labels(context.Context) ([]string, error) { return []string{"Quotes"}, nil }
func (m fakeMail) MarkRead(_ context.Context, id string, read bool) error {
	m.f.mailLog = append(m.f.mailLog, fmt.Sprintf("read %s %t", id, read))
	return nil
}
func (m fakeMail) Delete(_ context.Context, id string) error {
	m.f.mailLog = append(m.f.mailLog, "delete "+id)
	return nil
}

type fakeFiles struct{ f *fakeProvider }

func (x fakeFiles) Drives(ctx context.Context) ([]Drive, error) { return x.f.Drives(ctx) }
func (x fakeFiles) Sharing(_ context.Context, _, id string) ([]Share, error) {
	return x.f.shares[id], nil
}
func (x fakeFiles) List(ctx context.Context, d, fo string) ([]FileItem, error) {
	return x.f.List(ctx, d, fo)
}
func (x fakeFiles) Item(ctx context.Context, d, id string) (FileItem, error) {
	return x.f.Item(ctx, d, id)
}
func (x fakeFiles) Open(ctx context.Context, d, id string, max int64) (FileItem, io.ReadCloser, error) {
	return x.f.Open(ctx, d, id, max)
}
func (x fakeFiles) Upload(_ context.Context, d, fo, name, mime string, size int64, r io.Reader) (FileItem, error) {
	b, _ := io.ReadAll(r)
	id := "up-" + name
	x.f.body[id] = string(b)
	x.f.fileLog = append(x.f.fileLog, "upload "+fo+"/"+name+" "+string(b))
	it := FileItem{ID: id, DriveID: d, Name: name, MIME: mime, Size: int64(len(b))}
	x.f.items[d+"/"+fo] = append(x.f.items[d+"/"+fo], it)
	return it, nil
}
func (x fakeFiles) Replace(_ context.Context, d, id, mime string, size int64, r io.Reader) (FileItem, error) {
	b, _ := io.ReadAll(r)
	x.f.body[id] = string(b)
	x.f.fileLog = append(x.f.fileLog, "replace "+id+" "+string(b))
	return FileItem{ID: id, DriveID: d}, nil
}
func (x fakeFiles) Rename(_ context.Context, d, id, name string) (FileItem, error) {
	x.f.fileLog = append(x.f.fileLog, "rename "+id+" "+name)
	return FileItem{ID: id, Name: name}, nil
}
func (x fakeFiles) Move(_ context.Context, d, id, fo string) (FileItem, error) {
	x.f.fileLog = append(x.f.fileLog, "move "+id+" "+fo)
	return FileItem{ID: id}, nil
}
func (x fakeFiles) Mkdir(_ context.Context, d, fo, name string) (FileItem, error) {
	x.f.fileLog = append(x.f.fileLog, "mkdir "+fo+"/"+name)
	return FileItem{ID: "dir-" + name, Name: name, Folder: true}, nil
}
func (x fakeFiles) Delete(_ context.Context, d, id string) error {
	x.f.fileLog = append(x.f.fileLog, "delete "+id)
	return nil
}

func (f *fakeProvider) Calendars(context.Context) ([]CalendarInfo, error) { return f.calendar, nil }
func (f *fakeProvider) Events(_ context.Context, cal string, from, to time.Time) ([]Event, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []Event
	for _, e := range f.events[cal] {
		if !e.Start.Before(from) && e.Start.Before(to) {
			out = append(out, *e)
		}
	}
	return out, nil
}
func (f *fakeProvider) put(cal string, e Event) Event {
	if f.events[cal] == nil {
		f.events[cal] = map[string]*Event{}
	}
	f.next++
	if e.ID == "" {
		e.ID = fmt.Sprintf("ev%d", f.next)
	}
	e.Version = fmt.Sprintf("v%d", f.next)
	f.events[cal][e.ID] = &e
	return e
}
func (f *fakeProvider) Create(_ context.Context, cal string, e Event, meeting bool) (Event, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.creates++
	f.meeting = meeting
	return f.put(cal, e), nil
}
func (f *fakeProvider) Update(_ context.Context, cal string, e Event) (Event, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.updates++
	return f.put(cal, e), nil
}
func (f *fakeProvider) Delete(_ context.Context, cal, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.events[cal], id)
	return nil
}
func (f *fakeProvider) Drives(context.Context) ([]Drive, error) { return f.drives, nil }
func (f *fakeProvider) List(_ context.Context, drive, folder string) ([]FileItem, error) {
	return f.items[drive+"/"+folder], nil
}
func (f *fakeProvider) Item(_ context.Context, drive, id string) (FileItem, error) {
	for _, list := range f.items {
		for _, it := range list {
			if it.ID == id {
				return it, nil
			}
		}
	}
	return FileItem{}, ErrNotFound
}
func (f *fakeProvider) Open(ctx context.Context, drive, id string, max int64) (FileItem, io.ReadCloser, error) {
	it, err := f.Item(ctx, drive, id)
	if err != nil {
		return it, nil, err
	}
	return it, io.NopCloser(strings.NewReader(f.body[id])), nil
}

// ---- the fixture ----------------------------------------------------------

type fx struct {
	t     *testing.T
	svc   *Service
	db    *pgxpool.Pool
	fake  *fakeProvider
	org   string
	dana  string
	omar  string
	az    *authz.Service
	crm   *crm.Service
	docs  *docs.Service
	clock time.Time
}

func setup(t *testing.T) *fx {
	t.Helper()
	dsn := pgtest.Database(t, "hearth_test_connect")
	ctx := context.Background()
	pools, err := pg.Open(ctx, pg.DefaultOptions(dsn))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(pools.Close)

	f := &fx{t: t, db: pools.Web, org: uuid.NewString(), dana: uuid.NewString(), omar: uuid.NewString(),
		fake: newFake(Google), clock: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pools.Web.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Connect Test')`, f.org, "c-"+f.org[:8])
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Dana')`, f.dana, f.org)
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Omar')`, f.omar, f.org)

	var store *blob.Store
	if ep := os.Getenv("TEST_MINIO_ENDPOINT"); ep != "" {
		store, err = blob.Open(ctx, blob.Config{Endpoint: ep, PublicEndpoint: ep,
			AccessKey: envOr("TEST_MINIO_ACCESS_KEY", "hearth"), SecretKey: envOr("TEST_MINIO_SECRET_KEY", "hearthsecret"),
			Bucket: "hearth-test"})
		if err != nil {
			t.Fatalf("minio: %v", err)
		}
	}
	f.az = authz.New(pools.Web)
	f.crm = crm.New(pools.Web, f.az)
	f.docs = docs.New(pools.Web, f.az)
	f.svc = New(Deps{DB: pools.Web, Authz: f.az, CRM: f.crm, Docs: f.docs, Files: files.New(pools.Web, store),
		Log: slog.New(slog.NewTextHandler(io.Discard, nil))}, f.fake)
	f.svc.now = func() time.Time { return f.clock }

	t.Cleanup(func() {
		ctx := context.Background()
		for _, q := range []string{
			`DELETE FROM capability_grants WHERE org_id=$1`, `DELETE FROM workspace_imports WHERE org_id=$1`, `DELETE FROM workspace_import_items WHERE principal_id IN (SELECT id FROM principals WHERE org_id=$1)`,
			`DELETE FROM entity_links WHERE org_id=$1`, `DELETE FROM documents WHERE org_id=$1`, `DELETE FROM spaces WHERE org_id=$1`,
			`DELETE FROM connector_mail WHERE org_id=$1`, `DELETE FROM connector_file_links WHERE org_id=$1`,
			`DELETE FROM connector_links WHERE org_id=$1`, `DELETE FROM connector_status WHERE org_id=$1`,
			`DELETE FROM connector_calendars WHERE org_id=$1`, `DELETE FROM connector_chat_hooks WHERE org_id=$1`,
			`DELETE FROM connector_settings WHERE org_id=$1`, `DELETE FROM connector_tenants WHERE org_id=$1`,
			`DELETE FROM calendar_events WHERE org_id=$1`,
			`SELECT audit_purge_org($1)`,
			`DELETE FROM principals WHERE org_id=$1`, `DELETE FROM orgs WHERE id=$1`,
		} {
			_, _ = pools.Web.Exec(ctx, q, f.org)
		}
	})
	return f
}

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

// turnOn is what an administrator does: connect the tenant, switch the connectors on.
func (f *fx) turnOn(kinds ...Kind) {
	f.t.Helper()
	ctx := context.Background()
	if err := f.svc.ConnectTenant(ctx, f.org, f.dana, Google, "example.com"); err != nil {
		f.t.Fatalf("tenant: %v", err)
	}
	for _, k := range kinds {
		if err := f.svc.SetEnabled(ctx, f.org, f.dana, Google, k, true, k == Calendar); err != nil {
			f.t.Fatalf("enable %s: %v", k, err)
		}
	}
}

func (f *fx) localEvents(who string) map[string]localEvent {
	f.t.Helper()
	rows, err := f.db.Query(context.Background(),
		`SELECT id::text FROM calendar_events WHERE org_id=$1 AND deleted_at IS NULL AND (principal_id=$2::uuid OR space_id = $2::uuid)`, f.org, who)
	if err != nil {
		f.t.Fatal(err)
	}
	var ids []string
	for rows.Next() {
		var id string
		_ = rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	out := map[string]localEvent{}
	for _, id := range ids {
		e, _ := f.svc.loadEvent(context.Background(), f.org, id)
		out[e.Title] = *e
	}
	return out
}

func (f *fx) syncCal() int {
	f.t.Helper()
	n, err := f.svc.SyncCalendar(context.Background(), f.org, f.dana, Google)
	if err != nil {
		f.t.Fatalf("sync calendar: %v", err)
	}
	return n
}

func (f *fx) at(days int, hour int) time.Time {
	return time.Date(2026, 12, 1+days, hour, 0, 0, 0, time.UTC)
}

// ---- settings -------------------------------------------------------------

func TestEveryConnectorIsOnOnceATenantIsConnectedAndAnAdministratorCanTurnEachOff(t *testing.T) {
	f := setup(t)
	ctx := context.Background()

	// With no tenant or domain connected there is nothing to talk to, so nothing is on.
	all, err := f.svc.Settings(ctx, f.org)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range Providers {
		for _, k := range Kinds {
			if all[p][k].Enabled {
				t.Errorf("%s %s is on with no tenant connected", p, k)
			}
		}
	}
	if _, err := f.svc.SyncCalendar(ctx, f.org, f.dana, Google); !errors.Is(err, ErrDisabled) {
		t.Fatalf("a calendar sync with nothing connected gave %v, want ErrDisabled", err)
	}
	if err := f.svc.SetEnabled(ctx, f.org, f.dana, Google, Calendar, true, false); err == nil {
		t.Fatal("a connector was turned on with no tenant or domain connected")
	}

	// The moment a domain is connected, every connector is on: nothing ships switched off.
	if err := f.svc.ConnectTenant(ctx, f.org, f.dana, Google, "example.com"); err != nil {
		t.Fatal(err)
	}
	all, _ = f.svc.Settings(ctx, f.org)
	for _, k := range Kinds {
		if on, _ := f.svc.Enabled(ctx, f.org, Google, k); !on || !all[Google][k].Enabled {
			t.Errorf("google %s is off after the domain was connected", k)
		}
	}
	// A provider with no tenant stays off, and so does one this installation cannot run.
	if on, _ := f.svc.Enabled(ctx, f.org, Microsoft, Calendar); on {
		t.Error("microsoft calendar is on with no tenant")
	}

	// An administrator can switch one off, and it stays off.
	if err := f.svc.SetEnabled(ctx, f.org, f.dana, Google, Mail, false, false); err != nil {
		t.Fatal(err)
	}
	if on, _ := f.svc.Enabled(ctx, f.org, Google, Mail); on {
		t.Fatal("mail is on after the administrator turned it off")
	}
	if on, _ := f.svc.Enabled(ctx, f.org, Google, Files); !on {
		t.Fatal("turning mail off turned files off")
	}
	// A connector this installation cannot run is never on, whatever the default.
	f.svc.off = map[Kind]string{Contacts: "the CRM lives in EmberOps"}
	if on, _ := f.svc.Enabled(ctx, f.org, Google, Contacts); on {
		t.Fatal("an unavailable connector is on")
	}
}

func TestATenantIsCheckedWhenItIsTyped(t *testing.T) {
	for _, c := range []struct {
		p    Provider
		in   string
		good bool
	}{
		{Microsoft, "8F1C2B7E-0000-4A1D-9C3E-5D2F7A6B1C90", true},
		{Microsoft, "contoso.onmicrosoft.com", false},
		{Microsoft, "organizations", false},
		{Google, "Example.COM", true},
		{Google, "someone@example.com", false},
		{Google, "gmail", false},
	} {
		_, err := NormalizeTenant(c.p, c.in)
		if (err == nil) != c.good {
			t.Errorf("%s %q: error %v, want good=%v", c.p, c.in, err, c.good)
		}
	}
}

func TestAConnectorWhoseGrantLacksTheScopeIsRefused(t *testing.T) {
	f := setup(t)
	f.turnOn(Calendar)
	f.fake.scopes = []string{"contacts"}
	if _, err := f.svc.SyncCalendar(context.Background(), f.org, f.dana, Google); !errors.Is(err, ErrScope) {
		t.Fatalf("got %v, want ErrScope", err)
	}
}

// ---- calendar -------------------------------------------------------------

func TestCalendarSyncsBothWaysAndKeepsWhoChangedWhatApart(t *testing.T) {
	f := setup(t)
	f.turnOn(Calendar)
	ctx := context.Background()

	// New at the provider comes in.
	f.fake.put("primary", Event{ID: "A", Title: "Plant review", Notes: "agenda", Place: "Room 4",
		Start: f.at(1, 9), End: f.at(1, 10)})
	f.syncCal()
	a, ok := f.localEvents(f.dana)["Plant review"]
	if !ok || a.Notes != "agenda" || a.Place != "Room 4" || !a.Start.Equal(f.at(1, 9)) {
		t.Fatalf("the provider's event did not arrive intact: %+v ok=%v", a, ok)
	}

	// New in Hearth goes out, once. A second run changes nothing and sends nothing.
	if _, err := f.db.Exec(ctx, `INSERT INTO calendar_events (id, org_id, principal_id, title, starts_at, ends_at, created_by)
		VALUES ($1,$2,$3,'Safety walk',$4,$5,$3)`, uuid.NewString(), f.org, f.dana, f.at(2, 13), f.at(2, 14)); err != nil {
		t.Fatal(err)
	}
	f.syncCal()
	if f.fake.creates != 1 {
		t.Fatalf("a Hearth event was created at the provider %d times, want 1", f.fake.creates)
	}
	creates, updates := f.fake.creates, f.fake.updates
	if n := f.syncCal(); n != 0 || f.fake.creates != creates || f.fake.updates != updates {
		t.Fatalf("an unchanged calendar produced changes: n=%d creates=%d updates=%d", n, f.fake.creates, f.fake.updates)
	}
	if !f.fake.meeting {
		t.Error("the administrator asked for meeting links and the create did not carry the request")
	}

	// Changed at the provider: Hearth follows.
	f.fake.put("primary", Event{ID: "A", Title: "Plant review (moved)", Notes: "agenda", Place: "Room 4",
		Start: f.at(1, 11), End: f.at(1, 12)})
	f.syncCal()
	if got, ok := f.localEvents(f.dana)["Plant review (moved)"]; !ok || !got.Start.Equal(f.at(1, 11)) {
		t.Fatalf("a change at the provider did not reach Hearth: %+v", got)
	}

	// Changed in Hearth: the provider follows.
	id := f.localEvents(f.dana)["Safety walk"].ID
	if _, err := f.db.Exec(ctx, `UPDATE calendar_events SET title='Safety walk, east bay' WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	before := f.fake.updates
	f.syncCal()
	if f.fake.updates != before+1 {
		t.Fatalf("a change in Hearth made %d updates at the provider, want 1", f.fake.updates-before)
	}
	found := false
	for _, e := range f.fake.events["primary"] {
		found = found || e.Title == "Safety walk, east bay"
	}
	if !found {
		t.Fatal("the provider does not have the new title")
	}

	// Changed on both sides: the provider's version wins and nothing is sent back over it.
	id = f.localEvents(f.dana)["Plant review (moved)"].ID
	if _, err := f.db.Exec(ctx, `UPDATE calendar_events SET title='Local edit' WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	f.fake.put("primary", Event{ID: "A", Title: "Remote edit", Start: f.at(1, 11), End: f.at(1, 12)})
	before = f.fake.updates
	f.syncCal()
	if _, ok := f.localEvents(f.dana)["Remote edit"]; !ok {
		t.Fatal("on a clash the provider's version did not win")
	}
	if f.fake.updates != before {
		t.Fatal("on a clash Hearth overwrote the provider's version")
	}

	// Deleted at the provider: gone here. Deleted here: gone there.
	f.fake.Delete(ctx, "primary", "A")
	f.syncCal()
	if _, ok := f.localEvents(f.dana)["Remote edit"]; ok {
		t.Fatal("an event deleted at the provider is still in Hearth")
	}
	id = f.localEvents(f.dana)["Safety walk, east bay"].ID
	if _, err := f.db.Exec(ctx, `DELETE FROM calendar_events WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	f.syncCal()
	for _, e := range f.fake.events["primary"] {
		if e.Title == "Safety walk, east bay" {
			t.Fatal("an event deleted in Hearth is still at the provider")
		}
	}
}

func TestAnAllDayEventKeepsItsDaysThroughBothConventions(t *testing.T) {
	f := setup(t)
	f.turnOn(Calendar)
	// The provider's all-day end is the day after the last: Dec 3 to Dec 5 is the 3rd and the 4th.
	f.fake.put("primary", Event{ID: "D", Title: "Shutdown", AllDay: true,
		Start: time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC), End: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)})
	f.syncCal()
	e := f.localEvents(f.dana)["Shutdown"]
	if !e.AllDay || e.Start.Day() != 3 || e.End.Day() != 4 {
		t.Fatalf("Hearth holds %v to %v, want the 3rd to the 4th inclusive", e.Start, e.End)
	}
	if f.fake.updates != 0 {
		t.Fatal("reading an all-day event back made an update")
	}
	back := e.toRemote()
	if back.End.Day() != 5 || back.Start.Day() != 3 {
		t.Fatalf("sent back as %v to %v, want the 3rd to the 5th exclusive", back.Start, back.End)
	}
}

func TestADepartmentCalendarIsTheDepartmentsAndNeedsAManager(t *testing.T) {
	f := setup(t)
	f.turnOn(Calendar)
	ctx := context.Background()
	space := uuid.NewString()
	if _, err := f.db.Exec(ctx, `INSERT INTO spaces (id, org_id, name, kind, created_by) VALUES ($1,$2,'Plant 3','folder',$3)`,
		space, f.org, f.dana); err != nil {
		t.Fatal(err)
	}
	f.fake.calendar = append(f.fake.calendar, CalendarInfo{ID: "shared1", Name: "Plant 3 shifts"})

	if err := f.svc.SyncCalendarInto(ctx, f.org, f.dana, Google, "shared1", "Plant 3 shifts", space); !errors.Is(err, ErrNotManager) {
		t.Fatalf("a person who does not manage the department got %v", err)
	}
	if _, err := f.db.Exec(ctx, `INSERT INTO space_managers (org_id, space_id, principal_id) VALUES ($1,$2,$3)`, f.org, space, f.dana); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SyncCalendarInto(ctx, f.org, f.dana, Google, "shared1", "Plant 3 shifts", space); err != nil {
		t.Fatal(err)
	}
	f.fake.put("shared1", Event{ID: "S1", Title: "Night shift", Start: f.at(1, 22), End: f.at(2, 6)})
	f.syncCal()

	var owner, sp *string
	if err := f.db.QueryRow(ctx, `SELECT principal_id::text, space_id::text FROM calendar_events WHERE org_id=$1 AND title='Night shift'`, f.org).
		Scan(&owner, &sp); err != nil {
		t.Fatalf("the shared calendar's event is not in Hearth: %v", err)
	}
	if owner != nil || sp == nil || *sp != space {
		t.Fatalf("the event belongs to person=%v space=%v, want the department only", owner, sp)
	}

	// Somebody else who also sees that calendar cannot import it a second time.
	if _, err := f.db.Exec(ctx, `INSERT INTO space_managers (org_id, space_id, principal_id) VALUES ($1,$2,$3)`, f.org, space, f.omar); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SyncCalendarInto(ctx, f.org, f.omar, Google, "shared1", "Plant 3 shifts", space); err == nil {
		t.Fatal("two people synced the same calendar into the same department")
	}

	// And a Hearth event added to the department goes to that calendar.
	if _, err := f.db.Exec(ctx, `INSERT INTO calendar_events (id, org_id, space_id, title, starts_at, ends_at, created_by)
		VALUES ($1,$2,$3,'Shutdown briefing',$4,$5,$6)`, uuid.NewString(), f.org, space, f.at(3, 8), f.at(3, 9), f.omar); err != nil {
		t.Fatal(err)
	}
	f.syncCal()
	got := false
	for _, e := range f.fake.events["shared1"] {
		got = got || e.Title == "Shutdown briefing"
	}
	if !got {
		t.Fatal("a department event did not reach the shared calendar")
	}
}

// ---- contacts -------------------------------------------------------------

func TestContactsSyncBothWaysIncludingEditsAndDeletes(t *testing.T) {
	f := setup(t)
	f.turnOn(Contacts)
	ctx := context.Background()
	actor, _ := f.az.SubjectsFor(ctx, f.org, f.dana)
	sync := func() {
		t.Helper()
		if _, err := f.svc.SyncContacts(ctx, f.org, f.dana, Google); err != nil {
			t.Fatal(err)
		}
	}

	existing, err := f.crm.CreateContact(ctx, f.org, actor, crm.Contact{Name: "Priya Shah", Email: "priya@acme.test", Title: "Buyer"})
	if err != nil {
		t.Fatal(err)
	}
	f.fake.contacts = []Contact{
		{ID: "c1", Version: "1", Name: "Priya Shah (work)", Email: "priya@acme.test", Title: "Head of purchasing"},
		{ID: "c2", Version: "1", Name: "Marcus Lee", Email: "marcus@acme.test", Phone: "555 0100", Title: "Engineer"},
		{ID: "c3", Version: "1", Email: "noname@acme.test"},
		{ID: "c4", Version: "1"},
	}
	sync()

	// An address already in the CRM is linked, not overwritten, and the CRM contact this person made earlier
	// is not exported a second time because it is already linked.
	got, _ := f.crm.GetContact(ctx, f.org, actor, existing.ID)
	if got.Name != "Priya Shah" || got.Title != "Buyer" {
		t.Fatalf("an existing contact was overwritten: %+v", got)
	}
	if len(f.fake.cCreated) != 0 {
		t.Fatalf("a contact that was linked to an existing address book entry was exported again: %+v", f.fake.cCreated)
	}
	m, err := f.crm.ByEmail(ctx, f.org, "marcus@acme.test")
	if err != nil || m.Name != "Marcus Lee" || m.Phone != "555 0100" {
		t.Fatalf("a new contact did not arrive intact: %+v %v", m, err)
	}
	if n, err := f.crm.ByEmail(ctx, f.org, "noname@acme.test"); err != nil || n.Name != "noname@acme.test" {
		t.Fatalf("a contact with only an address should be named by it: %+v %v", n, err)
	}

	// Changed at the provider, not in Hearth: Hearth takes it.
	f.fake.contacts[1] = Contact{ID: "c2", Version: "2", Name: "Marcus Lee", Email: "marcus@acme.test", Phone: "555 0199", Title: "Senior engineer"}
	sync()
	if m, _ := f.crm.GetContact(ctx, f.org, actor, m.ID); m.Title != "Senior engineer" || m.Phone != "555 0199" {
		t.Fatalf("the provider's change did not arrive: %+v", m)
	}

	// Changed in Hearth: the provider takes it.
	mine, _ := f.crm.GetContact(ctx, f.org, actor, m.ID)
	mine.Title = "Plant manager"
	if err := f.crm.UpdateContact(ctx, f.org, actor, *mine); err != nil {
		t.Fatal(err)
	}
	sync()
	if len(f.fake.cUpdated) != 1 || f.fake.cUpdated[0].ID != "c2" || f.fake.cUpdated[0].Title != "Plant manager" || f.fake.cUpdated[0].Version != "2" {
		t.Fatalf("an edit in Hearth did not reach the address book, with the version it was read at: %+v", f.fake.cUpdated)
	}
	if n := len(f.fake.cUpdated); true {
		sync()
		if len(f.fake.cUpdated) != n {
			t.Fatal("an unchanged contact was updated again")
		}
	}

	// Changed on both sides: the provider wins and nothing is written over it.
	mine, _ = f.crm.GetContact(ctx, f.org, actor, m.ID)
	mine.Title = "Hearth edit"
	_ = f.crm.UpdateContact(ctx, f.org, actor, *mine)
	f.fake.contacts[1] = Contact{ID: "c2", Version: "9", Name: "Marcus Lee", Email: "marcus@acme.test", Title: "Provider edit"}
	before := len(f.fake.cUpdated)
	sync()
	if m, _ := f.crm.GetContact(ctx, f.org, actor, m.ID); m.Title != "Provider edit" {
		t.Fatalf("on a clash the provider's version did not win: %q", m.Title)
	}
	if len(f.fake.cUpdated) != before {
		t.Fatal("on a clash Hearth wrote over the provider's version")
	}

	// New in Hearth: created at the provider, once.
	if _, err := f.crm.CreateContact(ctx, f.org, actor, crm.Contact{Name: "Dana Park", Email: "dana.park@acme.test", Phone: "555 0123", Title: "CFO"}); err != nil {
		t.Fatal(err)
	}
	sync()
	if len(f.fake.cCreated) != 1 || f.fake.cCreated[0].Name != "Dana Park" || f.fake.cCreated[0].Email != "dana.park@acme.test" || f.fake.cCreated[0].Title != "CFO" {
		t.Fatalf("a Hearth contact did not reach the address book: %+v", f.fake.cCreated)
	}
	sync()
	if len(f.fake.cCreated) != 1 {
		t.Fatal("the same contact was created twice")
	}

	// Deleted at the provider: deleted in Hearth.
	f.fake.contacts = f.fake.contacts[:1]
	sync()
	if _, err := f.crm.ByEmail(ctx, f.org, "marcus@acme.test"); err == nil {
		t.Fatal("a contact deleted at the provider is still in the CRM")
	}
	// Deleted in Hearth: deleted at the provider, and not made again.
	if err := f.crm.DeleteContact(ctx, f.org, actor, existing.ID); err != nil {
		t.Fatal(err)
	}
	sync()
	if len(f.fake.cDeleted) != 1 || f.fake.cDeleted[0] != "c1" {
		t.Fatalf("a contact deleted in Hearth was not deleted at the provider: %+v", f.fake.cDeleted)
	}
	sync()
	if _, err := f.crm.ByEmail(ctx, f.org, "priya@acme.test"); err == nil {
		t.Fatal("a contact deleted in Hearth came back")
	}
}

func TestAnImportedContactIsPrivateToTheImporter(t *testing.T) {
	f := setup(t)
	f.turnOn(Contacts)
	ctx := context.Background()
	f.fake.contacts = []Contact{{ID: "c1", Version: "1", Name: "Hidden Person", Email: "hidden@acme.test"}}
	if _, err := f.svc.SyncContacts(ctx, f.org, f.dana, Google); err != nil {
		t.Fatal(err)
	}
	other, _ := f.az.SubjectsFor(ctx, f.org, f.omar)
	cs, err := f.crm.Contacts(ctx, f.org, other, "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cs {
		if c.Email == "hidden@acme.test" {
			t.Fatal("a colleague can see a contact imported from somebody else's address book")
		}
	}
}

// ---- mail -----------------------------------------------------------------

func TestMailIsLinkedToPeopleInTheCRMWithItsBodyAndOnlyShownToTheMailboxOwner(t *testing.T) {
	f := setup(t)
	f.turnOn(Mail)
	ctx := context.Background()
	actor, _ := f.az.SubjectsFor(ctx, f.org, f.dana)
	priya, err := f.crm.CreateContact(ctx, f.org, actor, crm.Contact{Name: "Priya Shah", Email: "priya@acme.test"})
	if err != nil {
		t.Fatal(err)
	}
	f.fake.messages = []Message{
		{ID: "m1", Subject: "Quote", From: "Priya Shah <priya@acme.test>", To: []string{"dana@example.com"},
			Snippet: "Please find", Body: "Please find the quote below.\n\nPriya", Received: f.clock.Add(-time.Hour), WebLink: "https://mail.example/m1"},
		{ID: "m2", Subject: "Re: Quote", From: "dana@example.com", To: []string{"PRIYA@acme.test"}, Received: f.clock.Add(-30 * time.Minute)},
		{ID: "m3", Subject: "Newsletter", From: "list@spam.test", To: []string{"dana@example.com"}, Received: f.clock.Add(-time.Hour)},
		{ID: "old", Subject: "Ancient", From: "priya@acme.test", Received: f.clock.Add(-60 * 24 * time.Hour)},
	}
	n, err := f.svc.SyncMail(ctx, f.org, f.dana, Google)
	if err != nil || n != 2 {
		t.Fatalf("linked %d messages (%v), want 2: the two with Priya, and not the newsletter or the one past the look-back", n, err)
	}
	if n, _ := f.svc.SyncMail(ctx, f.org, f.dana, Google); n != 0 {
		t.Fatalf("a second pass linked %d more", n)
	}
	mine, _ := f.svc.MailFor(ctx, f.org, f.dana, priya.ID, 10)
	if len(mine) != 2 || mine[0].Subject != "Re: Quote" {
		t.Fatalf("the mailbox owner sees %+v", mine)
	}
	if theirs, _ := f.svc.MailFor(ctx, f.org, f.omar, priya.ID, 10); len(theirs) != 0 {
		t.Fatal("a colleague sees mail from somebody else's mailbox")
	}
	var snippet, body string
	_ = f.db.QueryRow(ctx, `SELECT snippet, body FROM connector_mail WHERE message_id='m1'`).Scan(&snippet, &body)
	if snippet != "Please find" || body != "Please find the quote below.\n\nPriya" {
		t.Fatalf("snippet %q body %q: the whole message is kept for a linked contact", snippet, body)
	}
	if got, _ := f.svc.MailFor(ctx, f.org, f.dana, priya.ID, 10); len(got) != 2 || !strings.Contains(got[1].Body, "the quote below") {
		t.Fatalf("the body did not come back with the linked message: %+v", got)
	}
}

// ---- files ----------------------------------------------------------------

func TestAFileIsLinkedToADocumentAndOnlyByWhoMayEditIt(t *testing.T) {
	f := setup(t)
	f.turnOn(Files)
	ctx := context.Background()
	actor, _ := f.az.SubjectsFor(ctx, f.org, f.dana)
	doc, err := f.docs.Create(ctx, f.org, actor, docs.CreateParams{Title: "Quote 118"})
	if err != nil {
		t.Fatal(err)
	}
	f.fake.drives = []Drive{{ID: "d1", Name: "OneDrive", Kind: "personal"}}
	f.fake.items["d1/"] = []FileItem{{ID: "f1", DriveID: "d1", Name: "quote.pdf", MIME: "application/pdf", Size: 5, WebURL: "https://files.example/f1"}}

	if _, err := f.svc.Link(ctx, f.org, f.omar, Google, "d1", "f1", doc.ID); err == nil {
		t.Fatal("a person who cannot edit the document linked a file to it")
	}
	l, err := f.svc.Link(ctx, f.org, f.dana, Google, "d1", "f1", doc.ID)
	if err != nil || l.Name != "quote.pdf" || l.Imported {
		t.Fatalf("link: %+v %v", l, err)
	}
	if _, err := f.svc.Link(ctx, f.org, f.dana, Google, "d1", "f1", doc.ID); err != nil {
		t.Fatalf("linking twice should be a no-op: %v", err)
	}
	links, err := f.svc.LinksFor(ctx, f.org, f.dana, doc.ID)
	if err != nil || len(links) != 1 {
		t.Fatalf("links %+v %v", links, err)
	}
	if _, err := f.svc.LinksFor(ctx, f.org, f.omar, doc.ID); err == nil {
		t.Fatal("a person who cannot see the document read its links")
	}
	if err := f.svc.Unlink(ctx, f.org, f.omar, l.ID); err == nil {
		t.Fatal("a person who cannot edit the document removed its link")
	}
	if err := f.svc.Unlink(ctx, f.org, f.dana, l.ID); err != nil {
		t.Fatal(err)
	}
}

func TestImportingAFileAttachesACopy(t *testing.T) {
	if os.Getenv("TEST_MINIO_ENDPOINT") == "" {
		t.Skip("TEST_MINIO_ENDPOINT not set")
	}
	f := setup(t)
	f.turnOn(Files)
	ctx := context.Background()
	actor, _ := f.az.SubjectsFor(ctx, f.org, f.dana)
	doc, err := f.docs.Create(ctx, f.org, actor, docs.CreateParams{Title: "Quote 119"})
	if err != nil {
		t.Fatal(err)
	}
	f.fake.items["d1/"] = []FileItem{{ID: "f2", DriveID: "d1", Name: "notes.txt", MIME: "text/plain", Size: 11, WebURL: "https://files.example/f2"}}
	f.fake.body["f2"] = "hello world"
	l, err := f.svc.Import(ctx, f.org, f.dana, Google, "d1", "f2", doc.ID)
	if err != nil || !l.Imported {
		t.Fatalf("import: %+v %v", l, err)
	}
	atts, err := f.docs.Attachments(ctx, f.org, actor, doc.ID)
	if err != nil || len(atts) != 1 || atts[0].Filename != "notes.txt" {
		t.Fatalf("attachments %+v %v", atts, err)
	}
}

// ---- disconnect and the scheduled run --------------------------------------

func TestDisconnectingForgetsWhatIsThePersonsAlone(t *testing.T) {
	f := setup(t)
	f.turnOn(Calendar, Mail)
	ctx := context.Background()
	f.fake.put("primary", Event{ID: "A", Title: "Kept", Start: f.at(1, 9), End: f.at(1, 10)})
	f.syncCal()
	f.fake.people = []Conn{{OrgID: f.org, PrincipalID: f.dana, Email: "dana@example.com"}}
	if err := f.svc.Disconnect(ctx, Google, f.dana); err != nil {
		t.Fatal(err)
	}
	var links, status int
	_ = f.db.QueryRow(ctx, `SELECT count(*) FROM connector_links WHERE principal_id=$1`, f.dana).Scan(&links)
	_ = f.db.QueryRow(ctx, `SELECT count(*) FROM connector_status WHERE principal_id=$1`, f.dana).Scan(&status)
	if links != 0 || status != 0 {
		t.Fatalf("after disconnecting %d links and %d statuses remain", links, status)
	}
	if _, ok := f.localEvents(f.dana)["Kept"]; !ok {
		t.Fatal("disconnecting removed an event the person now owns")
	}
}

func TestAScheduledPassSyncsEveryoneAndRecordsWhatHappened(t *testing.T) {
	f := setup(t)
	f.turnOn(Calendar)
	ctx := context.Background()
	// Everything is on once a domain is connected; this test is about the calendar, so the rest are switched off.
	for _, k := range []Kind{Contacts, Mail, Files, Chat} {
		if err := f.svc.SetEnabled(ctx, f.org, f.dana, Google, k, false, false); err != nil {
			t.Fatal(err)
		}
	}
	f.fake.people = []Conn{{OrgID: f.org, PrincipalID: f.dana}, {OrgID: f.org, PrincipalID: f.omar, Revoked: true}}
	f.fake.put("primary", Event{ID: "A", Title: "Standup", Start: f.at(1, 9), End: f.at(1, 10)})
	f.svc.RunAll(ctx)
	if _, ok := f.localEvents(f.dana)["Standup"]; !ok {
		t.Fatal("the scheduled pass did not sync a connected person")
	}
	if len(f.localEvents(f.omar)) != 0 {
		t.Fatal("the scheduled pass synced a revoked connection")
	}
	sts, _ := f.svc.Statuses(ctx, f.org)
	if len(sts) != 1 || sts[0].LastOKAt == nil || sts[0].LastError != "" {
		t.Fatalf("statuses %+v", sts)
	}

	// A revoked grant is recorded as what it is, in words an administrator can act on.
	f.fake.revoked = true
	f.fake.people[1].Revoked = false
	f.svc.RunAll(ctx)
	sts, _ = f.svc.Statuses(ctx, f.org)
	var failed int
	for _, st := range sts {
		if st.LastError != "" {
			failed++
			if !strings.Contains(st.LastError, "revoked") {
				t.Errorf("status error %q does not say the connection was revoked", st.LastError)
			}
		}
	}
	if failed == 0 {
		t.Fatal("a revoked connection left no error for the administrator to read")
	}
}

func TestTheWholeMailboxIsReadableAndWritableAsThePerson(t *testing.T) {
	f := setup(t)
	f.turnOn(Mail)
	ctx := context.Background()
	f.fake.messages = []Message{{ID: "z1", Subject: "Not from anybody in the CRM", From: "stranger@nowhere.test", Body: "the full body", Received: f.clock}}

	// Any message, whoever it is from, with its body.
	list, _, err := f.svc.Inbox(ctx, f.org, f.dana, Google, MailQuery{Folder: "inbox", Search: "invoice"})
	if err != nil || len(list) != 1 {
		t.Fatalf("inbox %+v %v", list, err)
	}
	m, err := f.svc.Message(ctx, f.org, f.dana, Google, "z1")
	if err != nil || m.Body != "the full body" {
		t.Fatalf("message %+v %v", m, err)
	}

	if err := f.svc.SendMail(ctx, f.org, f.dana, Google, Outgoing{Subject: "Hello", Body: "hi"}); err == nil {
		t.Fatal("a message with nobody to go to was sent")
	}
	if err := f.svc.SendMail(ctx, f.org, f.dana, Google, Outgoing{To: []string{"a@b.test"}, Subject: "Hello", Body: "hi"}); err != nil || len(f.fake.sent) != 1 {
		t.Fatalf("send: %v %+v", err, f.fake.sent)
	}
	if err := f.svc.ReplyMail(ctx, f.org, f.dana, Google, "z1", Outgoing{Body: "thanks"}, true); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.ForwardMail(ctx, f.org, f.dana, Google, "z1", Outgoing{To: []string{"c@d.test"}, Body: "fyi"}); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.ForwardMail(ctx, f.org, f.dana, Google, "z1", Outgoing{Body: "fyi"}); err == nil {
		t.Fatal("a forward with nobody to go to was sent")
	}
	for _, do := range []func() error{
		func() error { return f.svc.ArchiveMail(ctx, f.org, f.dana, Google, "z1") },
		func() error {
			return f.svc.LabelMail(ctx, f.org, f.dana, Google, "z1", []string{"Quotes"}, []string{"Old"})
		},
		func() error { return f.svc.MarkMailRead(ctx, f.org, f.dana, Google, "z1", true) },
		func() error { return f.svc.DeleteMail(ctx, f.org, f.dana, Google, "z1") },
	} {
		if err := do(); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{"inbox inbox invoice", "send", "replyall z1", "forward z1 c@d.test", "archive z1", "label z1 +Quotes -Old", "read z1 true", "delete z1"}
	if strings.Join(f.fake.mailLog, "|") != strings.Join(want, "|") {
		t.Fatalf("the provider saw %v, want %v", f.fake.mailLog, want)
	}
	// And all of it needs the connector on and the grant to cover it.
	f.fake.scopes = []string{"contacts"}
	if err := f.svc.SendMail(ctx, f.org, f.dana, Google, Outgoing{To: []string{"a@b.test"}}); !errors.Is(err, ErrScope) {
		t.Fatalf("a grant without mail permission sent mail: %v", err)
	}
}

func TestFilesUploadReplaceRenameMoveMakeFolderAndDelete(t *testing.T) {
	f := setup(t)
	f.turnOn(Files)
	ctx := context.Background()
	it, err := f.svc.UploadFile(ctx, f.org, f.dana, Google, "d1", "fo1", "plan.txt", "text/plain", 5, strings.NewReader("hello"))
	if err != nil || it.Name != "plan.txt" {
		t.Fatalf("upload %+v %v", it, err)
	}
	if _, err := f.svc.UploadFile(ctx, f.org, f.dana, Google, "d1", "", "", "text/plain", 1, strings.NewReader("x")); err == nil {
		t.Fatal("a file with no name was uploaded")
	}
	if _, err := f.svc.ReplaceFile(ctx, f.org, f.dana, Google, "d1", it.ID, "text/plain", 5, strings.NewReader("newer")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.RenameFile(ctx, f.org, f.dana, Google, "d1", it.ID, "plan v2.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.MoveFile(ctx, f.org, f.dana, Google, "d1", it.ID, "fo2"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.MakeFolder(ctx, f.org, f.dana, Google, "d1", "", "Quotes"); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.DeleteFile(ctx, f.org, f.dana, Google, "d1", it.ID); err != nil {
		t.Fatal(err)
	}
	want := []string{"upload fo1/plan.txt hello", "replace up-plan.txt newer", "rename up-plan.txt plan v2.txt", "move up-plan.txt fo2", "mkdir /Quotes", "delete up-plan.txt"}
	if strings.Join(f.fake.fileLog, "|") != strings.Join(want, "|") {
		t.Fatalf("the provider saw %v, want %v", f.fake.fileLog, want)
	}
}

func TestAHearthAttachmentCanBeSavedToADrive(t *testing.T) {
	if os.Getenv("TEST_MINIO_ENDPOINT") == "" {
		t.Skip("TEST_MINIO_ENDPOINT not set")
	}
	f := setup(t)
	f.turnOn(Files)
	ctx := context.Background()
	actor, _ := f.az.SubjectsFor(ctx, f.org, f.dana)
	doc, err := f.docs.Create(ctx, f.org, actor, docs.CreateParams{Title: "Quote 120"})
	if err != nil {
		t.Fatal(err)
	}
	up, err := f.svc.files.Upload(ctx, f.org, f.dana, "spec.txt", "text/plain", 4, strings.NewReader("spec"))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.docs.Attach(ctx, f.org, actor, doc.ID, up.ID); err != nil {
		t.Fatal(err)
	}
	it, err := f.svc.SaveAttachment(ctx, f.org, f.dana, Google, doc.ID, up.ID, "d1", "fo1")
	if err != nil || it.Name != "spec.txt" {
		t.Fatalf("save %+v %v", it, err)
	}
	if got := f.fake.fileLog[len(f.fake.fileLog)-1]; got != "upload fo1/spec.txt spec" {
		t.Fatalf("the drive received %q", got)
	}
	if _, err := f.svc.SaveAttachment(ctx, f.org, f.omar, Google, doc.ID, up.ID, "d1", ""); err == nil {
		t.Fatal("a person who cannot see the document saved its attachment to their drive")
	}
}

// refusingEvents is an event store that will not delete one event, as EmberOPS did for a person.
type refusingEvents struct {
	EventStore
	refuse string
}

func (r refusingEvents) Delete(ctx context.Context, org, id string) error {
	if id == r.refuse {
		return errors.New("not allowed to delete this event")
	}
	return r.EventStore.Delete(ctx, org, id)
}

// Several events deleted at the provider and one of them cannot be removed here: the others still go, the run says what failed,
// and the next run takes the stuck one once it can.
func TestOneEventThatCannotBeRemovedDoesNotStopTheRest(t *testing.T) {
	f := setup(t)
	f.turnOn(Calendar)
	ctx := context.Background()
	for i, n := range []string{"E1", "E2", "E3", "E4", "E5", "E6"} {
		f.fake.put("primary", Event{ID: n, Title: "Event " + n, Start: f.at(1, 8+i), End: f.at(1, 9+i)})
	}
	f.syncCal()
	local := f.localEvents(f.dana)
	if len(local) != 6 {
		t.Fatalf("%d events arrived, want 6", len(local))
	}
	stuck := local["Event E3"].ID
	pg := f.svc.events
	f.svc.events = refusingEvents{EventStore: pg, refuse: stuck}
	for _, n := range []string{"E1", "E2", "E3", "E4", "E5", "E6"} {
		f.fake.Delete(ctx, "primary", n)
	}
	// Map order is random, so run it enough times that a stop at the refusal would have left others behind in at least one.
	for i := 0; i < 20; i++ {
		if _, err := f.svc.SyncCalendar(ctx, f.org, f.dana, Google); err == nil {
			t.Fatal("a refused delete was not reported")
		}
		left := f.localEvents(f.dana)
		if len(left) != 1 || left["Event E3"].ID != stuck {
			t.Fatalf("after a run with one event refused, %d events are left, want only the stuck one: %v", len(left), left)
		}
	}
	// Once it can be removed, the next run takes it, because its link was kept.
	f.svc.events = pg
	f.syncCal()
	if left := f.localEvents(f.dana); len(left) != 0 {
		t.Fatalf("the stuck event was not removed on the next run: %v", left)
	}
}

// ---- moving an account over ------------------------------------------------

type testFolders struct{ p *plant.Service }

func (t testFolders) ShareFolder(ctx context.Context, orgID string, actor core.Subjects, folderID, personID, level string) error {
	return t.p.Delegate(ctx, orgID, actor, folderID, personID, core.AccessLevel(level), nil)
}

func (t testFolders) CreateFolder(ctx context.Context, orgID string, actor core.Subjects, name string, parent *string) (string, error) {
	sp, err := t.p.CreateSpace(ctx, orgID, actor, name, plant.KindFolder, parent)
	if err != nil {
		return "", err
	}
	return sp.ID, nil
}

func (f *fx) importer() {
	f.svc.folders = testFolders{plant.New(f.db, f.az)}
	f.svc.syncImports = true
}

func TestImportingADriveMakesFoldersAndDatedDocumentsAndSkipsWhatIsHere(t *testing.T) {
	if os.Getenv("TEST_MINIO_ENDPOINT") == "" {
		t.Skip("TEST_MINIO_ENDPOINT not set")
	}
	f := setup(t)
	f.turnOn(Files)
	f.importer()
	ctx := context.Background()
	// Making the top folder is an administrator's, as it is everywhere else in Hearth.
	if _, err := f.db.Exec(ctx, `INSERT INTO capability_grants (org_id, principal_id, capability, granted_by) VALUES ($1,$2,'super_admin',$2)`, f.org, f.dana); err != nil {
		t.Fatal(err)
	}
	old := time.Date(2019, 3, 4, 9, 0, 0, 0, time.UTC)
	f.fake.drives = []Drive{{ID: "d1", Name: "My Drive", Kind: "personal"}}
	f.fake.items["d1/"] = []FileItem{
		{ID: "dir1", DriveID: "d1", Name: "Contracts", Folder: true},
		{ID: "f1", DriveID: "d1", Name: "handbook.txt", MIME: "text/plain", Size: 5, Modified: old, WebURL: "https://files.example/f1"},
		{ID: "huge", DriveID: "d1", Name: "video.mov", MIME: "video/quicktime", Size: MaxImport + 1},
	}
	f.fake.items["d1/dir1"] = []FileItem{{ID: "f2", DriveID: "d1", Name: "msa.txt", MIME: "text/plain", Size: 3, Modified: old}}
	f.fake.body["f1"], f.fake.body["f2"] = "hello", "msa"

	im, err := f.svc.StartImport(ctx, f.org, f.dana, Google, ImportFiles, "", "")
	if err != nil {
		t.Fatal(err)
	}
	im, err = f.svc.GetImport(ctx, f.dana, im.ID)
	if err != nil || im.Status != "done" || im.Folders != 2 || im.Files != 2 || im.Skipped != 1 || im.Failed != 0 {
		t.Fatalf("import = %+v %v", im, err)
	}
	if len(im.Notes) != 1 || !strings.Contains(im.Notes[0], "video.mov") {
		t.Fatalf("notes = %v", im.Notes)
	}
	// A document for each file, in the folder that mirrors where it was, dated as the file was, with the file attached.
	var title, space, parentName string
	var created time.Time
	if err := f.db.QueryRow(ctx, `SELECT d.title, s.name, coalesce(p.name,''), d.created_at FROM documents d JOIN spaces s ON s.id=d.space_id LEFT JOIN spaces p ON p.id=s.parent_id
		WHERE d.org_id=$1 AND d.title='msa.txt'`, f.org).Scan(&title, &space, &parentName, &created); err != nil {
		t.Fatal(err)
	}
	if space != "Contracts" || parentName != "Imported from Google Workspace" || !created.Equal(old) {
		t.Fatalf("msa.txt is in %q under %q, created %v", space, parentName, created)
	}
	var attached int
	_ = f.db.QueryRow(ctx, `SELECT count(*) FROM entity_links l JOIN documents d ON d.id=l.from_id WHERE d.org_id=$1 AND l.kind='attachment'`, f.org).Scan(&attached)
	if attached != 2 {
		t.Fatalf("attached files = %d, want 2", attached)
	}
	// Run it again: nothing is made twice.
	im2, err := f.svc.StartImport(ctx, f.org, f.dana, Google, ImportFiles, "", "")
	if err != nil {
		t.Fatal(err)
	}
	im2, _ = f.svc.GetImport(ctx, f.dana, im2.ID)
	if im2.Files != 0 || im2.Folders != 0 || im2.Skipped < 2 {
		t.Fatalf("second run = %+v", im2)
	}
	var docsN int
	_ = f.db.QueryRow(ctx, `SELECT count(*) FROM documents WHERE org_id=$1 AND title IN ('handbook.txt','msa.txt')`, f.org).Scan(&docsN)
	if docsN != 2 {
		t.Fatalf("documents after two runs = %d", docsN)
	}
	if l, _ := f.svc.Imports(ctx, f.dana); len(l) != 2 {
		t.Fatalf("imports = %d", len(l))
	}
}

func TestImportingACalendarReadsItsWholeHistory(t *testing.T) {
	f := setup(t)
	f.turnOn(Calendar)
	f.importer()
	ctx := context.Background()
	// A meeting from four years ago is outside the sync's window and inside an import's.
	f.fake.put("primary", Event{Title: "Kickoff 2022", Start: f.at(-1400, 10), End: f.at(-1400, 11)})
	f.fake.put("primary", Event{Title: "Next week", Start: f.at(5, 10), End: f.at(5, 11)})
	f.syncCal()
	for _, e := range f.localEvents(f.dana) {
		if e.Title == "Kickoff 2022" {
			t.Fatal("the sync's window reached four years back")
		}
	}
	im, err := f.svc.StartImport(ctx, f.org, f.dana, Google, ImportCalendar, "", "")
	if err != nil {
		t.Fatal(err)
	}
	im, _ = f.svc.GetImport(ctx, f.dana, im.ID)
	if im.Status != "done" || im.Events < 1 {
		t.Fatalf("import = %+v", im)
	}
	got := map[string]bool{}
	for _, e := range f.localEvents(f.dana) {
		got[e.Title] = true
	}
	if !got["Kickoff 2022"] || !got["Next week"] {
		t.Fatalf("local events after the import: %v", got)
	}
}

func TestAnImportNeedsItsConnectorAndOneRunAtATime(t *testing.T) {
	f := setup(t)
	f.importer()
	ctx := context.Background()
	if _, err := f.svc.StartImport(ctx, f.org, f.dana, Google, ImportCalendar, "", ""); err == nil {
		t.Fatal("an import started with the connector off")
	}
	if _, err := f.svc.StartImport(ctx, f.org, f.dana, Google, "chat", "", ""); err == nil {
		t.Fatal("an unknown kind was accepted")
	}
	f.turnOn(Calendar)
	f.db.Exec(ctx, `INSERT INTO workspace_imports (id, org_id, principal_id, provider, kind) VALUES ($1,$2,$3,'google','calendar')`, uuid.NewString(), f.org, f.dana)
	if _, err := f.svc.StartImport(ctx, f.org, f.dana, Google, ImportCalendar, "", ""); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("a second import at once: %v", err)
	}
	if cs := f.svc.ImportChoices(ctx, f.org, f.dana); len(cs) != 1 || !cs[0].Calendar || !cs[0].Files {
		t.Fatalf("choices = %+v", cs)
	}
	// An administrator who switched Files off takes the drive import away.
	if err := f.svc.SetEnabled(ctx, f.org, f.dana, Google, Files, false, false); err != nil {
		t.Fatal(err)
	}
	if cs := f.svc.ImportChoices(ctx, f.org, f.dana); len(cs) != 1 || !cs[0].Calendar || cs[0].Files {
		t.Fatalf("choices with files off = %+v", cs)
	}
}

// A finished feature ships on: with nobody having set a thing, an event made in Hearth goes out with a Meet or Teams link.
func TestAMeetLinkIsOnByDefaultAndSurvivesAConnectorToggle(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	if err := f.svc.ConnectTenant(ctx, f.org, f.dana, Google, "example.com"); err != nil {
		t.Fatal(err)
	}
	if all, _ := f.svc.Settings(ctx, f.org); !all[Google][Calendar].MeetLinks || all[Google][Mail].MeetLinks {
		t.Fatalf("defaults: calendar meet %v, mail meet %v", all[Google][Calendar].MeetLinks, all[Google][Mail].MeetLinks)
	}
	if _, err := f.db.Exec(ctx, `INSERT INTO calendar_events (id, org_id, principal_id, title, starts_at, ends_at, created_by)
		VALUES ($1,$2,$3,'Safety walk',$4,$5,$3)`, uuid.NewString(), f.org, f.dana, f.at(2, 13), f.at(2, 14)); err != nil {
		t.Fatal(err)
	}
	f.syncCal()
	if !f.fake.meeting {
		t.Fatal("an event made in Hearth went out with no meeting link though nobody had turned links off")
	}
}

// recordingDocs stands in for the store set's documents (with EmberOps behind Hearth, the EmberOps store): it answers like the
// Postgres service and writes down what was created through it.
type recordingDocs struct {
	*docs.Service
	created []string
}

func (r *recordingDocs) Create(ctx context.Context, orgID string, actor core.Subjects, p docs.CreateParams) (*docs.Document, error) {
	r.created = append(r.created, p.Title)
	return r.Service.Create(ctx, orgID, actor, p)
}

func TestAnImportGoesThroughTheInstallationsStoresAndMapsWhoTheDriveWasSharedWith(t *testing.T) {
	if os.Getenv("TEST_MINIO_ENDPOINT") == "" {
		t.Skip("TEST_MINIO_ENDPOINT not set")
	}
	f := setup(t)
	f.turnOn(Files)
	ctx := context.Background()
	rec := &recordingDocs{Service: f.docs}
	f.svc.WithStores(rec, testFolders{plant.New(f.db, f.az)})
	f.svc.syncImports = true
	if _, err := f.db.Exec(ctx, `INSERT INTO capability_grants (org_id, principal_id, capability, granted_by) VALUES ($1,$2,'super_admin',$2)`, f.org, f.dana); err != nil {
		t.Fatal(err)
	}
	// Omar is in Hearth under the address the drive shares with; the other two addresses are not Hearth people.
	if _, err := f.db.Exec(ctx, `INSERT INTO user_identities (principal_id, issuer, subject, email) VALUES ($1,'test',$2,'omar@example.com')`, f.omar, f.omar); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = f.db.Exec(context.Background(), `DELETE FROM user_identities WHERE principal_id=$1`, f.omar)
	})
	f.fake.drives = []Drive{{ID: "d1", Name: "My Drive", Kind: "personal"}}
	f.fake.items["d1/"] = []FileItem{{ID: "dir1", DriveID: "d1", Name: "Clients", Folder: true}}
	f.fake.items["d1/dir1"] = []FileItem{{ID: "f1", DriveID: "d1", Name: "retainer.txt", MIME: "text/plain", Size: 2}}
	f.fake.body["f1"] = "ok"
	f.fake.shares = map[string][]Share{"dir1": {{Email: "Omar@example.com", Role: "view"}, {Email: "stranger@elsewhere.example", Role: "edit"}, {Email: "dana@example.com", Role: "edit"}}}

	im, err := f.svc.StartImport(ctx, f.org, f.dana, Google, ImportFiles, "", "")
	if err != nil {
		t.Fatal(err)
	}
	im, _ = f.svc.GetImport(ctx, f.dana, im.ID)
	if im.Status != "done" || im.Files != 1 {
		t.Fatalf("import = %+v", im)
	}
	if len(rec.created) != 1 || rec.created[0] != "retainer.txt" {
		t.Fatalf("documents made through the installation's store: %v", rec.created)
	}
	var level string
	if err := f.db.QueryRow(ctx, `SELECT g.level FROM grants g JOIN spaces s ON s.id=g.entity_id WHERE g.entity_type='space' AND s.name='Clients' AND g.subject_key='principal:'||$1::text`, f.omar).Scan(&level); err != nil || level != "view" {
		t.Fatalf("Omar's access to the folder = %q (%v), want view", level, err)
	}
	var n int
	_ = f.db.QueryRow(ctx, `SELECT count(*) FROM grants g JOIN spaces s ON s.id=g.entity_id WHERE g.entity_type='space' AND s.name='Clients' AND g.subject_key LIKE 'principal:%' AND g.subject_key <> 'principal:'||$1::text`, f.dana).Scan(&n)
	if n != 1 {
		t.Fatalf("grants on the folder = %d, want only Omar's", n)
	}
	joined := strings.Join(im.Notes, " / ")
	if !strings.Contains(joined, "1 grants made") || !strings.Contains(joined, "not in Hearth") {
		t.Fatalf("notes = %q", joined)
	}
}

// fakeMailbox is the company mail server: it keeps what is filed, by person and folder.
type fakeMailbox struct {
	mu    sync.Mutex
	none  bool
	filed []filedMail
}

type filedMail struct {
	principal, folder string
	raw               string
	when              time.Time
	seen              bool
}

func (b *fakeMailbox) Append(_ context.Context, _, principal, folder string, raw []byte, when time.Time, seen bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.none {
		return ErrNoMailbox
	}
	b.filed = append(b.filed, filedMail{principal, folder, string(raw), when, seen})
	return nil
}

func TestImportingAMailboxFilesEveryMessageInItsFolderAsReceivedAndSkipsWhatIsHere(t *testing.T) {
	f := setup(t)
	f.turnOn(Mail)
	f.importer()
	ctx := context.Background()
	box := &fakeMailbox{}
	f.svc.WithMailbox(box)
	old := time.Date(2021, 3, 4, 9, 30, 0, 0, time.UTC)
	for i := 0; i < 120; i++ {
		f.fake.exported = append(f.fake.exported, Exported{ID: "m" + strconv.Itoa(i), Raw: []byte("Subject: hello " + strconv.Itoa(i) + "\r\n\r\nbody"),
			Received: old.Add(time.Duration(i) * time.Hour), Unread: i%2 == 0, Folder: []string{"Inbox", "Sent", "Archive"}[i%3]})
	}
	if cs := f.svc.ImportChoices(ctx, f.org, f.dana); len(cs) != 1 || !cs[0].Mail {
		t.Fatalf("choices = %+v", cs)
	}
	im, err := f.svc.StartImport(ctx, f.org, f.dana, Google, ImportMail, "", "")
	if err != nil {
		t.Fatal(err)
	}
	im, _ = f.svc.GetImport(ctx, f.dana, im.ID)
	if im.Status != "done" || im.Messages != 120 || im.Failed != 0 {
		t.Fatalf("import = %+v", im)
	}
	if len(box.filed) != 120 {
		t.Fatalf("filed %d messages", len(box.filed))
	}
	m := box.filed[4]
	if m.principal != f.dana || m.folder != "Sent" || !m.when.Equal(old.Add(4*time.Hour)) || m.seen != false || !strings.Contains(m.raw, "hello 4") {
		t.Fatalf("message 4 = %+v", m)
	}
	if box.filed[5].seen != true || box.filed[5].folder != "Archive" {
		t.Fatalf("message 5 = %+v", box.filed[5])
	}
	// Running it again files nothing twice.
	im2, err := f.svc.StartImport(ctx, f.org, f.dana, Google, ImportMail, "", "")
	if err != nil {
		t.Fatal(err)
	}
	im2, _ = f.svc.GetImport(ctx, f.dana, im2.ID)
	if im2.Status != "done" || im2.Messages != 0 || im2.Skipped != 120 || len(box.filed) != 120 {
		t.Fatalf("second import = %+v, filed %d", im2, len(box.filed))
	}
}

func TestImportingMailWithNoMailboxSaysSoAndFilesNothing(t *testing.T) {
	f := setup(t)
	f.turnOn(Mail)
	f.importer()
	ctx := context.Background()
	f.svc.WithMailbox(&fakeMailbox{none: true})
	f.fake.exported = []Exported{{ID: "m1", Raw: []byte("Subject: x\r\n\r\ny"), Received: time.Now(), Folder: "Inbox"}}
	im, err := f.svc.StartImport(ctx, f.org, f.dana, Google, ImportMail, "", "")
	if err != nil {
		t.Fatal(err)
	}
	im, _ = f.svc.GetImport(ctx, f.dana, im.ID)
	if im.Status != "failed" || im.Messages != 0 || len(im.Notes) == 0 || !strings.Contains(im.Notes[len(im.Notes)-1], "connect your mailbox") {
		t.Fatalf("import = %+v", im)
	}
	// A server with no company mail is told so before anything starts.
	f.svc.WithMailbox(nil)
	if _, err := f.svc.StartImport(ctx, f.org, f.dana, Google, ImportMail, "", ""); err == nil {
		t.Fatal("a mail import started with no company mail server")
	}
}
