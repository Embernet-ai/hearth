package university

import (
	"context"
	"encoding/json"
	"fmt"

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
		out = append(out, page...)
	}
	return out, nil
}
