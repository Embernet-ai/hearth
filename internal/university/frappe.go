package university

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Embernet-ai/hearth/internal/emberops"
)

// Frappe is the learning platform when it is Frappe LMS inside EmberOps, reached through the emberops_lms_integration app's calls.
// The calls run as Hearth's service account, which holds the LMS Manager role there.
type Frappe struct {
	ops *emberops.Client
}

// NewFrappe wraps an EmberOps client.
func NewFrappe(c *emberops.Client) *Frappe { return &Frappe{ops: c} }

const apiPrefix = "emberops_lms_integration.api."

// Courses lists the published courses.
func (f *Frappe) Courses(ctx context.Context) ([]Course, error) {
	var out []Course
	if err := f.ops.Call(ctx, apiPrefix+"list_courses", map[string]any{}, &out); err != nil {
		return nil, fmt.Errorf("university: list courses: %w", err)
	}
	return out, nil
}

// Enroll enrolls a person, by the email they sign in with. Enrolling twice is harmless.
func (f *Frappe) Enroll(ctx context.Context, user, course string) error {
	var out struct {
		Enrollment string `json:"enrollment"`
	}
	if err := f.ops.Call(ctx, apiPrefix+"enroll_user", map[string]any{"user": user, "course": course}, &out); err != nil {
		return fmt.Errorf("university: enroll %s in %s: %w", user, course, err)
	}
	return nil
}

// Unenroll takes back a person's enrollment, by the email they sign in with, when they have done nothing in it. The reason is empty when it
// is gone, "not enrolled" when there was none, and says why when the platform kept it.
func (f *Frappe) Unenroll(ctx context.Context, user, course string) (string, error) {
	var out struct {
		Removed bool   `json:"removed"`
		Reason  string `json:"reason"`
	}
	if err := f.ops.Call(ctx, apiPrefix+"unenroll_user", map[string]any{"user": user, "course": course}, &out); err != nil {
		return "", fmt.Errorf("university: unenroll %s from %s: %w", user, course, err)
	}
	if out.Removed {
		return "", nil
	}
	return out.Reason, nil
}

// Status reads progress for each pair.
func (f *Frappe) Status(ctx context.Context, pairs []Pair) ([]Progress, error) {
	// The platform answers a page at a time so a long list is not one slow request.
	var out []Progress
	for start := 0; start < len(pairs); start += 200 {
		end := min(start+200, len(pairs))
		b, err := json.Marshal(pairs[start:end])
		if err != nil {
			return nil, err
		}
		var page []Progress
		if err := f.ops.Call(ctx, apiPrefix+"enrollment_status", map[string]any{"pairs": string(b)}, &page); err != nil {
			return nil, fmt.Errorf("university: read progress: %w", err)
		}
		// A platform that answers with fewer rows than it was asked about (an empty answer, a cut-off one) has not said who is finished.
		// Reading that as "nobody finished" would put finished people on the noon roster, so a short answer is a failed read.
		if err := answeredAll(pairs[start:end], page); err != nil {
			return nil, err
		}
		out = append(out, page...)
	}
	return out, nil
}

// answeredAll checks the platform gave one answer for every pair asked about.
func answeredAll(asked []Pair, got []Progress) error {
	seen := make(map[Pair]bool, len(got))
	for _, p := range got {
		seen[Pair{User: strings.ToLower(p.User), Course: p.Course}] = true
	}
	for _, p := range asked {
		if !seen[Pair{User: strings.ToLower(p.User), Course: p.Course}] {
			return fmt.Errorf("university: read progress: the platform answered %d of %d people, so it did not say where %s stands", len(got), len(asked), p.User)
		}
	}
	return nil
}

// CertificatePDF reads a certificate as the platform prints it, with the file name the platform chose for it.
func (f *Frappe) CertificatePDF(ctx context.Context, certificate string) (*CertificatePDF, error) {
	var out struct {
		Filename string `json:"filename"`
		PDF      string `json:"pdf"` // base64
	}
	if err := f.ops.Call(ctx, apiPrefix+"certificate_pdf", map[string]any{"certificate": certificate}, &out); err != nil {
		return nil, err
	}
	b, err := base64.StdEncoding.DecodeString(out.PDF)
	if err != nil {
		return nil, fmt.Errorf("university: certificate %s: %w", certificate, err)
	}
	return &CertificatePDF{Filename: out.Filename, PDF: b}, nil
}
