package sheets

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// QUERY runs a statement in the Google Visualization query language over a block of cells: select, where, group by,
// pivot, order by, limit, offset, label and format. This file is the parser and the runner.

type qtok struct {
	k string // word, num, str, op, id (back quoted)
	s string
	n float64
}

func qlex(src string) ([]qtok, error) {
	var out []qtok
	i := 0
	for i < len(src) {
		c := src[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			i++
		case c == '\'' || c == '"':
			j := i + 1
			var b strings.Builder
			for j < len(src) && src[j] != c {
				if src[j] == '\\' && j+1 < len(src) {
					j++
				}
				b.WriteByte(src[j])
				j++
			}
			if j >= len(src) {
				return nil, errors.New("unterminated string")
			}
			out = append(out, qtok{k: "str", s: b.String()})
			i = j + 1
		case c == '`':
			j := strings.IndexByte(src[i+1:], '`')
			if j < 0 {
				return nil, errors.New("unterminated name")
			}
			out = append(out, qtok{k: "id", s: src[i+1 : i+1+j]})
			i += j + 2
		case c >= '0' && c <= '9' || c == '.' && i+1 < len(src) && src[i+1] >= '0' && src[i+1] <= '9':
			j := i
			for j < len(src) && (src[j] >= '0' && src[j] <= '9' || src[j] == '.') {
				j++
			}
			f, _ := strconv.ParseFloat(src[i:j], 64)
			out = append(out, qtok{k: "num", n: f})
			i = j
		case c == '<' || c == '>' || c == '!' || c == '=':
			j := i + 1
			if j < len(src) && (src[j] == '=' || c == '<' && src[j] == '>') {
				j++
			}
			out = append(out, qtok{k: "op", s: src[i:j]})
			i = j
		case strings.IndexByte("(),+-*/%", c) >= 0:
			out = append(out, qtok{k: "op", s: string(c)})
			i++
		case c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z':
			j := i
			for j < len(src) && (src[j] == '_' || src[j] == '.' || src[j] >= 'a' && src[j] <= 'z' || src[j] >= 'A' && src[j] <= 'Z' || src[j] >= '0' && src[j] <= '9') {
				j++
			}
			out = append(out, qtok{k: "word", s: src[i:j]})
			i = j
		default:
			return nil, fmt.Errorf("unexpected %q", string(c))
		}
	}
	return out, nil
}

// expr is a column, a literal, an aggregate, a scalar function or arithmetic.
type qexpr struct {
	kind string // col, lit, agg, fn, bin, neg
	col  int
	lit  Val
	name string
	args []*qexpr
}

type qcond struct {
	op   string // and, or, not, cmp, null, notnull
	l, r *qexpr
	cmp  string
	subs []*qcond
}

type qorder struct {
	e    *qexpr
	desc bool
}

type qlabel struct {
	e *qexpr
	s string
}

type qstmt struct {
	sel     []*qexpr // nil is select *
	where   *qcond
	group   []*qexpr
	pivot   []*qexpr
	order   []qorder
	limit   int
	offset  int
	labels  []qlabel
	formats []qlabel
}

type qparser struct {
	t    []qtok
	i    int
	cols func(name string) (int, bool)
}

func (p *qparser) word(w string) bool {
	if p.i < len(p.t) && p.t[p.i].k == "word" && strings.EqualFold(p.t[p.i].s, w) {
		p.i++
		return true
	}
	return false
}

func (p *qparser) peekWord(w string) bool {
	return p.i < len(p.t) && p.t[p.i].k == "word" && strings.EqualFold(p.t[p.i].s, w)
}

func (p *qparser) op(o string) bool {
	if p.i < len(p.t) && p.t[p.i].k == "op" && p.t[p.i].s == o {
		p.i++
		return true
	}
	return false
}

var qClauses = map[string]bool{"select": true, "where": true, "group": true, "pivot": true, "order": true, "limit": true, "offset": true, "label": true, "format": true, "options": true}

func (p *qparser) atClause() bool {
	return p.i < len(p.t) && p.t[p.i].k == "word" && qClauses[strings.ToLower(p.t[p.i].s)]
}

func parseQuery(src string, cols func(string) (int, bool)) (*qstmt, error) {
	t, err := qlex(src)
	if err != nil {
		return nil, err
	}
	p := &qparser{t: t, cols: cols}
	st := &qstmt{limit: -1}
	for p.i < len(p.t) {
		switch {
		case p.word("select"):
			if p.op("*") {
				break
			}
			for {
				e, err := p.expr()
				if err != nil {
					return nil, err
				}
				st.sel = append(st.sel, e)
				if !p.op(",") {
					break
				}
			}
		case p.word("where"):
			c, err := p.cond()
			if err != nil {
				return nil, err
			}
			st.where = c
		case p.word("group"):
			if !p.word("by") {
				return nil, errors.New("group needs by")
			}
			for {
				e, err := p.expr()
				if err != nil {
					return nil, err
				}
				st.group = append(st.group, e)
				if !p.op(",") {
					break
				}
			}
		case p.word("pivot"):
			for {
				e, err := p.expr()
				if err != nil {
					return nil, err
				}
				st.pivot = append(st.pivot, e)
				if !p.op(",") {
					break
				}
			}
		case p.word("order"):
			if !p.word("by") {
				return nil, errors.New("order needs by")
			}
			for {
				e, err := p.expr()
				if err != nil {
					return nil, err
				}
				o := qorder{e: e}
				if p.word("desc") {
					o.desc = true
				} else {
					p.word("asc")
				}
				st.order = append(st.order, o)
				if !p.op(",") {
					break
				}
			}
		case p.word("limit"):
			if p.i >= len(p.t) || p.t[p.i].k != "num" {
				return nil, errors.New("limit needs a number")
			}
			st.limit = int(p.t[p.i].n)
			p.i++
		case p.word("offset"):
			if p.i >= len(p.t) || p.t[p.i].k != "num" {
				return nil, errors.New("offset needs a number")
			}
			st.offset = int(p.t[p.i].n)
			p.i++
		case p.word("label"), p.word("format"):
			isLabel := strings.EqualFold(p.t[p.i-1].s, "label")
			for {
				e, err := p.expr()
				if err != nil {
					return nil, err
				}
				if p.i >= len(p.t) || p.t[p.i].k != "str" {
					return nil, errors.New("label and format need a string")
				}
				l := qlabel{e: e, s: p.t[p.i].s}
				p.i++
				if isLabel {
					st.labels = append(st.labels, l)
				} else {
					st.formats = append(st.formats, l)
				}
				if !p.op(",") {
					break
				}
			}
		case p.word("options"):
			p.i = len(p.t) // no_format and no_values change how the Google chart reads the result, not the rows
		default:
			return nil, fmt.Errorf("unexpected %q", p.t[p.i].s)
		}
	}
	return st, nil
}

func (p *qparser) expr() (*qexpr, error) {
	l, err := p.term()
	if err != nil {
		return nil, err
	}
	for {
		var o string
		switch {
		case p.op("+"):
			o = "+"
		case p.op("-"):
			o = "-"
		default:
			return l, nil
		}
		r, err := p.term()
		if err != nil {
			return nil, err
		}
		l = &qexpr{kind: "bin", name: o, args: []*qexpr{l, r}}
	}
}

func (p *qparser) term() (*qexpr, error) {
	l, err := p.factor()
	if err != nil {
		return nil, err
	}
	for {
		var o string
		switch {
		case p.op("*"):
			o = "*"
		case p.op("/"):
			o = "/"
		case p.op("%"):
			o = "%"
		default:
			return l, nil
		}
		r, err := p.factor()
		if err != nil {
			return nil, err
		}
		l = &qexpr{kind: "bin", name: o, args: []*qexpr{l, r}}
	}
}

var qAggs = map[string]bool{"sum": true, "avg": true, "count": true, "max": true, "min": true}
var qScalars = map[string]bool{"upper": true, "lower": true, "year": true, "month": true, "day": true, "hour": true, "minute": true, "second": true, "dayofweek": true, "quarter": true, "todate": true, "now": true, "datediff": true}

func (p *qparser) factor() (*qexpr, error) {
	if p.i >= len(p.t) {
		return nil, errors.New("unexpected end")
	}
	t := p.t[p.i]
	switch {
	case p.op("("):
		e, err := p.expr()
		if err != nil {
			return nil, err
		}
		if !p.op(")") {
			return nil, errors.New("missing )")
		}
		return e, nil
	case p.op("-"):
		e, err := p.factor()
		if err != nil {
			return nil, err
		}
		return &qexpr{kind: "neg", args: []*qexpr{e}}, nil
	case t.k == "num":
		p.i++
		return &qexpr{kind: "lit", lit: num(t.n)}, nil
	case t.k == "str":
		p.i++
		return &qexpr{kind: "lit", lit: txt(t.s)}, nil
	case t.k == "id":
		p.i++
		c, ok := p.cols(t.s)
		if !ok {
			return nil, fmt.Errorf("no column %s", t.s)
		}
		return &qexpr{kind: "col", col: c}, nil
	case t.k == "word":
		low := strings.ToLower(t.s)
		switch low {
		case "true", "false":
			p.i++
			return &qexpr{kind: "lit", lit: boolean(low == "true")}, nil
		case "date", "datetime", "timeofday":
			if p.i+1 < len(p.t) && p.t[p.i+1].k == "str" {
				p.i += 2
				d, ok := parseDate(p.t[p.i-1].s)
				if !ok {
					return nil, errors.New("bad date")
				}
				return &qexpr{kind: "lit", lit: num(d)}, nil
			}
		}
		if p.i+1 < len(p.t) && p.t[p.i+1].k == "op" && p.t[p.i+1].s == "(" && (qAggs[low] || qScalars[low]) {
			p.i += 2
			var args []*qexpr
			if !p.op(")") {
				for {
					e, err := p.expr()
					if err != nil {
						return nil, err
					}
					args = append(args, e)
					if p.op(",") {
						continue
					}
					if !p.op(")") {
						return nil, errors.New("missing )")
					}
					break
				}
			}
			k := "fn"
			if qAggs[low] {
				k = "agg"
			}
			return &qexpr{kind: k, name: low, args: args}, nil
		}
		p.i++
		c, ok := p.cols(t.s)
		if !ok {
			return nil, fmt.Errorf("no column %s", t.s)
		}
		return &qexpr{kind: "col", col: c}, nil
	}
	return nil, fmt.Errorf("unexpected %q", t.s)
}

func (p *qparser) cond() (*qcond, error) {
	l, err := p.and()
	if err != nil {
		return nil, err
	}
	for p.word("or") {
		r, err := p.and()
		if err != nil {
			return nil, err
		}
		l = &qcond{op: "or", subs: []*qcond{l, r}}
	}
	return l, nil
}

func (p *qparser) and() (*qcond, error) {
	l, err := p.not()
	if err != nil {
		return nil, err
	}
	for p.word("and") {
		r, err := p.not()
		if err != nil {
			return nil, err
		}
		l = &qcond{op: "and", subs: []*qcond{l, r}}
	}
	return l, nil
}

func (p *qparser) not() (*qcond, error) {
	if p.word("not") {
		c, err := p.not()
		if err != nil {
			return nil, err
		}
		return &qcond{op: "not", subs: []*qcond{c}}, nil
	}
	if p.i < len(p.t) && p.t[p.i].k == "op" && p.t[p.i].s == "(" {
		save := p.i
		p.i++
		c, err := p.cond()
		if err == nil && p.op(")") {
			return c, nil
		}
		p.i = save
	}
	l, err := p.expr()
	if err != nil {
		return nil, err
	}
	switch {
	case p.word("is"):
		neg := p.word("not")
		if !p.word("null") {
			return nil, errors.New("is needs null")
		}
		if neg {
			return &qcond{op: "notnull", l: l}, nil
		}
		return &qcond{op: "null", l: l}, nil
	case p.word("contains"), p.word("matches"), p.word("like"):
		w := strings.ToLower(p.t[p.i-1].s)
		r, err := p.expr()
		if err != nil {
			return nil, err
		}
		return &qcond{op: "cmp", cmp: w, l: l, r: r}, nil
	case p.word("starts"), p.word("ends"):
		w := strings.ToLower(p.t[p.i-1].s)
		if !p.word("with") {
			return nil, errors.New("starts and ends need with")
		}
		r, err := p.expr()
		if err != nil {
			return nil, err
		}
		return &qcond{op: "cmp", cmp: w + " with", l: l, r: r}, nil
	}
	if p.i < len(p.t) && p.t[p.i].k == "op" {
		o := p.t[p.i].s
		switch o {
		case "=", "!=", "<>", "<", ">", "<=", ">=":
			p.i++
			r, err := p.expr()
			if err != nil {
				return nil, err
			}
			if o == "<>" {
				o = "!="
			}
			return &qcond{op: "cmp", cmp: o, l: l, r: r}, nil
		}
	}
	return nil, errors.New("a condition needs a comparison")
}

// ---- running ----

type qrow []Val

func (e *qexpr) eval(row qrow) Val {
	switch e.kind {
	case "col":
		if e.col < len(row) {
			return row[e.col]
		}
		return Val{}
	case "lit":
		return e.lit
	case "neg":
		x, er := e.args[0].eval(row).number()
		if er != "" {
			return errv(er)
		}
		return num(-x)
	case "bin":
		a, b := e.args[0].eval(row), e.args[1].eval(row)
		if a.K == 0 || b.K == 0 {
			return Val{}
		}
		x, er := a.number()
		if er != "" {
			return errv(er)
		}
		y, er := b.number()
		if er != "" {
			return errv(er)
		}
		switch e.name {
		case "+":
			return num(x + y)
		case "-":
			return num(x - y)
		case "*":
			return num(x * y)
		case "/":
			if y == 0 {
				return errv(ErrDiv)
			}
			return num(x / y)
		}
		if y == 0 {
			return errv(ErrDiv)
		}
		return num(math.Mod(x, y))
	case "fn":
		var a Val
		if len(e.args) > 0 {
			a = e.args[0].eval(row)
		}
		if a.K == 0 && e.name != "now" {
			return Val{}
		}
		switch e.name {
		case "upper":
			return txt(strings.ToUpper(a.Text()))
		case "lower":
			return txt(strings.ToLower(a.Text()))
		case "now":
			return num(serial(nowUTC()))
		case "todate":
			x, _ := a.number()
			return num(math.Floor(x))
		case "datediff":
			if len(e.args) < 2 {
				return errv(ErrValue)
			}
			x, _ := a.number()
			y, _ := e.args[1].eval(row).number()
			return num(math.Floor(x) - math.Floor(y))
		}
		x, er := a.number()
		if er != "" {
			return errv(er)
		}
		t := serialTime(x)
		switch e.name {
		case "year":
			return num(float64(t.Year()))
		case "month":
			return num(float64(int(t.Month()) - 1)) // the query language counts months from 0
		case "day":
			return num(float64(t.Day()))
		case "hour":
			return num(float64(t.Hour()))
		case "minute":
			return num(float64(t.Minute()))
		case "second":
			return num(float64(t.Second()))
		case "dayofweek":
			return num(float64(int(t.Weekday()) + 1))
		case "quarter":
			return num(float64((int(t.Month())-1)/3 + 1))
		}
	}
	return errv(ErrValue)
}

func nullish(v Val) bool { return v.K == 0 || (v.K == 's' && v.S == "") }

func (c *qcond) test(row qrow) bool {
	switch c.op {
	case "and":
		return c.subs[0].test(row) && c.subs[1].test(row)
	case "or":
		return c.subs[0].test(row) || c.subs[1].test(row)
	case "not":
		return !c.subs[0].test(row)
	case "null":
		return nullish(c.l.eval(row))
	case "notnull":
		return !nullish(c.l.eval(row))
	}
	a, b := c.l.eval(row), c.r.eval(row)
	if nullish(a) || a.K == 'e' || b.K == 'e' {
		return false
	}
	switch c.cmp {
	case "contains":
		return strings.Contains(a.Text(), b.Text())
	case "starts with":
		return strings.HasPrefix(a.Text(), b.Text())
	case "ends with":
		return strings.HasSuffix(a.Text(), b.Text())
	case "matches":
		re, err := regexp.Compile("^(?:" + b.Text() + ")$")
		return err == nil && re.MatchString(a.Text())
	case "like":
		m, err := regexp.MatchString("(?is)^"+likeToRE(b.Text())+"$", a.Text())
		return err == nil && m
	}
	if (a.K == 'n') != (b.K == 'n') && a.K != 'b' && b.K != 'b' {
		if c.cmp == "!=" {
			return true
		}
		return false
	}
	d := compare(a, b)
	switch c.cmp {
	case "=":
		return d == 0
	case "!=":
		return d != 0
	case "<":
		return d < 0
	case ">":
		return d > 0
	case "<=":
		return d <= 0
	}
	return d >= 0
}

func likeToRE(p string) string {
	var b strings.Builder
	for _, r := range p {
		switch r {
		case '%':
			b.WriteString(".*")
		case '_':
			b.WriteString(".")
		default:
			b.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	return b.String()
}

func hasAgg(e *qexpr) bool {
	if e.kind == "agg" {
		return true
	}
	for _, a := range e.args {
		if hasAgg(a) {
			return true
		}
	}
	return false
}

// evalGroup works an expression over a group of rows: aggregates read the whole group, everything else reads its first row.
func (e *qexpr) evalGroup(rows []qrow) Val {
	if e.kind == "agg" {
		var vals []Val
		for _, r := range rows {
			v := e.args[0].eval(r)
			if !nullish(v) {
				vals = append(vals, v)
			}
		}
		switch e.name {
		case "count":
			return num(float64(len(vals)))
		}
		if len(vals) == 0 {
			return Val{}
		}
		if e.name == "max" || e.name == "min" {
			best := vals[0]
			for _, v := range vals[1:] {
				if (e.name == "max" && compare(v, best) > 0) || (e.name == "min" && compare(v, best) < 0) {
					best = v
				}
			}
			return best
		}
		t, c := 0.0, 0
		for _, v := range vals {
			if v.K == 'n' {
				t += v.N
				c++
			}
		}
		if e.name == "avg" {
			if c == 0 {
				return Val{}
			}
			return num(t / float64(c))
		}
		return num(t)
	}
	switch e.kind {
	case "bin", "neg", "fn":
		if hasAgg(e) {
			args := make([]*qexpr, len(e.args))
			for i, a := range e.args {
				args[i] = &qexpr{kind: "lit", lit: a.evalGroup(rows)}
			}
			return (&qexpr{kind: e.kind, name: e.name, args: args}).eval(nil)
		}
	}
	if len(rows) == 0 {
		return Val{}
	}
	return e.eval(rows[0])
}

func (e *qexpr) label() string {
	switch e.kind {
	case "col":
		return "\x00" + strconv.Itoa(e.col)
	case "agg":
		return e.name + " " + e.args[0].label()
	case "fn":
		parts := make([]string, len(e.args))
		for i, a := range e.args {
			parts[i] = a.label()
		}
		return e.name + "(" + strings.Join(parts, ", ") + ")"
	case "lit":
		return e.lit.Text()
	case "neg":
		return "-" + e.args[0].label()
	}
	return e.args[0].label() + " " + e.name + " " + e.args[1].label()
}

func qKey(vs []Val) string {
	var b strings.Builder
	for _, v := range vs {
		b.WriteByte(v.K)
		b.WriteString(v.Text())
		b.WriteByte(0)
	}
	return b.String()
}

// RunQuery is QUERY(data, query, headers): data is the block, headerRows how many of its top rows name the columns.
func RunQuery(data *Arr, src string, headerRows int) (*Arr, string) {
	heads := make([]string, data.C)
	if headerRows > 0 {
		for c := 0; c < data.C; c++ {
			heads[c] = data.at(0, c).Text()
		}
	}
	cols := func(name string) (int, bool) {
		up := strings.ToUpper(name)
		if len(up) > 3 && up[:3] == "COL" {
			if n, err := strconv.Atoi(up[3:]); err == nil && n >= 1 && n <= data.C {
				return n - 1, true
			}
		}
		if i := ColIndex(up); i >= 0 && i < data.C && ColName(i) == up {
			return i, true
		}
		for i, h := range heads {
			if h != "" && strings.EqualFold(h, name) {
				return i, true
			}
		}
		return 0, false
	}
	st, err := parseQuery(src, cols)
	if err != nil {
		return nil, ErrValue
	}
	var rows []qrow
	for r := headerRows; r < data.R; r++ {
		row := qrow(rowOf(data, r))
		if st.where == nil || st.where.test(row) {
			rows = append(rows, row)
		}
	}
	sel := st.sel
	if sel == nil {
		for c := 0; c < data.C; c++ {
			sel = append(sel, &qexpr{kind: "col", col: c})
		}
	}
	agg := len(st.group) > 0
	for _, s := range sel {
		if hasAgg(s) {
			agg = true
		}
	}
	type outRow struct {
		vals []Val
		keys []Val
		g    []qrow
	}
	var outs []outRow
	if agg {
		groups := map[string][]qrow{}
		var order []string
		for _, r := range rows {
			k := make([]Val, len(st.group))
			for i, g := range st.group {
				k[i] = g.eval(r)
			}
			ks := qKey(k)
			if _, ok := groups[ks]; !ok {
				order = append(order, ks)
			}
			groups[ks] = append(groups[ks], r)
		}
		if len(st.group) == 0 && len(rows) == 0 {
			order, groups[""] = []string{""}, nil
		}
		for _, ks := range order {
			g := groups[ks]
			vals := make([]Val, len(sel))
			for i, s := range sel {
				vals[i] = s.evalGroup(g)
			}
			outs = append(outs, outRow{vals: vals, g: g})
		}
		// the language orders groups by their group by columns unless told otherwise
		if len(st.order) == 0 && len(st.group) > 0 {
			sort.SliceStable(outs, func(i, j int) bool {
				for _, g := range st.group {
					c := compareSort(g.evalGroup(outs[i].g), g.evalGroup(outs[j].g))
					if c != 0 {
						return c < 0
					}
				}
				return false
			})
		}
	} else {
		for _, r := range rows {
			vals := make([]Val, len(sel))
			for i, s := range sel {
				vals[i] = s.eval(r)
			}
			outs = append(outs, outRow{vals: vals, g: []qrow{r}})
		}
	}
	if len(st.order) > 0 {
		sort.SliceStable(outs, func(i, j int) bool {
			for _, o := range st.order {
				a, b := o.e.evalGroup(outs[i].g), o.e.evalGroup(outs[j].g)
				c := compareSort(a, b)
				if c == 0 {
					continue
				}
				if o.desc {
					return c > 0
				}
				return c < 0
			}
			return false
		})
	}
	if st.offset > 0 {
		outs = outs[min(st.offset, len(outs)):]
	}
	if st.limit >= 0 && st.limit < len(outs) {
		outs = outs[:st.limit]
	}
	var result []Val
	width := len(sel)
	if headerRows > 0 || agg || len(st.labels) > 0 {
		for _, s := range sel {
			l := s.label()
			if pure := regexp.MustCompile("^\x00([0-9]+)$").FindStringSubmatch(l); pure != nil {
				c, _ := strconv.Atoi(pure[1])
				l = heads[c]
			} else if strings.Contains(l, "\x00") {
				l = regexp.MustCompile("\x00([0-9]+)").ReplaceAllStringFunc(l, func(m string) string {
					c, _ := strconv.Atoi(m[1:])
					if heads[c] != "" {
						return heads[c]
					}
					return ColName(c)
				})
			}
			for _, lb := range st.labels {
				if lb.e.label() == s.label() {
					l = lb.s
				}
			}
			result = append(result, txt(l))
		}
	}
	for _, o := range outs {
		result = append(result, o.vals...)
	}
	// the format clause: each column named in it shows its numbers and dates under the pattern
	for ci, s := range sel {
		for _, f := range st.formats {
			if f.e.label() != s.label() {
				continue
			}
			code := queryFormatCode(f.s)
			for i := ci; i < len(result); i += width {
				if result[i].K == 'n' {
					result[i].Fmt = code
				}
			}
		}
	}
	rowsN := len(result) / width
	if len(outs) == 0 {
		return nil, ErrNA
	}
	// a pivot spreads the values of its column across new columns, one per distinct value, for every aggregate
	if len(st.pivot) > 0 {
		return pivotResult(st, sel, rows, headerRows, heads, width)
	}
	return &Arr{R: rowsN, C: width, V: result}, ""
}

func pivotResult(st *qstmt, sel []*qexpr, rows []qrow, headerRows int, heads []string, width int) (*Arr, string) {
	pv := st.pivot[0]
	var keys []Val
	seen := map[string]bool{}
	for _, r := range rows {
		v := pv.eval(r)
		k := qKey([]Val{v})
		if !seen[k] {
			seen[k] = true
			keys = append(keys, v)
		}
	}
	sort.SliceStable(keys, func(i, j int) bool { return compareSort(keys[i], keys[j]) < 0 })
	var plain, aggs []*qexpr
	for _, s := range sel {
		if hasAgg(s) {
			aggs = append(aggs, s)
		} else {
			plain = append(plain, s)
		}
	}
	if len(aggs) == 0 {
		return nil, ErrValue
	}
	type g struct {
		first qrow
		rows  []qrow
	}
	groups := map[string]*g{}
	var order []string
	for _, r := range rows {
		k := make([]Val, len(st.group))
		for i, e := range st.group {
			k[i] = e.eval(r)
		}
		ks := qKey(k)
		if groups[ks] == nil {
			groups[ks] = &g{first: r}
			order = append(order, ks)
		}
		groups[ks].rows = append(groups[ks].rows, r)
	}
	sort.SliceStable(order, func(i, j int) bool {
		for _, e := range st.group {
			if c := compareSort(e.eval(groups[order[i]].first), e.eval(groups[order[j]].first)); c != 0 {
				return c < 0
			}
		}
		return false
	})
	label := func(e *qexpr) string {
		l := e.label()
		return regexp.MustCompile("\x00([0-9]+)").ReplaceAllStringFunc(l, func(m string) string {
			c, _ := strconv.Atoi(m[1:])
			if heads[c] != "" {
				return heads[c]
			}
			return ColName(c)
		})
	}
	w := len(plain) + len(keys)*len(aggs)
	out := []Val{}
	for _, p := range plain {
		out = append(out, txt(label(p)))
	}
	for _, k := range keys {
		for _, a := range aggs {
			if len(aggs) == 1 {
				out = append(out, txt(k.Text()+" "+label(a)))
			} else {
				out = append(out, txt(k.Text()+" "+label(a)))
			}
		}
	}
	for _, ks := range order {
		gr := groups[ks]
		for _, p := range plain {
			out = append(out, p.eval(gr.first))
		}
		for _, k := range keys {
			var sub []qrow
			for _, r := range gr.rows {
				if compare(pv.eval(r), k) == 0 && pv.eval(r).K == k.K {
					sub = append(sub, r)
				}
			}
			for _, a := range aggs {
				if len(sub) == 0 {
					out = append(out, Val{})
				} else {
					out = append(out, a.evalGroup(sub))
				}
			}
		}
	}
	_ = width
	return &Arr{R: len(out) / w, C: w, V: out}, ""
}

func nowUTC() time.Time { return time.Now().UTC() }

// queryFormatCode turns a pattern of the Google query language (ICU number patterns and date patterns such as
// yyyy-MM-dd, MM/dd/yyyy, HH:mm:ss or hh:mm a) into the format code the sheet's number formats read.
func queryFormatCode(p string) string {
	isDate := regexp.MustCompile(`[yMdHhsa]`).MatchString(strings.NewReplacer("'", "").Replace(regexp.MustCompile(`'[^']*'`).ReplaceAllString(p, "")))
	if !isDate {
		return p
	}
	// MM is the month and mm the minute in this language, the reverse of the sheet's codes where mm follows hh or precedes ss
	var b strings.Builder
	rs := []rune(p)
	inQuote := false
	for i := 0; i < len(rs); i++ {
		c := rs[i]
		if c == '\'' {
			inQuote = !inQuote
			b.WriteRune('"')
			continue
		}
		if inQuote {
			b.WriteRune(c)
			continue
		}
		j := i
		for j < len(rs) && rs[j] == c {
			j++
		}
		run := string(rs[i:j])
		switch c {
		case 'M':
			b.WriteString(strings.Repeat("m", j-i))
		case 'm':
			b.WriteString(strings.Repeat("m", j-i))
		case 'a':
			b.WriteString("AM/PM")
		case 'E':
			if j-i >= 4 {
				b.WriteString("dddd")
			} else {
				b.WriteString("ddd")
			}
		default:
			b.WriteString(run)
		}
		i = j - 1
	}
	return b.String()
}
