package channels_test

// Departments are the chat channels: a department gets its channel, the people filed under it are in it, and a person who joins,
// leaves or moves is handled by the database whichever way they were filed.

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

func TestDepartmentsAreTheChannels(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	db := f.pools.Web
	space := uuid.NewString()
	if _, err := db.Exec(ctx, `INSERT INTO spaces (id, org_id, name, kind, created_by, is_department) VALUES ($1,$2,'Quality','area',$3,true)`, space, f.org, f.alice); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.Exec(ctx, `DELETE FROM principal_departments WHERE org_id=$1`, f.org)
		_, _ = db.Exec(ctx, `DELETE FROM channel_members WHERE channel_id IN (SELECT id FROM channels WHERE org_id=$1)`, f.org)
		_, _ = db.Exec(ctx, `DELETE FROM channels WHERE org_id=$1`, f.org)
		_, _ = db.Exec(ctx, `DELETE FROM spaces WHERE org_id=$1`, f.org)
	})
	var ch string
	if err := db.QueryRow(ctx, `SELECT id::text FROM channels WHERE department_id=$1`, space).Scan(&ch); err != nil {
		t.Fatalf("a new department has no channel: %v", err)
	}
	count := func(q string, a ...any) int {
		var n int
		if err := db.QueryRow(ctx, q, a...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if _, err := db.Exec(ctx, `INSERT INTO principal_departments (org_id, principal_id, space_id) VALUES ($1,$2,$3)`, f.org, f.bob, space); err != nil {
		t.Fatal(err)
	}
	if n := count(`SELECT count(*) FROM channel_members WHERE channel_id=$1 AND principal_id=$2`, ch, f.bob); n != 1 {
		t.Fatalf("a person filed under the department is not in its channel")
	}
	if _, err := db.Exec(ctx, `UPDATE spaces SET name='Quality and Safety' WHERE id=$1`, space); err != nil {
		t.Fatal(err)
	}
	var name string
	_ = db.QueryRow(ctx, `SELECT name FROM channels WHERE id=$1`, ch).Scan(&name)
	if name != "Quality and Safety" {
		t.Fatalf("the channel did not follow the department's name: %q", name)
	}
	if _, err := db.Exec(ctx, `DELETE FROM principal_departments WHERE principal_id=$1 AND space_id=$2`, f.bob, space); err != nil {
		t.Fatal(err)
	}
	if n := count(`SELECT count(*) FROM channel_members WHERE channel_id=$1 AND principal_id=$2`, ch, f.bob); n != 0 {
		t.Fatalf("a person taken out of the department is still in its channel")
	}
	// the company channel has everybody, and a space that is not marked as a department has no channel
	for _, who := range []string{f.alice, f.bob} {
		if err := f.svc.EnsureEveryone(ctx, f.org, who); err != nil {
			t.Fatal(err)
		}
	}
	var everyone string
	if err := db.QueryRow(ctx, `SELECT id::text FROM channels WHERE org_id=$1 AND company`, f.org).Scan(&everyone); err != nil {
		t.Fatalf("no Everyone channel: %v", err)
	}
	if n := count(`SELECT count(*) FROM channel_members WHERE channel_id=$1`, everyone); n != 2 {
		t.Fatalf("Everyone has %d people, want alice and bob", n)
	}
	other := uuid.NewString()
	if _, err := db.Exec(ctx, `INSERT INTO spaces (id, org_id, name, kind, created_by) VALUES ($1,$2,'Daily reports','area',$3)`, other, f.org, f.alice); err != nil {
		t.Fatal(err)
	}
	if n := count(`SELECT count(*) FROM channels WHERE department_id=$1`, other); n != 0 {
		t.Fatalf("an area that is not a department got a channel")
	}
	if _, err := db.Exec(ctx, `UPDATE spaces SET is_department=false WHERE id=$1`, space); err != nil {
		t.Fatal(err)
	}
	if n := count(`SELECT count(*) FROM channels WHERE id=$1 AND archived_at IS NOT NULL`, ch); n != 1 {
		t.Fatalf("unmarking a department archives its channel, it never deletes it")
	}
	if _, err := db.Exec(ctx, `UPDATE spaces SET is_department=true WHERE id=$1`, space); err != nil {
		t.Fatal(err)
	}
	// a folder inside a department is not a department
	if _, err := db.Exec(ctx, `INSERT INTO spaces (id, org_id, parent_id, name, kind, created_by) VALUES ($1,$2,$3,'Audits','folder',$4)`, uuid.NewString(), f.org, space, f.alice); err != nil {
		t.Fatal(err)
	}
	if n := count(`SELECT count(*) FROM channels WHERE org_id=$1 AND department_id IS NOT NULL AND archived_at IS NULL`, f.org); n != 1 {
		t.Fatalf("%d department channels, want 1", n)
	}
}
