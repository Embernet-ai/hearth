package main

import (
	"reflect"
	"testing"
)

func TestSplitTaskIDs(t *testing.T) {
	got := splitTaskIDs(" 002e2314, 7aef0b66,,002e2314 ,51bdd15f ")
	want := []string{"002e2314", "7aef0b66", "51bdd15f"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if len(splitTaskIDs(" , ")) != 0 {
		t.Fatal("blanks must give no ids")
	}
}
