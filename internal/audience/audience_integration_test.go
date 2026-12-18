package audience_test

import (
	"context"
	"log/slog"
	"os"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/audience"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/crm"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

// memProps is the custom field side with the values held in memory, so the list changes can be read back without the CRM.
type memProps struct{ vals map[string]string }

func (m *memProps) PropertyDefs(context.Context, string, core.EntityType) ([]crm.PropertyDef, error) {
	return []crm.PropertyDef{{Key: audience.Field}}, nil
}
func (m *memProps) PropertyTexts(_ context.Context, _ string, _ core.EntityType, ids []string) (map[string]map[string]string, error) {
	out := map[string]map[string]string{}
	for _, id := range ids {
		out[id] = map[string]string{audience.Field: m.vals[id]}
	}
	return out, nil
}
func (m *memProps) SetProperties(_ context.Context, _ string, _ core.Subjects, ref core.Ref, v map[string]any) error {
	if s, ok := v[audience.Field].(string); ok {
		m.vals[ref.ID] = s
	} else {
		delete(m.vals, ref.ID)
	}
	return nil
}

func TestListsAreSeededCountedAddedAndRenamed(t *testing.T) {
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
	org, who, a, b := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	def := uuid.NewString()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pools.Web.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Audience Test')`, org, "au-"+org[:8])
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Pat')`, who, org)
	exec(`INSERT INTO contacts (id, org_id, name, email, created_by) VALUES ($1,$2,'A','a@x.example',$3), ($4,$2,'B','b@x.example',$3)`, a, org, who, b)
	exec(`INSERT INTO property_defs (id, org_id, key, display_name, data_type, applies_to) VALUES ($1,$2,'crm_contact_notify_lists','notify_lists','text','{contact}')`, def, org)
	exec(`INSERT INTO property_values (entity_type, entity_id, def_id, value, updated_by) VALUES ('contact',$1,$2,'"press-list, trade-press"',$3), ('contact',$4,$2,'"trade-press"',$3)`, a, def, who, b)
	t.Cleanup(func() {
		for _, q := range []string{`DELETE FROM property_values WHERE def_id=$2`, `DELETE FROM property_defs WHERE org_id=$1`, `DELETE FROM contacts WHERE org_id=$1`, `DELETE FROM audience_lists WHERE org_id=$1`} {
			if q == `DELETE FROM property_values WHERE def_id=$2` {
				_, _ = pools.Web.Exec(context.Background(), q, org, def)
				continue
			}
			_, _ = pools.Web.Exec(context.Background(), q, org)
		}
	})

	s := audience.New(pools.Web)
	ls, err := s.Lists(ctx, org)
	if err != nil || len(ls) != 4 {
		t.Fatalf("lists = %+v, %v; want the four defaults", ls, err)
	}
	got := map[string]int{}
	for _, l := range ls {
		got[l.Key] = l.Members
	}
	if got["press-list"] != 1 || got["trade-press"] != 2 || got["industry"] != 0 || got["partners"] != 0 {
		t.Fatalf("counts = %v", got)
	}
	l, err := s.Add(ctx, org, "OEM Integrators")
	if err != nil || l.Key != "oem-integrators" {
		t.Fatalf("add = %+v, %v", l, err)
	}
	if _, err := s.Add(ctx, org, "oem integrators"); err == nil {
		t.Fatal("a second list with the same key was accepted")
	}
	if err := s.Rename(ctx, org, "trade-press", "Trade media"); err != nil {
		t.Fatal(err)
	}
	if err := s.Rename(ctx, org, "nope", "X"); err == nil {
		t.Fatal("renaming a list that is not there was accepted")
	}
	ls, _ = s.Lists(ctx, org)
	if len(ls) != 5 {
		t.Fatalf("lists after add = %d, want 5", len(ls))
	}
	for _, l := range ls {
		if l.Key == "trade-press" && l.Name != "Trade media" {
			t.Fatalf("rename did not stick: %+v", l)
		}
	}

	m := &memProps{vals: map[string]string{a: "press-list, trade-press", b: "trade-press"}}
	res, err := s.SetMembers(ctx, m, org, core.Subjects{}, []string{a, b}, "industry", true)
	if err != nil || res.Changed != 2 || m.vals[a] != "press-list,trade-press,industry" || m.vals[b] != "trade-press,industry" {
		t.Fatalf("add to industry = %+v, %v, %v", res, err, m.vals)
	}
	res, _ = s.SetMembers(ctx, m, org, core.Subjects{}, []string{a, b}, "industry", true)
	if res.Already != 2 || res.Changed != 0 {
		t.Fatalf("repeat add = %+v", res)
	}
	res, _ = s.SetMembers(ctx, m, org, core.Subjects{}, []string{b}, "trade-press", false)
	if res.Changed != 1 || m.vals[b] != "industry" {
		t.Fatalf("take off = %+v, %v", res, m.vals)
	}
	if _, err := s.SetMembers(ctx, m, org, core.Subjects{}, []string{a}, "no-such-list", true); err == nil {
		t.Fatal("a list that does not exist was accepted")
	}
}
