package main

import "testing"

func TestEnvOr(t *testing.T) {
	t.Setenv("SITESEARCH_TEST_X", "")
	if got := envOr("SITESEARCH_TEST_X", ":8080"); got != ":8080" {
		t.Fatalf("got %q", got)
	}
	t.Setenv("SITESEARCH_TEST_X", ":9")
	if got := envOr("SITESEARCH_TEST_X", ":8080"); got != ":9" {
		t.Fatalf("got %q", got)
	}
}
