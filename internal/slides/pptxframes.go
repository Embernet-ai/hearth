package slides

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/Embernet-ai/hearth/internal/opc"
)

var (
	reFrameRel  = regexp.MustCompile(`\br:(?:id|dm|lo|qs|cs|embed|link|pict)="([^"]+)"`)
	reShapeID   = regexp.MustCompile(`<p:cNvPr id="(\d+)"`)
	reNSDecl    = regexp.MustCompile(`\bxmlns:(\w+)="([^"]*)"`)
	reUsedPfx   = regexp.MustCompile(`</?(\w+):\w+|\s(\w+):\w+=`)
	reSlideRoot = regexp.MustCompile(`<p:sld\b[^>]*>`)
)

// A slide the user edited is written from the deck, and the deck has no place for the SmartArt, the charts of kinds it does not draw, or the embedded objects
// that sit on it. keptFrames finds those in the slide as the file has it and puts them back on the written slide, with the relationships and parts they use,
// so an edit on a slide does not cost it its diagram.

// frameSpans gives the places of the shapes of a slide that are graphic frames, among the children of its shape tree.
func frameSpans(x []byte) [][2]int {
	dec := xml.NewDecoder(bytes.NewReader(x))
	dec.Strict = false
	var out [][2]int
	depth, start := 0, 0
	for {
		before := int(dec.InputOffset())
		tok, err := dec.Token()
		if err != nil {
			return out
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			if depth == 4 && t.Name.Local == "graphicFrame" {
				start = before
			}
		case xml.EndElement:
			if depth == 4 && t.Name.Local == "graphicFrame" {
				out = append(out, [2]int{start, int(dec.InputOffset())})
			}
			depth--
		}
	}
}

// keepFrames puts the graphic frames of the file's slide that the deck cannot draw onto sb, the slide as written, and returns it with its relationships.
// Relationship ids of the file's own keep their numbers, so a diagram's cached drawing, which names its relationship inside the diagram data, still finds it;
// the written slide's own ids that clash are renumbered.
func keepFrames(S *opc.Pkg, slidePart string, sb []byte, rl []opc.Rel) ([]byte, []opc.Rel) {
	srcX := S.Read(slidePart)
	if srcX == nil {
		return sb, rl
	}
	srels := opc.ParseRels(S.Read(opc.RelsName(slidePart)))
	byID := map[string]opc.Rel{}
	for _, r := range srels {
		byID[r.ID] = r
	}
	root := reSlideRoot.Find(srcX)
	srcNS := map[string]string{}
	for _, m := range reNSDecl.FindAllSubmatch(root, -1) {
		srcNS[string(m[1])] = string(m[2])
	}
	genRoot := reSlideRoot.Find(sb)
	genNS := map[string]bool{}
	for _, m := range reNSDecl.FindAllSubmatch(genRoot, -1) {
		genNS[string(m[1])] = true
	}
	type kept struct {
		xml  string
		rels []opc.Rel
	}
	var frames []kept
	hasDiagram := false
	for _, sp := range frameSpans(srcX) {
		f := string(srcX[sp[0]:sp[1]])
		if strings.Contains(f, "/drawingml/2006/table") || strings.Contains(f, "<a:tbl") {
			continue // tables are in the deck
		}
		var use []opc.Rel
		ok := true
		for _, m := range reFrameRel.FindAllStringSubmatch(f, -1) {
			r, found := byID[m[1]]
			if !found {
				ok = false
				break
			}
			use = append(use, r)
		}
		if !ok {
			continue
		}
		if strings.Contains(f, "/drawingml/2006/chart") {
			drawn := false
			for _, r := range use {
				if strings.HasSuffix(r.Type, "/chart") {
					if cb := S.Read(opc.Target(slidePart, r.Target)); cb != nil {
						_, drawn = chartSnapFrom(cb)
					}
				}
			}
			if drawn {
				continue // the deck draws this chart, so it is written from the deck
			}
		}
		if strings.Contains(f, "/drawingml/2006/diagram") {
			hasDiagram = true
		}
		// the prefixes the frame uses are declared on it, or on the written slide
		declared := map[string]bool{}
		for _, m := range reNSDecl.FindAllStringSubmatch(f, -1) {
			declared[m[1]] = true
		}
		add := ""
		for _, m := range reUsedPfx.FindAllStringSubmatch(f, -1) {
			p := m[1] + m[2]
			if p == "xml" || p == "xmlns" || declared[p] || genNS[p] {
				continue
			}
			u, found := srcNS[p]
			if !found {
				ok = false
				break
			}
			declared[p] = true
			add += ` xmlns:` + p + `="` + u + `"`
		}
		if !ok {
			continue
		}
		if add != "" {
			f = strings.Replace(f, "<p:graphicFrame", "<p:graphicFrame"+add, 1)
		}
		frames = append(frames, kept{xml: f, rels: use})
	}
	if len(frames) == 0 {
		return sb, rl
	}
	// the cached drawing of a diagram is named inside the diagram data by its relationship id on the slide, so every such relationship of the slide goes with it
	var extra []opc.Rel
	if hasDiagram {
		for _, r := range srels {
			if strings.HasSuffix(r.Type, "/diagramDrawing") {
				extra = append(extra, r)
			}
		}
	}
	take := map[string]opc.Rel{}
	for _, f := range frames {
		for _, r := range f.rels {
			take[r.ID] = r
		}
	}
	for _, r := range extra {
		take[r.ID] = r
	}
	// the written slide's own ids that clash with the file's are renumbered
	s := string(sb)
	n := 0
	var rls []opc.Rel
	for _, r := range rl {
		if _, clash := take[r.ID]; clash {
			old := r.ID
			for {
				n++
				r.ID = "rIdG" + strconv.Itoa(n)
				if _, c := take[r.ID]; !c {
					break
				}
			}
			s = strings.NewReplacer(`"`+old+`"`, `"`+r.ID+`"`).Replace(s)
		}
		rls = append(rls, r)
	}
	var ids []string
	for id := range take {
		ids = append(ids, id)
	}
	sortStrings(ids)
	for _, id := range ids {
		rls = append(rls, take[id])
	}
	next := 1
	for _, m := range reShapeID.FindAllStringSubmatch(s, -1) {
		v, _ := strconv.Atoi(m[1])
		next = max(next, v+1)
	}
	var add strings.Builder
	for _, f := range frames {
		x := reShapeID.ReplaceAllStringFunc(f.xml, func(string) string { return fmt.Sprintf(`<p:cNvPr id="%d"`, next) })
		if strings.Count(f.xml, "<p:cNvPr id=") > 0 {
			next++
		}
		add.WriteString(x)
	}
	i := strings.LastIndex(s, "</p:spTree>")
	if i < 0 {
		return sb, rl
	}
	return []byte(s[:i] + add.String() + s[i:]), rls
}

func sortStrings(a []string) {
	for i := 1; i < len(a); i++ {
		for j := i; j > 0 && a[j] < a[j-1]; j-- {
			a[j], a[j-1] = a[j-1], a[j]
		}
	}
}
