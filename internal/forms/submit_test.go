package forms

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func sample() Form {
	return Form{ID: "f1", Status: InProgress, Questions: []Question{
		{ID: "a", Type: "openText", Headline: "What did you see?", Required: true},
		{ID: "b", Type: "multipleChoiceSingle", Headline: "Guard in place?", Choices: []string{"Yes", "No"}, Keys: []string{"Yes"}},
		{ID: "c", Type: "multipleChoiceMulti", Headline: "Hazards", Choices: []string{"Oil", "Heat", "Noise"}},
		{ID: "d", Type: "rating", Headline: "Condition"},
		{ID: "e", Type: "nps", Headline: "Confidence"},
	}}
}

func TestCheckAcceptsAGoodSetAndScoresTheKey(t *testing.T) {
	data, score, err := sample().Check(map[string]any{"a": " belt frayed ", "b": "Yes", "c": []any{"Oil", "Heat"}, "d": float64(4), "e": float64(0)})
	if err != nil {
		t.Fatal(err)
	}
	if data["a"] != "belt frayed" || data["b"] != "Yes" || data["d"] != 4 || data["e"] != 0 || len(data["c"].([]string)) != 2 {
		t.Fatalf("data %v", data)
	}
	if score == nil || *score != 1 {
		t.Fatalf("score %v", score)
	}
}

func TestCheckRefusesWhatTheFormDoesNotAllow(t *testing.T) {
	bad := []map[string]any{
		{},                                    // required text missing
		{"a": "x", "b": "Maybe"},              // not a choice
		{"a": "x", "c": []any{"Oil", "Fire"}}, // not a choice in a multiple
		{"a": "x", "c": "Oil"},                // not a list
		{"a": "x", "d": float64(6)},           // out of range
		{"a": "x", "d": 2.5},                  // not whole
		{"a": "x", "e": float64(11)},          // out of range
		{"a": "x", "zzz": "?"},                // unknown question
		{"a": 5},                              // text must be text
	}
	for i, in := range bad {
		if _, _, err := sample().Check(in); !errors.Is(err, ErrAnswer) {
			t.Errorf("case %d accepted: %v", i, in)
		}
	}
}

func TestCheckLeavesOptionalQuestionsEmptyAndHasNoScoreWithoutAKey(t *testing.T) {
	f := Form{Questions: []Question{{ID: "a", Type: "openText", Headline: "Note"}}}
	data, score, err := f.Check(map[string]any{})
	if err != nil || len(data) != 0 || score != nil {
		t.Fatalf("%v %v %v", data, score, err)
	}
}

func TestSubmitPostsOneFinishedResponseWithTheScore(t *testing.T) {
	var got map[string]any
	var method, path, key string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path, key = r.Method, r.URL.Path, r.Header.Get("x-api-key")
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"data":{"id":"r1"}}`))
	}))
	defer srv.Close()
	score := 2.0
	if err := New(srv.URL, "k").Submit(context.Background(), "f1", map[string]any{"a": "x"}, &score); err != nil {
		t.Fatal(err)
	}
	if method != "POST" || path != "/api/v1/management/responses" || key != "k" {
		t.Fatalf("%s %s %s", method, path, key)
	}
	vars, _ := got["variables"].(map[string]any)
	if got["surveyId"] != "f1" || got["finished"] != true || vars[ScoreVariable] != 2.0 {
		t.Fatalf("body %v", got)
	}
}

func TestCheckWalksTheSkipRules(t *testing.T) {
	f := Form{Questions: []Question{
		{ID: "a", Type: "multipleChoiceSingle", Headline: "Did it run?", Choices: []string{"Yes", "No"}, Skips: map[string]int{"Yes": 3}},
		{ID: "b", Type: "openText", Headline: "Why not?", Required: true},
		{ID: "c", Type: "openText", Headline: "Anything else?"},
	}}
	if _, _, err := f.Check(map[string]any{"a": "Yes"}); err != nil {
		t.Fatalf("a skipped required question was demanded: %v", err)
	}
	if _, _, err := f.Check(map[string]any{"a": "No"}); !errors.Is(err, ErrAnswer) {
		t.Fatalf("an unskipped required question was not demanded: %v", err)
	}
}
