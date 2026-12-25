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

func TestCapabilityNamedKnowsTheSevenAndRefusesTheRest(t *testing.T) {
	for _, n := range []string{"super_admin", "finance", "time_all", "audit", "people", "agents", "rooms"} {
		if c, err := capabilityNamed(n); err != nil || string(c) != n {
			t.Errorf("%s: %v %v", n, c, err)
		}
	}
	if _, err := capabilityNamed("root"); err == nil {
		t.Error("an unknown capability was accepted")
	}
}

func TestWithoutDepartmentDropsOnlyThatOne(t *testing.T) {
	if got := withoutDepartment([]string{"b", "a", "c"}, "b"); !reflect.DeepEqual(got, []string{"a", "c"}) {
		t.Fatalf("drop: %v", got)
	}
	if got := withoutDepartment([]string{"a"}, "x"); !reflect.DeepEqual(got, []string{"a"}) {
		t.Fatalf("not held: %v", got)
	}
	if got := withoutDepartment([]string{"a"}, "a"); got == nil || len(got) != 0 {
		t.Fatalf("last one: %#v", got)
	}
}
