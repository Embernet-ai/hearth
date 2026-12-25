package sheets

import (
	"math"
	"sort"
	"strconv"
	"strings"
)

// Pivot tables. A pivot is a definition kept on a tab (Grid.Pivots) and drawn by the formula PIVOTTABLE("id") in its
// anchor cell, which fills the cells below and beside it the way any array formula does, so the table follows its data,
// reads on the page and on the server alike, and GETPIVOTDATA can ask it questions.

// PField is a row or column grouping: a column of the source, counted from its first column, and how its items sort.
type PField struct {
	Col  int  `json:"c"`
	Desc bool `json:"desc,omitempty"`
	NoTo bool `json:"nt,omitempty"` // no total for this field's groups
}

// PVal is a summary: a column of the source and what to do with it (SUM, COUNT, COUNTA, COUNTUNIQUE, AVERAGE, MAX,
// MIN, MEDIAN, PRODUCT, STDEV, STDEVP, VAR, VARP), and how to show it (default, or as a share of its row, column or
// the grand total).
type PVal struct {
	Col  int    `json:"c"`
	Fn   string `json:"fn,omitempty"`
	Show string `json:"show,omitempty"` // "", row, col, all
	Name string `json:"name,omitempty"`
}

// PFilter turns away source rows whose item in a column is listed.
type PFilter struct {
	Col  int      `json:"c"`
	Hide []string `json:"hide,omitempty"`
}

// Pivot is the definition of one pivot table.
type Pivot struct {
	ID      string    `json:"id"`
	Src     string    `json:"src"` // the data, a range like Data!A1:D99 whose first row names the columns
	Rows    []PField  `json:"rows,omitempty"`
	Cols    []PField  `json:"cols,omitempty"`
	Vals    []PVal    `json:"vals,omitempty"`
	Filters []PFilter `json:"filters,omitempty"`
	NoRowTo bool      `json:"norowto,omitempty"` // no grand total column
	NoColTo bool      `json:"nocolto,omitempty"` // no grand total row
	NoSub   bool      `json:"nosub,omitempty"`   // no subtotal rows for nested row groups
	ValRows bool      `json:"valrows,omitempty"` // with several values, lay them down the rows instead of across
}

const MaxPivots = 50

var pivotFns = map[string]bool{"SUM": true, "COUNT": true, "COUNTA": true, "COUNTUNIQUE": true, "AVERAGE": true, "MAX": true, "MIN": true, "MEDIAN": true, "PRODUCT": true, "STDEV": true, "STDEVP": true, "VAR": true, "VARP": true}

func (p *Pivot) fn(i int) string {
	if f := strings.ToUpper(p.Vals[i].Fn); pivotFns[f] {
		return f
	}
	return "SUM"
}

func (p *Pivot) valid() bool {
	if p == nil || p.ID == "" || len(p.ID) > 40 || len(p.Src) == 0 || len(p.Src) > 200 || len(p.Rows) > 8 || len(p.Cols) > 8 || len(p.Vals) > 20 || len(p.Filters) > 50 {
		return false
	}
	for _, v := range p.Vals {
		if v.Fn != "" && !pivotFns[strings.ToUpper(v.Fn)] {
			return false
		}
		if v.Show != "" && v.Show != "row" && v.Show != "col" && v.Show != "all" {
			return false
		}
	}
	return true
}

// setPivot sets, replaces or (with none) removes the pivot with an ID.
func (g *Grid) setPivot(op Op) error {
	id := op.ID
	if op.Pivot != nil {
		id = op.Pivot.ID
		if op.ID != "" {
			id = op.ID
		}
	}
	if id == "" || len(id) > 40 || (op.Pivot != nil && !op.Pivot.valid()) {
		return ErrBad
	}
	var out []Pivot
	replaced := false
	for _, p := range g.Pivots {
		if p.ID != id {
			out = append(out, p)
			continue
		}
		replaced = true
		if op.Pivot != nil {
			np := *op.Pivot
			np.ID = id
			out = append(out, np)
		}
	}
	if !replaced && op.Pivot != nil {
		if len(out) >= MaxPivots {
			return ErrBad
		}
		np := *op.Pivot
		np.ID = id
		out = append(out, np)
	}
	g.Pivots = out
	return nil
}

// movePivots keeps a pivot's data range pointing at its data when rows or columns move; here selfIsTarget says the move
// was on this tab, and target names the tab that moved.
func (g *Grid) movePivots(row, del bool, at, n int, selfIsTarget bool, target string) {
	for i := range g.Pivots {
		g.Pivots[i].Src = rewriteRefsFor(g.Pivots[i].Src, row, del, at, n, selfIsTarget, target)
	}
}

func aggVals(fn string, vs []Val) Val {
	var nums []float64
	seen := map[string]bool{}
	nonEmpty := 0
	for _, v := range vs {
		if v.K == 0 || (v.K == 's' && v.S == "") {
			continue
		}
		nonEmpty++
		seen[v.Text()] = true
		if v.K == 'n' {
			nums = append(nums, v.N)
		}
	}
	switch fn {
	case "COUNT":
		return num(float64(len(nums)))
	case "COUNTA":
		return num(float64(nonEmpty))
	case "COUNTUNIQUE":
		return num(float64(len(seen)))
	}
	if len(nums) == 0 {
		if fn == "SUM" {
			return num(0)
		}
		return Val{}
	}
	sum := 0.0
	for _, x := range nums {
		sum += x
	}
	mean := sum / float64(len(nums))
	switch fn {
	case "SUM":
		return num(sum)
	case "AVERAGE":
		return num(mean)
	case "MAX":
		m := nums[0]
		for _, x := range nums {
			m = math.Max(m, x)
		}
		return num(m)
	case "MIN":
		m := nums[0]
		for _, x := range nums {
			m = math.Min(m, x)
		}
		return num(m)
	case "PRODUCT":
		p := 1.0
		for _, x := range nums {
			p *= x
		}
		return num(p)
	case "MEDIAN":
		s := append([]float64(nil), nums...)
		sort.Float64s(s)
		if len(s)%2 == 1 {
			return num(s[len(s)/2])
		}
		return num((s[len(s)/2-1] + s[len(s)/2]) / 2)
	case "STDEV", "STDEVP", "VAR", "VARP":
		ss := 0.0
		for _, x := range nums {
			ss += (x - mean) * (x - mean)
		}
		d := float64(len(nums))
		if fn == "STDEV" || fn == "VAR" {
			d--
		}
		if d <= 0 {
			return errv(ErrDiv)
		}
		if strings.HasPrefix(fn, "STDEV") {
			return num(math.Sqrt(ss / d))
		}
		return num(ss / d)
	}
	return Val{}
}

type pivotData struct {
	head []string // the column names, from the first row of the data
	rows [][]Val  // the data rows that pass the filters
}

func pivotSource(p *Pivot, src *Arr) (*pivotData, bool) {
	if src == nil || src.R < 1 || src.C < 1 {
		return nil, false
	}
	d := &pivotData{}
	for c := 0; c < src.C; c++ {
		d.head = append(d.head, src.at(0, c).Text())
	}
	check := func(f int) bool { return f >= 0 && f < src.C }
	for _, f := range p.Rows {
		if !check(f.Col) {
			return nil, false
		}
	}
	for _, f := range p.Cols {
		if !check(f.Col) {
			return nil, false
		}
	}
	for _, v := range p.Vals {
		if !check(v.Col) {
			return nil, false
		}
	}
	for r := 1; r < src.R; r++ {
		row := rowOf(src, r)
		keep := true
		for _, f := range p.Filters {
			if !check(f.Col) {
				continue
			}
			t := row[f.Col].Text()
			for _, h := range f.Hide {
				if h == t {
					keep = false
				}
			}
		}
		if keep {
			d.rows = append(d.rows, row)
		}
	}
	return d, true
}

func (p *Pivot) valName(d *pivotData, i int) string {
	v := p.Vals[i]
	if v.Name != "" {
		return v.Name
	}
	return p.fn(i) + " of " + d.head[v.Col]
}

type pkey struct {
	texts []string
	vals  []Val
}

// keysOf is the distinct items of a list of fields over the rows, in the order the fields sort them.
func keysOf(fields []PField, rows [][]Val) []pkey {
	seen := map[string]pkey{}
	for _, r := range rows {
		k := pkey{}
		for _, f := range fields {
			k.texts = append(k.texts, r[f.Col].Text())
			k.vals = append(k.vals, r[f.Col])
		}
		seen[strings.Join(k.texts, "\x00")] = k
	}
	out := make([]pkey, 0, len(seen))
	for _, k := range seen {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool {
		for n, f := range fields {
			a, b := out[i].vals[n], out[j].vals[n]
			ba, bb := a.K == 0 || (a.K == 's' && a.S == ""), b.K == 0 || (b.K == 's' && b.S == "")
			if ba != bb {
				return bb
			}
			c := compareSort(a, b)
			if c == 0 {
				continue
			}
			if f.Desc {
				return c > 0
			}
			return c < 0
		}
		return false
	})
	return out
}

func (k pkey) has(prefix pkey) bool {
	for i, t := range prefix.texts {
		if k.texts[i] != t {
			return false
		}
	}
	return true
}

func matchRows(rows [][]Val, fields []PField, k pkey) [][]Val {
	var out [][]Val
	for _, r := range rows {
		ok := true
		for i, f := range fields[:len(k.texts)] {
			if r[f.Col].Text() != k.texts[i] {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, r)
		}
	}
	return out
}

func column(rows [][]Val, c int) []Val {
	out := make([]Val, len(rows))
	for i, r := range rows {
		out[i] = r[c]
	}
	return out
}

func percentText(x float64) Val {
	return txt(strconv.FormatFloat(math.Round(x*10000)/100, 'f', -1, 64) + "%")
}

// ComputePivot lays a pivot table out as an array: the labels, the summaries, and the totals.
func ComputePivot(p *Pivot, src *Arr) Val {
	d, ok := pivotSource(p, src)
	if !ok {
		return errv(ErrRef)
	}
	if len(p.Vals) == 0 && len(p.Rows) == 0 && len(p.Cols) == 0 {
		return errv(ErrValue)
	}
	vals := p.Vals
	if len(vals) == 0 { // a table of groups only counts the rows in each
		vals = []PVal{{Col: 0, Fn: "COUNTA"}}
		pc := *p
		pc.Vals = vals
		p = &pc
	}
	rowKeys := keysOf(p.Rows, d.rows)
	colKeys := keysOf(p.Cols, d.rows)
	if len(p.Cols) == 0 {
		colKeys = []pkey{{}}
	}
	if len(p.Rows) == 0 {
		rowKeys = []pkey{{}}
	}
	Lr, Lc, M := len(p.Rows), len(p.Cols), len(vals)
	valAcross := !p.ValRows && M > 1
	valDown := p.ValRows && M > 1
	// the summary of one value over the rows that pass a row prefix and a column prefix
	cellVal := func(rk, ck pkey, vi int) Val {
		rs := d.rows
		if len(rk.texts) > 0 {
			rs = matchRows(rs, p.Rows, rk)
		}
		if len(ck.texts) > 0 {
			rs = matchRows(rs, p.Cols, ck)
		}
		if len(rs) == 0 {
			return Val{}
		}
		return aggVals(p.fn(vi), column(rs, vals[vi].Col))
	}
	share := func(rk, ck pkey, vi int, v Val) Val {
		if v.K != 'n' {
			return v
		}
		var den Val
		switch vals[vi].Show {
		case "row":
			den = cellVal(rk, pkey{}, vi)
		case "col":
			den = cellVal(pkey{}, ck, vi)
		case "all":
			den = cellVal(pkey{}, pkey{}, vi)
		default:
			return v
		}
		if den.K != 'n' || den.N == 0 {
			return errv(ErrDiv)
		}
		return percentText(v.N / den.N)
	}
	type col struct {
		ck   pkey
		vi   int
		tot  bool
		head []string
	}
	var cols []col
	vcols := func(ck pkey, tot bool, head []string) {
		if valAcross {
			for vi := range vals {
				cols = append(cols, col{ck, vi, tot, append(append([]string(nil), head...), p.valName(d, vi))})
			}
		} else {
			cols = append(cols, col{ck, 0, tot, head})
		}
	}
	if Lc == 0 {
		vcols(pkey{}, false, nil)
	} else {
		for _, ck := range colKeys {
			vcols(ck, false, ck.texts)
		}
		if !p.NoRowTo {
			vcols(pkey{}, true, append([]string{"Grand Total"}, make([]string, Lc-1)...))
		}
	}
	// header rows: one per column grouping level, then the labels
	labelCols := max(Lr, 1)
	if valDown {
		labelCols = Lr + 1
	}
	var out [][]Val
	levels := Lc
	if valAcross && Lc > 0 {
		levels = Lc + 1
	}
	// each column grouping shows its name, then its items on the row below; the last row of items also names the row groupings
	keyRow := func(l int) []Val {
		row := make([]Val, labelCols+len(cols))
		prev := ""
		for ci, c := range cols {
			lab := c.head[min(l, len(c.head)-1)]
			if l < Lc {
				mark := strings.Join(c.head[:l+1], "\x00")
				if (mark == prev && !c.tot) || (c.tot && l > 0) {
					lab = ""
				}
				prev = mark
			}
			if lab != "" {
				row[labelCols+ci] = txt(lab)
			}
		}
		return row
	}
	for l := 0; l < levels; l++ {
		if l < Lc {
			nr := make([]Val, labelCols+len(cols))
			nr[labelCols] = txt(d.head[p.Cols[l].Col])
			out = append(out, nr)
		}
		out = append(out, keyRow(l))
	}
	last := make([]Val, labelCols+len(cols))
	if levels > 0 {
		last = out[len(out)-1]
	}
	for i, f := range p.Rows {
		last[i] = txt(d.head[f.Col])
	}
	if valDown {
		last[labelCols-1] = txt("Values")
	}
	if Lc == 0 {
		for ci, c := range cols {
			switch {
			case valAcross:
				last[labelCols+ci] = txt(c.head[len(c.head)-1])
			case valDown:
				last[labelCols+ci] = txt("Value")
			default:
				last[labelCols+ci] = txt(p.valName(d, 0))
			}
		}
		out = append(out, last)
	}
	emit := func(labels []string, rk pkey, bold bool) {
		vis := func(vi int) {
			row := make([]Val, labelCols+len(cols))
			for i, t := range labels {
				if t != "" {
					row[i] = txt(t)
				}
			}
			if valDown {
				row[labelCols-1] = txt(p.valName(d, vi))
			}
			for ci, c := range cols {
				v := vi
				if valAcross {
					v = c.vi
				}
				ck := c.ck
				if c.tot {
					ck = pkey{}
				}
				row[labelCols+ci] = share(rk, ck, v, cellVal(rk, ck, v))
			}
			out = append(out, row)
		}
		if valDown {
			for vi := range vals {
				vis(vi)
			}
		} else {
			vis(0)
		}
	}
	prevLabels := make([]string, Lr)
	for ri, rk := range rowKeys {
		labels := make([]string, max(Lr, 1))
		for i := 0; i < Lr; i++ {
			if prevLabels[i] != rk.texts[i] || (i > 0 && labels[i-1] != "") {
				labels[i] = rk.texts[i]
			}
			prevLabels[i] = rk.texts[i]
		}
		if Lr == 0 {
			labels[0] = ""
		}
		emit(labels, rk, false)
		// a subtotal after the last row of each outer group
		if Lr > 1 && !p.NoSub {
			for lvl := Lr - 2; lvl >= 0; lvl-- {
				if p.Rows[lvl].NoTo {
					continue
				}
				if ri == len(rowKeys)-1 || rowKeys[ri+1].texts[lvl] != rk.texts[lvl] || !rowKeys[ri+1].has(pkey{texts: rk.texts[:lvl+1]}) {
					lab := make([]string, Lr)
					lab[lvl] = rk.texts[lvl] + " Total"
					emit(lab, pkey{texts: rk.texts[:lvl+1]}, true)
				}
			}
		}
	}
	if !p.NoColTo && Lr > 0 {
		lab := make([]string, max(Lr, 1))
		lab[0] = "Grand Total"
		emit(lab, pkey{}, true)
	}
	if out[0][0].K == 0 { // the anchor cell shows its own value, which must not read as a zero
		out[0][0] = txt("")
	}
	w := labelCols + len(cols)
	flat := make([]Val, 0, len(out)*w)
	for _, r := range out {
		flat = append(flat, r...)
	}
	return arrOf(len(out), w, flat)
}

// PivotValue is what GETPIVOTDATA gives: one value of a pivot over the source rows whose items match, in the way the
// table would summarize them.
func PivotValue(p *Pivot, src *Arr, name string, want map[string]string) Val {
	d, ok := pivotSource(p, src)
	if !ok {
		return errv(ErrRef)
	}
	vals := p.Vals
	if len(vals) == 0 {
		return errv(ErrRef)
	}
	vi := -1
	for i := range vals {
		if strings.EqualFold(p.valName(d, i), name) {
			vi = i
		}
	}
	if vi < 0 {
		for i, v := range vals {
			if strings.EqualFold(d.head[v.Col], name) && vi < 0 {
				vi = i
			}
		}
	}
	if vi < 0 {
		return errv(ErrRef)
	}
	rs := d.rows
	for col, item := range want {
		ci := -1
		for i, h := range d.head {
			if strings.EqualFold(h, col) {
				ci = i
			}
		}
		if ci < 0 {
			return errv(ErrRef)
		}
		var keep [][]Val
		for _, r := range rs {
			if r[ci].Text() == item {
				keep = append(keep, r)
			}
		}
		rs = keep
	}
	if len(rs) == 0 {
		return errv(ErrRef)
	}
	return aggVals(p.fn(vi), column(rs, vals[vi].Col))
}

func (e *Eval) pivotByID(id string) *Pivot {
	for i := range e.g.Pivots {
		if e.g.Pivots[i].ID == id {
			return &e.g.Pivots[i]
		}
	}
	return nil
}

func (e *Eval) pivotSrc(p *Pivot) (*Arr, string) {
	e.arr++
	v := e.formula(p.Src)
	e.arr--
	if v.K == 'e' {
		return nil, v.S
	}
	return e.slicedSource(p, toArr(v)), ""
}

func init() {
	registry["PIVOTTABLE"] = func(e *Eval, n *node) Val {
		id, er := e.fstr(n, 0)
		if er != "" {
			return errv(er)
		}
		p := e.pivotByID(id)
		if p == nil {
			return errv(ErrRef)
		}
		src, er := e.pivotSrc(p)
		if er != "" {
			return errv(er)
		}
		return ComputePivot(p, src)
	}
	// GETPIVOTDATA(value_name, any_pivot_table_cell, [original_column, pivot_item, ...])
	registry["GETPIVOTDATA"] = func(e *Eval, n *node) Val {
		if len(n.args) < 2 || len(n.args)%2 != 0 {
			return errv(ErrNA)
		}
		name, er := e.fstr(n, 0)
		if er != "" {
			return errv(er)
		}
		ref := n.args[1]
		if ref.k != 'r' {
			return errv(ErrRef)
		}
		// the pivot whose table holds that cell
		at := ref.r1
		r0, c0, ok := ParseAddr(at)
		if !ok {
			return errv(ErrRef)
		}
		var found *Pivot
		for i := range e.g.Pivots {
			p := &e.g.Pivots[i]
			anchor := `=PIVOTTABLE("` + p.ID + `")`
			for a, c := range e.g.Cells {
				if c.V != anchor {
					continue
				}
				ar, ac, _ := ParseAddr(a)
				if r0 < ar || c0 < ac {
					continue
				}
				src, er := e.pivotSrc(p)
				if er != "" {
					return errv(er)
				}
				if t := ComputePivot(p, src); t.K == 'a' && r0 < ar+t.A.R && c0 < ac+t.A.C {
					found = p
				}
			}
		}
		if found == nil {
			return errv(ErrRef)
		}
		want := map[string]string{}
		for i := 2; i+1 < len(n.args); i += 2 {
			col, er := e.fstr(n, i)
			if er != "" {
				return errv(er)
			}
			item := e.eval(n.args[i+1])
			if item.K == 'e' {
				return item
			}
			want[col] = item.Text()
		}
		src, er := e.pivotSrc(found)
		if er != "" {
			return errv(er)
		}
		return PivotValue(found, src, name, want)
	}
}
