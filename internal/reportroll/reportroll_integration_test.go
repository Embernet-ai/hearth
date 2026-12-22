package reportroll_test

// The daily report roll call and the approval-status filter, against a real Postgres.

import (
	"context"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/reportroll"
)

const tuesday, sunday = "2026-12-22", "2026-12-20"

type fx struct {
	t                                       *testing.T
	svc                                     *reportroll.Service
	docs                                    *docs.Service
	az                                      *authz.Service
	org, pat, ann, bo, cy, di, ed, red, sal string
	pools                                   *pg.Pools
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
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(pools.Close)
	if err := pg.Migrate(ctx, pools, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	az := authz.New(pools.Web)
	f := &fx{t: t, pools: pools, az: az, docs: docs.New(pools.Web, az), svc: reportroll.New(pools.Web, auth.New(pools.Web, az, false)),
		org: uuid.NewString(), pat: uuid.NewString(), ann: uuid.NewString(), bo: uuid.NewString(), cy: uuid.NewString(),
		di: uuid.NewString(), ed: uuid.NewString(), red: uuid.NewString(), sal: uuid.NewString()}
	f.exec(`INSERT INTO orgs (id, slug, name) VALUES ($1, $2, 'Roll Test')`, f.org, "roll-"+f.org[:8])
	// Pat is the first person made, so the owner and an admin; the rest are ordinary.
	for i, p := range []struct{ id, name string }{{f.pat, "Pat"}, {f.ann, "Ann"}, {f.bo, "Bo"}, {f.cy, "Cy"}, {f.di, "Di"}, {f.ed, "Ed"}} {
		f.exec(`INSERT INTO principals (id, org_id, kind, display_name, created_at) VALUES ($1, $2, 'user', $3, '2026-01-01'::timestamptz + $4 * interval '1 minute')`, p.id, f.org, p.name, i)
	}
	f.exec(`INSERT INTO spaces (id, org_id, name, kind, created_by) VALUES ($1, $2, 'Red Team', 'area', $3)`, f.red, f.org, f.pat)
	f.exec(`INSERT INTO spaces (id, org_id, name, kind, created_by) VALUES ($1, $2, 'Sales', 'area', $3)`, f.sal, f.org, f.pat)
	for _, p := range []string{f.ann, f.bo, f.cy, f.ed} {
		f.exec(`UPDATE principals SET report_space_id = $2 WHERE id = $1`, p, f.red)
	}
	f.exec(`UPDATE principals SET report_space_id = $2 WHERE id = $1`, f.di, f.sal)
	f.exec(`INSERT INTO space_managers (org_id, space_id, principal_id) VALUES ($1, $2, $3)`, f.org, f.red, f.cy)
	f.exec(`UPDATE principals SET reports_exempt = true WHERE id = $1`, f.pat)
	t.Cleanup(func() {
		ctx := context.Background()
		for _, q := range []string{`SELECT audit_purge_org($1)`, `DELETE FROM grants WHERE org_id=$1`, `DELETE FROM document_versions WHERE document_id IN (SELECT id FROM documents WHERE org_id=$1)`,
			`DELETE FROM documents WHERE org_id=$1`, `DELETE FROM space_managers WHERE org_id=$1`, `DELETE FROM spaces WHERE org_id=$1`,
			`DELETE FROM capability_grants WHERE org_id=$1`, `DELETE FROM principals WHERE org_id=$1`, `DELETE FROM orgs WHERE id=$1`} {
			_, _ = pools.Web.Exec(ctx, q, f.org)
		}
	})
	return f
}

func (f *fx) exec(q string, a ...any) {
	f.t.Helper()
	if _, err := f.pools.Web.Exec(context.Background(), q, a...); err != nil {
		f.t.Fatalf("setup: %v\n%s", err, q)
	}
}

func (f *fx) file(who, space, day string) {
	f.t.Helper()
	subj, err := f.az.SubjectsFor(context.Background(), f.org, who)
	if err != nil {
		f.t.Fatal(err)
	}
	at, _ := time.ParseInLocation("2006-01-02", day, docs.OfficeZone())
	at = at.Add(12 * time.Hour)
	if _, err := f.docs.Create(context.Background(), f.org, subj, docs.CreateParams{Kind: docs.KindDailyReport, Title: "Daily report", Body: "did things", SpaceID: &space, ReportDate: &at}); err != nil {
		f.t.Fatalf("file: %v", err)
	}
}

func names(ps []reportroll.Person) string {
	var out []string
	for _, p := range ps {
		out = append(out, p.Name)
	}
	return strings.Join(out, ",")
}

func (f *fx) roll(viewer, day string) map[string]reportroll.Department {
	f.t.Helper()
	r, err := f.svc.ForDay(context.Background(), f.org, viewer, day, "", docs.OfficeZone())
	if err != nil {
		f.t.Fatalf("ForDay: %v", err)
	}
	m := map[string]reportroll.Department{}
	for _, d := range r.Departments {
		m[d.Path] = d
	}
	return m
}

func TestRollCallByDepartmentRespectsExemptionsAndWhoMaySee(t *testing.T) {
	f := setup(t)
	f.file(f.ann, f.red, tuesday)

	// An admin sees every department. Pat is exempt and in none; Ann filed; Bo, Cy and Ed owe one; Di owes one in Sales.
	all := f.roll(f.pat, tuesday)
	if got := names(all["Red Team"].Filed); got != "Ann" {
		t.Errorf("Red Team filed = %q", got)
	}
	if got := names(all["Red Team"].Missing); got != "Bo,Cy,Ed" {
		t.Errorf("Red Team missing = %q", got)
	}
	if got := names(all["Sales"].Missing); got != "Di" {
		t.Errorf("Sales missing = %q", got)
	}
	if got := names(all["No department"].Exempt); got != "Pat" {
		t.Errorf("exempt = %q", got)
	}
	if all["Red Team"].Filed[0].Status != "submitted" || all["Red Team"].Filed[0].DocID == "" {
		t.Errorf("Ann's report should be waiting for approval and open from the roll: %+v", all["Red Team"].Filed[0])
	}
	if all["Red Team"].Owed() != 4 {
		t.Errorf("Red Team owed = %d, want 4", all["Red Team"].Owed())
	}
	// Missing departments come first.
	r, _ := f.svc.ForDay(context.Background(), f.org, f.pat, tuesday, "", docs.OfficeZone())
	if r.Departments[len(r.Departments)-1].Path != "No department" {
		t.Errorf("No department should be last: %+v", r.Departments)
	}

	// A manager of Red Team sees Red Team, not Sales.
	mgr := f.roll(f.cy, tuesday)
	if _, ok := mgr["Sales"]; ok {
		t.Errorf("a Red Team manager sees Sales")
	}
	if got := names(mgr["Red Team"].Missing); got != "Bo,Cy,Ed" {
		t.Errorf("manager sees missing = %q", got)
	}

	// An ordinary person sees themselves and nobody else.
	own := f.roll(f.ed, tuesday)
	if len(own) != 1 || names(own["Red Team"].Missing) != "Ed" || len(own["Red Team"].Filed) != 0 {
		t.Errorf("Ed sees %+v", own)
	}

	// An approver also sees the people they approve for.
	f.exec(`UPDATE principals SET report_approver_id = $2 WHERE id = $1`, f.di, f.ed)
	ap := f.roll(f.ed, tuesday)
	if names(ap["Sales"].Missing) != "Di" || names(ap["Red Team"].Missing) != "Ed" {
		t.Errorf("approver sees %+v", ap)
	}
}

func TestRollCallExemptionEndsAndWeekendsAreNotOwed(t *testing.T) {
	f := setup(t)
	f.exec(`UPDATE principals SET reports_exempt = true, reports_exempt_until = '2027-01-04' WHERE id = $1`, f.bo)
	in := f.roll(f.pat, "2026-12-22")
	if names(in["Red Team"].Exempt) != "Bo" || in["Red Team"].Exempt[0].ExemptUntil != "2027-01-04" {
		t.Errorf("Bo should be exempt until 2027-01-04: %+v", in["Red Team"].Exempt)
	}
	// The first day they owe again, a Monday, they are asked.
	back := f.roll(f.pat, "2027-01-04")
	if !strings.Contains(names(back["Red Team"].Missing), "Bo") {
		t.Errorf("Bo owes on 2027-01-04: missing = %q", names(back["Red Team"].Missing))
	}
	// A Sunday nobody is scheduled: nobody is asked.
	wk := f.roll(f.pat, sunday)
	if len(wk["Red Team"].Missing) != 0 || names(wk["Red Team"].Away) == "" {
		t.Errorf("a Sunday off should ask nobody: %+v", wk["Red Team"])
	}
}

func TestReportsFilterByApprovalStatus(t *testing.T) {
	f := setup(t)
	f.file(f.ann, f.red, tuesday)
	f.file(f.di, f.sal, tuesday)
	f.exec(`UPDATE report_approvals SET status = 'approved' WHERE author_id = $1`, f.di)
	// Each person reads their own report, so the filter is checked as the two authors.
	for _, c := range []struct{ who, status, want string }{
		{f.ann, "submitted", "Ann"}, {f.ann, "approved", ""}, {f.ann, "", "Ann"},
		{f.di, "submitted", ""}, {f.di, "approved", "Di"}, {f.di, "", "Di"},
	} {
		subj, _ := f.az.SubjectsFor(context.Background(), f.org, c.who)
		es, err := f.docs.Reports(context.Background(), f.org, subj, docs.ReportFilter{From: tuesday, To: tuesday, Status: c.status})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, e := range es {
			got = append(got, e.Author)
		}
		if strings.Join(got, ",") != c.want {
			t.Errorf("%s with status %q: got %v, want %q", c.who[:4], c.status, got, c.want)
		}
		for _, e := range es {
			if (c.status == "submitted") != (e.Status == "submitted") && c.status != "" {
				t.Errorf("entry status %q under filter %q", e.Status, c.status)
			}
		}
	}
}
