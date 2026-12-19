package collab

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// maxRichBody is the largest document a rich edit may leave behind.
const maxRichBody = 16 << 20

// Rich is the Kind for a rich document: a ProseMirror document stored as JSON.
//
// An edit is {"steps": [...], "doc": {...}}: the ProseMirror steps the person made, written against the revision they hold,
// and the document those steps produced. The server accepts it only when that revision is still the current one, so it never
// rebases a step (it could not without the editor's schema). A browser that is behind gets ErrBehind, fetches the steps it
// missed, rebases its own over them, and sends again, which is how prosemirror-collab works. The log keeps the steps alone, so
// a long document does not cost its whole size in every log row.
type Rich struct{}

func (Rich) Name() string { return "rich" }

// Strict marks Rich as a Kind that rejects instead of rebasing.
func (Rich) Strict() {}

type richOp struct {
	Steps []json.RawMessage `json:"steps"`
	Doc   json.RawMessage   `json:"doc"`
	// Client names the browser that made the steps, so it can tell its own steps from other people's when it catches up.
	Client string `json:"client"`
}

func parseRich(raw json.RawMessage) (*richOp, error) {
	var op richOp
	if err := json.Unmarshal(raw, &op); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadOp, err)
	}
	if len(op.Steps) == 0 {
		return nil, fmt.Errorf("%w: no steps", ErrBadOp)
	}
	return &op, nil
}

// Apply checks that the document the browser sends is a document, and makes it the body.
func (Rich) Apply(_ string, raw json.RawMessage) (string, error) {
	op, err := parseRich(raw)
	if err != nil {
		return "", err
	}
	if len(op.Doc) == 0 || len(op.Doc) > maxRichBody {
		return "", fmt.Errorf("%w: document missing or too large", ErrBadOp)
	}
	var d struct {
		Type    string          `json:"type"`
		Content json.RawMessage `json:"content"`
	}
	if err := json.Unmarshal(op.Doc, &d); err != nil || d.Type != "doc" {
		return "", fmt.Errorf("%w: not a document", ErrBadOp)
	}
	var out bytes.Buffer
	if err := json.Compact(&out, op.Doc); err != nil {
		return "", fmt.Errorf("%w: %v", ErrBadOp, err)
	}
	return out.String(), nil
}

// Transform is never reached: Rich is Strict, so the engine answers ErrBehind first.
func (Rich) Transform(_, _ json.RawMessage) (json.RawMessage, error) { return nil, ErrBehind }

// Compact keeps what a browser catching up needs: the steps and who made them.
func (Rich) Compact(raw json.RawMessage) json.RawMessage {
	op, err := parseRich(raw)
	if err != nil {
		return raw
	}
	b, _ := json.Marshal(struct {
		Steps  []json.RawMessage `json:"steps"`
		Client string            `json:"client"`
	}{op.Steps, op.Client})
	return b
}
