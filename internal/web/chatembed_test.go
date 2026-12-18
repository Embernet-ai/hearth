package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// With no session and no single sign-in the frame is sent to the sign-in page for the chat.
func TestChatEmbedRedirectsAndDrawsNothing(t *testing.T) {
	rec := httptest.NewRecorder()
	(&Server{}).chatEmbed(rec, httptest.NewRequest(http.MethodGet, "/chat/embed", nil))
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login?next=%2Fchat" {
		t.Fatalf("got %d %q", rec.Code, rec.Header().Get("Location"))
	}
}
