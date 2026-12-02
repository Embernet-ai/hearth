package main

import (
	"reflect"
	"testing"
)

// A ClickUp path such as "white team service/cast nylon" must find its space even when the tree hangs it under a
// department, or the compare after an import reads links as missing that are there.
func TestPathSuffixesLetAClickUpPathFindASpaceUnderADepartment(t *testing.T) {
	got := pathSuffixes("engineering/white team service/cast nylon")
	want := []string{"engineering/white team service/cast nylon", "white team service/cast nylon", "cast nylon"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("pathSuffixes = %v", got)
	}
}
