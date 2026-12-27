package docexport

import (
	"bytes"
	"crypto/sha256"
	hx "encoding/hex"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/Embernet-ai/hearth/internal/opc"
)

// readImages serves the pictures of a file that was read, under the "import:N" names the reader gave them.
type readImages []Image

func (r readImages) Fetch(src string) ([]byte, string, bool) {
	n, ok := strings.CutPrefix(src, "import:")
	if !ok {
		return nil, "", false
	}
	i, err := strconv.Atoi(n)
	if err != nil || i < 0 || i >= len(r) {
		return nil, "", false
	}
	return r[i].Data, r[i].Type, true
}

var (
	reSectPr       = regexp.MustCompile(`(?s)<w:sectPr\b.*?</w:sectPr>`)
	reHFPart       = regexp.MustCompile(`^word/(header|footer)\w*\.xml$`)
	reStyleUse     = regexp.MustCompile(`<w:(?:pStyle|rStyle|tblStyle) w:val="([^"]+)"`)
	reStyleDef     = regexp.MustCompile(`(?s)<w:style\b[^>]*w:styleId="([^"]+)".*?</w:style>`)
	reAbsNum       = regexp.MustCompile(`(?s)<w:abstractNum\b.*?</w:abstractNum>`)
	reNumDef       = regexp.MustCompile(`(?s)<w:num\b[^>]*>.*?</w:num>`)
	reAbsID        = regexp.MustCompile(`w:abstractNumId="(\d+)"`)
	reAbsIDVal     = regexp.MustCompile(`<w:abstractNumId w:val="(\d+)"`)
	reNumIDAttr    = regexp.MustCompile(`w:numId="(\d+)"`)
	reNumIDUse     = regexp.MustCompile(`<w:numId w:val="(\d+)"/>`)
	reXMLRel       = regexp.MustCompile(`\br:(id|embed|link)="([^"]+)"`)
	reSettingsOpen = regexp.MustCompile(`<w:settings\b[^>]*>`)
	reSettingsZoom = regexp.MustCompile(`<w:zoom\b[^>]*/>`)
)

// DOCXOnto writes the document onto the Word file it was read from. The styles, theme, fonts, headers and footers, comments, custom parts and settings the
// edit did not touch go through byte for byte; the body, its lists, its footnotes and its pictures are written from the document. A source that is not
// a Word file is written as a new file.
func DOCXOnto(doc *Node, title string, imgs Images, src []byte) ([]byte, error) {
	gen, err := docxBuild(doc, title, imgs, true)
	if err != nil {
		return nil, err
	}
	S, ok := opc.Open(src)
	if !ok || !S.Has("word/document.xml") || !S.Has("word/_rels/document.xml.rels") || !S.Has("[Content_Types].xml") {
		return docxBuild(doc, title, imgs, false)
	}
	G, _ := opc.Open(gen)
	var B *opc.Pkg
	var plan *carryPlan
	if res, err := FromDOCX(src); err == nil {
		if bb, err := DOCX(res.Doc, title, readImages(res.Images)); err == nil {
			B, _ = opc.Open(bb)
		}
		known := map[string]bool{}
		for _, r := range opc.ParseRels(S.Read("word/_rels/document.xml.rels")) {
			known[r.ID] = true
		}
		plan = planCarry(res.Doc, doc, S.Read("word/document.xml"), known)
	}
	out := map[string][]byte{}
	remove := map[string]bool{}
	var ctAdd []string
	const wml = "application/vnd.openxmlformats-officedocument.wordprocessingml."
	docXML := plan.strip(string(G.Read("word/document.xml")))

	// the page setup, headers and footers: the file's own while the document's are what the file's gave
	srcDoc := string(S.Read("word/document.xml"))
	hfSame := B != nil
	if hfSame {
		gn, bn := 0, 0
		for _, nm := range G.Order {
			if reHFPart.MatchString(nm) {
				gn++
				if !bytes.Equal(G.Read(nm), B.Read(nm)) {
					hfSame = false
				}
			}
		}
		for _, nm := range B.Order {
			if reHFPart.MatchString(nm) {
				bn++
			}
		}
		hfSame = hfSame && gn == bn
	}
	gs, ss := reSectPr.FindAllString(docXML, -1), reSectPr.FindAllString(srcDoc, -1)
	keepHF := false
	if hfSame && len(gs) == len(ss) && len(gs) > 0 {
		bs := reSectPr.FindAllString(string(B.Read("word/document.xml")), -1)
		keepHF = len(bs) == len(gs)
		for i := 0; keepHF && i < len(gs); i++ {
			keepHF = gs[i] == bs[i]
		}
	}

	// relationships: the file's own, less what the old body used, plus what the new body uses
	srcRels := opc.ParseRels(S.Read("word/_rels/document.xml.rels"))
	genRels := opc.ParseRels(G.Read("word/_rels/document.xml.rels"))
	var rels []opc.Rel
	taken := map[string]bool{}
	kind := func(r opc.Rel) string { return path.Base(r.Type) }
	for _, r := range srcRels {
		switch kind(r) {
		case "hyperlink", "image", "oleObject", "chart", "diagramData", "diagramLayout", "diagramQuickStyle", "diagramColors", "package", "video", "audio":
			if plan == nil || !plan.rids[r.ID] { // the file's own relationship stays when a block carried over from the file uses it
				continue
			}
		case "header", "footer":
			if !keepHF {
				continue
			}
		}
		rels = append(rels, r)
		taken[r.ID] = true
	}
	has := func(k string) bool {
		for _, r := range rels {
			if kind(r) == k {
				return true
			}
		}
		return false
	}
	newID := func(want string) string {
		id := want
		for i := 1; taken[id]; i++ {
			id = want + "x" + strconv.Itoa(i)
		}
		taken[id] = true
		return id
	}
	remap := map[string]string{}
	for _, r := range genRels {
		switch kind(r) {
		case "hyperlink":
			if plan != nil && !strings.Contains(docXML, `"`+r.ID+`"`) {
				continue
			}
			id := newID(r.ID)
			remap[r.ID] = id
			rels = append(rels, opc.Rel{ID: id, Type: r.Type, Target: r.Target, Mode: r.Mode})
		case "image":
			if plan != nil && !strings.Contains(docXML, `"`+r.ID+`"`) {
				continue
			}
			data := G.Read(opc.Target("word/document.xml", r.Target))
			name := ""
			for _, nm := range S.Order { // a picture the file has already goes on as that part
				if strings.HasPrefix(nm, "word/media/") && bytes.Equal(S.Read(nm), data) {
					name = nm
					break
				}
			}
			if name == "" {
				sum := sha256.Sum256(data)
				name = "word/media/hearth-" + hx.EncodeToString(sum[:8]) + path.Ext(r.Target)
				if !S.Has(name) {
					out[name] = data
				}
				ctAdd = append(ctAdd, opc.Default(strings.TrimPrefix(path.Ext(name), ".")))
			}
			id := newID(r.ID)
			remap[r.ID] = id
			rels = append(rels, opc.Rel{ID: id, Type: r.Type, Target: opc.RelPath("word", name)})
		case "header", "footer":
			if !keepHF {
				id := newID(r.ID)
				remap[r.ID] = id
				rels = append(rels, opc.Rel{ID: id, Type: r.Type, Target: r.Target})
				nm := opc.Target("word/document.xml", r.Target)
				out[nm] = G.Read(nm)
				ctAdd = append(ctAdd, opc.Override(nm, wml+kind(r)+"+xml"))
			}
		}
	}
	if !keepHF { // the source's header parts go, and the document's own are named in its page setup
		for _, r := range srcRels {
			if k := kind(r); k == "header" || k == "footer" {
				remove[opc.Target("word/document.xml", r.Target)] = true
			}
		}
	}
	// the document's own references are renamed where the file's own ids would clash
	docXML = reXMLRel.ReplaceAllStringFunc(docXML, func(m string) string {
		sub := reXMLRel.FindStringSubmatch(m)
		if nw, ok := remap[sub[2]]; ok {
			return `r:` + sub[1] + `="` + nw + `"`
		}
		return m
	})
	if keepHF { // the file's own page setup refers to the file's own relationships, so it goes in after the renaming
		i := 0
		docXML = reSectPr.ReplaceAllStringFunc(docXML, func(string) string { i++; return ss[i-1] })
	}

	// styles: the file's own, with any a heading, list or quote in the body needs and the file lacks added
	stylesName := "word/styles.xml"
	for _, r := range srcRels {
		if kind(r) == "styles" {
			stylesName = opc.Target("word/document.xml", r.Target)
		}
	}
	if S.Has(stylesName) {
		st := string(S.Read(stylesName))
		have := map[string]bool{}
		for _, m := range reStyleDef.FindAllStringSubmatch(st, -1) {
			have[m[1]] = true
		}
		var add strings.Builder
		wanted := map[string]bool{}
		gst := string(G.Read("word/styles.xml"))
		fns := string(G.Read("word/footnotes.xml"))
		for _, m := range reStyleUse.FindAllStringSubmatch(docXML+fns, -1) {
			wanted[m[1]] = true
		}
		for _, m := range reStyleDef.FindAllStringSubmatch(gst, -1) {
			if wanted[m[1]] && !have[m[1]] {
				add.WriteString(m[0])
			}
		}
		if add.Len() > 0 {
			out[stylesName] = []byte(strings.Replace(st, "</w:styles>", add.String()+"</w:styles>", 1))
		}
	} else {
		out["word/styles.xml"] = G.Read("word/styles.xml")
		rels = append(rels, opc.Rel{ID: newID("rIdSt"), Type: opc.RelNS + "styles", Target: "styles.xml"})
		ctAdd = append(ctAdd, opc.Override("word/styles.xml", wml+"styles+xml"))
	}

	// lists: the file's own definitions stay, and the ones the body uses are added under numbers the file does not use
	if strings.Contains(docXML, "<w:numPr>") {
		numName := "word/numbering.xml"
		for _, r := range srcRels {
			if kind(r) == "numbering" {
				numName = opc.Target("word/document.xml", r.Target)
			}
		}
		gn := string(G.Read("word/numbering.xml"))
		if !S.Has(numName) {
			out["word/numbering.xml"] = []byte(gn)
			rels = append(rels, opc.Rel{ID: newID("rIdNum"), Type: opc.RelNS + "numbering", Target: "numbering.xml"})
			ctAdd = append(ctAdd, opc.Override("word/numbering.xml", wml+"numbering+xml"))
		} else {
			sn := string(S.Read(numName))
			maxAbs, maxNum := 0, 0
			for _, m := range reAbsID.FindAllStringSubmatch(sn, -1) {
				v, _ := strconv.Atoi(m[1])
				maxAbs = max(maxAbs, v)
			}
			for _, m := range reNumIDAttr.FindAllStringSubmatch(sn, -1) {
				v, _ := strconv.Atoi(m[1])
				maxNum = max(maxNum, v)
			}
			absMap, numMap := map[string]string{}, map[string]string{}
			// a definition the file already has (ours from an earlier save, or its own) is reused, so saving twice adds nothing the second time
			normAbs := func(a string) string { return reAbsID.ReplaceAllString(a, `w:abstractNumId="_"`) }
			haveAbs := map[string]string{}
			for _, a := range reAbsNum.FindAllString(sn, -1) {
				haveAbs[normAbs(a)] = reAbsID.FindStringSubmatch(a)[1]
			}
			normNum := func(n string) string {
				return reNumIDAttr.ReplaceAllString(n, `w:numId="_"`)
			}
			haveNum := map[string]string{}
			for _, nd := range reNumDef.FindAllString(sn, -1) {
				haveNum[normNum(nd)] = reNumIDAttr.FindStringSubmatch(nd)[1]
			}
			var abs, nums strings.Builder
			for _, a := range reAbsNum.FindAllString(gn, -1) {
				old := reAbsID.FindStringSubmatch(a)[1]
				if id, ok := haveAbs[normAbs(a)]; ok {
					absMap[old] = id
					continue
				}
				v, _ := strconv.Atoi(old)
				absMap[old] = strconv.Itoa(maxAbs + v)
				abs.WriteString(strings.Replace(a, `w:abstractNumId="`+old+`"`, `w:abstractNumId="`+absMap[old]+`"`, 1))
			}
			for _, nd := range reNumDef.FindAllString(gn, -1) {
				old := reNumIDAttr.FindStringSubmatch(nd)[1]
				v, _ := strconv.Atoi(old)
				mapped := reAbsIDVal.ReplaceAllStringFunc(nd, func(s string) string {
					return `<w:abstractNumId w:val="` + absMap[reAbsIDVal.FindStringSubmatch(s)[1]] + `"`
				})
				if id, ok := haveNum[normNum(mapped)]; ok {
					numMap[old] = id
					continue
				}
				numMap[old] = strconv.Itoa(maxNum + v)
				nums.WriteString(strings.Replace(mapped, `w:numId="`+old+`"`, `w:numId="`+numMap[old]+`"`, 1))
			}
			docXML = reNumIDUse.ReplaceAllStringFunc(docXML, func(s string) string {
				if n, ok := numMap[reNumIDUse.FindStringSubmatch(s)[1]]; ok {
					return `<w:numId w:val="` + n + `"/>`
				}
				return s
			})
			i := strings.Index(sn, "<w:num ")
			if i < 0 {
				i = strings.LastIndex(sn, "</w:numbering>")
			}
			if abs.Len() > 0 {
				sn = sn[:i] + abs.String() + sn[i:]
			}
			j := strings.Index(sn, "<w:numIdMacAtCleanup")
			if j < 0 {
				j = strings.LastIndex(sn, "</w:numbering>")
			}
			if nums.Len() > 0 {
				sn = sn[:j] + nums.String() + sn[j:]
			}
			if abs.Len() > 0 || nums.Len() > 0 {
				out[numName] = []byte(sn)
			}
		}
	}

	// footnotes: the document's when it has any
	if bytes.Contains(G.Read("word/footnotes.xml"), []byte(`<w:footnote w:id="1"`)) {
		fnName := "word/footnotes.xml"
		for _, r := range srcRels {
			if kind(r) == "footnotes" {
				fnName = opc.Target("word/document.xml", r.Target)
			}
		}
		out[fnName] = G.Read("word/footnotes.xml")
		if !has("footnotes") {
			rels = append(rels, opc.Rel{ID: newID("rIdFn"), Type: opc.RelNS + "footnotes", Target: "footnotes.xml"})
			ctAdd = append(ctAdd, opc.Override(fnName, wml+"footnotes+xml"))
		}
	}

	// settings: only the two switches the document's own page setup sets
	if S.Has("word/settings.xml") && B != nil && !bytes.Equal(G.Read("word/settings.xml"), B.Read("word/settings.xml")) {
		st := string(S.Read("word/settings.xml"))
		g := string(G.Read("word/settings.xml"))
		for _, tag := range []string{"<w:evenAndOddHeaders/>", "<w:displayBackgroundShape/>"} {
			want, have := strings.Contains(g, tag), strings.Contains(st, tag)
			switch {
			case want && !have:
				st = putSetting(st, tag)
			case !want && have:
				st = strings.Replace(st, tag, "", 1)
			}
		}
		out["word/settings.xml"] = []byte(st)
	}

	docXML = plan.assemble(docXML)
	out["word/document.xml"] = []byte(docXML)
	out["word/_rels/document.xml.rels"] = []byte(opc.RelsXML(rels))
	if bytes.Equal(out["word/document.xml"], S.Read("word/document.xml")) {
		delete(out, "word/document.xml")
	}
	if bytes.Equal(out["word/_rels/document.xml.rels"], S.Read("word/_rels/document.xml.rels")) {
		delete(out, "word/_rels/document.xml.rels")
	}
	if len(out) == 0 && len(remove) == 0 {
		return src, nil
	}
	return opc.Assemble(S, out, remove, ctAdd)
}

// putSetting adds one switch to a settings part where the schema puts it: the background switch after the zoom, the odd and even headers switch before the first of the settings that follow it.
func putSetting(st, tag string) string {
	if tag == "<w:displayBackgroundShape/>" {
		if loc := reSettingsZoom.FindStringIndex(st); loc != nil {
			return st[:loc[1]] + tag + st[loc[1]:]
		}
		if loc := reSettingsOpen.FindStringIndex(st); loc != nil {
			return st[:loc[1]] + tag + st[loc[1]:]
		}
		return st
	}
	at := -1
	for _, next := range []string{"<w:bookFold", "<w:drawingGrid", "<w:characterSpacingControl", "<w:footnotePr", "<w:endnotePr", "<w:compat", "<w:docVars", "<w:rsids", "<m:mathPr", "<w:themeFontLang", "<w:clrSchemeMapping", "</w:settings>"} {
		if i := strings.Index(st, next); i >= 0 && (at < 0 || i < at) {
			at = i
		}
	}
	if at < 0 {
		return st
	}
	return st[:at] + tag + st[at:]
}
