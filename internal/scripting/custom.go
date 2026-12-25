package scripting

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
)

// reserved are the names a person's file never calls from a cell: the trigger functions.
var reserved = map[string]bool{"ONOPEN": true, "ONEDIT": true, "ONINSTALL": true, "ONCHANGE": true, "ONSELECTIONCHANGE": true}

// CustomFunctions are the names of the functions of the document's project a cell may call. A function whose name ends in an underscore is private, as in
// Apps Script.
func (s *Service) CustomFunctions(ctx context.Context, doc DocContext, kind string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	add := func(files []File) {
		for _, f := range Functions(files) {
			if u := strings.ToUpper(f); !reserved[u] && !seen[u] {
				seen[u] = true
				out = append(out, f)
			}
		}
	}
	p, err := s.Store.Project(ctx, doc.OrgID, doc.DocID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	if p != nil {
		add(p.Files)
	}
	// the functions of the add-ons the person installed work in their cells too
	list, err := s.Store.installedFor(ctx, doc.OrgID, doc.Principal, kind)
	if err != nil {
		return nil, err
	}
	for _, ad := range list {
		add(ad.files)
	}
	return out, nil
}

// ErrNoFunction is a call to a name the script does not define.
var ErrNoFunction = errors.New("scripting: no such function")

// RunCustom runs a function for a cell. It reads the sheet and nothing else: whoever opens a sheet sees its custom functions answer without being asked
// for anything, because a function in a cell can change nothing and can reach nothing the viewer cannot already read. args are JSON values, one per
// argument. The answer is rows of values: one value is a block of one, a list of lists is a block, and a flat list is a column.
func (s *Service) RunCustom(ctx context.Context, doc DocContext, userName, name string, args []string) ([][]any, error) {
	find := func(files []File) string {
		for _, f := range Functions(files) {
			if strings.EqualFold(f, name) && !reserved[strings.ToUpper(f)] {
				return f
			}
		}
		return ""
	}
	var files []File
	var owner, projectID, addonID, fn string
	p, err := s.Store.Project(ctx, doc.OrgID, doc.DocID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	if p != nil {
		if fn = find(p.Files); fn != "" {
			files, owner, projectID = p.Files, p.ID, p.ID
		}
	}
	if fn == "" {
		h0 := s.host(doc, "", "", nil)
		if err := h0.Open(ctx); err != nil {
			return nil, err
		}
		list, err := s.Store.installedFor(ctx, doc.OrgID, doc.Principal, h0.st.Kind)
		if err != nil {
			return nil, err
		}
		for _, ad := range list {
			if f := find(ad.files); f != "" && ad.scope[ScopeDocRead] {
				fn, files, owner, addonID = f, ad.files, addonOwner(ad.ID, doc.Principal), ad.ID
				break
			}
		}
	}
	if fn == "" {
		return nil, ErrNoFunction
	}
	vals := make([]any, len(args))
	for i, a := range args {
		if err := json.Unmarshal([]byte(a), &vals[i]); err != nil {
			return nil, ErrBad
		}
	}
	// a runtime for this call only when the person's turn comes: one sheet's hundreds of cells cannot hold every runtime the server has
	release, err := s.gate.acquire(ctx, doc.Principal)
	if err != nil {
		return nil, err
	}
	defer release()
	h := s.host(doc, userName, owner, nil)
	if err := h.Open(ctx); err != nil {
		return nil, err
	}
	res := Run(ctx, Request{Files: files, Function: fn, Args: vals, Granted: map[string]bool{ScopeDocRead: true}, Host: h, Limits: LimitsFunc})
	_ = s.Store.RecordRun(ctx, doc.OrgID, projectID, addonID, doc.DocID, doc.Principal, fn, SrcCustom, res)
	if res.Err != nil {
		return nil, errors.New(res.Err.Message)
	}
	return rowsOf(res.Value), nil
}

func rowsOf(raw json.RawMessage) [][]any {
	if len(raw) == 0 {
		return [][]any{{nil}}
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return [][]any{{nil}}
	}
	list, ok := v.([]any)
	if !ok {
		return [][]any{{scalar(v)}}
	}
	var rows [][]any
	for _, x := range list {
		if row, ok := x.([]any); ok {
			r := make([]any, len(row))
			for i, c := range row {
				r[i] = scalar(c)
			}
			rows = append(rows, r)
		} else {
			rows = append(rows, []any{scalar(x)})
		}
		if len(rows) >= 5000 {
			break
		}
	}
	if len(rows) == 0 {
		return [][]any{{nil}}
	}
	return rows
}

// scalar is what one cell holds: a number, boolean or text; anything else (an object) is its text.
func scalar(v any) any {
	switch x := v.(type) {
	case nil, float64, bool, string:
		return x
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// CustomDocs are the @customfunction entries of the document's script and of the add-ons the person installed, for the formula box.
func (s *Service) CustomDocs(ctx context.Context, doc DocContext, kind string) []CustomDoc {
	var files []File
	if p, err := s.Store.Project(ctx, doc.OrgID, doc.DocID); err == nil && p != nil {
		files = append(files, p.Files...)
	}
	if list, err := s.Store.installedFor(ctx, doc.OrgID, doc.Principal, kind); err == nil {
		for _, ad := range list {
			files = append(files, ad.files...)
		}
	}
	return CustomDocs(files)
}
