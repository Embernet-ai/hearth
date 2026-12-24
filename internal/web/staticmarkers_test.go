package web

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// A merge that left its conflict markers in a page script broke Sheets for everyone (2.56.67), because the markers are a syntax error
// that no Go test reads. No file of the page may carry a line that starts a conflict.
func TestStaticFilesCarryNoConflictMarkers(t *testing.T) {
	re := regexp.MustCompile(`(?m)^(<<<<<<< |>>>>>>> |=======$)`)
	files, _ := filepath.Glob("static/*.js")
	css, _ := filepath.Glob("static/*.css")
	for _, f := range append(files, css...) {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if re.Match(b) {
			t.Errorf("%s has a merge conflict marker in it", f)
		}
	}
	if len(files) == 0 {
		t.Fatal("no scripts found under static")
	}
}
