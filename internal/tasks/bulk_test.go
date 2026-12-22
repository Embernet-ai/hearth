package tasks

import (
	"reflect"
	"testing"
)

func TestUniqAndWithout(t *testing.T) {
	if got := uniq([]string{"a", " b ", "a", ""}); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Fatalf("uniq: %v", got)
	}
	if got := without([]string{"a", "b", "c"}, []string{"b"}); !reflect.DeepEqual(got, []string{"a", "c"}) {
		t.Fatalf("without: %v", got)
	}
}

func TestDescribeNamesEachField(t *testing.T) {
	s, d := "done", "2026-12-24"
	if got := describe(Op{Status: &s, Due: &d, Archive: true}); got != "status, due date, archive" {
		t.Fatalf("describe: %q", got)
	}
}
