package web

import "testing"

func TestACallAndAHuddleLeaveDifferentLines(t *testing.T) {
	if got := huddleLine(true); got != "is calling. Join: " {
		t.Fatalf("call line = %q", got)
	}
	if got := huddleLine(false); got != "started a huddle. Join: " {
		t.Fatalf("huddle line = %q", got)
	}
}
