package slides

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/Embernet-ai/hearth/internal/opc"
)

// slideHash fingerprints a slide as it was read, without the fields that say where it came from, so a slide nobody touched can be told apart from one that was edited.
func slideHash(s Slide) string {
	s.Src, s.SH = "", ""
	b, _ := json.Marshal(s)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:10])
}

var (
	reSlidePart  = regexp.MustCompile(`^ppt/slides/slide(\d+)\.xml$`)
	reNotesPart  = regexp.MustCompile(`^ppt/notesSlides/notesSlide(\d+)\.xml$`)
	reSldID      = regexp.MustCompile(`<(?:\w+:)?sldId\b[^>]*/>`)
	reAttrID     = regexp.MustCompile(`\bid="(\d+)"`)
	reAttrRID    = regexp.MustCompile(`\br:id="([^"]+)"`)
	reSldIDLst   = regexp.MustCompile(`(?s)<((?:\w+:)?)sldIdLst>.*?</(?:\w+:)?sldIdLst>`)
	reSldSz      = regexp.MustCompile(`<(?:\w+:)?sldSz\b[^>]*/>`)
	reSldSzCX    = regexp.MustCompile(`\bcx="(\d+)"`)
	reSldSzCY    = regexp.MustCompile(`\bcy="(\d+)"`)
	reAttrIdCap  = regexp.MustCompile(`\bId="([^"]+)"`)
	reRelElement = regexp.MustCompile(`<Relationship\b[^>]*/>`)
)

// PPTXOnto writes the deck onto the PowerPoint file it was read from: every part the edit did not touch (masters, layouts, theme, fonts, pictures, slides that were not
// changed, with their transitions, charts and notes) goes through byte for byte, and only what changed is written. A deck with no source package, or a source that is not a
// PowerPoint file, is written as a new file.
func (d *Deck) PPTXOnto(srcData []byte) ([]byte, error) {
	gen, err := d.PPTX()
	if err != nil {
		return nil, err
	}
	S, ok := opc.Open(srcData)
	if !ok {
		return gen, nil
	}
	presB, relB, ctB := S.Read("ppt/presentation.xml"), S.Read("ppt/_rels/presentation.xml.rels"), S.Read("[Content_Types].xml")
	if presB == nil || relB == nil || ctB == nil || len(d.Slides) == 0 {
		return gen, nil
	}
	G, _ := opc.Open(gen)
	masterOn := d.Baked() != d
	n := len(d.Slides)

	// the slides the source has, in its order, with the ids and relationship ids it gave them
	prels := opc.ParseRels(relB)
	relByID := map[string]opc.Rel{}
	for _, r := range prels {
		relByID[r.ID] = r
	}
	type sid struct{ id, rid, name string }
	var srcIDs []sid
	maxSldID := 255
	for _, m := range reSldID.FindAll(presB, -1) {
		a, b := reAttrID.FindSubmatch(m), reAttrRID.FindSubmatch(m)
		if a == nil || b == nil {
			continue
		}
		v, _ := strconv.Atoi(string(a[1]))
		maxSldID = max(maxSldID, v)
		if r, ok := relByID[string(b[1])]; ok {
			srcIDs = append(srcIDs, sid{string(a[1]), string(b[1]), opc.Target("ppt/presentation.xml", r.Target)})
		}
	}
	inSrcList := map[string]sid{}
	for _, s := range srcIDs {
		inSrcList[s.name] = s
	}

	// which slide parts go on, which are rewritten from the model
	names := make([]string, n)
	keep := make([]bool, n)
	used := map[string]bool{}
	for i, sl := range d.Slides {
		if _, ok := inSrcList[sl.Src]; ok && sl.Src != "" && !used[sl.Src] {
			used[sl.Src] = true
			names[i] = sl.Src
			keep[i] = !masterOn && sl.SH != "" && sl.SH == slideHash(sl)
		}
	}
	maxN := 0
	for nm := range S.Files {
		if m := reSlidePart.FindStringSubmatch(nm); m != nil {
			v, _ := strconv.Atoi(m[1])
			maxN = max(maxN, v)
		}
	}
	for i := range names {
		if names[i] == "" {
			maxN++
			names[i] = fmt.Sprintf("ppt/slides/slide%d.xml", maxN)
		}
	}
	nameSet := map[string]bool{}
	for _, nm := range names {
		nameSet[nm] = true
	}
	for i := range keep { // a slide that jumps to a slide that is gone is written again so the jump goes somewhere
		if !keep[i] {
			continue
		}
		for _, r := range opc.ParseRels(S.Read(opc.RelsName(names[i]))) {
			if strings.HasSuffix(r.Type, "/slide") && r.Mode != "External" && !nameSet[opc.Target(names[i], r.Target)] {
				keep[i] = false
			}
		}
	}

	out := map[string][]byte{}  // parts written new or rewritten
	remove := map[string]bool{} // parts taken out of the package
	var ctAdd []string          // content types to add for new parts
	for _, s := range srcIDs {
		if !nameSet[s.name] {
			remove[s.name] = true
			remove[opc.RelsName(s.name)] = true
		}
	}

	// the layout a rewritten slide sits on
	layoutExists := func(p string) bool { return p != "" && S.Files[p] != nil && strings.Contains(p, "slideLayouts/") }
	blank := ""
	var layouts []string
	for _, nm := range S.Order {
		if strings.HasPrefix(nm, "ppt/slideLayouts/") && strings.HasSuffix(nm, ".xml") {
			layouts = append(layouts, nm)
			if blank == "" && bytes.Contains(S.Read(nm), []byte(`type="blank"`)) {
				blank = nm
			}
		}
	}
	if blank == "" && len(layouts) > 0 {
		blank = layouts[0]
	}
	// the notes master the source has, or a new one
	nmPath := ""
	for _, r := range prels {
		if strings.HasSuffix(r.Type, "/notesMaster") {
			nmPath = opc.Target("ppt/presentation.xml", r.Target)
		}
	}
	nmNew := false
	freeName := func(format string) string {
		for i := 1; ; i++ {
			nm := fmt.Sprintf(format, i)
			if S.Files[nm] == nil && out[nm] == nil {
				return nm
			}
		}
	}
	maxNotes := 0
	for nm := range S.Files {
		if m := reNotesPart.FindStringSubmatch(nm); m != nil {
			v, _ := strconv.Atoi(m[1])
			maxNotes = max(maxNotes, v)
		}
	}
	ctSlide := `application/vnd.openxmlformats-officedocument.presentationml.slide+xml`
	for i := range d.Slides {
		if keep[i] {
			continue
		}
		gname := fmt.Sprintf("ppt/slides/slide%d.xml", i+1)
		sb := G.Read(gname)
		if sb == nil {
			return nil, fmt.Errorf("slides: no slide %d to write", i+1)
		}
		var oldNotes string
		for _, r := range opc.ParseRels(S.Read(opc.RelsName(names[i]))) {
			if strings.HasSuffix(r.Type, "/notesSlide") {
				oldNotes = opc.Target(names[i], r.Target)
			}
		}
		stem := strings.TrimSuffix(path.Base(names[i]), ".xml")
		var rl []opc.Rel
		for _, r := range opc.ParseRels(G.Read(opc.RelsName(gname))) {
			switch {
			case strings.HasSuffix(r.Type, "/slideLayout"):
				lay := d.Slides[i].Lay
				if !layoutExists(lay) {
					lay = blank
				}
				if lay != "" {
					r.Target = opc.RelPath("ppt/slides", lay)
				}
			case strings.HasSuffix(r.Type, "/slide") && r.Mode == "":
				if m := reSlidePart.FindStringSubmatch(opc.Target(gname, r.Target)); m != nil {
					j, _ := strconv.Atoi(m[1])
					if j >= 1 && j <= n {
						r.Target = path.Base(names[j-1])
					}
				}
			case strings.HasSuffix(r.Type, "/image") && r.Mode == "":
				old := opc.Target(gname, r.Target)
				nm := "ppt/media/hearth-" + stem + "-" + path.Base(old)
				out[nm] = G.Read(old)
				r.Target = "../media/" + path.Base(nm)
				ext := strings.ToLower(strings.TrimPrefix(path.Ext(nm), "."))
				ctAdd = append(ctAdd, "default:"+ext)
			case strings.HasSuffix(r.Type, "/notesSlide"):
				nn := oldNotes
				if nn == "" {
					maxNotes++
					nn = fmt.Sprintf("ppt/notesSlides/notesSlide%d.xml", maxNotes)
				}
				gn := opc.Target(gname, r.Target)
				out[nn] = G.Read(gn)
				if nmPath == "" {
					nmPath = freeName("ppt/notesMasters/notesMaster%d.xml")
					nmNew = true
					out[nmPath] = G.Read("ppt/notesMasters/notesMaster1.xml")
					th := freeName("ppt/theme/theme%d.xml")
					out[th] = G.Read("ppt/theme/theme2.xml")
					out[opc.RelsName(nmPath)] = []byte(opc.RelsXML([]opc.Rel{opc.R("rId1", opc.RelNS+"theme", opc.RelPath(path.Dir(nmPath), th))}))
					ctAdd = append(ctAdd, "override:/"+nmPath+":application/vnd.openxmlformats-officedocument.presentationml.notesMaster+xml", "override:/"+th+":application/vnd.openxmlformats-officedocument.theme+xml")
				}
				out[opc.RelsName(nn)] = []byte(opc.RelsXML([]opc.Rel{
					opc.R("rId1", opc.RelNS+"notesMaster", opc.RelPath(path.Dir(nn), nmPath)),
					opc.R("rId2", opc.RelNS+"slide", opc.RelPath(path.Dir(nn), names[i])),
				}))
				if S.Files[nn] == nil {
					ctAdd = append(ctAdd, "override:/"+nn+":application/vnd.openxmlformats-officedocument.presentationml.notesSlide+xml")
				}
				r.Target = opc.RelPath("ppt/slides", nn)
			}
			rl = append(rl, r)
		}
		if S.Files[names[i]] != nil {
			sb, rl = keepFrames(S, names[i], sb, rl)
		}
		out[names[i]] = sb
		out[opc.RelsName(names[i])] = []byte(opc.RelsXML(rl))
		if S.Files[names[i]] == nil {
			ctAdd = append(ctAdd, "override:/"+names[i]+":"+ctSlide)
		}
		_ = oldNotes
	}

	// presentation.xml and its relationships: the slide list in the model's order, the size, the notes master
	nextRID := 1
	for _, r := range prels {
		if m := regexp.MustCompile(`^rId(\d+)$`).FindStringSubmatch(r.ID); m != nil {
			v, _ := strconv.Atoi(m[1])
			nextRID = max(nextRID, v+1)
		}
	}
	var newList []sid
	var addRels []opc.Rel
	for i := range d.Slides {
		if s, ok := inSrcList[names[i]]; ok {
			newList = append(newList, s)
			continue
		}
		maxSldID++
		s := sid{strconv.Itoa(maxSldID), "rId" + strconv.Itoa(nextRID), names[i]}
		nextRID++
		newList = append(newList, s)
		addRels = append(addRels, opc.R(s.rid, opc.RelNS+"slide", opc.RelPath("ppt", names[i])))
	}
	same := len(newList) == len(srcIDs)
	for i := 0; same && i < len(newList); i++ {
		same = newList[i] == srcIDs[i]
	}
	pres := string(presB)
	if !same {
		pfx := "p:"
		if m := reSldIDLst.FindStringSubmatch(pres); m != nil {
			pfx = m[1]
		}
		var lb strings.Builder
		lb.WriteString("<" + pfx + "sldIdLst>")
		for _, s := range newList {
			fmt.Fprintf(&lb, `<%ssldId id="%s" r:id="%s"/>`, pfx, s.id, s.rid)
		}
		lb.WriteString("</" + pfx + "sldIdLst>")
		if reSldIDLst.MatchString(pres) {
			pres = reSldIDLst.ReplaceAllLiteralString(pres, lb.String())
		} else if i := strings.Index(pres, "</"+pfx+"sldMasterIdLst>"); i >= 0 {
			i += len("</" + pfx + "sldMasterIdLst>")
			pres = pres[:i] + lb.String() + pres[i:]
		}
	}
	// the size: kept unless the deck's was changed
	if m := reSldSz.Find(presB); m != nil {
		cx, _ := strconv.ParseInt(string(reSldSzCX.FindSubmatch(m)[1]), 10, 64)
		cy, _ := strconv.ParseInt(string(reSldSzCY.FindSubmatch(m)[1]), 10, 64)
		if cx > 0 && cy > 0 {
			k := float64(Width) / float64(cx)
			if d.W != Width || d.H != int(math.Round(float64(cy)*k)) {
				pres = strings.Replace(pres, string(m), fmt.Sprintf(`<p:sldSz cx="%d" cy="%d"/>`, emu(float64(d.W)), emu(float64(d.H))), 1)
			}
		}
	}
	rels := string(relB)
	if nmNew {
		rid := "rId" + strconv.Itoa(nextRID)
		nextRID++
		addRels = append(addRels, opc.R(rid, opc.RelNS+"notesMaster", opc.RelPath("ppt", nmPath)))
		if i := strings.Index(pres, "</p:sldMasterIdLst>"); i >= 0 {
			i += len("</p:sldMasterIdLst>")
			pres = pres[:i] + `<p:notesMasterIdLst><p:notesMasterId r:id="` + rid + `"/></p:notesMasterIdLst>` + pres[i:]
		}
	}
	for _, m := range reRelElement.FindAll(relB, -1) {
		if r := relByID[string(reAttrIdCap.FindSubmatch(m)[1])]; strings.HasSuffix(r.Type, "/slide") && !nameSet[opc.Target("ppt/presentation.xml", r.Target)] {
			rels = strings.Replace(rels, string(m), "", 1)
		}
	}
	if len(addRels) > 0 {
		var b strings.Builder
		for _, r := range addRels {
			fmt.Fprintf(&b, `<Relationship Id="%s" Type="%s" Target="%s"/>`, r.ID, r.Type, r.Target)
		}
		rels = strings.Replace(rels, "</Relationships>", b.String()+"</Relationships>", 1)
	}
	if pres != string(presB) {
		out["ppt/presentation.xml"] = []byte(pres)
	}
	if rels != string(relB) {
		out["ppt/_rels/presentation.xml.rels"] = []byte(rels)
	}

	return opc.Assemble(S, out, remove, ctAdd)
}
