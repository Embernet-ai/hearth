package calendar_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/platform/pg/pgtest"
)

// The pin is a column on the person, and only a #rrggbb colour is accepted into it.
func TestACalendarPinIsAColumnOnThePerson(t *testing.T) {
	dsn := pgtest.Database(t, "hearth_test_calpin")
	ctx := context.Background()
	pools, err := pg.Open(ctx, pg.DefaultOptions(dsn))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pools.Close)
	org, p := uuid.NewString(), uuid.NewString()
	for _, q := range []string{
		`INSERT INTO orgs (id, slug, name) VALUES ('` + org + `','pin-` + org[:8] + `','Pin Test')`,
		`INSERT INTO principals (id, org_id, kind, display_name) VALUES ('` + p + `','` + org + `','user','Pinned')`,
	} {
		if _, err := pools.Web.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pools.Web.Exec(ctx, `UPDATE principals SET calendar_color='#ffffff' WHERE id=$1`, p); err != nil {
		t.Fatal(err)
	}
	if _, err := pools.Web.Exec(ctx, `UPDATE principals SET calendar_color='white' WHERE id=$1`, p); err == nil {
		t.Error("a colour that is not #rrggbb was accepted")
	}
}
