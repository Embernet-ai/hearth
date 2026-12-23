package docs

import (
	"strings"
	"testing"

	"github.com/Embernet-ai/hearth/internal/core"
)

// Me is the tasks assigned to a person. A task they created and gave to somebody else is not on their list.
func TestMeIsAssignedOnly(t *testing.T) {
	me := "70f5f918-71cf-4df1-ab6c-1f027dd73375"
	q := Query{Kind: KindTask, Filters: []Filter{{Field: Col("assignee"), Op: OpIs, Values: []string{me}}}}
	var b builder
	sql := b.compile("o", core.Subjects{}, q)
	if strings.Contains(sql, "created_by") {
		t.Errorf("Me matched on who created the task: %s", sql)
	}
	if !strings.Contains(sql, "t.assignee_id = $") {
		t.Errorf("Me did not match the assignee: %s", sql)
	}
}

func TestLimitRoundTrips(t *testing.T) {
	q := ParseQuery(map[string][]string{"limit": {"200"}})
	if q.Limit != 200 || q.Encode().Get("limit") != "200" {
		t.Errorf("limit did not round trip: %+v", q.Limit)
	}
}
