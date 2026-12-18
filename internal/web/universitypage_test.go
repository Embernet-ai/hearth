package web

import "testing"

// Opening the University goes through the platform's Vord entry, so a person with a Vord session lands in the courses with no sign-in page.
func TestTheUniversityLinksGoThroughTheVordEntry(t *testing.T) {
	got := uniEntry("https://university.embernet.ai/", "/lms/courses/safety-101")
	want := "https://university.embernet.ai/api/method/emberops_vord.sso.start?redirect_to=%2Flms%2Fcourses%2Fsafety-101"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	if uniEntry("", "/lms") != "" {
		t.Fatal("no platform address must give no link")
	}
}
