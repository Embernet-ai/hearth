//go:build !(js && wasm)

package sheets

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

// Conditional formatting and data validation in xlsx, both ways: a rule a person built in the sheet is a rule in the
// file Excel opens, and one read from a file is a rule on the tab. Rules the sheet has no kind for (data bars, icon sets,
// top ten) are left out of an import rather than guessed at.

var cfCriteria = map[string]string{"gt": ">", "gte": ">=", "lt": "<", "lte": "<=", "eq": "==", "ne": "!="}
var cfBack = map[string]string{">": "gt", ">=": "gte", "<": "lt", "<=": "lte", "==": "eq", "!=": "ne", "equal to": "eq", "not equal to": "ne", "greater than": "gt", "greater than or equal to": "gte", "less than": "lt", "less than or equal to": "lte"}

func (g *Grid) writeRules(f *excelize.File, sheet string) error {
	for _, c := range g.Cond {
		rng := strings.ReplaceAll(c.Range, " ", "")
		o := excelize.ConditionalFormatOptions{StopIfTrue: c.Stop}
		switch c.Kind {
		case "gt", "gte", "lt", "lte", "eq", "ne":
			o.Type, o.Criteria, o.Value = "cell", cfCriteria[c.Kind], c.V1
		case "is":
			o.Type, o.Criteria, o.Value = "cell", "==", `"`+strings.ReplaceAll(c.V1, `"`, `""`)+`"`
		case "between", "nbetween":
			o.Type, o.Criteria = "cell", map[string]string{"between": "between", "nbetween": "not between"}[c.Kind]
			o.MinValue, o.MaxValue = c.V1, c.V2
		case "contains", "ncontains", "begins", "ends":
			o.Type, o.Criteria, o.Value = "text", map[string]string{"contains": "containing", "ncontains": "not containing", "begins": "begins with", "ends": "ends with"}[c.Kind], c.V1
		case "empty":
			o.Type = "blanks"
		case "nempty":
			o.Type = "no_blanks"
		case "formula":
			o.Type, o.Criteria = "formula", strings.TrimPrefix(c.V1, "=")
		case "dateis", "datebefore", "dateafter":
			if p := map[string]string{"today": "today", "tomorrow": "tomorrow", "yesterday": "yesterday", "week": "last 7 days"}[c.V1]; p != "" && c.Kind == "dateis" {
				o.Type, o.Criteria = "time_period", p
			} else if d, ok := dateOf(strings.TrimSpace(c.V2)); ok && c.V1 == "exact" {
				t := serialTime(d)
				o.Type, o.Criteria = "cell", map[string]string{"dateis": "==", "datebefore": "<", "dateafter": ">"}[c.Kind]
				o.Value = fmt.Sprintf("DATE(%d,%d,%d)", t.Year(), int(t.Month()), t.Day())
			} else {
				continue
			}
		case "scale":
			if len(c.Scale) < 2 {
				continue
			}
			first, last := c.Scale[0], c.Scale[len(c.Scale)-1]
			o.Type, o.Criteria = "2_color_scale", "="
			o.MinType, o.MaxType = scaleType(first.K), scaleType(last.K)
			o.MinValue, o.MaxValue, o.MinColor, o.MaxColor = first.V, last.V, first.C, last.C
			if len(c.Scale) > 2 {
				mid := c.Scale[1]
				o.Type, o.MidType, o.MidValue, o.MidColor = "3_color_scale", scaleType(mid.K), mid.V, mid.C
			}
		default:
			continue
		}
		if c.Kind != "scale" && c.Look != nil {
			st := &excelize.Style{}
			if c.Look.Bg != "" {
				st.Fill = excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{c.Look.Bg}}
			}
			if c.Look.Fg != "" || c.Look.B || c.Look.I || c.Look.U || c.Look.St {
				st.Font = &excelize.Font{Color: c.Look.Fg, Bold: c.Look.B, Italic: c.Look.I, Strike: c.Look.St}
				if c.Look.U {
					st.Font.Underline = "single"
				}
			}
			id, err := f.NewConditionalStyle(st)
			if err != nil {
				return err
			}
			o.Format = &id
		}
		if err := f.SetConditionalFormat(sheet, rng, []excelize.ConditionalFormatOptions{o}); err != nil {
			return fmt.Errorf("sheets: xlsx rule %s: %w", c.ID, err)
		}
	}
	for _, v := range g.Valid {
		dv := excelize.NewDataValidation(true)
		dv.SetSqref(strings.ReplaceAll(v.Range, " ", ""))
		var err error
		switch v.Kind {
		case "list":
			err = dv.SetDropList(v.Items)
		case "listrange":
			dv.SetSqrefDropList(strings.TrimPrefix(v.V1, "="))
		case "checkbox":
			on, off := v.Checked, v.Off
			if on == "" {
				on = "TRUE"
			}
			if off == "" {
				off = "FALSE"
			}
			err = dv.SetDropList([]string{on, off})
		case "number":
			t := excelize.DataValidationTypeDecimal
			err = dv.SetRange(numArg(v.V1), numArg(v.V2), t, dvOp(v.Op))
		case "date":
			err = dv.SetRange(v.V1, v.V2, excelize.DataValidationTypeDate, dvOp(v.Op))
		case "text":
			dv.Type, dv.Formula1 = "custom", textRule(v)
		case "email":
			dv.Type, dv.Formula1 = "custom", `ISNUMBER(FIND("@",`+firstCell(v.Range)+`))`
		case "url":
			dv.Type, dv.Formula1 = "custom", `OR(LEFT(`+firstCell(v.Range)+`,7)="http://",LEFT(`+firstCell(v.Range)+`,8)="https://")`
		case "custom":
			dv.Type, dv.Formula1 = "custom", strings.TrimPrefix(v.V1, "=")
		default:
			continue
		}
		if err != nil {
			continue // a rule Excel cannot hold in this form is left out of the file, not the whole file
		}
		if v.NoDrop {
			dv.ShowDropDown = true // in the file format this flag hides the arrow
		}
		if v.Help != "" {
			style := excelize.DataValidationErrorStyleWarning
			if v.Strict {
				style = excelize.DataValidationErrorStyleStop
			}
			dv.SetError(style, "", v.Help)
		} else if v.Strict {
			dv.ShowErrorMessage, dv.ErrorStyle = true, strPtr("stop")
		}
		if err := f.AddDataValidation(sheet, dv); err != nil {
			return fmt.Errorf("sheets: xlsx validation %s: %w", v.ID, err)
		}
	}
	return nil
}

func strPtr(s string) *string { return &s }

func scaleType(k string) string {
	switch k {
	case "min", "max", "num", "percent", "percentile":
		return k
	}
	return "min"
}

func numArg(s string) any {
	if f, err := strconv.ParseFloat(strings.TrimSpace(s), 64); err == nil {
		return f
	}
	return strings.TrimSpace(s)
}

func dvOp(op string) excelize.DataValidationOperator {
	switch op {
	case "gt":
		return excelize.DataValidationOperatorGreaterThan
	case "gte":
		return excelize.DataValidationOperatorGreaterThanOrEqual
	case "lt":
		return excelize.DataValidationOperatorLessThan
	case "lte":
		return excelize.DataValidationOperatorLessThanOrEqual
	case "ne":
		return excelize.DataValidationOperatorNotEqual
	case "nbetween":
		return excelize.DataValidationOperatorNotBetween
	case "eq":
		return excelize.DataValidationOperatorEqual
	}
	return excelize.DataValidationOperatorBetween
}

func firstCell(rng string) string {
	r := strings.ToUpper(strings.ReplaceAll(strings.SplitN(rng, ",", 2)[0], "$", ""))
	return strings.SplitN(r, ":", 2)[0]
}

func textRule(v Valid) string {
	c, q := firstCell(v.Range), `"`+strings.ReplaceAll(v.V1, `"`, `""`)+`"`
	switch v.Op {
	case "ncontains":
		return "ISERROR(SEARCH(" + q + "," + c + "))"
	case "eq":
		return c + "=" + q
	}
	return "ISNUMBER(SEARCH(" + q + "," + c + "))"
}

// readRules brings the conditional formats and validations of a sheet of a file onto the tab.
func readRules(f *excelize.File, sheet string, g *Grid) {
	if cfs, err := f.GetConditionalFormats(sheet); err == nil {
		var keys []string
		for k := range cfs {
			keys = append(keys, k)
		}
		sortStrings(keys)
		n := 0
		for _, rng := range keys {
			for _, o := range cfs[rng] {
				r := CondRule{ID: "x" + strconv.Itoa(n), Range: strings.ReplaceAll(rng, " ", ","), Stop: o.StopIfTrue}
				n++
				ok := true
				switch o.Type {
				case "cell":
					switch o.Criteria {
					case "between":
						r.Kind, r.V1, r.V2 = "between", o.MinValue, o.MaxValue
					case "not between":
						r.Kind, r.V1, r.V2 = "nbetween", o.MinValue, o.MaxValue
					default:
						k, has := cfBack[o.Criteria]
						r.Kind, r.V1, ok = k, o.Value, has
					}
				case "text":
					k := map[string]string{"containing": "contains", "not containing": "ncontains", "begins with": "begins", "ends with": "ends"}[o.Criteria]
					r.Kind, r.V1, ok = k, o.Value, k != ""
				case "time_period":
					w := map[string]string{"today": "today", "tomorrow": "tomorrow", "yesterday": "yesterday", "last 7 days": "week"}[o.Criteria]
					r.Kind, r.V1, ok = "dateis", w, w != ""
				case "blanks":
					r.Kind = "empty"
				case "no_blanks":
					r.Kind = "nempty"
				case "formula":
					r.Kind, r.V1 = "formula", "="+strings.TrimPrefix(o.Criteria, "=")
				case "2_color_scale", "3_color_scale":
					r.Kind = "scale"
					r.Scale = []Stop{{K: o.MinType, V: o.MinValue, C: normHex(o.MinColor)}}
					if o.Type == "3_color_scale" {
						r.Scale = append(r.Scale, Stop{K: o.MidType, V: o.MidValue, C: normHex(o.MidColor)})
					}
					r.Scale = append(r.Scale, Stop{K: o.MaxType, V: o.MaxValue, C: normHex(o.MaxColor)})
				default:
					ok = false
				}
				if !ok || r.Kind == "" || len(g.Cond) >= 200 {
					continue
				}
				if o.Format != nil && r.Kind != "scale" {
					r.Look = dxfLook(f, *o.Format)
				}
				g.Cond = append(g.Cond, r)
			}
		}
	}
	if dvs, err := f.GetDataValidations(sheet); err == nil {
		for i, d := range dvs {
			v := Valid{ID: "v" + strconv.Itoa(i), Range: strings.ReplaceAll(d.Sqref, " ", ","), Strict: d.ErrorStyle == nil || *d.ErrorStyle == "stop", NoDrop: d.ShowDropDown}
			if d.Error != nil {
				v.Help = *d.Error
			}
			if d.ShowErrorMessage == false && d.ErrorStyle == nil {
				v.Strict = false
			}
			switch d.Type {
			case "list":
				f1 := strings.TrimSpace(d.Formula1)
				if strings.HasPrefix(f1, `"`) {
					v.Kind, v.Items = "list", splitItems(strings.Trim(f1, `"`))
				} else {
					v.Kind, v.V1 = "listrange", "="+strings.TrimPrefix(f1, "=")
				}
			case "whole", "decimal":
				v.Kind, v.Op, v.V1, v.V2 = "number", dvBack(d.Operator), d.Formula1, d.Formula2
			case "date":
				v.Kind, v.Op, v.V1, v.V2 = "date", dvBack(d.Operator), d.Formula1, d.Formula2
			case "custom":
				v.Kind, v.V1 = "custom", "="+strings.TrimPrefix(d.Formula1, "=")
			default:
				continue
			}
			if len(g.Valid) < 200 {
				g.Valid = append(g.Valid, v)
			}
		}
	}
}

func splitItems(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func dvBack(op string) string {
	switch op {
	case "greaterThan":
		return "gt"
	case "greaterThanOrEqual":
		return "gte"
	case "lessThan":
		return "lt"
	case "lessThanOrEqual":
		return "lte"
	case "notEqual":
		return "ne"
	case "notBetween":
		return "nbetween"
	case "equal":
		return "eq"
	}
	return "between"
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

// dxfLook reads the look of a conditional style back from the file.
func dxfLook(f *excelize.File, id int) *Format {
	st, err := f.GetConditionalStyle(id)
	if err != nil || st == nil {
		return nil
	}
	l := &Format{}
	if len(st.Fill.Color) > 0 {
		l.Bg = normHex(st.Fill.Color[0])
	}
	if st.Font != nil {
		l.Fg, l.B, l.I, l.St = normHex(st.Font.Color), st.Font.Bold, st.Font.Italic, st.Font.Strike
		l.U = st.Font.Underline != ""
	}
	if *l == (Format{}) {
		return nil
	}
	return l
}

func normHex(c string) string {
	c = strings.TrimPrefix(strings.ToLower(c), "#")
	if len(c) == 8 {
		c = c[2:]
	}
	if len(c) == 6 {
		return "#" + c
	}
	return ""
}
