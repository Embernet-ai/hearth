package clickup

import (
	"context"
	"testing"

	"github.com/Embernet-ai/hearth/internal/core"
)

// A folder or list the import made is found again by the source's own path, so renaming it in Hearth ("CRM" became "CRM files")
// does not make the next run build a second "CRM" beside it and file the work there.
func TestAnImportedFolderIsFoundByItsPathAfterARename(t *testing.T) {
	ctx := context.Background()
	w := newWorld()
	var actor core.Subjects
	l := List{Space: "Sales", Folder: "CRM", Name: "Leads"}

	first := (&spaceTree{made: map[string]string{}}).spaceFor(ctx, w, "o", actor, l)
	if first == nil {
		t.Fatal("the first run made no space")
	}
	folder := w.spaces["CRM"]
	list := w.spaces["Leads"]
	if folder == "" || list == "" {
		t.Fatalf("expected the folder and the list to be made, got %v", w.spaces)
	}

	// Somebody renames the folder. The fake store looks up by name, as the real one does, so the old name no longer finds it.
	delete(w.spaces, "CRM")
	w.spaces["CRM files"] = folder

	// A later run: a fresh tree, as every run starts with.
	second := (&spaceTree{made: map[string]string{}}).spaceFor(ctx, w, "o", actor, l)
	if second == nil || *second != *first {
		t.Fatalf("the second run filed into %v, want the list it made the first time (%s)", second, *first)
	}
	if _, again := w.spaces["CRM"]; again {
		t.Error("the second run made a new CRM folder beside the renamed one")
	}
	n := 0
	for _, id := range w.spaces {
		if id == folder {
			n++
		}
	}
	if n != 1 {
		t.Errorf("the folder is in the tree %d times", n)
	}
}
