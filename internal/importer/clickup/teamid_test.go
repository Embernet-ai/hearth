package clickup

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A token that sees two workspaces refuses to guess, and picks the one CLICKUP_TEAM_ID names. An id it cannot see is an error.
func TestTeamIDPicksTheWorkspaceNamed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"teams":[{"id":"111","name":"One"},{"id":"222","name":"Two"}]}`))
	}))
	defer srv.Close()
	c := NewClient("tok")
	c.Base = srv.URL
	t.Setenv("CLICKUP_TEAM_ID", "")
	if _, err := c.TeamID(context.Background()); err == nil || !strings.Contains(err.Error(), "refusing to guess") {
		t.Fatalf("two workspaces and no choice must refuse: %v", err)
	}
	t.Setenv("CLICKUP_TEAM_ID", "222")
	if id, err := c.TeamID(context.Background()); err != nil || id != "222" {
		t.Fatalf("the named workspace: %q %v", id, err)
	}
	t.Setenv("CLICKUP_TEAM_ID", "333")
	if _, err := c.TeamID(context.Background()); err == nil {
		t.Fatal("a workspace the token cannot see must be an error")
	}
}
