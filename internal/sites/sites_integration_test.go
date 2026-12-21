package sites_test

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/sites"
)

type fx struct {
	t                       *testing.T
	pools                   *pg.Pools
	az                      *authz.Service
	s                       *sites.Service
	org, other              string
	owner, member, outsider string
	space                   string
	stranger, strangerOrg   string
}

func setup(t *testing.T) *fx {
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
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	if err := pg.Migrate(ctx, pools, log); err != nil {
		t.Fatal(err)
	}
	f := &fx{t: t, pools: pools, az: authz.New(pools.Web), org: uuid.NewString(), other: uuid.NewString(), owner: uuid.NewString(), member: uuid.NewString(),
		outsider: uuid.NewString(), space: uuid.NewString(), stranger: uuid.NewString()}
	f.s = sites.New(pools.Web, f.az)
	exec := func(sql string, a ...any) {
		t.Helper()
		if _, err := pools.Web.Exec(ctx, sql, a...); err != nil {
			t.Fatalf("setup %q: %v", sql, err)
		}
	}
	for _, o := range []string{f.org, f.other} {
		exec(`INSERT INTO orgs (id, slug, name) VALUES ($1, $2, 'Test Org')`, o, "org-"+o[:8])
	}
	for n, id := range map[string]string{"owner": f.owner, "member": f.member, "outsider": f.outsider} {
		exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1, $2, 'user', $3)`, id, f.org, n)
	}
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1, $2, 'user', 'stranger')`, f.stranger, f.other)
	exec(`INSERT INTO spaces (id, org_id, name, kind, created_by) VALUES ($1, $2, 'Plant Engineering', 'folder', $3)`, f.space, f.org, f.owner)
	exec(`INSERT INTO principal_departments (org_id, principal_id, space_id) VALUES ($1, $2, $3)`, f.org, f.member, f.space)
	t.Cleanup(func() {
		c := context.Background()
		_, _ = pools.Web.Exec(c, `DELETE FROM sites WHERE org_id IN ($1,$2)`, f.org, f.other)
		_, _ = pools.Web.Exec(c, `DELETE FROM grants WHERE org_id IN ($1,$2)`, f.org, f.other)
	})
	return f
}

func (f *fx) subj(p, org string) core.Subjects {
	f.t.Helper()
	s, err := f.az.SubjectsFor(context.Background(), org, p)
	if err != nil {
		f.t.Fatal(err)
	}
	return s
}

// A site is made with a home page, built up page by page, shown to the public only once published, and archived rather than deleted.
func TestSiteLifecycle(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	slug := "t-" + strings.ToLower(uuid.NewString()[:12])
	own, other := f.subj(f.owner, f.org), f.subj(f.stranger, f.other)

	site, err := f.s.Create(ctx, f.org, own, sites.CreateParams{Title: "Plant 2", Slug: slug})
	if err != nil || len(site.Pages) != 1 || site.Pages[0].Slug != "home" || site.Published || site.Level != "admin" {
		t.Fatalf("create: %v %+v", err, site)
	}
	if _, err := f.s.Create(ctx, f.other, other, sites.CreateParams{Title: "Copy", Slug: slug}); !errors.Is(err, sites.ErrTaken) {
		t.Fatalf("the same address twice: %v", err)
	}
	if _, err := f.s.Create(ctx, f.org, own, sites.CreateParams{Title: "Bad", Slug: "Has Spaces"}); !errors.Is(err, sites.ErrBad) {
		t.Fatalf("a bad address: %v", err)
	}
	if _, err := f.s.Published(ctx, slug); !errors.Is(err, sites.ErrNotFound) {
		t.Fatalf("an unpublished site was public: %v", err)
	}
	o := sites.SaveOpts{Actor: f.owner, Owner: true}
	if _, err := f.s.SavePage(ctx, f.org, site.ID, "about", "About", []*sites.Block{{Type: "text", Text: "We make pumps"}}, o); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.SavePage(ctx, f.org, site.ID, "about", "About us", []*sites.Block{{Type: "text", Text: "We make pumps and valves"}}, o); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.SavePage(ctx, f.org, site.ID, "bad", "Bad", []*sites.Block{{Type: "button", Label: "x", URL: "javascript:alert(1)"}}, o); !errors.Is(err, sites.ErrBad) {
		t.Fatalf("a javascript button was kept: %v", err)
	}
	if _, err := f.s.Get(ctx, f.other, other, site.ID); !errors.Is(err, sites.ErrNotFound) {
		t.Fatalf("another org read the site: %v", err)
	}
	yes := true
	if _, err := f.s.Update(ctx, f.org, own, site.ID, sites.Settings{Theme: &sites.Theme{Color: "#336699", Font: "serif"}, Published: &yes}); err != nil {
		t.Fatal(err)
	}
	pub, err := f.s.Published(ctx, slug)
	if err != nil || len(pub.Pages) != 2 || pub.Pages[1].Title != "About us" || pub.Theme.Color != "#336699" {
		t.Fatalf("published: %v %+v", err, pub)
	}
	img := uuid.NewString()
	if _, err := f.s.SavePage(ctx, f.org, site.ID, "gallery", "Gallery", []*sites.Block{{Type: "image", File: img, Alt: "a pump"}}, o); err != nil {
		t.Fatal(err)
	}
	if !f.s.UsesFile(ctx, slug, img) || f.s.UsesFile(ctx, slug, uuid.NewString()) {
		t.Fatal("a picture is served only to a site that shows it")
	}
	if err := f.s.ArchivePage(ctx, site.ID, "home"); !errors.Is(err, sites.ErrBad) {
		t.Fatalf("the home page was archived: %v", err)
	}
	if err := f.s.ArchivePage(ctx, site.ID, "about"); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.s.Get(ctx, f.org, own, site.ID); len(got.Pages) != 2 {
		t.Fatalf("an archived page leaves the site: %d", len(got.Pages))
	}
	if err := f.s.Archive(ctx, f.org, site.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Published(ctx, slug); !errors.Is(err, sites.ErrNotFound) {
		t.Fatalf("an archived site stayed public: %v", err)
	}
}

// A department gets its site on its own, readable by the department and nobody else, and the group lists follow the levels.
func TestDepartmentSiteAndAccess(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	if err := f.s.EnsureForSpaces(ctx, f.org); err != nil {
		t.Fatal(err)
	}
	if err := f.s.EnsureForSpaces(ctx, f.org); err != nil {
		t.Fatal(err)
	}
	mem, out, own := f.subj(f.member, f.org), f.subj(f.outsider, f.org), f.subj(f.owner, f.org)
	list, err := f.s.List(ctx, f.org, mem)
	if err != nil || len(list) != 1 || list[0].SpaceID != f.space || list[0].Kind != "team" || list[0].Title != "Plant Engineering" {
		t.Fatalf("the department's site: %v %+v", err, list)
	}
	if l, _ := f.s.List(ctx, f.org, out); len(l) != 0 {
		t.Fatalf("an outsider saw the department's site: %d", len(l))
	}
	if l, _ := f.s.List(ctx, f.org, own); len(l) != 1 || l[0].Level != "admin" {
		t.Fatalf("the creator owns it: %+v", l)
	}
	id := list[0].ID
	if _, err := f.s.Get(ctx, f.org, out, id); !errors.Is(err, sites.ErrNotFound) {
		t.Fatalf("an outsider opened it: %v", err)
	}
	got, err := f.s.Get(ctx, f.org, mem, id)
	if err != nil || got.Level != "view" || len(got.Pages) != 1 {
		t.Fatalf("a department member reads it: %v %+v", err, got)
	}
	home := got.Pages[0]
	var kinds []string
	for _, b := range home.Blocks {
		kinds = append(kinds, b.Type)
	}
	if strings.Join(kinds, ",") != "hero,columns,library,list" {
		t.Fatalf("the home page has news, a library, a list, quick links, events and people: %v", kinds)
	}
	// Giving an outsider the site by name makes them a member, then a visitor again, and takes it away.
	if err := f.s.SetMember(ctx, f.org, f.owner, id, "principal:"+f.outsider, "edit"); err != nil {
		t.Fatal(err)
	}
	if l, _, err := f.s.Level(ctx, f.org, f.subj(f.outsider, f.org), id); err != nil || l != core.AccessEdit {
		t.Fatalf("an editor: %v %v", l, err)
	}
	ms, _ := f.s.Members(ctx, id)
	found := false
	for _, m := range ms {
		found = found || (m.Name == "outsider" && m.Group == "members")
	}
	if !found {
		t.Fatalf("the share list: %+v", ms)
	}
	if err := f.s.SetMember(ctx, f.org, f.owner, id, "principal:"+f.outsider, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Get(ctx, f.org, f.subj(f.outsider, f.org), id); !errors.Is(err, sites.ErrNotFound) {
		t.Fatalf("access was not taken back: %v", err)
	}
	if err := f.s.SetMember(ctx, f.org, f.owner, id, "principal:"+f.owner, ""); !errors.Is(err, sites.ErrBad) {
		t.Fatalf("the last owner was removed: %v", err)
	}
	// Archiving the department archives its site, and it is not made again.
	if _, err := f.pools.Web.Exec(ctx, `UPDATE spaces SET deleted_at=now() WHERE id=$1`, f.space); err != nil {
		t.Fatal(err)
	}
	if err := f.s.EnsureForSpaces(ctx, f.org); err != nil {
		t.Fatal(err)
	}
	if l, _ := f.s.List(ctx, f.org, own); len(l) != 0 {
		t.Fatalf("an archived department kept its site: %d", len(l))
	}
}

// News, versions, approval, comments, likes, follows, templates and search, on one site.
func TestNewsVersionsApprovalAndSocial(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	own, mem := f.subj(f.owner, f.org), f.subj(f.member, f.org)
	site, err := f.s.Create(ctx, f.org, own, sites.CreateParams{Title: "Company news", Slug: "n-" + strings.ToLower(uuid.NewString()[:12]), Kind: "communication"})
	if err != nil {
		t.Fatal(err)
	}
	o := sites.SaveOpts{Actor: f.owner, Owner: true}
	// the whole company reads a site with no department
	if l, _, err := f.s.Level(ctx, f.org, mem, site.ID); err != nil || l != core.AccessView {
		t.Fatalf("a company-wide site is read by everybody: %v %v", l, err)
	}
	n := o
	n.Kind, n.Promote = "news", func() *bool { b := true; return &b }()
	sum := "The shop floor is closed Friday."
	n.Summary = &sum
	if _, err := f.s.SavePage(ctx, f.org, site.ID, "shutdown", "Friday shutdown", []*sites.Block{{Type: "richtext", Text: "Plan for **Friday**."}}, n); err != nil {
		t.Fatal(err)
	}
	news, err := f.s.News(ctx, f.org, mem, site.ID, "site", 5)
	if err != nil || len(news) != 1 || news[0].Title != "Friday shutdown" || !news[0].Promoted {
		t.Fatalf("news: %v %+v", err, news)
	}
	if org, _ := f.s.News(ctx, f.org, mem, "", "org", 5); len(org) != 1 {
		t.Fatalf("the organization's news: %d", len(org))
	}
	// the news does not show on the public page, nor in the list of pages a public reader has
	yes := true
	if _, err := f.s.Update(ctx, f.org, own, site.ID, sites.Settings{Published: &yes}); err != nil {
		t.Fatal(err)
	}
	pub, _ := f.s.Published(ctx, site.Slug)
	for _, p := range pub.Pages {
		if p.Kind == "news" {
			t.Fatal("a news post is public")
		}
	}
	// versions: each live save keeps one, and a restore is a new one
	if _, err := f.s.SavePage(ctx, f.org, site.ID, "shutdown", "Friday shutdown", []*sites.Block{{Type: "richtext", Text: "Plan changed."}}, o); err != nil {
		t.Fatal(err)
	}
	vs, _ := f.s.Versions(ctx, site.ID, "shutdown")
	if len(vs) != 2 || vs[0].Version != 2 {
		t.Fatalf("versions: %+v", vs)
	}
	if _, err := f.s.Restore(ctx, f.org, site.ID, "shutdown", 1, o); err != nil {
		t.Fatal(err)
	}
	vs, _ = f.s.Versions(ctx, site.ID, "shutdown")
	pg, _ := f.s.Page(ctx, site.ID, "shutdown", f.owner, true)
	if len(vs) != 3 || !strings.Contains(sites.PlainText(pg.Blocks), "Friday") {
		t.Fatalf("restore: %+v %q", vs, sites.PlainText(pg.Blocks))
	}
	// approval: a member's change waits, readers see the old page, the owner approves
	if err := f.s.SetMember(ctx, f.org, f.owner, site.ID, "principal:"+f.member, "edit"); err != nil {
		t.Fatal(err)
	}
	req := true
	if _, err := f.s.Update(ctx, f.org, own, site.ID, sites.Settings{RequireApproval: &req}); err != nil {
		t.Fatal(err)
	}
	m := sites.SaveOpts{Actor: f.member}
	if _, err := f.s.SavePage(ctx, f.org, site.ID, "shutdown", "Friday shutdown", []*sites.Block{{Type: "richtext", Text: "Member edit."}}, m); err != nil {
		t.Fatal(err)
	}
	pg, _ = f.s.Page(ctx, site.ID, "shutdown", f.member, true)
	if pg.Draft == nil || !pg.Draft.Submitted || strings.Contains(sites.PlainText(pg.Blocks), "Member") {
		t.Fatalf("a change waits for approval: %+v", pg)
	}
	read, _ := f.s.Page(ctx, site.ID, "shutdown", f.member, false)
	if strings.Contains(sites.PlainText(read.Blocks), "Member") || read.Draft != nil {
		t.Fatal("a reader saw the unapproved change")
	}
	if _, err := f.s.Decide(ctx, f.org, site.ID, "shutdown", f.owner, true, "good"); err != nil {
		t.Fatal(err)
	}
	pg, _ = f.s.Page(ctx, site.ID, "shutdown", f.owner, true)
	if pg.Draft != nil || !strings.Contains(sites.PlainText(pg.Blocks), "Member") {
		t.Fatalf("approval publishes: %+v", pg)
	}
	// a member's new page waits as pending and is not listed for readers
	if _, err := f.s.SavePage(ctx, f.org, site.ID, "plan", "Plan", []*sites.Block{{Type: "text", Text: "x"}}, m); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.s.Get(ctx, f.org, f.subj(f.outsider, f.org), site.ID); got != nil {
		for _, p := range got.Pages {
			if p.Slug == "plan" {
				t.Fatal("an unapproved page is listed to a reader")
			}
		}
	}
	// likes and comments
	if err := f.s.Like(ctx, pg.ID, f.member, true); err != nil {
		t.Fatal(err)
	}
	if err := f.s.AddComment(ctx, pg.ID, f.member, "Thanks for the heads up"); err != nil {
		t.Fatal(err)
	}
	pg, _ = f.s.Page(ctx, site.ID, "shutdown", f.member, true)
	if pg.Likes != 1 || !pg.Liked || pg.Comments != 1 {
		t.Fatalf("social: %+v", pg)
	}
	cs, _ := f.s.Comments(ctx, pg.ID)
	if err := f.s.DeleteComment(ctx, pg.ID, cs[0].ID, f.outsider, false); !errors.Is(err, sites.ErrNotFound) {
		t.Fatalf("somebody else's comment was removed: %v", err)
	}
	if err := f.s.DeleteComment(ctx, pg.ID, cs[0].ID, f.owner, true); err != nil {
		t.Fatal(err)
	}
	// follow and visit
	_ = f.s.Follow(ctx, site.ID, f.member, true)
	f.s.Visit(ctx, site.ID, f.member)
	if l, _ := f.s.List(ctx, f.org, mem); len(l) != 1 || !l[0].Following || l[0].Visits != 1 {
		t.Fatalf("following: %+v", l)
	}
	// templates
	tpl, err := f.s.SaveTemplate(ctx, f.org, f.owner, "Weekly note", "news", []*sites.Block{{Type: "richtext", Text: "This week"}})
	if err != nil {
		t.Fatal(err)
	}
	bl, err := f.s.TemplateBlocks(ctx, f.org, tpl.ID, "", "")
	if err != nil || len(bl) != 1 {
		t.Fatalf("a saved template: %v", err)
	}
	// search finds a live page by its words, and only on sites the person reads
	hits, err := f.s.Search(ctx, f.org, mem, "member edit", "", 10)
	if err != nil || len(hits) != 1 || hits[0].Slug != "shutdown" {
		t.Fatalf("search: %v %+v", err, hits)
	}
	if h, _ := f.s.Search(ctx, f.org, f.subj(f.stranger, f.other), "member edit", "", 10); len(h) != 0 {
		t.Fatal("another company found the page")
	}
	// hubs: a site joins a hub only when it may edit it
	hub, _ := f.s.Create(ctx, f.org, own, sites.CreateParams{Title: "Hub", Slug: "h-" + strings.ToLower(uuid.NewString()[:12])})
	_, _ = f.s.Update(ctx, f.org, own, hub.ID, sites.Settings{Hub: &yes})
	hid := hub.ID
	if _, err := f.s.Update(ctx, f.org, own, site.ID, sites.Settings{HubID: &hid}); err != nil {
		t.Fatalf("join the hub: %v", err)
	}
	if hn, _ := f.s.News(ctx, f.org, own, site.ID, "hub", 10); len(hn) != 1 {
		t.Fatalf("hub news: %d", len(hn))
	}
}

// Every department and project has its site with nobody opening Sites: the startup sweep makes them for every organization, a project under a
// department included, and running it again changes nothing.
func TestEnsureAllMakesSitesForEveryDepartmentAndProject(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	project := uuid.NewString()
	if _, err := f.pools.Web.Exec(ctx, `INSERT INTO spaces (id, org_id, parent_id, name, kind, created_by) VALUES ($1,$2,$3,'Line 4 rebuild','project',$4)`, project, f.org, f.space, f.owner); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := f.s.EnsureAll(ctx); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err := f.pools.Web.QueryRow(ctx, `SELECT count(*) FROM sites WHERE org_id=$1 AND space_id = ANY($2::uuid[]) AND archived_at IS NULL`, f.org, []string{f.space, project}).Scan(&n); err != nil || n != 2 {
		t.Fatalf("a site for the department and for its project: %d %v", n, err)
	}
}
