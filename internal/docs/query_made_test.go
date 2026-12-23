package docs

import (
	"net/url"
	"strings"
	"testing"

	"github.com/Embernet-ai/hearth/internal/core"
)

const madeMe = "70f5f918-71cf-4df1-ab6c-1f027dd73375"

// An admin's Me is what is assigned to them and what they created, so a task they add and hand to somebody else stays in view.
func TestMeIncludesWhatTheyCreated(t *testing.T) {
	q := Query{Kind: KindTask, WithMade: madeMe, Filters: []Filter{{Field: Col("assignee"), Op: OpIs, Values: []string{madeMe}}}}
	var b builder
	sql := b.compile("o", core.Subjects{}, q)
	if !strings.Contains(sql, "d.created_by = $") {
		t.Errorf("Me did not include created tasks: %s", sql)
	}
	// Another person's list stays theirs alone.
	other := Query{Kind: KindTask, WithMade: madeMe, Filters: []Filter{{Field: Col("assignee"), Op: OpIs, Values: []string{"11111111-2222-3333-4444-555555555555"}}}}
	var c builder
	if got := c.compile("o", core.Subjects{}, other); strings.Contains(got, "d.created_by = $") {
		t.Errorf("a colleague's list took the viewer's created tasks: %s", got)
	}
	// The choice rides in the address.
	if back := ParseQuery(url.Values(q.Encode())); back.WithMade != madeMe {
		t.Errorf("madeby did not round trip: %+v", back.WithMade)
	}
}
