package university

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// SignatureHeader carries the hex HMAC-SHA256 of the exact body over the shared secret.
const SignatureHeader = "X-University-Signature"

// Sign is the signature the platform puts on a completion message.
func Sign(secret string, body []byte) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write(body)
	return hex.EncodeToString(m.Sum(nil))
}

// Verify reports whether sig is the signature of body. An empty secret verifies nothing, so an install with no secret refuses every message.
func Verify(secret string, body []byte, sig string) bool {
	if secret == "" || sig == "" {
		return false
	}
	want, err := hex.DecodeString(strings.TrimSpace(sig))
	if err != nil {
		return false
	}
	m := hmac.New(sha256.New, []byte(secret))
	m.Write(body)
	return hmac.Equal(m.Sum(nil), want)
}

type completion struct {
	User        string `json:"user"`
	Course      string `json:"course"`
	Certificate string `json:"certificate"`
	CompletedOn string `json:"completed_on"`
}

// Completed is the handler for POST /api/university/completed: the platform telling Hearth a person finished a course.
func (s *Service) Completed(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	if err != nil {
		http.Error(w, "unreadable", http.StatusBadRequest)
		return
	}
	if !Verify(s.secret, body, r.Header.Get(SignatureHeader)) {
		http.Error(w, "not signed", http.StatusUnauthorized)
		return
	}
	var c completion
	if err := json.Unmarshal(body, &c); err != nil || c.User == "" || c.Course == "" {
		http.Error(w, "need user and course", http.StatusBadRequest)
		return
	}
	on := s.now()
	if t, err := time.Parse("2006-01-02", c.CompletedOn); err == nil {
		on = t
	}
	n, err := s.Complete(r.Context(), c.User, c.Course, c.Certificate, on)
	if err != nil {
		s.log.ErrorContext(r.Context(), "university: complete", "error", err)
		http.Error(w, "could not record it", http.StatusInternalServerError)
		return
	}
	if c.Course == RequiredCourse {
		// The finish is the moment to say so, not the next poll. A failure here is only a few minutes' delay: the poll sweeps again.
		_ = s.SweepAllTraining(r.Context())
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"closed":` + strconv.Itoa(n) + `}`))
}
