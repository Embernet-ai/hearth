package api

// Make a Sheet or a Slides deck as a tool (K34). The assistant, whichever one the person uses, writes the content and these tools file it as the
// caller: Hearth's own assistant, Claude, ChatGPT and Grok all go through the same two tools and get the same file. The builders are in internal/docmake.

import (
	"context"
	"fmt"

	"github.com/Embernet-ai/hearth/internal/agents"
	"github.com/Embernet-ai/hearth/internal/docmake"
	"github.com/Embernet-ai/hearth/internal/docs"
)

func asStrings(v any) []string {
	var out []string
	if l, ok := v.([]any); ok {
		for _, x := range l {
			out = append(out, fmt.Sprint(x))
		}
	}
	return out
}

var docMakeTools = []appTool{
	{name: "sheet_create", write: true,
		desc: "Make a new Sheet from a table you write. rows is a list of rows, each a list of cell text, the first row the column headings. A cell that starts with = is a formula (=SUM(B2:B6)). Up to 500 rows and 40 columns. The sheet is filed for the person and opens at /sheets/<id>.",
		props: map[string]any{"title": p("string", "The sheet's name."),
			"rows":  map[string]any{"type": "array", "items": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}, "description": "Rows of cell text, headings first."},
			"space": p("string", "Optional. A folder id to file it in.")},
		required: []string{"title", "rows"},
		run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
			if !covers(c, docs.KindSheet) {
				return "", userError("this tool does not cover sheets")
			}
			var rows [][]string
			if l, ok := a["rows"].([]any); ok {
				for _, r := range l {
					rows = append(rows, asStrings(r))
				}
			}
			g, err := docmake.BuildSheet(docmake.Sheet{Title: argStr(a, "title"), Rows: rows})
			if err != nil {
				return "", userError("sheet_create: " + err.Error())
			}
			cp := docs.CreateParams{Kind: docs.KindSheet, Title: argStr(a, "title"), Body: g.String(), BodyFormat: docs.FormatPlain}
			if sp := argStr(a, "space"); sp != "" {
				cp.SpaceID = &sp
			}
			create := s.docs.CreateAsAgent
			if c.Person {
				create = s.docs.Create
			}
			d, err := create(ctx, c.OrgID, c.Subjects, cp)
			if err != nil {
				return "", userError("sheet_create: could not make it: " + err.Error())
			}
			return fmt.Sprintf("Made sheet %q with %d rows, id %s, at /sheets/%s.", d.Title, len(rows), d.ID, d.ID), nil
		}},
	{name: "deck_create", write: true,
		desc: "Make a new Slides presentation from an outline you write: an opening slide (title and subtitle) and then one entry per slide with its heading, 2 to 5 short bullets and speaker notes. Up to 40 slides. The deck is filed for the person and opens at /slides/<id>.",
		props: map[string]any{"title": p("string", "The presentation's name and opening heading."), "subtitle": p("string", "Optional. The line under the opening heading."),
			"slides": map[string]any{"type": "array", "description": "The slides after the opening one.", "items": map[string]any{"type": "object", "properties": map[string]any{
				"title": p("string", "The slide heading."), "bullets": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}, "notes": p("string", "Optional speaker notes.")}}},
			"space": p("string", "Optional. A folder id to file it in.")},
		required: []string{"title", "slides"},
		run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
			if !covers(c, docs.KindDeck) {
				return "", userError("this tool does not cover presentations")
			}
			o := docmake.Outline{Title: argStr(a, "title"), Subtitle: argStr(a, "subtitle")}
			if l, ok := a["slides"].([]any); ok {
				for _, x := range l {
					m, _ := x.(map[string]any)
					o.Slides = append(o.Slides, docmake.Slide{Title: argStr(m, "title"), Bullets: asStrings(m["bullets"]), Notes: argStr(m, "notes")})
				}
			}
			d0, err := docmake.BuildDeck(o)
			if err != nil {
				return "", userError("deck_create: " + err.Error())
			}
			cp := docs.CreateParams{Kind: docs.KindDeck, Title: o.Title, Body: d0.String(), BodyFormat: docs.FormatPlain}
			if sp := argStr(a, "space"); sp != "" {
				cp.SpaceID = &sp
			}
			create := s.docs.CreateAsAgent
			if c.Person {
				create = s.docs.Create
			}
			d, err := create(ctx, c.OrgID, c.Subjects, cp)
			if err != nil {
				return "", userError("deck_create: could not make it: " + err.Error())
			}
			return fmt.Sprintf("Made presentation %q with %d slides, id %s, at /slides/%s.", d.Title, len(d0.Slides), d.ID, d.ID), nil
		}},
}
