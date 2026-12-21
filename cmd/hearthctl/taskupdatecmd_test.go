package main

import (
	"strings"
	"testing"
	"time"
)

func TestTaskNoteAddsADatedNoteAndKeepsTheBody(t *testing.T) {
	day := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	got := taskNote("First line.\n\n", "Closed", day, "  Shipped at https://example.com.  ")
	want := "First line.\n\n---\nClosed 2026-12-21.\n\nShipped at https://example.com.\n"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	if !strings.HasPrefix(taskNote("", "Update", day, "x"), "\n\n---\nUpdate 2026-12-21.") {
		t.Fatal("an empty body still gets the note")
	}
}
