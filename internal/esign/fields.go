package esign

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
)

// MaxSigners and MaxFields are Google's limits for a request, and ours.
const (
	MaxSigners = 10
	MaxFields  = 200
)

// Field kinds a document can carry.
const (
	KindSignature = "signature"
	KindInitials  = "initials"
	KindName      = "name"
	KindText      = "text"
	KindDate      = "date"
)

// Field is one signature field found in a frozen document.
type Field struct {
	ID     string
	Kind   string
	Signer int // 1-based position of the signer it belongs to
	Hint   string
}

// node is the part of a ProseMirror node that finding fields needs.
type node struct {
	Type    string         `json:"type"`
	Attrs   map[string]any `json:"attrs"`
	Content []*node        `json:"content"`
}

func attr(n *node, k string) string {
	if n.Attrs == nil {
		return ""
	}
	switch v := n.Attrs[k].(type) {
	case string:
		return v
	case float64:
		return strconv.Itoa(int(v))
	}
	return ""
}

// Fields reads every signature field out of a rich document body, in document order.
func Fields(body string) ([]Field, error) {
	var doc node
	if err := json.Unmarshal([]byte(body), &doc); err != nil || doc.Type != "doc" {
		return nil, errors.New("esign: not a document")
	}
	var out []Field
	var walk func(n *node)
	walk = func(n *node) {
		if n.Type == "signField" {
			k := attr(n, "kind")
			switch k {
			case KindSignature, KindInitials, KindName, KindText, KindDate:
			default:
				k = KindSignature
			}
			who, _ := strconv.Atoi(attr(n, "signer"))
			out = append(out, Field{ID: attr(n, "id"), Kind: k, Signer: who, Hint: attr(n, "hint")})
			return
		}
		for _, c := range n.Content {
			walk(c)
		}
	}
	walk(&doc)
	seen := map[string]bool{}
	for i := range out {
		if out[i].ID == "" || seen[out[i].ID] {
			return nil, fmt.Errorf("esign: field %d has no unique id", i+1)
		}
		seen[out[i].ID] = true
	}
	return out, nil
}
