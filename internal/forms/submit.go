package forms

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// Answer problems a person can fix, said in the words the phone shows.
var (
	ErrNotLive = errors.New("forms: that form is not taking answers")
	ErrAnswer  = errors.New("forms: an answer is not one the form allows")
)

// Takes reports whether a form is open for answers right now: live, or scheduled and past its publish date and before its close date.
func (f Form) Takes() bool {
	return f.Status == InProgress
}

// Check turns what a phone sent into the answers the forms app keeps, one entry per question id, and the quiz score when the form has an answer key.
// A text answer is a string, a single choice is one of the form's labels, a multiple choice is a list of its labels, a rating is 1 to 5 and a score
// is 0 to 10. A required question left empty is refused, and so is anything the question does not offer. Questions a rule skips are not asked, so they are not required and stay empty.
func (f Form) Check(in map[string]any) (data map[string]any, score *float64, err error) {
	data = map[string]any{}
	known := map[string]bool{}
	pts, keyed := 0.0, false
	for _, q := range f.Questions {
		known[q.ID] = true
		if len(q.Keys) > 0 {
			keyed = true
		}
	}
	for i := 0; i < len(f.Questions); i++ {
		q := f.Questions[i]
		raw, given := in[q.ID]
		if !given || isEmpty(raw) {
			if q.Required {
				return nil, nil, fmt.Errorf("%w: %q needs an answer", ErrAnswer, q.Headline)
			}
			continue
		}
		switch q.Type {
		case "multipleChoiceSingle":
			s, ok := raw.(string)
			if !ok || !has(q.Choices, s) {
				return nil, nil, fmt.Errorf("%w: pick one of the choices for %q", ErrAnswer, q.Headline)
			}
			data[q.ID] = s
			if has(q.Keys, s) {
				pts++
			}
			// A rule on this answer sends the person on to a later question: the ones in between are not asked, so none of them is required.
			if n := q.Skips[s]; n-1 > i {
				i = n - 2
			}
		case "multipleChoiceMulti":
			list, ok := raw.([]any)
			if !ok {
				return nil, nil, fmt.Errorf("%w: pick from the choices for %q", ErrAnswer, q.Headline)
			}
			var out []string
			for _, x := range list {
				s, ok := x.(string)
				if !ok || !has(q.Choices, s) {
					return nil, nil, fmt.Errorf("%w: pick from the choices for %q", ErrAnswer, q.Headline)
				}
				out = append(out, s)
			}
			data[q.ID] = out
			for _, s := range out {
				if has(q.Keys, s) {
					pts++
				}
			}
		case "rating", "nps":
			n, ok := number(raw)
			lo, hi := 1.0, 5.0
			if q.Type == "nps" {
				lo, hi = 0, 10
			}
			if !ok || n < lo || n > hi || n != float64(int(n)) {
				return nil, nil, fmt.Errorf("%w: %q takes a whole number from %d to %d", ErrAnswer, q.Headline, int(lo), int(hi))
			}
			data[q.ID] = int(n)
			if has(q.Keys, strconv.Itoa(int(n))) {
				pts++
			}
		default:
			s, ok := raw.(string)
			if !ok {
				return nil, nil, fmt.Errorf("%w: %q takes text", ErrAnswer, q.Headline)
			}
			if len(s) > 10000 {
				return nil, nil, fmt.Errorf("%w: %q is too long", ErrAnswer, q.Headline)
			}
			data[q.ID] = strings.TrimSpace(s)
		}
	}
	for id := range in {
		if !known[id] {
			return nil, nil, fmt.Errorf("%w: there is no question %q", ErrAnswer, id)
		}
	}
	if keyed {
		score = &pts
	}
	return data, score, nil
}

func has(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func isEmpty(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(x) == ""
	case []any:
		return len(x) == 0
	}
	return false
}

func number(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	}
	return 0, false
}

// Submit records one finished set of answers to a form in the forms app, the way the form's own page does when somebody sends it.
func (c *Client) Submit(ctx context.Context, formID string, data map[string]any, score *float64) error {
	body := map[string]any{"surveyId": formID, "finished": true, "data": data}
	if score != nil {
		body["variables"] = map[string]any{ScoreVariable: *score}
	}
	return c.do(ctx, http.MethodPost, "/responses", nil, body, nil)
}
