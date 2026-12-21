package main

import (
	"strings"
	"testing"

	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/crm"
)

func TestFoldLineNeverSaysMergedForANoOp(t *testing.T) {
	none := foldLine(core.EntityCompany, "a", "b", crm.MergeResult{Folded: 1, Moved: map[string]int{}})
	if strings.HasPrefix(none, "MERGED") || !strings.HasPrefix(none, "NOTHING MOVED") {
		t.Errorf("a fold that moved nothing printed %q", none)
	}
	some := foldLine(core.EntityCompany, "a", "b", crm.MergeResult{Folded: 1, Moved: map[string]int{"deals": 1, "contacts": 2}})
	if !strings.HasPrefix(some, "MERGED") || !strings.Contains(some, "contacts=2 deals=1") || !strings.Contains(some, "moved 3 rows") {
		t.Errorf("fold line = %q", some)
	}
}
