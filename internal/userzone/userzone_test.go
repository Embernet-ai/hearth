package userzone_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/platform/pg/pgtest"
	"github.com/Embernet-ai/hearth/internal/userzone"
)

func load(t *testing.T, name string) *time.Location {
	t.Helper()
	l, err := time.LoadLocation(name)
	if err != nil {
		t.Skip("no zone data")
	}
	return l
}

func TestOnlyARealZoneNameIsTaken(t *testing.T) {
	for _, ok := range []string{"America/Mexico_City", "America/Argentina/Buenos_Aires", "America/New_York", " Europe/London "} {
		if _, err := userzone.Valid(ok); err != nil {
			t.Errorf("%q refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "Local", "local", "UTC+2", "Mars/Olympus", "America/", "../etc/passwd"} {
		if _, err := userzone.Valid(bad); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
	if !userzone.Meaningless("UTC") || !userzone.Meaningless("Etc/UTC") || userzone.Meaningless("America/Mexico_City") {
		t.Error("a device that says UTC has said nothing, and a real zone has")
	}
}

// A day is counted on the person's own clock: 02:00Z on 22 December is still the evening of the 21st in Cleveland and Mexico City and the
// 21st in Buenos Aires, and across Cleveland's clock change the same Mexico City morning lands on a different Cleveland hour.
func TestADayIsCountedOnThePersonsClock(t *testing.T) {
	ny, mx, ba := load(t, "America/New_York"), load(t, "America/Mexico_City"), load(t, "America/Argentina/Buenos_Aires")
	at := time.Date(2026, 12, 22, 2, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		loc  *time.Location
		want string
	}{{ny, "2026-12-21"}, {mx, "2026-12-21"}, {ba, "2026-12-21"}} {
		if got := userzone.Date(at, c.loc).Format("2006-01-02"); got != c.want {
			t.Errorf("%s: %s, want %s", c.loc, got, c.want)
		}
	}
	at = time.Date(2027, 3, 15, 3, 30, 0, 0, time.UTC) // 23:30 on the 14th in Cleveland (EDT), 21:30 in Mexico City, 00:30 on the 15th in Buenos Aires
	if got := userzone.Date(at, ny).Format("2006-01-02"); got != "2027-03-14" {
		t.Errorf("Cleveland after the change: %s", got)
	}
	if got := userzone.Date(at, ba).Format("2006-01-02"); got != "2027-03-15" {
		t.Errorf("Buenos Aires: %s", got)
	}
}

// An all-day date is the same date for everyone and never slides to the evening before.
func TestAnAllDayDateIsTheSameForEveryone(t *testing.T) {
	ny, mx := load(t, "America/New_York"), load(t, "America/Mexico_City")
	day := time.Date(2027, 1, 5, 0, 0, 0, 0, ny)
	got := userzone.Float(day, mx)
	if got.Year() != 2027 || got.Month() != 1 || got.Day() != 5 || got.Hour() != 0 || got.Location() != mx {
		t.Errorf("read in Mexico City: %s", got)
	}
	if a := day.In(mx); a.Day() != 4 {
		t.Fatalf("premise: the instant is the 4th in Mexico City, got %s", a)
	}
}

func TestTheRequestCarriesThePersonsZone(t *testing.T) {
	mx := load(t, "America/Mexico_City")
	if userzone.From(context.Background()) != time.Local {
		t.Error("with no zone set the company zone stands")
	}
	if userzone.From(userzone.With(context.Background(), mx)) != mx {
		t.Error("the zone set on the request was not returned")
	}
}

func setup(t *testing.T) (*userzone.Service, string, func(string) string) {
	t.Helper()
	dsn := pgtest.Database(t, "hearth_test_userzone")
	ctx := context.Background()
	pools, err := pg.Open(ctx, pg.DefaultOptions(dsn))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pools.Close)
	org := uuid.NewString()
	if _, err := pools.Web.Exec(ctx, `INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Zone Test')`, org, "zt-"+org[:8]); err != nil {
		t.Fatal(err)
	}
	who := func(name string) string {
		id := uuid.NewString()
		if _, err := pools.Web.Exec(ctx, `INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user',$3)`, id, org, name); err != nil {
			t.Fatal(err)
		}
		return id
	}
	return userzone.New(pools.Web), who("Ann"), who
}

// The device names the zone the first time and never again; a zone the person picked is never replaced by a device, and a pick always wins.
func TestADeviceNamesTheZoneOnceAndNeverOverAPick(t *testing.T) {
	svc, ann, who := setup(t)
	ctx := context.Background()
	mx := load(t, "America/Mexico_City")
	if got := svc.Of(ctx, ann); got != time.Local {
		t.Fatalf("before anything is said the company zone stands, got %s", got)
	}
	if ok, err := svc.Device(ctx, ann, "UTC"); err != nil || ok {
		t.Fatalf("a device saying UTC has said nothing: taken %v err %v", ok, err)
	}
	if ok, err := svc.Device(ctx, ann, "America/Mexico_City"); err != nil || !ok {
		t.Fatalf("the first device report was not taken: %v %v", ok, err)
	}
	if got := svc.Of(ctx, ann); got.String() != mx.String() {
		t.Fatalf("zone after the device spoke: %s", got)
	}
	if ok, _ := svc.Device(ctx, ann, "Europe/London"); ok {
		t.Fatal("a second device report replaced the first")
	}
	z, _ := svc.Lookup(ctx, ann)
	if z.Source != userzone.SourceDevice || z.Name != "America/Mexico_City" {
		t.Fatalf("stored: %+v", z)
	}
	if _, err := svc.Choose(ctx, ann, "America/Argentina/Buenos_Aires"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := svc.Device(ctx, ann, "America/Mexico_City"); ok {
		t.Fatal("a device report replaced a zone the person picked")
	}
	z, _ = svc.Lookup(ctx, ann)
	if z.Source != userzone.SourceChosen || z.Name != "America/Argentina/Buenos_Aires" {
		t.Fatalf("after the pick: %+v", z)
	}
	if _, err := svc.Choose(ctx, ann, "Mars/Olympus"); err == nil {
		t.Fatal("a name that is no zone was saved")
	}
	// another person is untouched
	if got := svc.Of(ctx, who("Bob")); got != time.Local {
		t.Fatalf("Bob reads %s", got)
	}
}
