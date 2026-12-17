package university

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestASignatureVerifiesOnlyTheBodyItSigned(t *testing.T) {
	body := []byte(`{"user":"a@b.c","course":"x"}`)
	sig := Sign("s3cret", body)
	if !Verify("s3cret", body, sig) {
		t.Fatal("the signature of this body did not verify")
	}
	for name, c := range map[string]struct {
		secret string
		body   []byte
		sig    string
	}{
		"other body":   {"s3cret", []byte(`{"user":"a@b.c","course":"y"}`), sig},
		"other secret": {"nope", body, sig},
		"empty secret": {"", body, Sign("", body)},
		"no signature": {"s3cret", body, ""},
		"not hex":      {"s3cret", body, "zz"},
	} {
		if Verify(c.secret, c.body, c.sig) {
			t.Errorf("%s verified", name)
		}
	}
}

func TestTheCompletionEndpointRefusesWhatIsNotSigned(t *testing.T) {
	s := New(Config{WebhookSecret: "s3cret"})
	body := `{"user":"a@b.c","course":"x"}`
	for name, sig := range map[string]string{"unsigned": "", "wrong": Sign("other", []byte(body))} {
		r := httptest.NewRequest(http.MethodPost, "/api/university/completed", strings.NewReader(body))
		if sig != "" {
			r.Header.Set(SignatureHeader, sig)
		}
		w := httptest.NewRecorder()
		s.Completed(w, r)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("%s: status %d, want 401", name, w.Code)
		}
	}
}
