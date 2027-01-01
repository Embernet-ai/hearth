package main

import "testing"

// The Documents editor in the desktop client reads these with a token and no cookie; each one left off the list sends it to the sign-in page.
func TestEditorBearerPathsCoverTheDocumentEditorAndTheCalendar(t *testing.T) {
	have := map[string]bool{}
	for _, p := range editorBearerPaths {
		have[p] = true
	}
	for _, want := range []string{"/write/", "/sheets/", "/slides/", "/collab/", "/documents/", "/comments/", "/dictionary.json", "/doc-blocks.json", "/scripts/", "/calendar", "/app/zone", "/settings/timezone"} {
		if !have[want] {
			t.Errorf("a token does not reach %s, so the editor in Halyard tells the person their sign-in ended", want)
		}
	}
}
