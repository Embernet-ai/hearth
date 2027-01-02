package main

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// A name that is not an id goes to the email finder it was given, untouched and trimmed; only an id is read as an id.
func TestByEmailOrIDLeavesEmailsToTheEmailFinder(t *testing.T) {
	var got string
	find := byEmailOrID(func(_ context.Context, _ *pgxpool.Pool, _, who string) (string, error) {
		got = who
		return "found", nil
	}, true)
	id, err := find(context.Background(), nil, "org", "  Ann@Example.com ")
	if err != nil || id != "found" || got != "Ann@Example.com" {
		t.Fatalf("email: %q %q %v", id, got, err)
	}
	boom := errors.New("no such email")
	failing := byEmailOrID(func(context.Context, *pgxpool.Pool, string, string) (string, error) { return "", boom }, false)
	if _, err := failing(context.Background(), nil, "org", "nobody@example.com"); !errors.Is(err, boom) {
		t.Fatalf("the finder's error was lost: %v", err)
	}
}
