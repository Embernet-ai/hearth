// Package docassist is what the Documents editor asks the assistant to do: translate a whole document into another language, and
// write, refine, summarize and reply on the person's behalf. It builds the prompts and reads the answers back; the model call is a
// function handed in, so the words go wherever the customer pointed their assistant and nowhere else.
package docassist

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Embernet-ai/hearth/internal/docexport"
)

// Complete is one question to the model: a system line, the person's text, the answer.
type Complete func(ctx context.Context, purpose, system, user string) (string, error)

// Language is a language a document can be translated into.
type Language struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// Languages is the list the Translate dialog offers: the languages Docs offers that a model can write.
var Languages = []Language{
	{"af", "Afrikaans"}, {"sq", "Albanian"}, {"ar", "Arabic"}, {"hy", "Armenian"}, {"az", "Azerbaijani"}, {"eu", "Basque"},
	{"be", "Belarusian"}, {"bn", "Bengali"}, {"bs", "Bosnian"}, {"bg", "Bulgarian"}, {"ca", "Catalan"}, {"zh-CN", "Chinese (Simplified)"},
	{"zh-TW", "Chinese (Traditional)"}, {"hr", "Croatian"}, {"cs", "Czech"}, {"da", "Danish"}, {"nl", "Dutch"}, {"en", "English"},
	{"et", "Estonian"}, {"fil", "Filipino"}, {"fi", "Finnish"}, {"fr", "French"}, {"gl", "Galician"}, {"ka", "Georgian"},
	{"de", "German"}, {"el", "Greek"}, {"gu", "Gujarati"}, {"he", "Hebrew"}, {"hi", "Hindi"}, {"hu", "Hungarian"},
	{"is", "Icelandic"}, {"id", "Indonesian"}, {"ga", "Irish"}, {"it", "Italian"}, {"ja", "Japanese"}, {"kn", "Kannada"},
	{"kk", "Kazakh"}, {"ko", "Korean"}, {"lv", "Latvian"}, {"lt", "Lithuanian"}, {"mk", "Macedonian"}, {"ms", "Malay"},
	{"ml", "Malayalam"}, {"mr", "Marathi"}, {"mn", "Mongolian"}, {"ne", "Nepali"}, {"no", "Norwegian"}, {"fa", "Persian"},
	{"pl", "Polish"}, {"pt", "Portuguese"}, {"pa", "Punjabi"}, {"ro", "Romanian"}, {"ru", "Russian"}, {"sr", "Serbian"},
	{"sk", "Slovak"}, {"sl", "Slovenian"}, {"es", "Spanish"}, {"sw", "Swahili"}, {"sv", "Swedish"}, {"ta", "Tamil"},
	{"te", "Telugu"}, {"th", "Thai"}, {"tr", "Turkish"}, {"uk", "Ukrainian"}, {"ur", "Urdu"}, {"uz", "Uzbek"},
	{"vi", "Vietnamese"}, {"cy", "Welsh"}, {"zu", "Zulu"},
}

// LanguageName finds a language by its code.
func LanguageName(code string) (string, bool) {
	for _, l := range Languages {
		if strings.EqualFold(l.Code, code) {
			return l.Name, true
		}
	}
	return "", false
}

// batch limits: a model answers a list faster and more faithfully in small groups.
const (
	batchItems = 40
	batchChars = 5000
)

type run struct {
	n      *docexport.Node
	text   string
	lead   string
	trail  string
	footer bool
	title  bool
}

// collect walks the document for the words a person reads: text, and the text of a footnote. A code block is left as it is.
func collect(n *docexport.Node, inCode bool, out *[]*run) {
	if n == nil {
		return
	}
	code := inCode || n.Type == "codeBlock" || n.Type == "code_block"
	if n.Type == "text" && !code {
		t := strings.TrimSpace(n.Text)
		if t != "" {
			i := strings.Index(n.Text, t)
			*out = append(*out, &run{n: n, text: t, lead: n.Text[:i], trail: n.Text[i+len(t):]})
		}
	}
	if n.Type == "footnote" {
		if s, _ := n.Attrs["text"].(string); strings.TrimSpace(s) != "" {
			*out = append(*out, &run{n: n, text: strings.TrimSpace(s), footer: true})
		}
	}
	for _, c := range n.Content {
		collect(c, code, out)
	}
}

func translateSystem(lang string) string {
	return "You translate text into " + lang + ". The user sends a JSON array of strings. Reply with a JSON array of the same length, in the same order, " +
		"each string translated into " + lang + ". Keep numbers, URLs, email addresses, product names, code and {placeholders} exactly as they are. " +
		"Keep each string's capitalization style and punctuation. Reply with the JSON array only, no commentary."
}

// parseList reads the model's JSON array, which may sit inside a code fence or after a sentence.
func parseList(s string, n int) ([]string, error) {
	i, j := strings.Index(s, "["), strings.LastIndex(s, "]")
	if i < 0 || j < i {
		return nil, errors.New("the model did not answer with a list")
	}
	var out []string
	if err := json.Unmarshal([]byte(s[i:j+1]), &out); err != nil {
		return nil, fmt.Errorf("the model's list could not be read: %w", err)
	}
	if len(out) != n {
		return nil, fmt.Errorf("the model returned %d strings for %d", len(out), n)
	}
	return out, nil
}

func translateStrings(ctx context.Context, c Complete, lang string, in []string) ([]string, error) {
	b, _ := json.Marshal(in)
	ans, err := c(ctx, "translate", translateSystem(lang), string(b))
	if err == nil {
		if out, perr := parseList(ans, len(in)); perr == nil {
			return out, nil
		}
	} else {
		return nil, err
	}
	if len(in) == 1 {
		// one string the model would not return as a list: take its answer as the translation
		one, err := c(ctx, "translate", "You translate text into "+lang+". Reply with the translation only.", in[0])
		if err != nil {
			return nil, err
		}
		return []string{strings.TrimSpace(one)}, nil
	}
	// a list that came back short or ragged: ask again for each half, so one bad answer never costs the whole document
	mid := len(in) / 2
	a, err := translateStrings(ctx, c, lang, in[:mid])
	if err != nil {
		return nil, err
	}
	z, err := translateStrings(ctx, c, lang, in[mid:])
	if err != nil {
		return nil, err
	}
	return append(a, z...), nil
}

// Translate rewrites every run of text in the document into the language, keeping the structure and each run's styling, and
// returns the translated title with it. The document is changed in place.
func Translate(ctx context.Context, c Complete, doc *docexport.Node, title, lang string) (string, error) {
	var runs []*run
	collect(doc, false, &runs)
	newTitle := title
	if strings.TrimSpace(title) != "" {
		runs = append(runs, &run{text: strings.TrimSpace(title), title: true})
	}
	for start := 0; start < len(runs); {
		end, chars := start, 0
		for end < len(runs) && end-start < batchItems && (end == start || chars+len(runs[end].text) <= batchChars) {
			chars += len(runs[end].text)
			end++
		}
		in := make([]string, 0, end-start)
		for _, r := range runs[start:end] {
			in = append(in, r.text)
		}
		out, err := translateStrings(ctx, c, lang, in)
		if err != nil {
			return "", err
		}
		for i, r := range runs[start:end] {
			t := strings.TrimSpace(out[i])
			if t == "" {
				t = r.text
			}
			if r.title {
				newTitle = t
				continue
			}
			if r.footer {
				r.n.Attrs["text"] = t
			} else {
				r.n.Text = r.lead + t + r.trail
			}
		}
		start = end
	}
	return newTitle, nil
}
