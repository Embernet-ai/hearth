package collab

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docexport"
)

// RichBody is the document's rich body as the editor holds it, read from the document itself (not from a copy kept in another system, which can
// lag an edit). A Markdown or plain document is turned into a rich one first, here, the way the editor does the first time somebody opens it,
// so a person who imports a Markdown file and asks for signatures is never told to open it in the editor first.
func (e *Engine) RichBody(ctx context.Context, orgID string, actor core.Subjects, docID string) (*State, error) {
	st, err := e.Open(ctx, orgID, actor, docID)
	if err != nil {
		return nil, err
	}
	if st.Kind != "doc" {
		return nil, ErrKind
	}
	if st.Format == "rich" {
		return st, nil
	}
	rich, err := json.Marshal(docexport.FromMarkdown([]byte(st.Body)).Doc)
	if err != nil {
		return nil, err
	}
	conv, err := e.Convert(ctx, orgID, actor, docID, rich, st.Version)
	if errors.Is(err, ErrConverted) {
		// somebody edited or converted it first: read what is there now
		return e.Open(ctx, orgID, actor, docID)
	}
	return conv, err
}
