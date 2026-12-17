package main

import (
	"encoding/json"
	"sort"
	"testing"
	"time"
)

// The EmberOps endpoint (emberops_hearth.ops_move.work_order_history) reads these keys by name. A renamed field here would send
// comments that land with no id, no date or no body, so the names are pinned to what the endpoint reads.
func TestOpsMovePayloadCarriesTheKeysTheEndpointReads(t *testing.T) {
	at := time.Date(2026, 1, 28, 7, 11, 0, 0, time.UTC)
	keys := func(v any) []string {
		b, _ := json.Marshal(v)
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		var out []string
		for k := range m {
			out = append(out, k)
		}
		sort.Strings(out)
		return out
	}
	eq := func(name string, got, want []string) {
		if len(got) != len(want) {
			t.Fatalf("%s keys = %v, want %v", name, got, want)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("%s keys = %v, want %v", name, got, want)
			}
		}
	}
	eq("comment", keys(opsComment{ID: "m1", At: at, Author: "A", AuthorEmail: "a@x", Body: "<p>x</p>"}), []string{"at", "author", "author_email", "body", "id"})
	eq("version", keys(opsVersion{At: at, Title: "t", Body: "b", AuthorEmail: "a@x"}), []string{"at", "author_email", "body", "title"})
	eq("file", keys(opsFile{Filename: "f", Content: "Yg==", At: at, AuthorEmail: "a@x"}), []string{"at", "author_email", "content", "filename"})
	b, _ := json.Marshal(opsComment{At: at})
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	if m["at"] != "2026-01-28T07:11:00Z" {
		t.Fatalf("a date goes out as %v, EmberOps reads RFC 3339", m["at"])
	}
}
