package channels

import "testing"

// A notification, an inbox line and a digest show the words of a message, not the marks that style them.
func TestExcerptDropsUnderlineStrikeAndSizeMarks(t *testing.T) {
	got := excerpt("Is the ++line++ down? ~~no~~ [size=huge]yes[/size]\nsecond line")
	if want := "Is the line down? no yes"; got != want {
		t.Fatalf("excerpt = %q, want %q", got, want)
	}
	if got := excerpt("C++ and C++ stay"); got != "C++ and C++ stay" {
		t.Fatalf("plain text changed: %q", got)
	}
}
