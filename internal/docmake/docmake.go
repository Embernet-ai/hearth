// Package docmake makes a Sheet or a Slides deck from a prompt (K34, Docs "create a spreadsheet or a deck from a prompt"). One set of builders turns
// structured content (rows of cells, an outline of slides) into the Grid or Deck Hearth stores, and two functions ask whatever model the customer
// connected to write that content. The same builders sit behind the sheet_create and deck_create tools, so Hearth's own assistant, Claude, ChatGPT and
// Grok all make the same file the same way.
package docmake

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Embernet-ai/hearth/internal/sheets"
	"github.com/Embernet-ai/hearth/internal/slides"
)

// Complete is one question to the model: a system line, the person's text, the answer.
type Complete func(ctx context.Context, purpose, system, user string) (string, error)

// AskError is a request the person must change before the model is asked.
type AskError string

func (e AskError) Error() string { return string(e) }

const (
	MaxRows   = 500
	MaxCols   = 40
	MaxSlides = 40
	maxCell   = 2000
	maxPrompt = 4000
)

// Sheet is a table to file: a name and rows of cell text, the first row the headings. A cell that starts with = is a formula.
type Sheet struct {
	Title string     `json:"title"`
	Rows  [][]string `json:"rows"`
}

// Slide is one slide of an outline.
type Slide struct {
	Title   string   `json:"title"`
	Bullets []string `json:"bullets"`
	Notes   string   `json:"notes"`
}

// Outline is a deck to file: a name, a subtitle for the opening slide, and the slides after it.
type Outline struct {
	Title    string  `json:"title"`
	Subtitle string  `json:"subtitle"`
	Slides   []Slide `json:"slides"`
}

// BuildSheet turns rows into a sheet with the headings in bold and frozen.
func BuildSheet(s Sheet) (*sheets.Grid, error) {
	if len(s.Rows) == 0 {
		return nil, AskError("a sheet needs at least one row")
	}
	if len(s.Rows) > MaxRows {
		return nil, AskError(fmt.Sprintf("a sheet made this way holds up to %d rows", MaxRows))
	}
	g := sheets.New()
	cols := 0
	for r, row := range s.Rows {
		if len(row) > MaxCols {
			return nil, AskError(fmt.Sprintf("a sheet made this way holds up to %d columns", MaxCols))
		}
		if len(row) > cols {
			cols = len(row)
		}
		for c, v := range row {
			v = strings.TrimSpace(v)
			if len(v) > maxCell {
				v = v[:maxCell]
			}
			if v == "" {
				continue
			}
			cell := &sheets.Cell{V: v}
			if r == 0 {
				cell.F = &sheets.Format{B: true}
			}
			g.Cells[sheets.Addr(r, c)] = cell
		}
	}
	if len(s.Rows) > g.Rows {
		g.Rows = len(s.Rows) + 20
	}
	if cols > g.Cols {
		g.Cols = cols
	}
	g.Fr = 1
	return g, nil
}

// BuildDeck turns an outline into a deck: a title slide, then one slide per entry with its heading, its bullets and its speaker notes.
func BuildDeck(o Outline) (*slides.Deck, error) {
	if len(o.Slides) == 0 {
		return nil, AskError("a deck needs at least one slide after the title")
	}
	if len(o.Slides) > MaxSlides {
		return nil, AskError(fmt.Sprintf("a deck made this way holds up to %d slides", MaxSlides))
	}
	title := strings.TrimSpace(o.Title)
	if title == "" {
		title = "Untitled presentation"
	}
	d := slides.New(title)
	if sub := strings.TrimSpace(o.Subtitle); sub != "" {
		d.Slides[0].Els[1].Text = sub
	} else {
		d.Slides[0].Els = d.Slides[0].Els[:1]
	}
	for i, s := range o.Slides {
		n := i + 2
		sl := slides.Slide{ID: fmt.Sprintf("s%d", n), Notes: strings.TrimSpace(s.Notes)}
		sl.Els = append(sl.Els, slides.El{ID: fmt.Sprintf("s%dt", n), T: "text", X: 80, Y: 50, W: 1120, H: 100, Text: strings.TrimSpace(s.Title), Size: 44, B: true})
		var b []string
		for _, x := range s.Bullets {
			if x = strings.TrimSpace(x); x != "" {
				b = append(b, "\u2022 "+x)
			}
		}
		if len(b) > 0 {
			sl.Els = append(sl.Els, slides.El{ID: fmt.Sprintf("s%db", n), T: "text", X: 100, Y: 180, W: 1080, H: 480, Text: strings.Join(b, "\n"), Size: 28})
		}
		d.Slides = append(d.Slides, sl)
	}
	return d, nil
}

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// jsonOf cuts the first JSON object out of a model's answer, which may wrap it in a fence or a sentence.
func jsonOf(ans string) string {
	i, j := strings.Index(ans, "{"), strings.LastIndex(ans, "}")
	if i < 0 || j <= i {
		return ""
	}
	return ans[i : j+1]
}

const sheetSystem = "You make a spreadsheet for a company's staff. Reply with one JSON object and nothing else: {\"title\": string, \"rows\": [[string, ...], ...]}. " +
	"The first row holds the column headings. Every other row is data. Write a cell that adds, averages or counts as a formula starting with = (for example =SUM(B2:B6)). " +
	"Use plain numbers without currency symbols in number columns, and put the unit in the heading. Never invent facts the person did not give you: when they ask for a template, leave the data cells empty or use a clear placeholder. " +
	"Write in the language of the request."

const deckSystem = "You make a slide presentation for a company's staff. Reply with one JSON object and nothing else: {\"title\": string, \"subtitle\": string, \"slides\": [{\"title\": string, \"bullets\": [string, ...], \"notes\": string}, ...]}. " +
	"The title and subtitle are for the opening slide. Each slide has a heading of up to 8 words and 2 to 5 bullets of up to 14 words, and notes the speaker can read aloud. " +
	"Never invent facts or figures the person did not give you. Write in the language of the request."

// MakeSheet asks the model for a table and builds it.
func MakeSheet(ctx context.Context, c Complete, prompt string) (string, *sheets.Grid, error) {
	prompt = strings.TrimSpace(clip(prompt, maxPrompt))
	if prompt == "" {
		return "", nil, AskError("say what the sheet is for")
	}
	ans, err := c(ctx, "sheet from a prompt", sheetSystem, prompt)
	if err != nil {
		return "", nil, err
	}
	var s Sheet
	if err := json.Unmarshal([]byte(jsonOf(ans)), &s); err != nil {
		return "", nil, errors.New("the model's answer was not a table; try again")
	}
	g, err := BuildSheet(s)
	if err != nil {
		return "", nil, err
	}
	t := strings.TrimSpace(s.Title)
	if t == "" {
		t = "Untitled sheet"
	}
	return t, g, nil
}

// MakeDeck asks the model for an outline and builds it.
func MakeDeck(ctx context.Context, c Complete, prompt string) (string, *slides.Deck, error) {
	prompt = strings.TrimSpace(clip(prompt, maxPrompt))
	if prompt == "" {
		return "", nil, AskError("say what the presentation is about")
	}
	ans, err := c(ctx, "deck from a prompt", deckSystem, prompt)
	if err != nil {
		return "", nil, err
	}
	var o Outline
	if err := json.Unmarshal([]byte(jsonOf(ans)), &o); err != nil {
		return "", nil, errors.New("the model's answer was not an outline; try again")
	}
	d, err := BuildDeck(o)
	if err != nil {
		return "", nil, err
	}
	t := strings.TrimSpace(o.Title)
	if t == "" {
		t = "Untitled presentation"
	}
	return t, d, nil
}
