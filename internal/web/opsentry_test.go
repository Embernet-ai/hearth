package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Live 2027-01-01: the old Wiki address sent a signed-in staff member to EmberOps' login page, where a click on "Login with Vord" was still
// needed. EmberOps' sign-in entry takes a browser with a Vord session straight to the page, so every redirect into EmberOps goes through it.
func TestOpsEntryGoesThroughTheSignInEntry(t *testing.T) {
	s := &Server{kbBase: "https://ops.test"}
	got := s.opsEntry("/knowledge-base/how-to")
	want := "https://ops.test/api/method/emberops_vord.sso.start?redirect_to=%2Fknowledge-base%2Fhow-to"
	if got != want {
		t.Fatalf("opsEntry = %q, want %q", got, want)
	}
}

func TestPlantAddressOpensEmberOpsThroughTheEntry(t *testing.T) {
	s := &Server{kbBase: "https://ops.test"}
	rec := httptest.NewRecorder()
	s.movedToOps(rec, httptest.NewRequest(http.MethodGet, "/assets", nil), "/app/asset")
	loc := rec.Header().Get("Location")
	if rec.Code != http.StatusFound || !strings.HasPrefix(loc, "https://ops.test/api/method/emberops_vord.sso.start?redirect_to=") || !strings.HasSuffix(loc, "%2Fapp%2Fasset") {
		t.Fatalf("a plant address must open EmberOps through the sign-in entry: %d %q", rec.Code, loc)
	}
}
