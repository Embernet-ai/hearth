//go:build !(js && wasm)

package sheets

import (
	"encoding/json"

	"github.com/Embernet-ai/hearth/internal/collab"
)

// Moves says which rows or columns an edit inserts or deletes, so what is pinned to a cell outside the body, a comment,
// follows it (collab.Mover).
func (Kind) Moves(body string, raw json.RawMessage) []collab.Move {
	var op Op
	if json.Unmarshal(raw, &op) != nil || (op.T != "ins" && op.T != "del") {
		return nil
	}
	g, err := Parse(body)
	if err != nil {
		return nil
	}
	t := g.Tab(op.Tab)
	if t == nil {
		return nil
	}
	return []collab.Move{{Tab: t.ID, Row: op.Axis == "r", Del: op.T == "del", At: op.At, N: op.N}}
}
