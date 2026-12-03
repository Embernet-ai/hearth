package clickup

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Archiving a space does not archive what is in it: the four archived spaces ClickUp holds had ordinary folders, lists and
// open tasks, and a walk that asked an archived space only for archived folders never saw them.
func TestSnapshotReadsTheOrdinaryFoldersOfAnArchivedSpace(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("archived")
		switch p := r.URL.Path; {
		case p == "/v2/team":
			_, _ = w.Write([]byte(`{"teams":[{"id":"T","name":"W","members":[]}]}`))
		case p == "/v2/team/T/space" && q == "false":
			_, _ = w.Write([]byte(`{"spaces":[{"id":"S1","name":"Live"}]}`))
		case p == "/v2/team/T/space" && q == "true":
			_, _ = w.Write([]byte(`{"spaces":[{"id":"S2","name":"Shepherd Boy"}]}`))
		case p == "/v2/space/S2/folder" && q == "false":
			_, _ = w.Write([]byte(`{"folders":[{"id":"F1","name":"Ordinary","lists":[{"id":"L1","name":"Open work"}]}]}`))
		case p == "/v2/space/S2/list" && q == "false":
			_, _ = w.Write([]byte(`{"lists":[{"id":"L2","name":"Loose"}]}`))
		case strings.HasSuffix(p, "/folder"), strings.HasSuffix(p, "/list") && !strings.Contains(p, "/task"):
			_, _ = w.Write([]byte(`{"folders":[],"lists":[]}`))
		case p == "/v2/list/L1/task":
			_, _ = w.Write([]byte(`{"tasks":[{"id":"t1","name":"Service call","status":{"status":"open"}}]}`))
		case strings.Contains(p, "/task"):
			_, _ = w.Write([]byte(`{"tasks":[]}`))
		case strings.Contains(p, "/docs"):
			_, _ = w.Write([]byte(`{"docs":[]}`))
		case strings.Contains(p, "/chat/"):
			_, _ = w.Write([]byte(`{"data":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := NewClient("x")
	c.Base, c.Archived = srv.URL+"/v2", true
	snap, err := TakeCRMSnapshot(context.Background(), c, nil)
	if err != nil {
		t.Fatal(err)
	}
	var folder, list bool
	for _, n := range snap.Nodes {
		folder = folder || (n.ID == "F1" && n.ParentID == "S2")
		list = list || (n.ID == "L1" && n.ParentID == "F1")
	}
	if !folder || !list {
		t.Fatalf("the ordinary folder and list of the archived space were not read: %+v", snap.Nodes)
	}
	if len(snap.Tasks) != 1 || snap.Tasks[0].Space != "Shepherd Boy" || snap.Tasks[0].Folder != "Ordinary" {
		t.Fatalf("tasks = %+v", snap.Tasks)
	}
}
