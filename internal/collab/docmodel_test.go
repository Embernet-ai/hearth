package collab

import (
	"encoding/json"
	"strings"
	"testing"
)

const modelDoc = `{"type":"doc","content":[
 {"type":"heading","attrs":{"level":1},"content":[{"type":"text","text":"Plant report"}]},
 {"type":"paragraph","content":[{"type":"text","text":"Line "},{"type":"text","marks":[{"type":"bold"}],"text":"one"},{"type":"text","text":" is fine."}]},
 {"type":"paragraph","content":[{"type":"text","text":"Second paragraph"}]},
 {"type":"bulletList","content":[{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"bolts"}]}]}]}
]}`

func ops(t *testing.T, list ...map[string]any) []json.RawMessage {
	t.Helper()
	var out []json.RawMessage
	for _, o := range list {
		b, _ := json.Marshal(o)
		out = append(out, b)
	}
	return out
}

func blocksOf(t *testing.T, body string) []map[string]any {
	t.Helper()
	m, err := DocModel(body, "")
	if err != nil {
		t.Fatal(err)
	}
	return m["blocks"].([]map[string]any)
}

func TestDocModelReadsBlocksRunsListsAndTables(t *testing.T) {
	bl := blocksOf(t, modelDoc)
	if len(bl) != 4 || bl[0]["type"] != "heading" || bl[0]["level"] != 1 || bl[0]["text"] != "Plant report" {
		t.Fatalf("%+v", bl)
	}
	runs := bl[1]["runs"].([]docRun)
	if len(runs) != 3 || runs[1].Text != "one" || len(runs[1].Marks) != 1 || runs[1].Marks[0] != "bold" {
		t.Fatalf("%+v", runs)
	}
	if items := bl[3]["items"].([]string); len(items) != 1 || items[0] != "bolts" {
		t.Fatalf("%+v", bl[3])
	}
	body, _, err := ApplyDocOps(modelDoc, ops(t, map[string]any{"op": "appendTable", "cells": [][]string{{"Item", "Qty"}, {"Bolts", "10"}}}))
	if err != nil {
		t.Fatal(err)
	}
	tb := blocksOf(t, body)[4]
	if rows := tb["rows"].([][]string); tb["type"] != "table" || rows[1][1] != "10" || rows[0][0] != "Item" {
		t.Fatalf("%+v", tb)
	}
}

func TestDocOpsHeadingsFormatsAndText(t *testing.T) {
	body, res, err := ApplyDocOps(modelDoc, ops(t,
		map[string]any{"op": "appendParagraph", "text": "Summary", "heading": 2},
		map[string]any{"op": "setHeading", "at": 2, "level": 3},
		map[string]any{"op": "format", "at": 1, "from": 0, "to": 4, "mark": "italic", "on": true},
		map[string]any{"op": "format", "at": 1, "from": 5, "to": 8, "mark": "bold", "on": false},
		map[string]any{"op": "insertText", "at": 2, "offset": 6, "text": "😀 "},
		map[string]any{"op": "format", "at": 2, "from": 0, "to": 5, "mark": "link", "on": true, "href": "https://example.com/x"},
	))
	if err != nil {
		t.Fatal(err)
	}
	if res[0] != 4 {
		t.Fatalf("appendParagraph answers its index: %v", res)
	}
	bl := blocksOf(t, body)
	if bl[4]["type"] != "heading" || bl[4]["level"] != 2 || bl[4]["text"] != "Summary" {
		t.Fatalf("%+v", bl[4])
	}
	if bl[2]["type"] != "heading" || bl[2]["level"] != 3 {
		t.Fatalf("a paragraph made a heading: %+v", bl[2])
	}
	runs := bl[1]["runs"].([]docRun)
	if len(runs) != 2 || runs[0].Text != "Line" || runs[0].Marks[0] != "italic" || runs[1].Text != " one is fine." || len(runs[1].Marks) != 0 {
		t.Fatalf("italic on, bold off on part of a run, and the plain runs that now touch are one: %+v", runs)
	}
	if bl[2]["text"] != "Second😀  paragraph" {
		t.Fatalf("insertText counts UTF-16 units, so an emoji is two: %q", bl[2]["text"])
	}
	if r := bl[2]["runs"].([]docRun); r[0].Href != "https://example.com/x" || r[0].Text != "Secon" {
		t.Fatalf("%+v", r)
	}
	if _, _, err := ApplyDocOps(modelDoc, ops(t, map[string]any{"op": "format", "at": 1, "from": 0, "to": 3, "mark": "link", "on": true, "href": "javascript:alert(1)"})); err == nil {
		t.Fatal("a javascript link was accepted")
	}
	if _, _, err := ApplyDocOps(modelDoc, ops(t, map[string]any{"op": "setHeading", "at": 3, "level": 1})); err == nil {
		t.Fatal("a list made a heading")
	}
	if _, _, err := ApplyDocOps(modelDoc, ops(t, map[string]any{"op": "setText", "at": 99, "text": "x"})); err == nil {
		t.Fatal("a block that does not exist")
	}
}

func TestDocOpsTablesAndReplace(t *testing.T) {
	body, _, err := ApplyDocOps(modelDoc, ops(t,
		map[string]any{"op": "insertTable", "at": 1, "cells": [][]string{{"a", "b"}, {"c"}}},
		map[string]any{"op": "setCell", "at": 1, "row": 1, "col": 1, "text": "d"},
		map[string]any{"op": "appendRow", "at": 1, "cells": [][]string{{"e", "f"}}},
		map[string]any{"op": "removeRow", "at": 1, "row": 0},
	))
	if err != nil {
		t.Fatal(err)
	}
	rows := blocksOf(t, body)[1]["rows"].([][]string)
	if len(rows) != 2 || rows[0][0] != "c" || rows[0][1] != "d" || rows[1][1] != "f" {
		t.Fatalf("%v", rows)
	}
	body, res, err := ApplyDocOps(modelDoc, ops(t,
		map[string]any{"op": "replaceText", "pattern": `(\w+) paragraph`, "replacement": "$1 part"},
		map[string]any{"op": "replace", "find": "fine", "with": "$5 fine", "all": true},
	))
	if err != nil || res[0] != 1 || res[1] != 1 {
		t.Fatalf("%v %v", err, res)
	}
	bl := blocksOf(t, body)
	if bl[2]["text"] != "Second part" || bl[1]["text"] != "Line one is $5 fine." {
		t.Fatalf("%q %q", bl[2]["text"], bl[1]["text"])
	}
	if _, _, err := ApplyDocOps(modelDoc, ops(t, map[string]any{"op": "replaceText", "pattern": "("})); err == nil {
		t.Fatal("a pattern that is not valid")
	}
	cleared, _, _ := ApplyDocOps(modelDoc, ops(t, map[string]any{"op": "clear"}))
	if bl := blocksOf(t, cleared); len(bl) != 1 || bl[0]["text"] != "" {
		t.Fatalf("a cleared document keeps one empty block: %+v", bl)
	}
}

// The edit a run leaves is one replace over the blocks that changed, written against the positions of the document the script started from.
func TestDiffOpIsOneReplaceOverTheChangedBlocks(t *testing.T) {
	d, _ := parseDoc(modelDoc)
	w := func(i int) int { s, _ := d.Content[i].size(); return s }
	body, _, _ := ApplyDocOps(modelDoc, ops(t, map[string]any{"op": "setText", "at": 2, "text": "Changed"}))
	op, err := DiffOp(modelDoc, body)
	if err != nil || op == nil {
		t.Fatalf("%v %s", err, op)
	}
	var e struct {
		Steps []struct {
			StepType string `json:"stepType"`
			From, To int
			Slice    struct{ Content []json.RawMessage }
		} `json:"steps"`
		Doc json.RawMessage `json:"doc"`
	}
	if err := json.Unmarshal(op, &e); err != nil || len(e.Steps) != 1 {
		t.Fatalf("%v %s", err, op)
	}
	s := e.Steps[0]
	if s.StepType != "replace" || s.From != w(0)+w(1) || s.To != w(0)+w(1)+w(2) || len(s.Slice.Content) != 1 || !strings.Contains(string(s.Slice.Content[0]), "Changed") {
		t.Fatalf("%+v want from %d to %d", s, w(0)+w(1), w(0)+w(1)+w(2))
	}
	if same, _ := DiffOp(modelDoc, modelDoc); same != nil {
		t.Fatal("no change is no edit")
	}
	// a block removed from the end, and blocks added at the end
	short, _, _ := ApplyDocOps(modelDoc, ops(t, map[string]any{"op": "removeBlock", "at": 3}))
	op, _ = DiffOp(modelDoc, short)
	var r struct {
		Steps []struct {
			From, To int
			Slice    any
		}
	}
	_ = json.Unmarshal(op, &r)
	if len(r.Steps) != 1 || r.Steps[0].From != w(0)+w(1)+w(2) || r.Steps[0].To != w(0)+w(1)+w(2)+w(3) || r.Steps[0].Slice != nil {
		t.Fatalf("%+v", r)
	}
}

func TestSelectionAndCursorMapToBlocksAndOffsets(t *testing.T) {
	d, _ := parseDoc(modelDoc)
	w := func(i int) int { s, _ := d.Content[i].size(); return s }
	start1 := w(0) // the second block begins here; its text starts one unit later
	sel := func(from, to int) map[string]any {
		b, _ := json.Marshal(DocSelection{From: from, To: to})
		m, err := DocModel(modelDoc, string(b))
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	m := sel(start1+1+5, start1+1+8) // "one" in "Line one is fine."
	els := m["selection"].([]map[string]any)
	if len(els) != 1 || els[0]["block"] != 1 || els[0]["start"] != 5 || els[0]["end"] != 8 || els[0]["partial"] != true {
		t.Fatalf("%+v", els)
	}
	m = sel(start1+1, start1+w(1)+w(2)-1) // both paragraphs whole
	els = m["selection"].([]map[string]any)
	if len(els) != 2 || els[0]["partial"] != false || els[1]["block"] != 2 {
		t.Fatalf("%+v", els)
	}
	m = sel(start1+1+4, start1+1+4)
	if c := m["cursor"].(map[string]any); c["block"] != 1 || c["offset"] != 4 || m["selection"] != nil {
		t.Fatalf("%+v", m)
	}
	if m, _ := DocModel(modelDoc, ""); m["selection"] != nil || m["cursor"] != nil {
		t.Fatal("no selection reported")
	}
}
