package remotearchive_test

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/forms"
	"github.com/Embernet-ai/hearth/internal/mautic"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/remotearchive"
	"github.com/Embernet-ai/hearth/internal/social"
)

type fakeForms struct {
	forms map[string]*forms.Form
	calls []string
}

func (f *fakeForms) Enabled() bool { return true }
func (f *fakeForms) Get(_ context.Context, id string) (*forms.Form, error) {
	x, ok := f.forms[id]
	if !ok {
		return nil, errors.New("no such form")
	}
	c := *x
	return &c, nil
}
func (f *fakeForms) SetStatus(_ context.Context, id string, s forms.Status) error {
	f.forms[id].Status = s
	f.calls = append(f.calls, "status:"+string(s))
	return nil
}
func (f *fakeForms) Schedule(_ context.Context, id string, p, c string) error {
	f.forms[id].PublishOn, f.forms[id].CloseOn = p, c
	// The forms app shows a draft with a publish day as scheduled while it waits.
	if p != "" && f.forms[id].Status == forms.Draft {
		f.forms[id].Status = forms.Scheduled
	}
	f.calls = append(f.calls, "schedule")
	return nil
}

type fakeSocial struct{ posts map[string]*social.Post }

func (f *fakeSocial) Enabled() bool { return true }
func (f *fakeSocial) Posts(context.Context, time.Time, time.Time) ([]social.Post, error) {
	var out []social.Post
	for _, p := range f.posts {
		out = append(out, *p)
	}
	return out, nil
}
func (f *fakeSocial) SetStatus(_ context.Context, id, status string) error {
	if status == "draft" {
		f.posts[id].State = "DRAFT"
	} else {
		f.posts[id].State = "QUEUE"
	}
	return nil
}

type fakeMkt struct {
	email map[int64]*mautic.Email
	camp  map[int64]*mautic.Campaign
	seg   map[int64]*mautic.Segment
	cont  map[int64]*mautic.Contact
	in    map[int64][]int64 // contact id to the segments it is in
	dncAt []string
}

func (f *fakeMkt) GetContact(_ context.Context, id int64) (*mautic.Contact, error) {
	if c, ok := f.cont[id]; ok {
		x := *c
		return &x, nil
	}
	return nil, errors.New("no contact")
}
func (f *fakeMkt) SaveContact(_ context.Context, id int64, in mautic.ContactInput) (int64, error) {
	c := f.cont[id]
	// Mautic adds a tag and removes one written with a leading minus; the rest are set as given.
	var tags []string
	for _, t := range in.Tags {
		if strings.HasPrefix(t, "-") {
			continue
		}
		dup := false
		for _, x := range tags {
			dup = dup || x == t
		}
		if !dup {
			tags = append(tags, t)
		}
	}
	for _, t := range in.Tags {
		if strings.HasPrefix(t, "-") {
			var kept []string
			for _, x := range tags {
				if x != strings.TrimPrefix(t, "-") {
					kept = append(kept, x)
				}
			}
			tags = kept
		}
	}
	c.Tags = tags
	return id, nil
}
func (f *fakeMkt) SetDoNotEmail(_ context.Context, id int64, on bool, comment string) error {
	f.cont[id].DoNotEmail = on
	if on {
		f.dncAt = append(f.dncAt, comment)
	}
	return nil
}
func (f *fakeMkt) ContactSegments(_ context.Context, id int64) ([]int64, error) {
	return append([]int64{}, f.in[id]...), nil
}
func (f *fakeMkt) SegmentAdd(_ context.Context, seg, id int64) error {
	f.in[id] = append(f.in[id], seg)
	return nil
}
func (f *fakeMkt) SegmentRemove(_ context.Context, seg, id int64) error {
	var kept []int64
	for _, x := range f.in[id] {
		if x != seg {
			kept = append(kept, x)
		}
	}
	f.in[id] = kept
	return nil
}

func (f *fakeMkt) GetEmail(_ context.Context, id int64) (*mautic.Email, error) {
	if e, ok := f.email[id]; ok {
		c := *e
		return &c, nil
	}
	return nil, errors.New("no email")
}
func (f *fakeMkt) SetEmailPublished(_ context.Context, id int64, on bool) error {
	f.email[id].Published = on
	return nil
}
func (f *fakeMkt) Campaigns(context.Context, string, int, int) ([]mautic.Campaign, int, error) {
	var out []mautic.Campaign
	for _, c := range f.camp {
		out = append(out, *c)
	}
	return out, len(out), nil
}
func (f *fakeMkt) SetCampaignPublished(_ context.Context, id int64, on bool) error {
	f.camp[id].Published = on
	return nil
}
func (f *fakeMkt) SegmentList(context.Context) ([]mautic.Segment, error) {
	var out []mautic.Segment
	for _, s := range f.seg {
		out = append(out, *s)
	}
	return out, nil
}
func (f *fakeMkt) SaveSegment(_ context.Context, id int64, name, alias, desc string, pub bool) (int64, error) {
	f.seg[id].Name, f.seg[id].Description, f.seg[id].Published = name, desc, pub
	return id, nil
}

func setup(t *testing.T) (*remotearchive.Service, *fakeForms, *fakeSocial, *fakeMkt, string, string) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pools, err := pg.Open(ctx, pg.DefaultOptions(dsn))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pools.Close)
	if err := pg.Migrate(ctx, pools, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))); err != nil {
		t.Fatal(err)
	}
	org, who := uuid.NewString(), uuid.NewString()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Remote Test')`, []any{org, "ra-" + org[:8]}},
		{`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Pat')`, []any{who, org}},
	} {
		if _, err := pools.Web.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		c := context.Background()
		for _, q := range []string{`DELETE FROM remote_archives WHERE org_id=$1`, `SELECT audit_purge_org($1)`, `DELETE FROM principals WHERE org_id=$1`, `DELETE FROM orgs WHERE id=$1`} {
			_, _ = pools.Web.Exec(c, q, org)
		}
	})
	svc := remotearchive.New(pools.Web)
	ff := &fakeForms{forms: map[string]*forms.Form{
		"live":  {ID: "live", Name: "Survey", Status: forms.InProgress},
		"sched": {ID: "sched", Name: "Soon", Status: forms.Scheduled, PublishOn: "2031-01-02", CloseOn: "2031-02-03"},
		"draft": {ID: "draft", Name: "Wip", Status: forms.Draft},
	}}
	fs := &fakeSocial{posts: map[string]*social.Post{
		"q": {ID: "q", Content: "queued post", State: "QUEUE"}, "d": {ID: "d", Content: "draft post", State: "DRAFT"}, "p": {ID: "p", Content: "out", State: "PUBLISHED"},
	}}
	fm := &fakeMkt{
		email: map[int64]*mautic.Email{1: {ID: 1, Name: "News", Published: true}, 2: {ID: 2, Name: "Off", Published: false}},
		camp:  map[int64]*mautic.Campaign{3: {ID: 3, Name: "Drip", Published: true}},
		seg:   map[int64]*mautic.Segment{4: {ID: 4, Name: "Buyers", Alias: "buyers", Description: "d", Published: true}},
		cont: map[int64]*mautic.Contact{
			10: {ID: 10, First: "Dana", Email: "d@x.example", Tags: []string{"vip", "east"}},
			11: {ID: 11, First: "Opt", Email: "o@x.example", DoNotEmail: true, Tags: []string{"lapsed"}},
		},
		in: map[int64][]int64{10: {4, 5}, 11: {5}},
	}
	svc.Forms, svc.Social, svc.Marketing = ff, fs, fm
	return svc, ff, fs, fm, org, who
}

func TestArchiveSetsTheRemoteStateAndRestoreSetsBackExactlyWhatItWas(t *testing.T) {
	svc, ff, fs, fm, org, who := setup(t)
	ctx := context.Background()

	for _, id := range []string{"live", "sched", "draft"} {
		before := *ff.forms[id]
		name, err := svc.Archive(ctx, org, who, remotearchive.KindForm, id)
		if err != nil || name != before.Name {
			t.Fatalf("archive form %s: %q %v", id, name, err)
		}
		if ff.forms[id].Status != forms.Paused {
			t.Errorf("form %s is %s after the archive, want paused", id, ff.forms[id].Status)
		}
		if !svc.Hidden(ctx, org, remotearchive.KindForm)[id] {
			t.Errorf("form %s is not hidden from the lists", id)
		}
		if _, err := svc.Archive(ctx, org, who, remotearchive.KindForm, id); !errors.Is(err, remotearchive.ErrNotFound) {
			t.Errorf("a second archive of %s: %v", id, err)
		}
		if err := svc.Restore(ctx, org, who, remotearchive.KindForm, id); err != nil {
			t.Fatalf("restore form %s: %v", id, err)
		}
		if got := *ff.forms[id]; got.Status != before.Status || got.PublishOn != before.PublishOn || got.CloseOn != before.CloseOn {
			t.Errorf("form %s restored to %+v, was %+v", id, got, before)
		}
		if svc.Hidden(ctx, org, remotearchive.KindForm)[id] {
			t.Errorf("a restored form %s is still hidden", id)
		}
		if err := svc.Restore(ctx, org, who, remotearchive.KindForm, id); !errors.Is(err, remotearchive.ErrNotFound) {
			t.Errorf("restoring %s when it is not archived: %v", id, err)
		}
	}

	// Posts: a queued one goes back on the schedule, a draft stays a draft, a published one cannot be taken back.
	for id, want := range map[string]string{"q": "QUEUE", "d": "DRAFT"} {
		if _, err := svc.Archive(ctx, org, who, remotearchive.KindPost, id); err != nil {
			t.Fatal(err)
		}
		if fs.posts[id].State == "QUEUE" {
			t.Errorf("post %s is still queued after the archive", id)
		}
		if err := svc.Restore(ctx, org, who, remotearchive.KindPost, id); err != nil {
			t.Fatal(err)
		}
		if fs.posts[id].State != want {
			t.Errorf("post %s restored to %s, want %s", id, fs.posts[id].State, want)
		}
	}
	if _, err := svc.Archive(ctx, org, who, remotearchive.KindPost, "p"); !errors.Is(err, remotearchive.ErrUnsupported) {
		t.Errorf("archiving a published post: %v", err)
	}
	if svc.Hidden(ctx, org, remotearchive.KindPost)["p"] {
		t.Error("a refused archive hid the post")
	}

	// Marketing: published goes back published, unpublished stays unpublished.
	type pub func() bool
	for _, c := range []struct {
		kind string
		id   int64
		now  pub
	}{
		{remotearchive.KindEmail, 1, func() bool { return fm.email[1].Published }},
		{remotearchive.KindEmail, 2, func() bool { return fm.email[2].Published }},
		{remotearchive.KindCampaign, 3, func() bool { return fm.camp[3].Published }},
		{remotearchive.KindSegment, 4, func() bool { return fm.seg[4].Published }},
	} {
		id := strconv.FormatInt(c.id, 10)
		was := c.now()
		if _, err := svc.Archive(ctx, org, who, c.kind, id); err != nil {
			t.Fatalf("archive %s %s: %v", c.kind, id, err)
		}
		if c.now() {
			t.Errorf("%s %s is still published after the archive", c.kind, id)
		}
		if rows, err := svc.List(ctx, org, c.kind, 10); err != nil || len(rows) != 1 || rows[0].RemoteID != id {
			t.Errorf("list %s: %v %v", c.kind, rows, err)
		}
		if err := svc.Restore(ctx, org, who, c.kind, id); err != nil {
			t.Fatalf("restore %s %s: %v", c.kind, id, err)
		}
		if c.now() != was {
			t.Errorf("%s %s restored to published=%v, was %v", c.kind, id, c.now(), was)
		}
	}
	if fm.seg[4].Name != "Buyers" || fm.seg[4].Description != "d" {
		t.Errorf("the segment lost its fields: %+v", fm.seg[4])
	}
	if _, err := svc.Archive(ctx, org, who, remotearchive.KindEmail, "99"); !errors.Is(err, remotearchive.ErrNotFound) {
		t.Errorf("archiving an email that does not exist: %v", err)
	}
}

func TestArchivingAMarketingContactMarksItDoNotContactAndRestoreReversesExactlyThat(t *testing.T) {
	svc, _, _, fm, org, who := setup(t)
	ctx := context.Background()
	for _, c := range []struct {
		id       int64
		dnc      bool
		tags     []string
		segments []int64
	}{{10, false, []string{"vip", "east"}, []int64{4, 5}}, {11, true, []string{"lapsed"}, []int64{5}}} {
		id := strconv.FormatInt(c.id, 10)
		if _, err := svc.Archive(ctx, org, who, remotearchive.KindContact, id); err != nil {
			t.Fatalf("archive %s: %v", id, err)
		}
		got := fm.cont[c.id]
		if !got.DoNotEmail {
			t.Errorf("%s is not do-not-contact after the archive", id)
		}
		hasArchived := false
		for _, tg := range got.Tags {
			hasArchived = hasArchived || tg == "archived"
		}
		if !hasArchived {
			t.Errorf("%s is not tagged archived: %v", id, got.Tags)
		}
		if len(fm.in[c.id]) != 0 {
			t.Errorf("%s is still in segments %v", id, fm.in[c.id])
		}
		if !svc.Hidden(ctx, org, remotearchive.KindContact)[id] {
			t.Errorf("%s is not hidden from the lists", id)
		}
		if _, err := svc.Archive(ctx, org, who, remotearchive.KindContact, id); !errors.Is(err, remotearchive.ErrNotFound) {
			t.Errorf("a second archive of %s: %v", id, err)
		}
		if err := svc.Restore(ctx, org, who, remotearchive.KindContact, id); err != nil {
			t.Fatalf("restore %s: %v", id, err)
		}
		if fm.cont[c.id].DoNotEmail != c.dnc {
			t.Errorf("%s restored with do-not-contact %v, was %v", id, fm.cont[c.id].DoNotEmail, c.dnc)
		}
		if strings.Join(fm.cont[c.id].Tags, ",") != strings.Join(c.tags, ",") {
			t.Errorf("%s restored with tags %v, was %v", id, fm.cont[c.id].Tags, c.tags)
		}
		if len(fm.in[c.id]) != len(c.segments) {
			t.Errorf("%s restored into segments %v, was %v", id, fm.in[c.id], c.segments)
		}
		if err := svc.Restore(ctx, org, who, remotearchive.KindContact, id); !errors.Is(err, remotearchive.ErrNotFound) {
			t.Errorf("restoring %s when it is not archived: %v", id, err)
		}
	}
	if len(fm.dncAt) != 1 || !strings.HasPrefix(fm.dncAt[0], mautic.ArchiveComment) {
		t.Errorf("the do-not-contact comments: %v (only the contact that was not opted out should get one, and it must name the archive)", fm.dncAt)
	}
}
