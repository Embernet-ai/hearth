package web

import "testing"

// A task of the viewer's under a customer's folder came back as both "Task done" and "Service work". The page keys the list on
// the address, so two rows with one address left the dashboard on its loader for good (Patrick, 2026-12-04).
func TestRecentKeepsOneRowPerAddress(t *testing.T) {
	in := []recentRow{
		{Kind: "Task done", Title: "CODESYS Runtime", Href: "/documents/a"},
		{Kind: "Task done", Title: "Graphics layout", Href: "/documents/b"},
		{Kind: "Deal won", Title: "Goldman", Href: "/deals/c"},
		{Kind: "Service work", Title: "CODESYS Runtime", Href: "/documents/a"},
		{Kind: "Service work", Title: "Task 8", Href: "/documents/d"},
	}
	got := uniqueRecent(in)
	want := []string{"/documents/a", "/documents/b", "/deals/c", "/documents/d"}
	if len(got) != len(want) {
		t.Fatalf("got %d rows, want %d: %+v", len(got), len(want), got)
	}
	for i, h := range want {
		if got[i].Href != h {
			t.Fatalf("row %d is %s, want %s", i, got[i].Href, h)
		}
	}
	if got[0].Kind != "Task done" {
		t.Fatalf("the first row for an address is kept, got %q", got[0].Kind)
	}
}
