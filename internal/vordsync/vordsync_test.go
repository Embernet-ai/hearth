package vordsync

import (
	"reflect"
	"testing"
)

func TestTheRoleFollowsExecutiveAndNeverDropsTheKeepList(t *testing.T) {
	keep := map[string]bool{"patrick@x.test": true, "eric@x.test": true}
	add, remove := Diff(
		[]string{"Patrick@x.test", "new@x.test", "stay@x.test"},
		[]string{"patrick@x.test", "eric@x.test", "stay@x.test", "gone@x.test"}, keep)
	if !reflect.DeepEqual(add, []string{"new@x.test"}) {
		t.Errorf("add = %v, want only the newcomer", add)
	}
	// eric is no longer in Executive in Hearth, yet he is on the keep list, so he stays; gone@ goes.
	if !reflect.DeepEqual(remove, []string{"gone@x.test"}) {
		t.Errorf("remove = %v, want only gone@ (eric is kept)", remove)
	}
	a2, r2 := Diff([]string{"a@x.test"}, []string{"a@x.test"}, keep)
	if len(a2)+len(r2) != 0 {
		t.Errorf("already in step, yet add %v remove %v", a2, r2)
	}
}
