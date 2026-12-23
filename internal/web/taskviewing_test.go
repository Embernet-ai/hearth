package web

import "testing"

func TestAssigneeFromList(t *testing.T) {
	me := "70f5f918-71cf-4df1-ab6c-1f027dd73375"
	other := "11111111-2222-3333-4444-555555555555"
	cases := []struct{ back, want string }{
		{"/tasks", me},
		{"/tasks?status=todo", me},
		{"/tasks?who=all", ""},
		{"/tasks?f=assignee:is:" + other, other},
		{"/documents?kind=task", me},
		{"/documents", ""},
		{"/calendar", ""},
		{"", ""},
	}
	for _, c := range cases {
		if got := assigneeFromList(c.back, me); got != c.want {
			t.Errorf("assigneeFromList(%q) = %q, want %q", c.back, got, c.want)
		}
	}
}
