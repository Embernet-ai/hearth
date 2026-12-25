package web

// IMPORTRANGE, IMPORTDATA, IMPORTHTML, IMPORTXML, IMPORTFEED and AI for Sheets (internal/sheets/feeds.go and imports.go).
// The page's formula engine asks; this answers, from the server, so a sheet never reaches out from the browser and never
// reaches into our network. Web addresses go through internal/safefetch, another sheet is read with the asker's own
// access, and AI is Hearth's own assistant, with no outside provider.

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Embernet-ai/hearth/internal/assistant"
	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/safefetch"
	"github.com/Embernet-ai/hearth/internal/scripting"
	"github.com/Embernet-ai/hearth/internal/sheets"
)

// pages is the fetcher the IMPORT functions use: text and data only, 5 MB at most, kept five minutes, never anything
// inside our network.
var pages = safefetch.New(safefetch.Options{MaxBytes: 5 << 20, Timeout: 12 * time.Second, CacheFor: 5 * time.Minute, CacheMax: 128})

var importFns = map[string]bool{"IMPORTRANGE": true, "IMPORTDATA": true, "IMPORTHTML": true, "IMPORTXML": true, "IMPORTFEED": true, "AI": true}

var docIDRE = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)

// aiLimits keeps one person's AI() calls to 120 an hour; the same prompt within ten minutes is answered from memory.
type aiLimits struct {
	mu    sync.Mutex
	count map[string][]time.Time
	seen  map[string]aiSeen
}
type aiSeen struct {
	at   time.Time
	text string
}

var aiGate = &aiLimits{count: map[string][]time.Time{}, seen: map[string]aiSeen{}}

func (l *aiLimits) allow(who string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	cut := time.Now().Add(-time.Hour)
	var keep []time.Time
	for _, t := range l.count[who] {
		if t.After(cut) {
			keep = append(keep, t)
		}
	}
	if len(keep) >= 120 {
		l.count[who] = keep
		return false
	}
	l.count[who] = append(keep, time.Now())
	return true
}

// sheetResolver answers requests for one person: another sheet is read as they may read it.
func (s *Server) sheetResolver(r *http.Request) *sheets.Resolver {
	id := auth.From(r.Context())
	res := &sheets.Resolver{
		Fetch: func(ctx context.Context, u string) ([]byte, error) {
			res, err := pages.Get(ctx, u)
			return res.Body, err
		},
		Range: func(ctx context.Context, ref, rng string) ([][]any, error) {
			docID := docIDRE.FindString(ref)
			if docID == "" {
				return nil, sheets.ErrBad
			}
			d, err := s.docs.Get(ctx, id.OrgID, id.Subjects, docID) // the asker's own grants decide
			if err != nil || d.Kind != docs.KindSheet {
				return nil, sheets.ErrBad
			}
			g, err := sheets.Parse(d.Body)
			if err != nil {
				return nil, err
			}
			return sheets.ReadRange(g, rng)
		},
		Ask: func(ctx context.Context, prompt string) (string, error) {
			if s.ai == nil || !s.ai.Enabled() {
				return "", sheets.ErrNoSource
			}
			key := id.PrincipalID + "\x1f" + prompt
			aiGate.mu.Lock()
			if c, ok := aiGate.seen[key]; ok && time.Since(c.at) < 10*time.Minute {
				aiGate.mu.Unlock()
				return c.text, nil
			}
			aiGate.mu.Unlock()
			if !aiGate.allow(id.PrincipalID) {
				return "", sheets.ErrNoSource
			}
			m, u, err := s.ai.Client().Chat(ctx, []assistant.Message{
				{Role: "system", Content: "You answer for one spreadsheet cell. Reply with the answer only, plain text, no markdown, no preamble, at most a few sentences."},
				{Role: "user", Content: prompt},
			}, nil)
			if s.aiAudit != nil {
				_ = s.aiAudit(ctx, id.OrgID, id.PrincipalID, "sheets.ai", map[string]any{"prompt_tokens": u.PromptTokens, "completion_tokens": u.CompletionTokens, "ok": err == nil})
			}
			if err != nil {
				return "", err
			}
			text := strings.TrimSpace(m.Content)
			if len(text) > 2000 {
				text = text[:2000]
			}
			aiGate.mu.Lock()
			if len(aiGate.seen) > 2000 {
				aiGate.seen = map[string]aiSeen{}
			}
			aiGate.seen[key] = aiSeen{time.Now(), text}
			aiGate.mu.Unlock()
			return text, nil
		},
	}
	if s.scripts != nil && r.PathValue("id") != "" && strings.HasPrefix(r.URL.Path, "/sheets/") {
		res.Custom = func(ctx context.Context, name string, args []string) ([][]any, error) {
			return s.scripts.RunCustom(ctx, scripting.DocContext{OrgID: id.OrgID, DocID: r.PathValue("id"), Principal: id.PrincipalID, Actor: id.Subjects}, id.DisplayName, name, args)
		}
	}
	return res
}

// postSheetImports answers a page's list of requests. Anyone who can open the sheet may ask.
func (s *Server) postSheetImports(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.openSheet(w, r); !ok {
		return
	}
	var in struct {
		Reqs []sheets.Request `json:"reqs"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&in); err != nil || len(in.Reqs) == 0 || len(in.Reqs) > 40 {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	res := s.sheetResolver(r)
	out := make([]sheets.Answer, len(in.Reqs))
	var wg sync.WaitGroup
	slots := make(chan struct{}, 6) // a script runtime each: a burst of custom functions is worked through, not all at once
	for i, q := range in.Reqs {
		custom := strings.HasPrefix(q.Fn, sheets.CustomPrefix) && len(q.Fn) > len(sheets.CustomPrefix)
		if !custom && (!importFns[q.Fn] || len(q.Args) == 0 || len(q.Args) > 4) || custom && len(q.Args) > 20 {
			out[i] = sheets.Answer{Key: q.Key, Err: sheets.ErrValue}
			continue
		}
		bad := false
		for _, a := range q.Args {
			if len(a) > 8000 {
				bad = true
			}
		}
		if bad {
			out[i] = sheets.Answer{Key: q.Key, Err: sheets.ErrValue}
			continue
		}
		q.Key = sheets.FeedKey(q.Fn, q.Args) // never the page's word for what the key is
		wg.Add(1)
		go func(i int, q sheets.Request) {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
			defer cancel()
			out[i] = res.Answer(ctx, q)
		}(i, q)
	}
	wg.Wait()
	s.writeJSON(w, http.StatusOK, map[string]any{"answers": out})
}

// resolveSheetFeeds fetches what the sheet's formulas ask for from outside it, imports and the assistant and the functions of the sheet's script, so a
// file or a block shows what the page shows.
func (s *Server) resolveSheetFeeds(r *http.Request, g *sheets.Grid) {
	res := s.sheetResolver(r)
	if s.scripts != nil {
		id := auth.From(r.Context())
		if names, err := s.scripts.CustomFunctions(r.Context(), scripting.DocContext{OrgID: id.OrgID, DocID: r.PathValue("id"), Principal: id.PrincipalID, Actor: id.Subjects}, "sheet"); err == nil {
			for _, n := range names {
				if usesFunction(g, n) {
					res.Customs = append(res.Customs, n)
				}
			}
		}
	}
	if sheets.UsesFeeds(g) || len(res.Customs) > 0 {
		sheets.ResolveFeeds(r.Context(), g, res)
	}
}

// usesFunction says whether any formula of the sheet calls the function.
func usesFunction(g *sheets.Grid, name string) bool {
	call := strings.ToUpper(name) + "("
	for _, t := range g.All() {
		for _, c := range t.Cells {
			if c != nil && strings.HasPrefix(c.V, "=") && strings.Contains(strings.ToUpper(c.V), call) {
				return true
			}
		}
	}
	return false
}
