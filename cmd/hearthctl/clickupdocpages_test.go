package main

import "testing"

// Every way ClickUp can put one of our files into a page's text is found; another workspace's files and ordinary links
// are not.
func TestFileRegexpFindsOurFilesInAnyMarkup(t *testing.T) {
	re := fileRegexp("9014507609")
	own := "https://t9014507609.p.clickup-attachments.com/t9014507609/abc/diagram.png"
	text := "![a](" + own + ")\n" +
		"[the pdf](https://t9014507609.p.clickup-attachments.com/t9014507609/def/spec%20sheet.pdf \"title\")\n" +
		"<img src=\"https://t9014507609.p.clickup-attachments.com/t9014507609/ghi/photo.jpg\" width=\"300\">\n" +
		"bare https://t9014507609.p.clickup-attachments.com/t9014507609/jkl/notes.txt, then text\n" +
		"![sample](https://t20542222.p.clickup-attachments.com/t20542222/zzz/image.png)\n" +
		"[a site](https://example.com/page)\n"
	got := uniq(re.FindAllString(text, -1))
	want := []string{
		own,
		"https://t9014507609.p.clickup-attachments.com/t9014507609/def/spec%20sheet.pdf",
		"https://t9014507609.p.clickup-attachments.com/t9014507609/ghi/photo.jpg",
		"https://t9014507609.p.clickup-attachments.com/t9014507609/jkl/notes.txt",
	}
	if len(got) != len(want) {
		t.Fatalf("found %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: %q, want %q", i, got[i], want[i])
		}
	}
}
