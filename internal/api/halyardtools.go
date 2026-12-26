package api

// The tools that put a file on the screen of the person's own Halyard. An assistant that runs in the cloud cannot reach the
// program on a laptop, so it asks Hearth, and Hearth tells the Halyard that person is signed in with, over the live stream Halyard
// already holds open to Hearth for chat. The event is addressed to the person alone (their own stream), so only their own Halyard
// hears it, and what opens is Hearth's own document, sheet or presentation: the same file, the same rights, the same editor.

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/Embernet-ai/hearth/internal/agents"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/sheets"
	"github.com/Embernet-ai/hearth/internal/slides"
)

// openEvent is the live event Halyard listens for.
const openEvent = "open"

// WithHalyardOpen gives the tools a way to speak to one person's live stream: publish(person, event name, data).
func (s *Service) WithHalyardOpen(publish func(person, name, data string)) *Service {
	s.openPub = publish
	return s
}

var halyardKinds = map[string]string{docs.KindDoc: "document", docs.KindSheet: "sheet", docs.KindDeck: "presentation", docs.KindPDF: "PDF"}

// halyardTools are offered when a deployment has live streams to speak to.
func (s *Service) halyardTools() []appTool {
	if s.openPub == nil {
		return nil
	}
	return halyardOpenTools
}

var halyardOpenTools = []appTool{
	{name: "new_in_halyard", write: true,
		desc: "Make a new blank document, sheet or presentation in Hearth and open it in the Halyard app the person is signed in to, on their own computer. Use it when the person says \"open a new document\", \"start a spreadsheet\" or \"open a blank deck\". Halyard opens it if it is running; the file is in Hearth Files either way, and the person saves it to a folder from Halyard's File menu or you file it with space_id.",
		props: map[string]any{
			"kind":     p("string", "doc, sheet or deck."),
			"title":    p("string", "Optional. The file's name. Defaults to Untitled document, Untitled sheet or Untitled presentation."),
			"space_id": p("string", "Optional. A department or folder id (from list or search) to file it under."),
		},
		required: []string{"kind"},
		run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
			if !c.Person {
				return "", userError("open in Halyard is for a signed-in person, not an agent token")
			}
			kind := strings.ToLower(argStr(a, "kind"))
			if kind == "document" {
				kind = docs.KindDoc
			}
			title := strings.TrimSpace(argStr(a, "title"))
			cp := docs.CreateParams{Kind: kind, Title: title, BodyFormat: docs.FormatPlain}
			switch kind {
			case docs.KindDoc:
				if title == "" {
					cp.Title = "Untitled document"
				}
				cp.BodyFormat = ""
			case docs.KindSheet:
				if title == "" {
					cp.Title = "Untitled sheet"
				}
				cp.Body = sheets.New().String()
			case docs.KindDeck:
				if title == "" {
					cp.Title = "Untitled presentation"
				}
				cp.Body = slides.New(cp.Title).String()
			default:
				return "", userError("kind is doc, sheet or deck")
			}
			if sp := argStr(a, "space_id"); sp != "" {
				cp.SpaceID = &sp
			}
			d, err := s.docs.Create(ctx, c.OrgID, c.Subjects, cp)
			if err != nil {
				return "", err
			}
			s.sendOpen(c, d)
			return "Made " + halyardKinds[kind] + " \"" + d.Title + "\" (" + d.ID + ") and sent it to the person's Halyard. It is in Hearth Files if Halyard is not running.", nil
		}},
	{name: "open_in_halyard",
		desc: "Open an existing Hearth document, sheet, presentation or PDF in the Halyard app the person is signed in to, on their own computer. Use the id from search or list. Halyard opens it if it is running; otherwise it stays in Hearth Files.",
		props: map[string]any{
			"id": p("string", "The file id, as returned by search or list."),
		},
		required: []string{"id"},
		run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
			if !c.Person {
				return "", userError("open in Halyard is for a signed-in person, not an agent token")
			}
			d, err := s.docs.Get(ctx, c.OrgID, c.Subjects, argStr(a, "id"))
			if err != nil {
				return "", docs.ErrNotFound
			}
			if _, ok := halyardKinds[d.Kind]; !ok {
				return "", userError("Halyard opens documents, sheets, presentations and PDFs; this is a " + d.Kind)
			}
			s.sendOpen(c, d)
			return "Sent \"" + d.Title + "\" (" + d.ID + ") to the person's Halyard.", nil
		}},
}

func (s *Service) sendOpen(c *agents.Caller, d *docs.Document) {
	b, _ := json.Marshal(map[string]string{"id": d.ID, "kind": d.Kind, "title": d.Title})
	s.openPub(c.AgentID, openEvent, string(b))
}
