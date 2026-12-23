package web

// Everybody's task list opens on their own assigned tasks, with a picker for somebody else's or everyone's.

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/platform/pg/pgtest"
)

func TestAnAdminsTaskListOpensOnTheirOwnTasks(t *testing.T) {
	dsn := pgtest.Database(t, "hearth_test_webtaskviewing")
	ctx := context.Background()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	pools, err := pg.Open(ctx, pg.DefaultOptions(dsn))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pools.Close)
	if err := pg.Migrate(ctx, pools, log); err != nil {
		t.Fatal(err)
	}
	az := authz.New(pools.Web)
	as := auth.New(pools.Web, az, false)
	boss, err := as.Setup(ctx, "Fireball", "Boss", "boss@example.com", "a-long-enough-password")
	if err != nil {
		t.Fatal(err)
	}
	var org string
	if err := pools.Web.QueryRow(ctx, `SELECT id::text FROM orgs LIMIT 1`).Scan(&org); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pools.Web.Exec(context.Background(), `SELECT audit_purge_org($1)`, org) })
	ana, err := as.AddPerson(ctx, org, boss, "Ana Field", "ana@example.com", "a-long-enough-password")
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{docs: docs.New(pools.Web, az), log: log}

	identity := func(who string) *auth.Identity {
		subj, err := az.SubjectsFor(ctx, org, who)
		if err != nil {
			t.Fatal(err)
		}
		return &auth.Identity{PrincipalID: who, OrgID: org, Subjects: subj}
	}
	r := httptest.NewRequest("GET", "/tasks", nil)
	taskReq := func() listRequest {
		return listRequest{query: docs.Query{Kind: docs.KindTask}, viewKind: docs.ViewTable, base: "/tasks"}
	}

	// Default: Me, as a real assignee filter, so every link on the page carries it.
	req := taskReq()
	v := s.taskViewing(r, identity(boss), &req)
	if v == nil || v.Label != "Me" {
		t.Fatalf("an admin's default view = %+v, want Me", v)
	}
	if len(req.query.Filters) != 1 || req.query.Filters[0].Field.Column != "assignee" || req.query.Filters[0].Values[0] != boss {
		t.Fatalf("the default did not narrow the query to the admin's own tasks: %+v", req.query.Filters)
	}

	// Another person, by the link the picker offers.
	var anaHref, allHref string
	for _, o := range v.Options {
		switch o.Label {
		case "Ana Field":
			anaHref = o.Href
		case "Everyone":
			allHref = o.Href
		}
	}
	if anaHref == "" || allHref == "" {
		t.Fatalf("the picker is missing people: %+v", v.Options)
	}
	follow := func(href string) (listRequest, *TaskViewing) {
		u, _ := url.Parse(href)
		rq := listRequest{query: docs.ParseQuery(u.Query()), viewKind: docs.ViewTable, base: "/tasks"}
		rq.query.Kind = docs.KindTask
		return rq, s.taskViewing(r, identity(boss), &rq)
	}
	rq, v2 := follow(anaHref)
	if v2.Label != "Ana Field" || len(rq.query.Filters) != 1 || rq.query.Filters[0].Values[0] != ana {
		t.Fatalf("viewing Ana = %q %+v", v2.Label, rq.query.Filters)
	}
	// Everyone: no assignee filter at all, and it stays that way.
	rq, v3 := follow(allHref)
	if v3.Label != "Everyone" || len(rq.query.Filters) != 0 {
		t.Fatalf("viewing everyone = %q %+v", v3.Label, rq.query.Filters)
	}

	// Everybody opens on their own assigned tasks, an admin or not; the query still decides what each may see.
	req = taskReq()
	if got := s.taskViewing(r, identity(ana), &req); got == nil || got.Label != "Me" || len(req.query.Filters) != 1 || req.query.Filters[0].Values[0] != ana {
		t.Fatalf("a person's default is not their own assigned tasks: %+v %+v", got, req.query.Filters)
	}
	// Me is assigned to me and nothing else: no created-by match rides along.
	if req.query.Filters[0].Op != docs.OpIs {
		t.Fatalf("Me is not a plain assignee filter: %+v", req.query.Filters)
	}
	// "All documents" opens an admin on their own tasks too, narrowing only the tasks in it.
	every := listRequest{query: docs.Query{}, viewKind: docs.ViewTable, base: "/documents"}
	if got := s.taskViewing(r, identity(boss), &every); got == nil || got.Label != "Me" || every.query.TaskAssignee != boss {
		t.Fatalf("an admin's all documents list did not default to their own tasks: %+v %q", got, every.query.TaskAssignee)
	}
	someone := listRequest{query: viewingAs(docs.Query{}, ana), viewKind: docs.ViewTable, base: "/documents"}
	if got := s.taskViewing(r, identity(boss), &someone); got == nil || got.Label != "Ana Field" {
		t.Fatalf("viewing Ana on all documents = %+v", got)
	}
	// And a list of one other kind has none.
	other := listRequest{query: docs.Query{Kind: docs.KindDoc}, viewKind: docs.ViewTable, base: "/documents"}
	if got := s.taskViewing(r, identity(boss), &other); got != nil || len(other.query.Filters) != 0 {
		t.Fatalf("the documents list was given a picker: %+v", got)
	}
}
