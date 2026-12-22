package main

import (
	"reflect"
	"testing"
)

func TestWithDepartmentKeepsWhatAPersonHoldsAndAddsOnce(t *testing.T) {
	got := withDepartment([]string{"b", "a"}, "c")
	if !reflect.DeepEqual(got, []string{"a", "b", "c"}) {
		t.Fatalf("add: %v", got)
	}
	if got = withDepartment([]string{"a", "c"}, "c"); !reflect.DeepEqual(got, []string{"a", "c"}) {
		t.Fatalf("again: %v", got)
	}
	if got = withDepartment(nil, "x"); !reflect.DeepEqual(got, []string{"x"}) {
		t.Fatalf("none held: %v", got)
	}
}

func TestEmailsSplitsAndTrims(t *testing.T) {
	if got := emails(" a@x , ,b@x"); !reflect.DeepEqual(got, []string{"a@x", "b@x"}) {
		t.Fatalf("%v", got)
	}
}
