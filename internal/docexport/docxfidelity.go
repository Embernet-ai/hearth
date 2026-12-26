package docexport

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// What a Word file says about how a paragraph and a run look lives in three places: on the paragraph or run itself, in the style it names (and the
// styles that style is based on), and in the document defaults. The reader below folds all three into the one answer the editor stores, so a heading
// that gets its font, colour and spacing from its style opens looking the way Word showed it.

type dxStyle struct {
	typ, basedOn string
	def          bool
	ppr, rpr     *el
}

type dxStyles struct {
	by       map[string]*dxStyle
	defPPr   *el
	defRPr   *el
	defParaS string // the paragraph style a paragraph gets when it names none
}

func readStyles(root *el) *dxStyles {
	s := &dxStyles{by: map[string]*dxStyle{}}
	if root == nil {
		return s
	}
	if dd := root.find("docDefaults"); dd != nil {
		s.defPPr = dd.find("pPrDefault").find("pPr")
		s.defRPr = dd.find("rPrDefault").find("rPr")
	}
	for _, e := range root.all("style") {
		st := &dxStyle{typ: e.a("type"), basedOn: e.find("basedOn").a("val"), def: e.a("default") == "1" || e.a("default") == "true", ppr: e.find("pPr"), rpr: e.find("rPr")}
		s.by[e.a("styleId")] = st
		if st.def && st.typ == "paragraph" {
			s.defParaS = e.a("styleId")
		}
	}
	return s
}

// chain lists a style and the styles it is based on, nearest first.
func (s *dxStyles) chain(id string) []*dxStyle {
	var out []*dxStyle
	seen := map[string]bool{}
	for id != "" && !seen[id] && len(out) < 12 {
		seen[id] = true
		st := s.by[id]
		if st == nil {
			break
		}
		out = append(out, st)
		id = st.basedOn
	}
	return out
}

// rprFor merges the run properties of a run: its own, its character style, its paragraph's style chain and the document defaults. A property the
// nearer one sets wins.
func (s *dxStyles) rprFor(own *el, paraStyle, runStyle string) *el {
	if s == nil {
		return own
	}
	merged := &el{name: "rPr", attr: map[string]string{}}
	have := map[string]bool{}
	add := func(src *el) {
		if src == nil {
			return
		}
		for _, k := range src.kids {
			if k.name == "#text" || k.name == "rStyle" || have[k.name] {
				continue
			}
			have[k.name] = true
			merged.kids = append(merged.kids, k)
		}
	}
	add(own)
	for _, st := range s.chain(runStyle) {
		add(st.rpr)
	}
	ps := paraStyle
	if ps == "" {
		ps = s.defParaS
	}
	for _, st := range s.chain(ps) {
		add(st.rpr)
	}
	add(s.defRPr)
	if len(merged.kids) == 0 {
		return own
	}
	return merged
}

// pprAttr finds one attribute of one paragraph property (spacing/line, ind/left) on the paragraph, then its style chain, then the defaults.
func (s *dxStyles) pprAttr(own *el, style, tag, attr string) (string, bool) {
	if e := own.find(tag); e != nil {
		if v, ok := e.attr[attr]; ok {
			return v, true
		}
	}
	if s == nil {
		return "", false
	}
	st := style
	if st == "" {
		st = s.defParaS
	}
	for _, x := range s.chain(st) {
		if e := x.ppr.find(tag); e != nil {
			if v, ok := e.attr[attr]; ok {
				return v, true
			}
		}
	}
	if e := s.defPPr.find(tag); e != nil {
		if v, ok := e.attr[attr]; ok {
			return v, true
		}
	}
	return "", false
}

func atof(v string) (float64, bool) {
	f, err := strconv.ParseFloat(v, 64)
	return f, err == nil
}

// paraLayout turns the indent, line spacing and the space around a paragraph into the attributes the editor keeps: inches for the indents, a multiple
// of the type size for the line height, points for the space before and after.
func (s *dxStyles) paraLayout(ppr *el, style string, list bool, attrs map[string]any) {
	r2 := func(f float64) float64 { return math.Round(f*100) / 100 }
	if !list {
		left, hasL := s.pprAttr(ppr, style, "ind", "left")
		if !hasL {
			left, hasL = s.pprAttr(ppr, style, "ind", "start")
		}
		right, hasR := s.pprAttr(ppr, style, "ind", "right")
		if !hasR {
			right, hasR = s.pprAttr(ppr, style, "ind", "end")
		}
		first, hasF := s.pprAttr(ppr, style, "ind", "firstLine")
		hang, hasH := s.pprAttr(ppr, style, "ind", "hanging")
		l, _ := atof(left)
		if hasL && l > 0 {
			attrs["indent"] = r2(l / twip)
		}
		if hasR {
			if v, ok := atof(right); ok && v > 0 {
				attrs["rightIndent"] = r2(v / twip)
			}
		}
		switch {
		case hasH:
			if h, ok := atof(hang); ok && h > 0 {
				attrs["firstLine"] = r2(math.Max(0, (l-h)/twip))
			}
		case hasF:
			if f, ok := atof(first); ok && f > 0 {
				attrs["firstLine"] = r2((l + f) / twip)
			}
		}
	}
	if rule, _ := s.pprAttr(ppr, style, "spacing", "lineRule"); rule == "" || rule == "auto" {
		if line, ok := s.pprAttr(ppr, style, "spacing", "line"); ok {
			if v, ok := atof(line); ok && v >= 120 && v <= 1440 && math.Abs(v-240) > 1 {
				attrs["lineHeight"] = r2(v / 240)
			}
		}
	}
	if b, ok := s.pprAttr(ppr, style, "spacing", "before"); ok {
		if v, ok := atof(b); ok && v > 0 {
			attrs["spaceBefore"] = r2(v / 20)
		}
	}
	if a, ok := s.pprAttr(ppr, style, "spacing", "after"); ok {
		if v, ok := atof(a); ok && v > 0 {
			attrs["spaceAfter"] = r2(v / 20)
		}
	}
}

// paraSpacing writes the paragraph properties Documents keeps for layout, in the order WordprocessingML wants them: spacing, then the indents.
func paraSpacing(n *Node) string {
	var s strings.Builder
	lh, hasLH := n.Attrs["lineHeight"].(float64)
	sb, hasSB := n.Attrs["spaceBefore"].(float64)
	sa, hasSA := n.Attrs["spaceAfter"].(float64)
	if (hasLH && lh > 0) || (hasSB && sb >= 0) || (hasSA && sa >= 0) {
		s.WriteString("<w:spacing")
		if hasSB && sb >= 0 {
			fmt.Fprintf(&s, ` w:before="%d"`, int(math.Round(sb*20)))
		}
		if hasSA && sa >= 0 {
			fmt.Fprintf(&s, ` w:after="%d"`, int(math.Round(sa*20)))
		}
		if hasLH && lh > 0 {
			fmt.Fprintf(&s, ` w:line="%d" w:lineRule="auto"`, int(math.Round(lh*240)))
		}
		s.WriteString("/>")
	}
	ind, hasI := n.Attrs["indent"].(float64)
	ri, hasR := n.Attrs["rightIndent"].(float64)
	fl, hasF := n.Attrs["firstLine"].(float64)
	if (hasI && ind > 0) || (hasR && ri > 0) || hasF {
		s.WriteString("<w:ind")
		left := 0.0
		if hasI && ind > 0 {
			left = ind
			fmt.Fprintf(&s, ` w:left="%d"`, int(math.Round(ind*twip)))
		}
		if hasR && ri > 0 {
			fmt.Fprintf(&s, ` w:right="%d"`, int(math.Round(ri*twip)))
		}
		if hasF {
			if d := fl - left; d >= 0 {
				fmt.Fprintf(&s, ` w:firstLine="%d"`, int(math.Round(d*twip)))
			} else {
				fmt.Fprintf(&s, ` w:hanging="%d"`, int(math.Round(-d*twip)))
			}
		}
		s.WriteString("/>")
	}
	return s.String()
}

// drawing reads a picture or a text box out of a run. A picture keeps its size on the line and the way text runs around it; a text box gives its
// paragraphs to the document, after the paragraph it sat in.
func (d *docxIn) drawing(c *el, out *[]*Node) {
	if tb := c.deep("txbxContent"); tb != nil {
		sub := &docxIn{b: d.b, files: d.files, rels: d.rels, styles: d.styles, numFmt: d.numFmt, notes: d.notes, sty: d.sty, contentIn: d.contentIn}
		d.extra = append(d.extra, sub.blocks(tb)...)
		return
	}
	blip := c.deep("blip")
	if blip == nil {
		return
	}
	target := d.rel(blip.a("embed"))
	if target == "" {
		return
	}
	data, ok := d.files[target]
	if !ok {
		return
	}
	alt, name := "", ""
	if dp := c.deep("docPr"); dp != nil {
		alt, name = dp.a("descr"), dp.a("name")
	}
	img := d.b.picture(pathBase(target), "", data)
	if img == nil {
		return
	}
	if alt != "" {
		img.Attrs["alt"] = alt
	} else if name != "" && !strings.HasPrefix(name, "Picture") {
		img.Attrs["alt"] = name
	}
	if ext := c.deep("extent"); ext != nil && d.contentIn > 0 {
		if cx, ok := atof(ext.a("cx")); ok && cx > 0 {
			pct := math.Round(cx/emuIn/d.contentIn*1000) / 10
			if pct >= 1 {
				img.Attrs["width"] = strconv.FormatFloat(math.Min(pct, 100), 'f', -1, 64) + "%"
			}
		}
	}
	if an := c.find("anchor"); an != nil {
		wrap := "front"
		switch {
		case an.find("wrapTopAndBottom") != nil:
			wrap = "break"
		case an.find("wrapSquare") != nil || an.find("wrapTight") != nil || an.find("wrapThrough") != nil:
			wrap = "left"
			if ph := an.find("positionH"); ph != nil {
				if al := ph.find("align"); al != nil && textOf(al) == "right" {
					wrap = "right"
				} else if off := ph.find("posOffset"); off != nil {
					// a picture set in the right half of the line wraps on the right
					if v, ok := atof(textOf(off)); ok && d.contentIn > 0 && v/emuIn > d.contentIn/2 {
						wrap = "right"
					}
				}
			}
		case an.a("behindDoc") == "1":
			wrap = "behind"
		}
		img.Attrs["wrap"] = wrap
	}
	*out = append(*out, img)
}

func textOf(e *el) string {
	var s strings.Builder
	for _, k := range e.kids {
		s.WriteString(k.text)
	}
	return strings.TrimSpace(s.String())
}

func pathBase(p string) string {
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[i+1:]
	}
	return p
}

// contentWidthOf is the inches between the margins of a section, Letter with one inch margins when it says nothing.
func contentWidthOf(sect *el) float64 {
	w, l, r := 8.5, 1.0, 1.0
	if sz := sect.find("pgSz"); sz != nil {
		if v, ok := atof(sz.a("w")); ok && v > 0 {
			w = v / twip
		}
	}
	if m := sect.find("pgMar"); m != nil {
		if v, ok := atof(m.a("left")); ok && v >= 0 {
			l = v / twip
		}
		if v, ok := atof(m.a("right")); ok && v >= 0 {
			r = v / twip
		}
	}
	if w-l-r < 1 {
		return 6.5
	}
	return w - l - r
}
