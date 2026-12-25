package scripting

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"

	"github.com/Embernet-ai/hearth/internal/collab"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/safefetch"
	"github.com/Embernet-ai/hearth/internal/sheets"
)

func init() {
	RegisterHost(ScopeDocRead, "doc.info", "sheet.info", "sheet.read", "doc.text", "doc.model")
	RegisterHost(ScopeFetch, "net.get", "net.post")
	RegisterHost(ScopeRecordsRead, "records.list")
	RegisterHost(ScopeRecordsWrite, "records.createTask")
	RegisterHost(ScopeDocWrite, "sheet.setValues", "sheet.format", "sheet.clear", "sheet.note", "sheet.insert", "sheet.delete", "sheet.freeze", "sheet.merge",
		"sheet.sort", "sheet.addTab", "sheet.deleteTab", "sheet.renameTab", "doc.append", "doc.replace", "doc.edit")
}

// Bounds of one run on a sheet.
const (
	maxReadCells  = 250000
	maxWriteCells = 100000
	chunkCells    = 2000
)

// DocContext says where a run happens: what the person has open.
type DocContext struct {
	OrgID     string
	DocID     string
	Principal string
	Actor     core.Subjects
	// ActiveTab is the name of the tab the person is looking at; Selection is the A1 range they have selected, if any.
	ActiveTab string
	Selection string
}

// DocHost is the Host for a run in a sheet or a document. Reads see the script's own earlier writes; the writes to a sheet are kept as the
// sheet's own edits and sent through the collaboration engine when the run ends, so people looking at the sheet see them live.
type DocHost struct {
	Eng   *collab.Engine
	Store *Store
	Ctx   DocContext
	// Project is the project the run belongs to; its small store is Storage.
	Project string
	// User is the name and id the script sees from Session.user().
	UserName string
	// Docs reads and makes Hearth records as the person; Fetch gets web addresses; Hosts are the web hosts the person allowed.
	Docs  *docs.Service
	Fetch *safefetch.Fetcher
	Hosts []string

	st *collab.State
	// a rich document is worked on as a copy: the script's changes are made to docBody and sent as one edit when the run ends, so a run that fails changes nothing
	docBody string
	grid    *sheets.Grid
	ops     []sheets.Op
	cells   int
	fetches int
	eval    map[string]*sheets.Eval
}

// Open reads the document the run is in. A person who cannot see it gets collab.ErrNotFound.
func (h *DocHost) Open(ctx context.Context) error {
	st, err := h.Eng.Open(ctx, h.Ctx.OrgID, h.Ctx.Actor, h.Ctx.DocID)
	if err != nil {
		return err
	}
	h.st = st
	h.docBody = st.Body
	if st.Kind == "sheet" {
		g, err := sheets.Parse(st.Body)
		if err != nil {
			return err
		}
		h.grid = g
	}
	return nil
}

func (h *DocHost) tab(name string) (*sheets.Grid, error) {
	if h.grid == nil {
		return nil, errors.New("this is not a sheet")
	}
	if name == "" {
		name = h.Ctx.ActiveTab
	}
	if name == "" {
		return h.grid, nil
	}
	t := h.grid.ByName(name)
	if t == nil {
		return nil, fmt.Errorf("there is no sheet named %q", name)
	}
	return t, nil
}

func (h *DocHost) evalFor(t *sheets.Grid) *sheets.Eval {
	if h.eval == nil {
		h.eval = map[string]*sheets.Eval{}
	}
	if e, ok := h.eval[t.ID]; ok {
		return e
	}
	e := sheets.NewTabEval(h.grid, t.ID)
	h.eval[t.ID] = e
	return e
}

// apply records an op and changes the local copy, so a later read in the same run sees it.
func (h *DocHost) apply(op sheets.Op) error {
	if err := h.grid.Apply(op); err != nil {
		return err
	}
	h.ops = append(h.ops, op)
	h.eval = nil
	return nil
}

func jsVal(v sheets.Val) any {
	switch v.K {
	case 0:
		return nil
	case 'n':
		if math.IsInf(v.N, 0) || math.IsNaN(v.N) {
			return "#NUM!"
		}
		return v.N
	case 'b':
		return v.N != 0
	case 'a':
		return "#VALUE!"
	}
	return v.S
}

// typed turns what a script passes for a cell into what a person would type.
func typed(v any) (string, error) {
	switch x := v.(type) {
	case nil:
		return "", nil
	case string:
		return x, nil
	case bool:
		if x {
			return "TRUE", nil
		}
		return "FALSE", nil
	case float64:
		if math.IsInf(x, 0) || math.IsNaN(x) {
			return "", errors.New("a number cell cannot hold Infinity or NaN")
		}
		return strconv.FormatFloat(x, 'f', -1, 64), nil
	}
	return "", fmt.Errorf("a cell holds text, a number, true or false, not %T", v)
}

type rect struct{ R1, C1, R2, C2 int }

func (r rect) cells() int { return (r.R2 - r.R1 + 1) * (r.C2 - r.C1 + 1) }

func readRect(a []json.RawMessage, from int) (rect, error) {
	if len(a) < from+4 {
		return rect{}, errors.New("a range needs a first row and column and a last row and column")
	}
	var v [4]int
	for i := 0; i < 4; i++ {
		if err := json.Unmarshal(a[from+i], &v[i]); err != nil {
			return rect{}, errors.New("a range is whole numbers")
		}
	}
	r := rect{v[0], v[1], v[2], v[3]}
	if r.R1 < 0 || r.C1 < 0 || r.R2 < r.R1 || r.C2 < r.C1 || r.R2 >= sheets.MaxRows || r.C2 >= sheets.MaxCols {
		return rect{}, errors.New("that range is outside the sheet")
	}
	return r, nil
}

func str(a []json.RawMessage, i int) string {
	if i >= len(a) {
		return ""
	}
	var s string
	_ = json.Unmarshal(a[i], &s)
	return s
}

// Call is the bridge the runtime hands calls to once the scope is checked.
func (h *DocHost) Call(ctx context.Context, name string, raw json.RawMessage) (any, error) {
	var a []json.RawMessage
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, errors.New("bad arguments")
		}
	}
	switch name {
	case "session.user":
		return map[string]string{"name": h.UserName, "id": h.Ctx.Principal}, nil
	case "store.get":
		return h.Store.StoreGet(ctx, h.Project, str(a, 0))
	case "store.set":
		if len(a) < 2 {
			return nil, errors.New("set needs a key and a value")
		}
		var v any
		_ = json.Unmarshal(a[1], &v)
		return nil, h.Store.StoreSet(ctx, h.Project, str(a, 0), v)
	case "store.delete":
		return nil, h.Store.StoreDelete(ctx, h.Project, str(a, 0))
	case "store.keys":
		ks, err := h.Store.StoreKeys(ctx, h.Project)
		if ks == nil {
			ks = []string{}
		}
		return ks, err
	case "doc.info":
		return map[string]any{"kind": h.st.Kind, "title": h.st.Title, "activeTab": h.Ctx.ActiveTab, "selection": h.Ctx.Selection, "id": h.Ctx.DocID}, nil
	case "doc.text":
		return h.docText(ctx)
	case "doc.model":
		return h.docModel()
	case "doc.edit":
		return h.docEdit(a)
	case "doc.append":
		return h.docAppend(ctx, str(a, 0))
	case "doc.replace":
		var all bool
		if len(a) > 2 {
			_ = json.Unmarshal(a[2], &all)
		}
		return h.docReplace(ctx, str(a, 0), str(a, 1), all)
	}
	switch name {
	case "net.get":
		return h.netGet(ctx, str(a, 0))
	case "net.post":
		return h.netPost(ctx, a)
	case "records.list":
		return h.recordsList(ctx, a)
	case "records.createTask":
		return h.createTask(ctx, a)
	}
	if !strings.HasPrefix(name, "sheet.") {
		return nil, errors.New("unknown call " + name)
	}
	return h.sheetCall(name, a)
}

func (h *DocHost) sheetCall(name string, a []json.RawMessage) (any, error) {
	if h.grid == nil {
		return nil, errors.New("this is not a sheet")
	}
	switch name {
	case "sheet.info":
		var out []map[string]any
		for _, t := range h.grid.All() {
			lr, lc := lastCell(t)
			out = append(out, map[string]any{"name": t.TabName(), "rows": t.Rows, "cols": t.Cols, "lastRow": lr, "lastCol": lc, "frozenRows": t.Fr, "frozenCols": t.Fc})
		}
		return map[string]any{"tabs": out, "active": h.activeName()}, nil
	case "sheet.addTab":
		n := str(a, 0)
		return nil, h.apply(sheets.Op{T: "addtab", Name: n, ID: newTabID(h.grid)})
	}
	t, err := h.tab(str(a, 0))
	if err != nil {
		return nil, err
	}
	switch name {
	case "sheet.read":
		r, err := readRect(a, 1)
		if err != nil {
			return nil, err
		}
		if r.cells() > maxReadCells {
			return nil, errors.New("that range is too large to read at once")
		}
		e := h.evalFor(t)
		vals, disp, forms := make([][]any, 0, r.R2-r.R1+1), make([][]string, 0, r.R2-r.R1+1), make([][]string, 0, r.R2-r.R1+1)
		for row := r.R1; row <= r.R2; row++ {
			vr, dr, fr := make([]any, 0, r.C2-r.C1+1), make([]string, 0, r.C2-r.C1+1), make([]string, 0, r.C2-r.C1+1)
			for col := r.C1; col <= r.C2; col++ {
				ad := sheets.Addr(row, col)
				v := e.Cell(ad)
				var f *sheets.Format
				form := ""
				if c := t.Cells[ad]; c != nil {
					f = c.F
					if strings.HasPrefix(c.V, "=") {
						form = c.V
					}
				}
				vr = append(vr, jsVal(v))
				dr = append(dr, sheets.Display(v, f))
				fr = append(fr, form)
			}
			vals, disp, forms = append(vals, vr), append(disp, dr), append(forms, fr)
		}
		return map[string]any{"values": vals, "display": disp, "formulas": forms}, nil
	case "sheet.setValues":
		if len(a) < 4 {
			return nil, errors.New("setValues needs a first row and column and the values")
		}
		var r0, c0 int
		var m [][]any
		if json.Unmarshal(a[1], &r0) != nil || json.Unmarshal(a[2], &c0) != nil || json.Unmarshal(a[3], &m) != nil || r0 < 0 || c0 < 0 {
			return nil, errors.New("setValues needs numbers and a grid of values")
		}
		var batch []sheets.SetCell
		flush := func() error {
			if len(batch) == 0 {
				return nil
			}
			err := h.apply(sheets.Op{T: "set", Tab: t.ID, Cells: batch})
			batch = nil
			return err
		}
		for i, row := range m {
			for j, v := range row {
				ad := sheets.Addr(r0+i, c0+j)
				if r0+i >= sheets.MaxRows || c0+j >= sheets.MaxCols {
					return nil, errors.New("that range is outside the sheet")
				}
				if h.cells++; h.cells > maxWriteCells {
					return nil, errors.New("the script wrote more than 100,000 cells in one run")
				}
				s, err := typed(v)
				if err != nil {
					return nil, err
				}
				batch = append(batch, sheets.SetCell{C: ad, V: &s})
				if len(batch) >= chunkCells {
					if err := flush(); err != nil {
						return nil, err
					}
				}
			}
		}
		return nil, flush()
	case "sheet.format":
		r, err := readRect(a, 1)
		if err != nil {
			return nil, err
		}
		if len(a) < 6 {
			return nil, errors.New("format needs a look")
		}
		patch := map[string]any{}
		if err := json.Unmarshal(a[5], &patch); err != nil {
			return nil, errors.New("format needs a look")
		}
		return nil, h.formatRect(t, r, patch)
	case "sheet.clear":
		r, err := readRect(a, 1)
		if err != nil {
			return nil, err
		}
		what := str(a, 5)
		if r.cells() > maxWriteCells {
			return nil, errors.New("that range is too large to clear at once")
		}
		var batch []sheets.SetCell
		for ad, c := range t.Cells {
			row, col, ok := sheets.ParseAddr(ad)
			if !ok || row < r.R1 || row > r.R2 || col < r.C1 || col > r.C2 || c == nil {
				continue
			}
			sc := sheets.SetCell{C: ad}
			if what == "all" || what == "content" {
				empty := ""
				sc.V = &empty
			}
			if what == "all" || what == "format" {
				sc.F = json.RawMessage("null")
			}
			batch = append(batch, sc)
		}
		return nil, h.applyBatches(t, batch)
	case "sheet.note":
		ad := str(a, 1)
		if _, _, ok := sheets.ParseAddr(ad); !ok {
			return nil, errors.New("that is not a cell")
		}
		return nil, h.apply(sheets.Op{T: "note", Tab: t.ID, ID: ad, Note: str(a, 2)})
	case "sheet.insert", "sheet.delete":
		var at, n int
		if len(a) < 4 || json.Unmarshal(a[2], &at) != nil || json.Unmarshal(a[3], &n) != nil || at < 0 || n < 1 || n > 10000 {
			return nil, errors.New("that needs a place and a count")
		}
		ax := str(a, 1)
		if ax != "r" && ax != "c" {
			return nil, errors.New("rows or columns")
		}
		t0 := "ins"
		if name == "sheet.delete" {
			t0 = "del"
		}
		return nil, h.apply(sheets.Op{T: t0, Tab: t.ID, Axis: ax, At: at, N: n})
	case "sheet.freeze":
		var rows, cols int
		if len(a) < 3 || json.Unmarshal(a[1], &rows) != nil || json.Unmarshal(a[2], &cols) != nil {
			return nil, errors.New("freeze needs rows and columns")
		}
		return nil, h.apply(sheets.Op{T: "freeze", Tab: t.ID, Rows: rows, Cols: cols})
	case "sheet.merge":
		r, err := readRect(a, 1)
		if err != nil {
			return nil, err
		}
		var un bool
		if len(a) > 5 {
			_ = json.Unmarshal(a[5], &un)
		}
		return nil, h.apply(sheets.Op{T: "merge", Tab: t.ID, Merge: &sheets.Merge{R1: r.R1, C1: r.C1, R2: r.R2, C2: r.C2}, Un: un})
	case "sheet.sort":
		r, err := readRect(a, 1)
		if err != nil {
			return nil, err
		}
		var keys []sheets.SortKey
		var header bool
		if len(a) < 6 || json.Unmarshal(a[5], &keys) != nil {
			return nil, errors.New("sort needs keys")
		}
		if len(a) > 6 {
			_ = json.Unmarshal(a[6], &header)
		}
		return nil, h.apply(sheets.Op{T: "sort", Tab: t.ID, Merge: &sheets.Merge{R1: r.R1, C1: r.C1, R2: r.R2, C2: r.C2}, Keys: keys, Header: header})
	case "sheet.deleteTab":
		return nil, h.apply(sheets.Op{T: "deltab", Tab: t.ID})
	case "sheet.renameTab":
		return nil, h.apply(sheets.Op{T: "rntab", Tab: t.ID, Name: str(a, 1)})
	}
	return nil, errors.New("unknown call " + name)
}

func (h *DocHost) activeName() string {
	if h.Ctx.ActiveTab != "" {
		return h.Ctx.ActiveTab
	}
	return h.grid.TabName()
}

func (h *DocHost) applyBatches(t *sheets.Grid, all []sheets.SetCell) error {
	for len(all) > 0 {
		n := min(chunkCells, len(all))
		if h.cells += n; h.cells > maxWriteCells {
			return errors.New("the script changed more than 100,000 cells in one run")
		}
		if err := h.apply(sheets.Op{T: "set", Tab: t.ID, Cells: all[:n]}); err != nil {
			return err
		}
		all = all[n:]
	}
	return nil
}

var formatKeys = map[string]bool{"b": true, "i": true, "u": true, "st": true, "bg": true, "fg": true, "al": true, "va": true, "wr": true, "sz": true, "ff": true, "fmt": true, "ind": true, "rot": true, "hr": true, "dir": true}

// formatRect merges a look into every cell of a block, keeping what each cell already has.
func (h *DocHost) formatRect(t *sheets.Grid, r rect, patch map[string]any) error {
	for k := range patch {
		if !formatKeys[k] {
			return fmt.Errorf("%q is not something a cell can be set to", k)
		}
	}
	if r.cells() > maxWriteCells {
		return errors.New("that range is too large to format at once")
	}
	var batch []sheets.SetCell
	for row := r.R1; row <= r.R2; row++ {
		for col := r.C1; col <= r.C2; col++ {
			ad := sheets.Addr(row, col)
			cur := map[string]any{}
			if c := t.Cells[ad]; c != nil && c.F != nil {
				b, _ := json.Marshal(c.F)
				_ = json.Unmarshal(b, &cur)
			}
			for k, v := range patch {
				if v == nil || v == "" || v == false || v == float64(0) {
					delete(cur, k)
				} else {
					cur[k] = v
				}
			}
			b, _ := json.Marshal(cur)
			if len(cur) == 0 {
				b = []byte("null")
			}
			batch = append(batch, sheets.SetCell{C: ad, F: json.RawMessage(b)})
		}
	}
	return h.applyBatches(t, batch)
}

func lastCell(t *sheets.Grid) (row, col int) {
	for ad, c := range t.Cells {
		if c == nil || c.V == "" {
			continue
		}
		r, cl, ok := sheets.ParseAddr(ad)
		if !ok {
			continue
		}
		row, col = max(row, r+1), max(col, cl+1)
	}
	return
}

func newTabID(g *sheets.Grid) string {
	for i := len(g.Tabs) + 1; ; i++ {
		id := "t" + strconv.Itoa(i)
		if g.Tab(id) == nil {
			return id
		}
	}
}

// Commit sends the edits of the run to the sheet. It returns how many edits were applied; an error says the rest were not.
func (h *DocHost) Commit(ctx context.Context) (applied int, err error) {
	if h.st != nil && h.grid == nil {
		return h.commitDoc(ctx)
	}
	if len(h.ops) == 0 || h.st == nil {
		return 0, nil
	}
	rev := h.st.Rev
	for _, op := range h.ops {
		b, err := json.Marshal(op)
		if err != nil {
			return applied, err
		}
		res, err := h.Eng.Submit(ctx, h.Ctx.OrgID, h.Ctx.Actor, h.Ctx.DocID, rev, b)
		if err != nil {
			return applied, err
		}
		rev = res.Rev
		applied++
	}
	return applied, nil
}

func (h *DocHost) richDoc() error {
	if h.grid != nil {
		return errors.New("a sheet has no text; read and set its cells")
	}
	if h.st.Format != "rich" {
		return errors.New("this document is not rich text, so a script cannot edit it by block")
	}
	return nil
}

func (h *DocHost) docText(ctx context.Context) (any, error) {
	if h.grid != nil {
		return nil, errors.New("a sheet has no text; read its cells")
	}
	if h.st.Format != "rich" {
		return h.docBody, nil
	}
	return collab.PlainText(h.docBody)
}

// docModel is the document as a script reads it: its blocks, and the person's selection or cursor when the page reported one.
func (h *DocHost) docModel() (any, error) {
	if err := h.richDoc(); err != nil {
		return nil, err
	}
	return collab.DocModel(h.docBody, h.Ctx.Selection)
}

// docEdit makes a script's changes to the working copy and answers each one.
func (h *DocHost) docEdit(a []json.RawMessage) (any, error) {
	if err := h.richDoc(); err != nil {
		return nil, err
	}
	if len(a) < 1 {
		return nil, errors.New("edit needs a list of changes")
	}
	var ops []json.RawMessage
	if err := json.Unmarshal(a[0], &ops); err != nil || len(ops) == 0 || len(ops) > 200 {
		return nil, errors.New("edit takes 1 to 200 changes")
	}
	body, res, err := collab.ApplyDocOps(h.docBody, ops)
	if err != nil {
		return nil, err
	}
	h.docBody = body
	return res, nil
}

func (h *DocHost) docOne(op map[string]any) (any, error) {
	b, _ := json.Marshal([]any{op})
	res, err := h.docEdit([]json.RawMessage{b})
	if err != nil {
		return nil, err
	}
	return res.([]any)[0], nil
}

func (h *DocHost) docAppend(ctx context.Context, text string) (any, error) {
	if len(text) > 1<<20 {
		return nil, errors.New("that is too much text for one append")
	}
	_, err := h.docOne(map[string]any{"op": "appendParagraphs", "text": text})
	return nil, err
}

func (h *DocHost) docReplace(ctx context.Context, find, with string, all bool) (any, error) {
	if find == "" {
		return nil, errors.New("replace needs text to find")
	}
	return h.docOne(map[string]any{"op": "replace", "find": find, "with": with, "all": all})
}

// commitDoc sends the run's changes to the document as one edit, against the revision the run started from. A person who typed meanwhile makes it stale, and the
// script is asked to run again rather than guessing how to merge.
func (h *DocHost) commitDoc(ctx context.Context) (int, error) {
	if h.docBody == h.st.Body {
		return 0, nil
	}
	op, err := collab.DiffOp(h.st.Body, h.docBody)
	if err != nil || op == nil {
		return 0, err
	}
	if _, err := h.Eng.Submit(ctx, h.Ctx.OrgID, h.Ctx.Actor, h.Ctx.DocID, h.st.Rev, op); err != nil {
		if errors.Is(err, collab.ErrBehind) {
			return 0, errors.New("the document changed while the script ran; run it again")
		}
		return 0, err
	}
	return 1, nil
}

// maxFetches bounds the web calls of one run, GET and POST together.
const maxFetches = 100

// webAddress checks a script's address: a web address, on a host the person listed, and no more than maxFetches in one run.
func (h *DocHost) webAddress(raw string) error {
	if h.Fetch == nil {
		return errors.New("fetching web addresses is not switched on here")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" {
		return errors.New("that is not a web address")
	}
	ok := false
	for _, host := range h.Hosts {
		if strings.EqualFold(strings.TrimSpace(host), u.Hostname()) {
			ok = true
		}
	}
	if !ok {
		return fmt.Errorf("you have not allowed this script to call %s; add the host under Extensions, Script permissions", u.Hostname())
	}
	if h.fetches++; h.fetches > maxFetches {
		return fmt.Errorf("the script made more than %d web calls in one run", maxFetches)
	}
	return nil
}

// fetchError turns what the fetcher refused into a sentence a script author can act on.
func fetchError(err error) error {
	switch {
	case errors.Is(err, safefetch.ErrStatus):
		return fmt.Errorf("the site answered %s", strings.TrimPrefix(err.Error(), safefetch.ErrStatus.Error()+": "))
	case errors.Is(err, safefetch.ErrBlocked):
		return errors.New("that address is not one a script can reach")
	case errors.Is(err, safefetch.ErrTooBig):
		return errors.New("that answer is too large")
	case errors.Is(err, safefetch.ErrType):
		return errors.New("that address answered with something that is not text or data")
	case errors.Is(err, safefetch.ErrBadRequest):
		return errors.New(strings.TrimPrefix(err.Error(), safefetch.ErrBadRequest.Error()+": "))
	}
	return errors.New("that address could not be fetched")
}

func fetchReply(res safefetch.Result) map[string]any {
	body := res.Body
	if len(body) > 1<<20 {
		body = body[:1<<20]
	}
	return map[string]any{"body": string(body), "type": res.Type}
}

// netGet fetches a web address the person allowed the host of, through the same guarded fetcher the sheet's IMPORT functions use (no private
// addresses, a size cap, a time cap).
func (h *DocHost) netGet(ctx context.Context, raw string) (any, error) {
	if err := h.webAddress(raw); err != nil {
		return nil, err
	}
	res, err := h.Fetch.Get(ctx, raw)
	if err != nil {
		return nil, fetchError(err)
	}
	return fetchReply(res), nil
}

// netPost sends a body to a web address the person allowed the host of, through the same guard: the arguments are the address, the body as text, its content
// type, and a few headers (an Authorization one, say). The call is never cached and a redirect is not followed.
func (h *DocHost) netPost(ctx context.Context, a []json.RawMessage) (any, error) {
	raw := str(a, 0)
	if err := h.webAddress(raw); err != nil {
		return nil, err
	}
	hdr := map[string]string{}
	if len(a) > 3 && string(a[3]) != "null" {
		var m map[string]any
		if err := json.Unmarshal(a[3], &m); err != nil {
			return nil, errors.New("headers are a set of names and text values")
		}
		for k, v := range m {
			s, ok := v.(string)
			if !ok {
				return nil, errors.New("headers are a set of names and text values")
			}
			hdr[k] = s
		}
	}
	res, err := h.Fetch.Post(ctx, raw, []byte(str(a, 1)), str(a, 2), hdr)
	if err != nil {
		return nil, fetchError(err)
	}
	return fetchReply(res), nil
}

// recordsList lists records the person can already see, newest first: tasks, or documents of one kind.
func (h *DocHost) recordsList(ctx context.Context, a []json.RawMessage) (any, error) {
	if h.Docs == nil {
		return nil, errors.New("records are not switched on here")
	}
	var f struct {
		Kind   string `json:"kind"`
		Status string `json:"status"`
		Limit  int    `json:"limit"`
	}
	if len(a) > 0 {
		_ = json.Unmarshal(a[0], &f)
	}
	if f.Kind == "" {
		f.Kind = docs.KindTask
	}
	if f.Limit <= 0 || f.Limit > 100 {
		f.Limit = 50
	}
	list, err := h.Docs.List(ctx, h.Ctx.OrgID, h.Ctx.Actor, docs.ListParams{Kind: f.Kind, Status: f.Status, Limit: f.Limit})
	if err != nil {
		return nil, errors.New("those records could not be read")
	}
	out := make([]map[string]any, 0, len(list))
	for _, d := range list {
		m := map[string]any{"id": d.ID, "kind": d.Kind, "title": d.Title, "updatedAt": d.UpdatedAt.UTC().Format("2006-01-02T15:04:05Z")}
		if d.Task != nil {
			m["status"] = d.Task.Status
		}
		out = append(out, m)
	}
	return out, nil
}

// createTask makes a task as the person.
func (h *DocHost) createTask(ctx context.Context, a []json.RawMessage) (any, error) {
	if h.Docs == nil {
		return nil, errors.New("records are not switched on here")
	}
	var t struct {
		Title string `json:"title"`
		Body  string `json:"body"`
	}
	if len(a) > 0 {
		_ = json.Unmarshal(a[0], &t)
	}
	t.Title = strings.TrimSpace(t.Title)
	if t.Title == "" || len(t.Title) > 300 || len(t.Body) > 20000 {
		return nil, errors.New("a task needs a title of up to 300 characters")
	}
	d, err := h.Docs.Create(ctx, h.Ctx.OrgID, h.Ctx.Actor, docs.CreateParams{Kind: docs.KindTask, Title: t.Title, Body: t.Body, Task: &docs.TaskFields{Status: docs.StatusTodo}})
	if err != nil {
		return nil, errors.New("the task could not be made")
	}
	return map[string]any{"id": d.ID, "title": d.Title}, nil
}
