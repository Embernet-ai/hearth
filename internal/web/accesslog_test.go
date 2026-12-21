package web

import "testing"

func TestAccessPaths(t *testing.T) {
	const id = "985af3c0-2d9c-4812-aa86-901f4bd81c4b"
	for path, want := range map[string]string{
		"/documents/" + id:                  "document.read",
		"/write/" + id:                      "document.read",
		"/sheets/" + id:                     "document.read",
		"/documents/" + id + "/files/" + id: "file.download",
		"/documents/" + id + "/export/pdf":  "export.download",
		"/documents/" + id + "/history":     "",
		"/documents/new":                    "",
	} {
		got := ""
		for _, p := range accessPaths {
			if p.re.MatchString(path) {
				got = p.action
				break
			}
		}
		if got != want {
			t.Errorf("%s: got %q want %q", path, got, want)
		}
	}
}
