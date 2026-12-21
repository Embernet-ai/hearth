package companyzone

import (
	"testing"
	"time"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestDefaultIsClevelandWithDaylightSaving(t *testing.T) {
	loc, err := Load(env(nil))
	if err != nil || loc.String() != Default {
		t.Fatalf("got %v %v", loc, err)
	}
	// The same 15:00 UTC reads 10:00 in December and 11:00 in July: the zone moves, a fixed offset would not.
	for _, c := range []struct {
		utc  time.Time
		want string
	}{
		{time.Date(2026, 12, 21, 15, 0, 0, 0, time.UTC), "10:00 EST"},
		{time.Date(2026, 7, 21, 15, 0, 0, 0, time.UTC), "11:00 EDT"},
	} {
		if got := c.utc.In(loc).Format("15:04 MST"); got != c.want {
			t.Fatalf("%v read %s, want %s", c.utc, got, c.want)
		}
	}
}

func TestAnotherZoneAndABadOne(t *testing.T) {
	if loc, err := Load(env(map[string]string{Env: "Europe/Berlin"})); err != nil || loc.String() != "Europe/Berlin" {
		t.Fatalf("got %v %v", loc, err)
	}
	if _, err := Load(env(map[string]string{Env: "Mars/Olympus"})); err == nil {
		t.Fatal("a bad zone name must be refused, not read as UTC")
	}
}

func TestApplySetsLocal(t *testing.T) {
	old := time.Local
	defer func() { time.Local = old }()
	t.Setenv(Env, "")
	if _, err := Apply(); err != nil {
		t.Fatal(err)
	}
	if time.Local.String() != Default {
		t.Fatalf("local is %s", time.Local)
	}
}
