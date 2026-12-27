//go:build !(js && wasm)

package sheets

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"html"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/Embernet-ai/hearth/internal/opc"
)

// A workbook the user edited is written from the workbook, which holds the cells, the looks, the charts and pictures and the rules. What Excel keeps beyond
// that, the tables, the comments, the page setup, headers and footers, protection, print ranges and other defined names, the file's properties and its
// theme, is not in the workbook. carryXLSX puts each of them back from the file the workbook was read from, part by part, so an edit costs the file none of them.

var (
	// the order the parts of a worksheet go in, which is what Excel reads them by
	sheetOrder = []string{"sheetPr", "dimension", "sheetViews", "sheetFormatPr", "cols", "sheetData", "sheetCalcPr", "sheetProtection", "protectedRanges", "scenarios", "autoFilter", "sortState", "dataConsolidate", "customSheetViews", "mergeCells", "phoneticPr", "conditionalFormatting", "dataValidations", "hyperlinks", "printOptions", "pageMargins", "pageSetup", "headerFooter", "rowBreaks", "colBreaks", "customProperties", "cellWatches", "ignoredErrors", "smartTags", "drawing", "legacyDrawing", "legacyDrawingHF", "drawingHF", "picture", "oleObjects", "controls", "webPublishItems", "tableParts", "extLst"}
	// the parts of a worksheet the file's own replace the workbook's
	sheetCarried = []string{"sheetProtection", "protectedRanges", "printOptions", "pageMargins", "pageSetup", "headerFooter", "rowBreaks", "colBreaks", "customProperties", "ignoredErrors", "legacyDrawing", "legacyDrawingHF", "tableParts"}

	reRIDAttr   = regexp.MustCompile(`\br:id="([^"]+)"`)
	reSheetTag  = regexp.MustCompile(`<sheet\b[^>]*>`)
	reDefName   = regexp.MustCompile(`(?s)<definedName\b[^>]*>.*?</definedName>`)
	reAttrName  = regexp.MustCompile(`\bname="([^"]*)"`)
	reAttrRIDW  = regexp.MustCompile(`\br:id="([^"]*)"`)
	reLocalID   = regexp.MustCompile(`\blocalSheetId="(\d+)"`)
	reTableCol  = regexp.MustCompile(`<tableColumn\b[^>]*\bname="([^"]*)"`)
	reTableRef  = regexp.MustCompile(`<table\b[^>]*\bref="([^"]+)"`)
	reHdrRows   = regexp.MustCompile(`<table\b[^>]*\bheaderRowCount="(\d+)"`)
	reLastDigit = regexp.MustCompile(`^(.*?)(\d+)(\.[A-Za-z]+)?$`)
)

// sheetParts maps each tab's name to its part, for a workbook package, in the order of the workbook.
func sheetParts(P *opc.Pkg) (names []string, parts map[string]string) {
	parts = map[string]string{}
	wb := P.Read("xl/workbook.xml")
	rels := map[string]string{}
	for _, r := range opc.ParseRels(P.Read("xl/_rels/workbook.xml.rels")) {
		rels[r.ID] = opc.Target("xl/workbook.xml", r.Target)
	}
	for _, m := range reSheetTag.FindAll(wb, -1) {
		n, id := reAttrName.FindSubmatch(m), reAttrRIDW.FindSubmatch(m)
		if n == nil || id == nil {
			continue
		}
		name := html.UnescapeString(string(n[1]))
		names = append(names, name)
		parts[name] = rels[string(id[1])]
	}
	return
}

// topSpans gives the places of the children of the root element of a part, with their names.
func topSpans(x []byte) (spans [][2]int, names []string) {
	dec := xml.NewDecoder(strings.NewReader(string(x)))
	dec.Strict = false
	depth, start := 0, 0
	for {
		before := int(dec.InputOffset())
		tok, err := dec.Token()
		if err != nil {
			return
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			if depth == 2 {
				start = before
				names = append(names, t.Name.Local)
			}
		case xml.EndElement:
			if depth == 2 {
				spans = append(spans, [2]int{start, int(dec.InputOffset())})
			}
			depth--
		}
	}
}

func orderOf(name string) int {
	for i, n := range sheetOrder {
		if n == name {
			return i
		}
	}
	return len(sheetOrder)
}

type xlsxCarry struct {
	S, G    *opc.Pkg
	tabs    map[string]*Grid
	orig    map[string]*Grid // the workbook's tabs as the file has them, by name
	out     map[string][]byte
	ctAdd   []string
	used    map[string]bool
	brought map[string]string // a part of the file taken along, to the name it has in the written package
}

// freeName is a part name the written package does not have yet, as near the given one as numbering allows.
func (c *xlsxCarry) freeName(p string) string {
	taken := func(n string) bool { return c.G.Has(n) || c.out[n] != nil || c.used[n] }
	if !taken(p) {
		return p
	}
	m := reLastDigit.FindStringSubmatch(p)
	if m == nil {
		return p + "x"
	}
	n, _ := strconv.Atoi(m[2])
	for i := n + 1; ; i++ {
		if q := m[1] + strconv.Itoa(i) + m[3]; !taken(q) {
			return q
		}
	}
}

// contentType is the entry that gives a part of the file its content type, as the file has it.
func (c *xlsxCarry) contentType(part string) string {
	ct := string(c.S.Read("[Content_Types].xml"))
	if m := regexp.MustCompile(`<Override\b[^>]*PartName="/` + regexp.QuoteMeta(part) + `"[^>]*ContentType="([^"]+)"`).FindStringSubmatch(ct); m != nil {
		return opc.Override(part, m[1])
	}
	if m := regexp.MustCompile(`<Override\b[^>]*ContentType="([^"]+)"[^>]*PartName="/` + regexp.QuoteMeta(part) + `"`).FindStringSubmatch(ct); m != nil {
		return opc.Override(part, m[1])
	}
	ext := strings.TrimPrefix(path.Ext(part), ".")
	if m := regexp.MustCompile(`<Default\b[^>]*Extension="(?i:` + regexp.QuoteMeta(ext) + `)"[^>]*ContentType="([^"]+)"`).FindStringSubmatch(ct); m != nil {
		return opc.Override(part, m[1])
	}
	return ""
}

// bring copies a part of the file, and what it leads to, into the written package under a free name, and returns the name.
func (c *xlsxCarry) bring(part string) (string, bool) {
	if n, ok := c.brought[part]; ok {
		return n, true
	}
	b := c.S.Read(part)
	ct := c.contentType(part)
	if b == nil || ct == "" {
		return "", false
	}
	name := c.freeName(part)
	c.used[name] = true
	c.brought[part] = name
	c.out[name] = b
	c.ctAdd = append(c.ctAdd, strings.Replace(ct, "/"+part+":", "/"+name+":", 1))
	if rels := c.S.Read(opc.RelsName(part)); rels != nil {
		var keep []opc.Rel
		for _, r := range opc.ParseRels(rels) {
			if r.Mode == "External" {
				keep = append(keep, r)
				continue
			}
			t := opc.Target(part, r.Target)
			if c.G.Has(t) && bytes.Equal(c.G.Read(t), c.S.Read(t)) { // a part the written package has as the file has it stands for the file's
				r.Target = opc.RelPath(path.Dir(name), t)
				keep = append(keep, r)
				continue
			}
			if n, ok := c.bring(t); ok {
				r.Target = opc.RelPath(path.Dir(name), n)
				keep = append(keep, r)
			}
		}
		c.out[opc.RelsName(name)] = []byte(opc.RelsXML(keep))
	}
	return name, true
}

// tableFits is whether a table of the file still matches the sheet it is on: its header cells say what its columns are called.
func (c *xlsxCarry) tableFits(tab *Grid, table []byte) bool {
	if tab == nil {
		return false
	}
	if m := reHdrRows.FindSubmatch(table); m != nil && string(m[1]) == "0" {
		return true
	}
	ref := reTableRef.FindSubmatch(table)
	if ref == nil {
		return false
	}
	a, b, ok := strings.Cut(string(ref[1]), ":")
	if !ok {
		return false
	}
	r1, c1, ok1 := ParseAddr(a)
	_, c2, ok2 := ParseAddr(b)
	if !ok1 || !ok2 {
		return false
	}
	cols := reTableCol.FindAllSubmatch(table, -1)
	if len(cols) != c2-c1+1 {
		return false
	}
	for i, m := range cols {
		cell := tab.Cells[Addr(r1, c1+i)]
		if cell == nil || cell.V != html.UnescapeString(string(m[1])) {
			return false
		}
	}
	return true
}

func (c *xlsxCarry) sheet(name, sp, gp string) {
	sx, gx := c.S.Read(sp), c.G.Read(gp)
	if sx == nil || gx == nil {
		return
	}
	srels := map[string]opc.Rel{}
	for _, r := range opc.ParseRels(c.S.Read(opc.RelsName(sp))) {
		srels[r.ID] = r
	}
	grels := opc.ParseRels(c.G.Read(opc.RelsName(gp)))
	gset := map[string]bool{}
	for _, r := range grels {
		gset[r.ID] = true
	}
	next := 0
	newID := func() string {
		for {
			next++
			if id := "rIdKept" + strconv.Itoa(next); !gset[id] {
				gset[id] = true
				return id
			}
		}
	}
	// the pivot tables of the sheet are relationships of their own, which the cache of each goes with
	pivots := false
	for _, r := range srels {
		if strings.HasSuffix(r.Type, "/pivotTable") && r.Mode != "External" {
			if n, ok := c.bring(opc.Target(sp, r.Target)); ok {
				grels = append(grels, opc.Rel{ID: newID(), Type: r.Type, Target: opc.RelPath(path.Dir(gp), n)})
				pivots = true
			}
		}
	}
	// the file's own parts of this sheet
	sSpans, sNames := topSpans(sx)
	carried := append([]string{}, sheetCarried...)
	if c.drawingKept(name) { // the charts and pictures are the file's own while the workbook has not changed them
		carried = append(carried, "drawing")
	}
	want := map[string]string{}
	for i, n := range sNames {
		for _, k := range carried {
			if n == k {
				want[n] = string(sx[sSpans[i][0]:sSpans[i][1]])
			}
		}
	}
	if len(want) == 0 {
		if pivots {
			c.out[opc.RelsName(gp)] = []byte(opc.RelsXML(grels))
		}
		return
	}
	// a piece that leads to another part of the file takes that part along, and a table that no longer matches its sheet stays behind
	for _, k := range carried {
		raw, ok := want[k]
		if !ok {
			continue
		}
		if k == "tableParts" { // the tables that still match their sheet are kept one by one
			if raw = c.fittingTables(name, sp, sx, srels, &grels, newID, raw); raw == "" {
				delete(want, k)
				continue
			}
			want[k] = raw
			continue
		}
		var failed bool
		raw = reRIDAttr.ReplaceAllStringFunc(raw, func(m string) string {
			r, ok := srels[reRIDAttr.FindStringSubmatch(m)[1]]
			if !ok || r.Mode == "External" {
				failed = !ok
				return m
			}
			part := opc.Target(sp, r.Target)
			n, ok := c.bring(part)
			if !ok {
				failed = true
				return m
			}
			id := newID()
			grels = append(grels, opc.Rel{ID: id, Type: r.Type, Target: opc.RelPath(path.Dir(gp), n)})
			return `r:id="` + id + `"`
		})
		if failed {
			delete(want, k)
			continue
		}
		want[k] = raw
	}
	// the comments of the sheet are a relationship of their own, which the legacy drawing's pictures of the comment boxes go with
	if _, ok := want["legacyDrawing"]; ok {
		for _, r := range srels {
			if strings.HasSuffix(r.Type, "/comments") {
				if n, ok := c.bring(opc.Target(sp, r.Target)); ok {
					grels = append(grels, opc.Rel{ID: newID(), Type: r.Type, Target: opc.RelPath(path.Dir(gp), n)})
				}
			}
		}
	}
	// put them in the written sheet, in the place the schema gives each
	gSpans, gNames := topSpans(gx)
	var b strings.Builder
	last := 0
	insertAt := func(order int) int {
		for i, n := range gNames {
			if orderOf(n) > order {
				return gSpans[i][0]
			}
		}
		return strings.LastIndex(string(gx), "</worksheet>")
	}
	type edit struct {
		from, to int
		text     string
	}
	var edits []edit
	for i, n := range gNames { // the workbook's own version of a piece the file has goes
		if _, ok := want[n]; ok {
			edits = append(edits, edit{gSpans[i][0], gSpans[i][1], ""})
		}
	}
	if _, ok := want["drawing"]; ok { // the workbook's own drawing and what it holds is replaced, and the parts of it go with it
		kept := grels[:0:0]
		for _, r := range grels {
			if !strings.HasSuffix(r.Type, "/drawing") || strings.HasPrefix(r.ID, "rIdKept") {
				kept = append(kept, r)
			}
		}
		grels = kept
	}
	for _, k := range sheetOrder {
		raw, ok := want[k]
		if !ok {
			continue
		}
		edits = append(edits, edit{insertAt(orderOf(k)), insertAt(orderOf(k)), raw})
	}
	// apply from the front: removals first at their place, then insertions, each in file order
	sortEdits := func() {
		for i := 1; i < len(edits); i++ {
			for j := i; j > 0 && (edits[j].from < edits[j-1].from || (edits[j].from == edits[j-1].from && edits[j].to < edits[j-1].to)); j-- {
				edits[j], edits[j-1] = edits[j-1], edits[j]
			}
		}
	}
	sortEdits()
	for _, e := range edits {
		if e.from < last {
			continue
		}
		b.WriteString(string(gx[last:e.from]))
		b.WriteString(e.text)
		last = e.to
	}
	b.WriteString(string(gx[last:]))
	out := b.String()
	if !strings.Contains(out[:min(len(out), 600)], `xmlns:r=`) && strings.Contains(out, ` r:id="`) {
		out = strings.Replace(out, "<worksheet ", `<worksheet xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" `, 1)
	}
	c.out[gp] = []byte(out)
	c.out[opc.RelsName(gp)] = []byte(opc.RelsXML(grels))
}

// fittingTables writes the tableParts piece for the tables of a sheet that still match it.
func (c *xlsxCarry) fittingTables(name, sp string, sx []byte, srels map[string]opc.Rel, grels *[]opc.Rel, newID func() string, raw string) string {
	var kept []string
	for _, m := range regexp.MustCompile(`<tablePart\b[^>]*>`).FindAllString(raw, -1) {
		id := reRIDAttr.FindStringSubmatch(m)
		if id == nil {
			continue
		}
		r, ok := srels[id[1]]
		if !ok {
			continue
		}
		part := opc.Target(sp, r.Target)
		if !c.tableFits(c.tabs[name], c.S.Read(part)) {
			continue
		}
		n, ok := c.bring(part)
		if !ok {
			continue
		}
		nid := newID()
		*grels = append(*grels, opc.Rel{ID: nid, Type: r.Type, Target: opc.RelPath(path.Dir(spOf(c, name)), n)})
		kept = append(kept, `<tablePart r:id="`+nid+`"/>`)
	}
	if len(kept) == 0 {
		return ""
	}
	return `<tableParts count="` + strconv.Itoa(len(kept)) + `">` + strings.Join(kept, "") + `</tableParts>`
}

func spOf(c *xlsxCarry, name string) string {
	_, gp := sheetParts(c.G)
	return gp[name]
}

// workbook puts back the defined names the workbook did not write (print ranges and titles, and the file's own names) and the workbook protection.
func (c *xlsxCarry) workbook(sNames, gNames []string) {
	sx, gx := string(c.S.Read("xl/workbook.xml")), string(c.G.Read("xl/workbook.xml"))
	if sx == "" || gx == "" {
		return
	}
	have := map[string]bool{}
	for _, m := range reDefName.FindAllString(gx, -1) {
		have[defKey(m, gNames, sNames)] = true
	}
	gIdx := map[string]int{}
	for i, n := range gNames {
		gIdx[n] = i
	}
	var add strings.Builder
	for _, m := range reDefName.FindAllString(sx, -1) {
		if strings.Contains(m, "#REF!") {
			continue
		}
		if l := reLocalID.FindStringSubmatch(m); l != nil {
			i, _ := strconv.Atoi(l[1])
			if i >= len(sNames) {
				continue
			}
			j, ok := gIdx[sNames[i]]
			if !ok {
				continue
			}
			m = reLocalID.ReplaceAllString(m, `localSheetId="`+strconv.Itoa(j)+`"`)
		}
		if k := defKey(m, gNames, gNames); have[k] {
			continue
		} else {
			have[k] = true
		}
		add.WriteString(m)
	}
	if add.Len() > 0 {
		switch {
		case strings.Contains(gx, "</definedNames>"):
			gx = strings.Replace(gx, "</definedNames>", add.String()+"</definedNames>", 1)
		case strings.Contains(gx, "</sheets>"):
			gx = strings.Replace(gx, "</sheets>", "</sheets><definedNames>"+add.String()+"</definedNames>", 1)
		}
	}
	if m := regexp.MustCompile(`<workbookProtection\b[^>]*/>`).FindString(sx); m != "" && !strings.Contains(gx, "<workbookProtection") {
		if i := strings.Index(gx, "<bookViews"); i >= 0 {
			gx = gx[:i] + m + gx[i:]
		} else if i := strings.Index(gx, "<sheets>"); i >= 0 {
			gx = gx[:i] + m + gx[i:]
		}
	}
	if gx != string(c.G.Read("xl/workbook.xml")) {
		c.out["xl/workbook.xml"] = []byte(gx)
	}
}

func defKey(m string, _ []string, _ []string) string {
	n := reAttrName.FindStringSubmatch(m)
	l := reLocalID.FindStringSubmatch(m)
	k := ""
	if n != nil {
		k = n[1]
	}
	if l != nil {
		k += "@" + l[1]
	}
	return k
}

// carryXLSX writes the file's own tables, comments, page setup, protection, names, properties and theme onto the workbook the save wrote. tabs are the
// workbook's tabs by name. The file as written when anything cannot be read.
func carryXLSX(gen, cur []byte, tabs, orig map[string]*Grid) []byte {
	S, ok1 := opc.Open(cur)
	G, ok2 := opc.Open(gen)
	if !ok1 || !ok2 || !S.Has("xl/workbook.xml") || !G.Has("xl/workbook.xml") {
		return gen
	}
	c := &xlsxCarry{S: S, G: G, tabs: tabs, orig: orig, out: map[string][]byte{}, used: map[string]bool{}, brought: map[string]string{}}
	sNames, sParts := sheetParts(S)
	gNames, gParts := sheetParts(G)
	for _, n := range sNames {
		if gp, ok := gParts[n]; ok {
			c.sheet(n, sParts[n], gp)
		}
	}
	c.workbook(sNames, gNames)
	c.pivotCaches()
	// what describes the file: its properties and its theme
	for _, p := range []string{"docProps/core.xml", "docProps/app.xml", "xl/theme/theme1.xml"} {
		if S.Has(p) && G.Has(p) {
			c.out[p] = S.Read(p)
		}
	}
	grel := opc.ParseRels(G.Read("_rels/.rels"))
	haveType := map[string]bool{}
	for _, r := range grel {
		haveType[path.Base(r.Type)] = true
	}
	changed := false
	for _, r := range opc.ParseRels(S.Read("_rels/.rels")) {
		if k := path.Base(r.Type); (k == "custom-properties" || k == "thumbnail") && !haveType[k] && r.Mode != "External" {
			if n, ok := c.bring(r.Target); ok {
				grel = append(grel, opc.Rel{ID: "rIdKept" + k, Type: r.Type, Target: n})
				changed = true
			}
		}
	}
	if changed {
		c.out["_rels/.rels"] = []byte(opc.RelsXML(grel))
	}
	res, err := opc.Assemble(G, c.out, map[string]bool{}, c.ctAdd)
	if err != nil {
		return gen
	}
	return res
}

// drawingKept says whether the file's own drawing of a sheet stands for the charts and pictures the workbook has on it: the workbook's are the ones it read from the file.
func (c *xlsxCarry) drawingKept(name string) bool {
	now, was := c.tabs[name], c.orig[name]
	if now == nil || was == nil {
		return false
	}
	same := func(a, b any) bool {
		x, _ := json.Marshal(a)
		y, _ := json.Marshal(b)
		return bytes.Equal(x, y)
	}
	pics := func(g *Grid) map[string]string {
		m := map[string]string{}
		for k, cell := range g.Cells {
			if cell != nil && dataImageFormula.MatchString(cell.V) {
				m[k] = cell.V
			}
		}
		return m
	}
	return same(now.Charts, was.Charts) && same(now.Pics, was.Pics) && same(pics(now), pics(was))
}

var rePivotCache = regexp.MustCompile(`(?s)<pivotCaches>.*?</pivotCaches>`)
var rePivotCacheOne = regexp.MustCompile(`<pivotCache\b[^>]*?(?:/>|>\s*</pivotCache>)`)

// pivotCaches puts the file's list of pivot caches into the written workbook, for the caches the pivot tables carried over use.
func (c *xlsxCarry) pivotCaches() {
	sx := string(c.S.Read("xl/workbook.xml"))
	gx := string(c.G.Read("xl/workbook.xml"))
	if w := c.out["xl/workbook.xml"]; w != nil {
		gx = string(w)
	}
	list := rePivotCache.FindString(sx)
	if list == "" || strings.Contains(gx, "<pivotCaches>") || len(c.brought) == 0 {
		return
	}
	srels := map[string]opc.Rel{}
	for _, r := range opc.ParseRels(c.S.Read("xl/_rels/workbook.xml.rels")) {
		srels[r.ID] = r
	}
	grels := opc.ParseRels(c.G.Read("xl/_rels/workbook.xml.rels"))
	taken := map[string]bool{}
	for _, r := range grels {
		taken[r.ID] = true
	}
	var kept strings.Builder
	for _, m := range rePivotCacheOne.FindAllString(list, -1) {
		id := reAttrRIDW.FindStringSubmatch(m)
		if id == nil {
			continue
		}
		r, ok := srels[id[1]]
		if !ok {
			continue
		}
		n, ok := c.brought[opc.Target("xl/workbook.xml", r.Target)]
		if !ok {
			continue
		}
		nid := "rIdKeptCache" + strconv.Itoa(len(grels))
		for taken[nid] {
			nid += "x"
		}
		taken[nid] = true
		grels = append(grels, opc.Rel{ID: nid, Type: r.Type, Target: opc.RelPath("xl", n)})
		kept.WriteString(reAttrRIDW.ReplaceAllString(m, `r:id="`+nid+`"`))
	}
	if kept.Len() == 0 {
		return
	}
	block := "<pivotCaches>" + kept.String() + "</pivotCaches>"
	switch {
	case strings.Contains(gx, "<extLst"):
		gx = strings.Replace(gx, "<extLst", block+"<extLst", 1)
	case strings.Contains(gx, "</workbook>"):
		gx = strings.Replace(gx, "</workbook>", block+"</workbook>", 1)
	default:
		return
	}
	if !strings.Contains(gx[:min(len(gx), 800)], "xmlns:r=") {
		gx = strings.Replace(gx, "<workbook ", `<workbook xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" `, 1)
	}
	c.out["xl/workbook.xml"] = []byte(gx)
	c.out["xl/_rels/workbook.xml.rels"] = []byte(opc.RelsXML(grels))
}
