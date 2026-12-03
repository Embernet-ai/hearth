package blocklist

import (
	"strings"
	"testing"
	"time"
)

func person(name, email string) Entry {
	return Entry{ID: "p1", Kind: Person, Name: name, Email: email, AddedByName: "Eric", AddedAt: time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC), Reason: "per Eric 2026-12-03"}
}

func company(name, domain string) Entry {
	return Entry{ID: "c1", Kind: Company, Name: name, Domain: domain, AddedByName: "Eric", AddedAt: time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)}
}

// A person is held by address, in any spelling of it, and never by name alone.
func TestAPersonIsMatchedByAddress(t *testing.T) {
	e := person("Tom Sisk", "tom@ts-controls.com")
	for _, a := range []string{"tom@ts-controls.com", "TOM@TS-Controls.com", "Tom Sisk <Tom@ts-controls.com>", "  tom@ts-controls.com "} {
		if !e.Matches(Target{Emails: []string{a}}) {
			t.Errorf("%q should be blocked", a)
		}
	}
	if !e.Matches(Target{Emails: []string{"other@x.com", "tom@ts-controls.com"}}) {
		t.Error("a contact whose second address is blocked is blocked")
	}
	if e.Matches(Target{Name: "Tom Sisk", Emails: []string{"tom@elsewhere.com"}}) {
		t.Error("another Tom Sisk at another address is somebody else; a name alone blocks nobody")
	}
	if e.Matches(Target{Emails: []string{"tom2@ts-controls.com"}}) {
		t.Error("a colleague at the same company is not the person")
	}
}

// A company is held by its domain, subdomains included, and by its name with the legal ending left off.
func TestACompanyIsMatchedByDomainAndName(t *testing.T) {
	e := company("TS Controls", "ts-controls.com")
	for _, tc := range []Target{
		{Emails: []string{"anyone@ts-controls.com"}},
		{Emails: []string{"anyone@mail.ts-controls.com"}},
		{Domain: "ts-controls.com"},
		{Company: "TS Controls"},
		{Company: "ts controls, inc."},
		{Company: "TS-Controls LLC"},
	} {
		if !e.Matches(tc) {
			t.Errorf("%+v should be blocked", tc)
		}
	}
	for _, tc := range []Target{
		{Emails: []string{"anyone@notts-controls.com"}},
		{Emails: []string{"anyone@ts-controls.com.evil.example"}},
		{Company: "TS Controls Europe"},
		{Emails: []string{"x@gmail.com"}},
		{},
	} {
		if e.Matches(tc) {
			t.Errorf("%+v must not be blocked", tc)
		}
	}
}

// An entry taken off the list blocks nothing.
func TestARemovedEntryBlocksNothing(t *testing.T) {
	e := person("Tom Sisk", "tom@ts-controls.com")
	now := time.Now()
	e.RemovedAt = &now
	if e.Matches(Target{Emails: []string{"tom@ts-controls.com"}}) {
		t.Fatal("a removed entry still blocks")
	}
}

// The refusal says plainly who is blocked, by whom, when and why.
func TestTheRefusalNamesWhoBlockedThem(t *testing.T) {
	err := refusal([]Entry{company("TS Controls", "ts-controls.com")}, Target{Emails: []string{"Tom <tom@ts-controls.com>"}})
	if !IsBlocked(err) {
		t.Fatalf("err = %v, want a block", err)
	}
	for _, want := range []string{"Blocked", "tom@ts-controls.com", "block list", "Eric", "2026-12-03", "Nobody contacts them"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%q is missing from %q", want, err.Error())
		}
	}
	if refusal([]Entry{company("TS Controls", "ts-controls.com")}, Target{Emails: []string{"a@b.com"}}) != nil {
		t.Error("somebody who is not blocked was refused")
	}
}

func TestInputIsCleanedAndChecked(t *testing.T) {
	in, err := Input{Kind: Company, Name: " TS Controls ", Domain: "https://WWW.TS-Controls.com/about"}.clean()
	if err != nil || in.Domain != "ts-controls.com" || in.Name != "TS Controls" {
		t.Errorf("company = %+v, %v", in, err)
	}
	in, err = Input{Kind: Company, Name: "x", Domain: "@ts-controls.com"}.clean()
	if err != nil || in.Domain != "ts-controls.com" {
		t.Errorf("@domain = %+v, %v", in, err)
	}
	for _, bad := range []Input{
		{Kind: Person, Name: "Tom", Email: "not an address"},
		{Kind: Person, Name: "", Email: "a@b.com"},
		{Kind: Company},
		{Kind: Company, Name: "x", Domain: "localhost"},
		{Kind: "robot", Name: "x"},
	} {
		if _, err := bad.clean(); err == nil {
			t.Errorf("%+v should be refused", bad)
		}
	}
}
