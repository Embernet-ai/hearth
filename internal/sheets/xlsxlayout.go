//go:build !(js && wasm)

package sheets

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

// What Excel keeps about how a sheet looks, beyond its cells: how wide each column is, how tall the rows set by hand are, the pictures
// floating over the cells, and the pictures placed in cells (Excel's "Place in cell", kept as rich values). They are read from the
// file's own XML, because the Excel library hands none of them back whole, and they are written back the same way, so opening a
// workbook and saving it again keeps the sheet looking as it did.

const (
	nsDrawing = "http://schemas.openxmlformats.org/drawingml/2006/spreadsheetDrawing"
	nsRel     = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
)

type xlsxPackage map[string][]byte

func readPackage(data []byte) (xlsxPackage, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	p := xlsxPackage{}
	for _, zf := range zr.File {
		if zf.UncompressedSize64 > 64<<20 {
			continue
		}
		rc, err := zf.Open()
		if err != nil {
			return nil, err
		}
		b, err := io.ReadAll(io.LimitReader(rc, 64<<20))
		rc.Close()
		if err != nil {
			return nil, err
		}
		p[zf.Name] = b
	}
	return p, nil
}

type relation struct{ id, typ, target string }

// rels reads the relationships of a part, with each target made a full path inside the package.
func (p xlsxPackage) rels(part string) []relation {
	b := p[path.Join(path.Dir(part), "_rels", path.Base(part)+".rels")]
	if b == nil {
		return nil
	}
	var doc struct {
		R []struct {
			ID     string `xml:"Id,attr"`
			Type   string `xml:"Type,attr"`
			Target string `xml:"Target,attr"`
			Mode   string `xml:"TargetMode,attr"`
		} `xml:"Relationship"`
	}
	if xml.Unmarshal(b, &doc) != nil {
		return nil
	}
	var out []relation
	for _, r := range doc.R {
		if r.Mode == "External" {
			continue
		}
		t := r.Target
		if strings.HasPrefix(t, "/") {
			t = strings.TrimPrefix(t, "/")
		} else {
			t = path.Join(path.Dir(part), t)
		}
		out = append(out, relation{r.ID, r.Type, t})
	}
	return out
}

func relTarget(rs []relation, id string) string {
	for _, r := range rs {
		if r.id == id {
			return r.target
		}
	}
	return ""
}

// sheetParts maps each sheet's name to the part that holds it.
func (p xlsxPackage) sheetParts() map[string]string {
	var wb struct {
		Sheets []struct {
			Name string `xml:"name,attr"`
			ID   string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
		} `xml:"sheets>sheet"`
	}
	out := map[string]string{}
	if xml.Unmarshal(p["xl/workbook.xml"], &wb) != nil {
		return out
	}
	rs := p.rels("xl/workbook.xml")
	for _, s := range wb.Sheets {
		if t := relTarget(rs, s.ID); t != "" {
			out[s.Name] = t
		}
	}
	return out
}

func attrOf(se xml.StartElement, name string) string {
	for _, a := range se.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

func dataURL(file string, b []byte) (string, bool) {
	if len(b) == 0 || len(b) > maxPictureBytes {
		return "", false
	}
	var mime string
	switch strings.ToLower(path.Ext(file)) {
	case ".png":
		mime = "png"
	case ".jpg", ".jpeg":
		mime = "jpeg"
	case ".gif":
		mime = "gif"
	case ".svg":
		mime = "svg+xml"
	case ".emf":
		// a Windows metafile cannot be drawn by a page; it rides in the sheet untouched and is written back as it came
		mime = "x-emf"
	case ".wmf":
		mime = "x-wmf"
	default:
		return "", false
	}
	return "data:image/" + mime + ";base64," + base64.StdEncoding.EncodeToString(b), true
}

// readLayout reads the column widths, row heights, floating pictures and pictures in cells of every sheet into its grid.
func readLayout(data []byte, byName map[string]*Grid) {
	p, err := readPackage(data)
	if err != nil {
		return
	}
	rich := p.richImages()
	parts := p.sheetParts()
	digit := p.digitWidth(parts, byName)
	for name, g := range byName {
		part := parts[name]
		if part == "" || p[part] == nil {
			continue
		}
		cells, draw := readSheetLayout(p[part], g, digit)
		if draw != "" {
			if t := relTarget(p.rels(part), draw); t != "" {
				p.readDrawing(t, g)
			}
		}
		n := 0
		keys := make([]string, 0, len(cells))
		for a := range cells {
			keys = append(keys, a)
		}
		sort.Strings(keys)
		for _, a := range keys {
			img, ok := rich[cells[a]]
			if !ok || n >= maxPictures {
				continue
			}
			r, c, ok := ParseAddr(a)
			if !ok {
				continue
			}
			k := Addr(r, c)
			cell := g.Cells[k]
			if cell == nil {
				cell = &Cell{}
				g.Cells[k] = cell
			}
			cell.V = `=IMAGE("` + img + `",1)`
			n++
		}
		g.fit()
	}
}

// maxStyledBlanks bounds how many cells that hold nothing but a style are kept for one sheet, so a column or row Excel formatted whole costs nothing.
const maxStyledBlanks = 50000

// readStyledBlanks gives back the cells that hold no value but carry a style: a ruled or shaded blank after the last value of its row, or a row of them.
// The row reader stops at the last value, so without this the first save of a workbook dropped every rule, fill and alignment on such a cell.
func readStyledBlanks(f *excelize.File, data []byte, byName map[string]*Grid, styles map[int]*Format) {
	p, err := readPackage(data)
	if err != nil {
		return
	}
	parts := p.sheetParts()
	for name, g := range byName {
		part := parts[name]
		if part == "" || p[part] == nil {
			continue
		}
		n := 0
		dec := xml.NewDecoder(bytes.NewReader(p[part]))
		for n < maxStyledBlanks {
			t, err := dec.Token()
			if err != nil {
				break
			}
			se, ok := t.(xml.StartElement)
			if !ok || se.Name.Local != "c" {
				continue
			}
			if s := attrOf(se, "s"); s == "" || s == "0" {
				continue
			}
			a := attrOf(se, "r")
			r, c, ok := ParseAddr(a)
			if !ok || r >= MaxRows || c >= MaxCols {
				continue
			}
			k := Addr(r, c)
			if g.Cells[k] != nil {
				continue
			}
			sid, err := f.GetCellStyle(name, a)
			if err != nil || sid == 0 {
				continue
			}
			look, seen := styles[sid]
			if !seen {
				look = readLook(f, sid)
				styles[sid] = look
			}
			if look == nil {
				continue
			}
			g.Cells[k] = &Cell{F: look}
			n++
		}
		g.fit()
	}
}

// customWidths lists the widths a sheet part sets by hand, with the hidden columns left out.
func customWidths(b []byte) []float64 {
	var out []float64
	dec := xml.NewDecoder(bytes.NewReader(b))
	for {
		t, err := dec.Token()
		if err != nil {
			return out
		}
		if se, ok := t.(xml.StartElement); ok && se.Name.Local == "col" && (attrOf(se, "customWidth") == "1" || attrOf(se, "customWidth") == "true") && attrOf(se, "hidden") != "1" {
			if w, err := strconv.ParseFloat(attrOf(se, "width"), 64); err == nil && w > 0 {
				out = append(out, w)
			}
		}
	}
}

// defaultFontPt is the size of the workbook's default font (the first font of its styles), 11 when it cannot be read.
func (p xlsxPackage) defaultFontPt() float64 {
	var st struct {
		Fonts []struct {
			Sz struct {
				V float64 `xml:"val,attr"`
			} `xml:"sz"`
		} `xml:"fonts>font"`
	}
	if xml.Unmarshal(p["xl/styles.xml"], &st) != nil || len(st.Fonts) == 0 || st.Fonts[0].Sz.V <= 0 {
		return 11
	}
	return st.Fonts[0].Sz.V
}

// digitWidth is how many pixels one character of a column width is in this workbook. Excel stores a width in characters of the workbook's
// default font, so a column is that width times the font's widest digit: 7 pixels on Calibri 11, but 9 on Rockwell Nova 12, so a file
// from a machine with a wider default font showed every column about a fifth too narrow when read at 7.
func (p xlsxPackage) digitWidth(parts map[string]string, byName map[string]*Grid) int {
	var ws []float64
	for name := range byName {
		if part := parts[name]; part != "" && p[part] != nil {
			ws = append(ws, customWidths(p[part])...)
		}
	}
	return digitWidthOf(ws, p.defaultFontPt())
}

// digitWidthOf finds the digit width from the stored widths themselves: Excel writes a width as the whole pixels of the column divided by the
// digit width and cut to 1/256, so the digit width that makes the most fractional widths come out as whole pixels is the one the file was made
// on. When every width is a whole number of characters that proves nothing, and the size of the default font decides.
func digitWidthOf(widths []float64, defaultPt float64) int {
	best, bestN := 0, 0
	for m := 5; m <= 13; m++ {
		n := 0
		for _, w := range widths {
			if math.Abs(w-math.Round(w)) < 0.002 {
				continue
			}
			px := w * float64(m)
			if math.Abs(px-math.Round(px)) <= float64(m)/256+0.005 {
				n++
			}
		}
		if n > bestN || n == bestN && n > 0 && m == 7 {
			best, bestN = m, n
		}
	}
	if bestN > 0 {
		return best
	}
	return min(max(int(defaultPt*4/3*0.5+0.5), 5), 13)
}

// readSheetLayout reads one sheet part: widths and heights into the grid, the cells that hold a picture (address to the vm number of its
// rich value), and the id of the sheet's drawing.
func readSheetLayout(b []byte, g *Grid, digit int) (map[string]int, string) {
	cells := map[string]int{}
	drawing := ""
	dec := xml.NewDecoder(bytes.NewReader(b))
	for {
		t, err := dec.Token()
		if err != nil {
			break
		}
		se, ok := t.(xml.StartElement)
		if !ok {
			continue
		}
		switch se.Name.Local {
		case "col":
			if attrOf(se, "customWidth") != "1" && attrOf(se, "customWidth") != "true" || attrOf(se, "hidden") == "1" {
				continue
			}
			lo, e1 := strconv.Atoi(attrOf(se, "min"))
			hi, e2 := strconv.Atoi(attrOf(se, "max"))
			w, e3 := strconv.ParseFloat(attrOf(se, "width"), 64)
			if e1 != nil || e2 != nil || e3 != nil || w <= 0 || lo < 1 {
				continue
			}
			hi = min(hi, MaxCols)
			for c := lo; c <= hi; c++ {
				if g.W == nil {
					g.W = map[string]int{}
					g.Cw = map[string]float64{}
				}
				g.W[ColName(c-1)] = max(int(w*float64(digit)+0.5), 1)
				g.Cw[ColName(c-1)] = w * float64(digit) / 7 // in the characters a Calibri 11 file would write for the same pixels, which is what a save writes
			}
		case "row":
			if attrOf(se, "customHeight") != "1" && attrOf(se, "customHeight") != "true" {
				continue
			}
			r, e1 := strconv.Atoi(attrOf(se, "r"))
			h, e2 := strconv.ParseFloat(attrOf(se, "ht"), 64)
			if e1 != nil || e2 != nil || h <= 0 || r < 1 || r > MaxRows {
				continue
			}
			if g.H == nil {
				g.H = map[int]float64{}
			}
			g.H[r-1] = h
		case "c":
			if vm, err := strconv.Atoi(attrOf(se, "vm")); err == nil && vm > 0 {
				cells[attrOf(se, "r")] = vm
			}
		case "drawing":
			for _, a := range se.Attr {
				if a.Name.Local == "id" {
					drawing = a.Value
				}
			}
		}
	}
	return cells, drawing
}

// richImages maps a cell's vm number to the picture it holds, through metadata.xml and the richData parts.
func (p xlsxPackage) richImages() map[int]string {
	out := map[int]string{}
	if p["xl/metadata.xml"] == nil || p["xl/richData/rdrichvalue.xml"] == nil {
		return out
	}
	var meta struct {
		Future []struct {
			Name string `xml:"name,attr"`
			Bk   []struct {
				I []struct {
					I string `xml:"i,attr"`
				} `xml:"extLst>ext>rvb"`
			} `xml:"bk"`
		} `xml:"futureMetadata"`
		Types []struct {
			Name string `xml:"name,attr"`
		} `xml:"metadataTypes>metadataType"`
		Value []struct {
			Rc []struct {
				T int `xml:"t,attr"`
				V int `xml:"v,attr"`
			} `xml:"rc"`
		} `xml:"valueMetadata>bk"`
	}
	if xml.Unmarshal(p["xl/metadata.xml"], &meta) != nil {
		return out
	}
	var rvs struct {
		Rv []struct {
			S int      `xml:"s,attr"`
			V []string `xml:"v"`
		} `xml:"rv"`
	}
	var structs struct {
		S []struct {
			K []struct {
				N string `xml:"n,attr"`
			} `xml:"k"`
		} `xml:"s"`
	}
	var rel struct {
		Rel []struct {
			ID string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
		} `xml:"rel"`
	}
	if xml.Unmarshal(p["xl/richData/rdrichvalue.xml"], &rvs) != nil || xml.Unmarshal(p["xl/richData/rdrichvaluestructure.xml"], &structs) != nil || xml.Unmarshal(p["xl/richData/richValueRel.xml"], &rel) != nil {
		return out
	}
	rels := p.rels("xl/richData/richValueRel.xml")
	for vm, bk := range meta.Value {
		if len(bk.Rc) == 0 {
			continue
		}
		rc := bk.Rc[0]
		if rc.T < 1 || rc.T > len(meta.Types) || meta.Types[rc.T-1].Name != "XLRICHVALUE" {
			continue
		}
		var fm = -1
		for _, f := range meta.Future {
			if f.Name == "XLRICHVALUE" && rc.V >= 0 && rc.V < len(f.Bk) && len(f.Bk[rc.V].I) > 0 {
				fm, _ = strconv.Atoi(f.Bk[rc.V].I[0].I)
			}
		}
		if fm < 0 || fm >= len(rvs.Rv) {
			continue
		}
		rv := rvs.Rv[fm]
		if rv.S < 0 || rv.S >= len(structs.S) {
			continue
		}
		idx := -1
		for i, k := range structs.S[rv.S].K {
			if k.N == "_rvRel:LocalImageIdentifier" {
				idx = i
			}
		}
		if idx < 0 || idx >= len(rv.V) {
			continue
		}
		ri, err := strconv.Atoi(strings.TrimSpace(rv.V[idx]))
		if err != nil || ri < 0 || ri >= len(rel.Rel) {
			continue
		}
		file := relTarget(rels, rel.Rel[ri].ID)
		if u, ok := dataURL(file, p[file]); ok && file != "" {
			out[vm+1] = u
		}
	}
	return out
}

type anchorPos struct{ col, colOff, row, rowOff int64 }

// readDrawing reads the pictures of a drawing part: one named for a cell's IMAGE formula goes back on its cell, and every other floats
// over the sheet where Excel put it, at the size Excel gave it.
func (p xlsxPackage) readDrawing(part string, g *Grid) {
	b := p[part]
	if b == nil {
		return
	}
	rels := p.rels(part)
	dec := xml.NewDecoder(bytes.NewReader(b))
	var (
		in, inPic, inFrom, inTo bool
		kind                    string
		from, to                anchorPos
		cx, cy, ax, ay          int64
		name, alt, embed, field string
	)
	n := len(g.Pics)
	for {
		t, err := dec.Token()
		if err != nil {
			return
		}
		switch e := t.(type) {
		case xml.StartElement:
			l := e.Name.Local
			switch {
			case !in && (l == "oneCellAnchor" || l == "twoCellAnchor" || l == "absoluteAnchor"):
				in, kind = true, l
				inPic, inFrom, inTo = false, false, false
				from, to, cx, cy, ax, ay, name, alt, embed = anchorPos{}, anchorPos{}, 0, 0, 0, 0, "", "", ""
			case !in:
			case l == "pic" && e.Name.Space == nsDrawing:
				inPic = true
			case l == "from":
				inFrom = true
			case l == "to":
				inTo = true
			case l == "col" || l == "colOff" || l == "row" || l == "rowOff":
				field = l
			case l == "ext" && e.Name.Space == nsDrawing:
				cx, _ = strconv.ParseInt(attrOf(e, "cx"), 10, 64)
				cy, _ = strconv.ParseInt(attrOf(e, "cy"), 10, 64)
			case l == "ext" && inPic && ax == 0:
				ax, _ = strconv.ParseInt(attrOf(e, "cx"), 10, 64)
				ay, _ = strconv.ParseInt(attrOf(e, "cy"), 10, 64)
			case l == "cNvPr" && inPic:
				name, alt = attrOf(e, "name"), attrOf(e, "descr")
			case l == "blip" && inPic:
				for _, a := range e.Attr {
					if a.Name.Local == "embed" {
						embed = a.Value
					}
				}
			}
		case xml.CharData:
			if in && field != "" && (inFrom || inTo) {
				v, _ := strconv.ParseInt(strings.TrimSpace(string(e)), 10, 64)
				pos := &from
				if inTo {
					pos = &to
				}
				switch field {
				case "col":
					pos.col = v
				case "colOff":
					pos.colOff = v
				case "row":
					pos.row = v
				case "rowOff":
					pos.rowOff = v
				}
				field = ""
			}
		case xml.EndElement:
			switch {
			case e.Name.Local == "from":
				inFrom = false
			case e.Name.Local == "to":
				inTo = false
			case in && e.Name.Local == kind:
				in = false
				file := relTarget(rels, embed)
				u, ok := dataURL(file, p[file])
				if !ok || n >= maxPictures || from.col >= MaxCols || from.row >= MaxRows {
					continue
				}
				w, h := cx, cy
				if kind != "oneCellAnchor" || w == 0 || h == 0 {
					w, h = ax, ay
				}
				if w <= 0 || h <= 0 {
					w, h = 100*EMUPerPixel, 100*EMUPerPixel
				}
				if name == cellImageName {
					a := Addr(int(from.row), int(from.col))
					if c := g.Cells[a]; c == nil || c.V == "" {
						if c == nil {
							g.Cells[a] = &Cell{V: `=IMAGE("` + u + `")`}
						} else {
							c.V = `=IMAGE("` + u + `")`
						}
					}
					n++
					continue
				}
				g.Pics = append(g.Pics, Pic{R: int(from.row), C: int(from.col), X: from.colOff, Y: from.rowOff, CX: w, CY: h, U: u, Alt: alt})
				n++
			}
		}
	}
}

var (
	richCellRE   = regexp.MustCompile(`<c r="([A-Z]+[0-9]+)"((?: [a-zA-Z]+="[^"]*")*)><f>HLPIC</f>(?:<v></v>|<v/>)?</c>`)
	anchorNameRE = regexp.MustCompile(`name="hlpic-(\d+)-(\d+)"`)
)

// richWriter collects what the pictures placed in cells need: the pictures themselves and the one each cell holds.
type richWriter struct {
	media  []richMedia
	byHash map[[32]byte]int
	cells  []int // the picture of each cell, in vm order
}

type richMedia struct {
	ext  string
	data []byte
}

func (rw *richWriter) image(ext string, b []byte) int {
	if rw.byHash == nil {
		rw.byHash = map[[32]byte]int{}
	}
	h := sha256.Sum256(b)
	if i, ok := rw.byHash[h]; ok {
		return i
	}
	rw.media = append(rw.media, richMedia{ext, b})
	rw.byHash[h] = len(rw.media) - 1
	return len(rw.media) - 1
}

// withLayout finishes the xlsx the Excel library wrote: it puts the pictures placed in cells in as rich values, the way Excel stores
// them, and sets each floating picture to the exact offset and size it came with.
func withLayout(data []byte, tabs []*Grid) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	rw := &richWriter{}
	files := map[string][]byte{}
	var names []string
	for _, zf := range zr.File {
		rc, err := zf.Open()
		if err != nil {
			return nil, err
		}
		body, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return nil, err
		}
		files[zf.Name], names = body, append(names, zf.Name)
	}
	for _, n := range names {
		switch {
		case strings.HasPrefix(n, "xl/worksheets/sheet") && strings.HasSuffix(n, ".xml"):
			i, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(n, "xl/worksheets/sheet"), ".xml"))
			if i >= 1 && i <= len(tabs) {
				files[n] = rw.sheet(files[n], tabs[i-1])
			}
		case strings.HasPrefix(n, "xl/drawings/drawing") && strings.HasSuffix(n, ".xml"):
			files[n] = exactAnchors(files[n], tabs)
		}
	}
	names = putRawPictures(files, names, tabs)
	if len(rw.cells) > 0 {
		names = rw.parts(files, names)
	}
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	for _, n := range names {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: n, Method: zip.Deflate})
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(files[n]); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// sheet turns each marker cell into the cell Excel writes for a picture placed in it: an error value with a vm number.
func (rw *richWriter) sheet(body []byte, g *Grid) []byte {
	return richCellRE.ReplaceAllFunc(body, func(m []byte) []byte {
		sm := richCellRE.FindSubmatch(m)
		r, c, ok := ParseAddr(string(sm[1]))
		if !ok {
			return m
		}
		cell := g.Cells[Addr(r, c)]
		if cell == nil {
			return m
		}
		ext, b, ok := pictureOf(cell.V)
		if !ok {
			return m
		}
		rw.cells = append(rw.cells, rw.image(ext, b))
		attrs := regexp.MustCompile(` t="[^"]*"`).ReplaceAllString(string(sm[2]), "")
		return []byte(`<c r="` + string(sm[1]) + `"` + attrs + ` t="e" vm="` + strconv.Itoa(len(rw.cells)) + `"><v>#VALUE!</v></c>`)
	})
}

const xmlHead = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"

// parts adds the parts Excel keeps pictures placed in cells in, next to the sheets, and lists them where the package says what it holds.
func (rw *richWriter) parts(files map[string][]byte, names []string) []string {
	put := func(n string, body string) {
		if _, ok := files[n]; !ok {
			names = append(names, n)
		}
		files[n] = []byte(body)
	}
	n := len(rw.cells)
	var fut, val, rvs, rel, relx strings.Builder
	for i, m := range rw.cells {
		fmt.Fprintf(&fut, `<bk><extLst><ext uri="{3e2802c4-a4d2-4d8b-9148-e3be6c30e623}"><xlrd:rvb i="%d"/></ext></extLst></bk>`, i)
		fmt.Fprintf(&val, `<bk><rc t="1" v="%d"/></bk>`, i)
		fmt.Fprintf(&rvs, `<rv s="0"><v>%d</v><v>5</v></rv>`, m)
	}
	put("xl/metadata.xml", xmlHead+`<metadata xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:xlrd="http://schemas.microsoft.com/office/spreadsheetml/2017/richdata"><metadataTypes count="1"><metadataType name="XLRICHVALUE" minSupportedVersion="120000" copy="1" pasteAll="1" pasteValues="1" merge="1" splitFirst="1" rowColShift="1" clearFormats="1" clearComments="1" assign="1" coerce="1"/></metadataTypes><futureMetadata name="XLRICHVALUE" count="`+strconv.Itoa(n)+`">`+fut.String()+`</futureMetadata><valueMetadata count="`+strconv.Itoa(n)+`">`+val.String()+`</valueMetadata></metadata>`)
	put("xl/richData/rdrichvalue.xml", xmlHead+`<rvData xmlns="http://schemas.microsoft.com/office/spreadsheetml/2017/richdata" count="`+strconv.Itoa(n)+`">`+rvs.String()+`</rvData>`)
	put("xl/richData/rdrichvaluestructure.xml", xmlHead+`<rvStructures xmlns="http://schemas.microsoft.com/office/spreadsheetml/2017/richdata" count="1"><s t="_localImage"><k n="_rvRel:LocalImageIdentifier" t="i"/><k n="CalcOrigin" t="i"/></s></rvStructures>`)
	put("xl/richData/rdRichValueTypes.xml", xmlHead+`<rvTypesInfo xmlns="http://schemas.microsoft.com/office/spreadsheetml/2017/richdata2" xmlns:mc="http://schemas.openxmlformats.org/markup-compatibility/2006" mc:Ignorable="x" xmlns:x="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><global><keyFlags><key name="_Self"><flag name="ExcludeFromFile" value="1"/><flag name="ExcludeFromCalcComparison" value="1"/></key><key name="_DisplayString"><flag name="ExcludeFromCalcComparison" value="1"/></key><key name="_Flags"><flag name="ExcludeFromCalcComparison" value="1"/></key><key name="_Format"><flag name="ExcludeFromCalcComparison" value="1"/></key><key name="_SubLabel"><flag name="ExcludeFromCalcComparison" value="1"/></key><key name="_Attribution"><flag name="ExcludeFromCalcComparison" value="1"/></key><key name="_Icon"><flag name="ExcludeFromCalcComparison" value="1"/></key><key name="_Display"><flag name="ExcludeFromCalcComparison" value="1"/></key><key name="_CanonicalPropertyNames"><flag name="ExcludeFromCalcComparison" value="1"/></key><key name="_ClassificationId"><flag name="ExcludeFromCalcComparison" value="1"/></key></keyFlags></global></rvTypesInfo>`)
	exts := map[string]bool{}
	for i, m := range rw.media {
		fmt.Fprintf(&rel, `<rel r:id="rId%d"/>`, i+1)
		file := fmt.Sprintf("hlrich%d%s", i+1, m.ext)
		fmt.Fprintf(&relx, `<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="../media/%s"/>`, i+1, file)
		put("xl/media/"+file, string(m.data))
		exts[strings.TrimPrefix(m.ext, ".")] = true
	}
	put("xl/richData/richValueRel.xml", xmlHead+`<richValueRels xmlns="http://schemas.microsoft.com/office/spreadsheetml/2022/richvaluerel" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">`+rel.String()+`</richValueRels>`)
	put("xl/richData/_rels/richValueRel.xml.rels", xmlHead+`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`+relx.String()+`</Relationships>`)

	ct := string(files["[Content_Types].xml"])
	var add strings.Builder
	for e := range exts {
		if !strings.Contains(ct, `Extension="`+e+`"`) {
			mime := mimeOfExt("." + e)
			add.WriteString(`<Default Extension="` + e + `" ContentType="` + mime + `"/>`)
		}
	}
	for _, o := range [][2]string{{"/xl/metadata.xml", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheetMetadata+xml"}, {"/xl/richData/richValueRel.xml", "application/vnd.ms-excel.richvaluerel+xml"}, {"/xl/richData/rdrichvalue.xml", "application/vnd.ms-excel.rdrichvalue+xml"}, {"/xl/richData/rdrichvaluestructure.xml", "application/vnd.ms-excel.rdrichvaluestructure+xml"}, {"/xl/richData/rdRichValueTypes.xml", "application/vnd.ms-excel.rdrichvaluetypes+xml"}} {
		add.WriteString(`<Override PartName="` + o[0] + `" ContentType="` + o[1] + `"/>`)
	}
	files["[Content_Types].xml"] = []byte(strings.Replace(ct, "</Types>", add.String()+"</Types>", 1))

	wr := string(files["xl/_rels/workbook.xml.rels"])
	var rs strings.Builder
	for i, r := range [][2]string{{"sheetMetadata", "http://schemas.openxmlformats.org/officeDocument/2006/relationships/sheetMetadata|metadata.xml"}, {"rdRichValue", "http://schemas.microsoft.com/office/2017/06/relationships/rdRichValue|richData/rdrichvalue.xml"}, {"rdRichValueStructure", "http://schemas.microsoft.com/office/2017/06/relationships/rdRichValueStructure|richData/rdrichvaluestructure.xml"}, {"rdRichValueTypes", "http://schemas.microsoft.com/office/2017/06/relationships/rdRichValueTypes|richData/rdRichValueTypes.xml"}, {"richValueRel", "http://schemas.microsoft.com/office/2022/10/relationships/richValueRel|richData/richValueRel.xml"}} {
		t, target, _ := strings.Cut(r[1], "|")
		fmt.Fprintf(&rs, `<Relationship Id="rIdHL%d" Type="%s" Target="%s"/>`, i+1, t, target)
	}
	files["xl/_rels/workbook.xml.rels"] = []byte(strings.Replace(wr, "</Relationships>", rs.String()+"</Relationships>", 1))
	return names
}

var emuRE = map[string]*regexp.Regexp{
	"colOff": regexp.MustCompile(`<xdr:colOff>-?\d+</xdr:colOff>`),
	"rowOff": regexp.MustCompile(`<xdr:rowOff>-?\d+</xdr:rowOff>`),
	"xext":   regexp.MustCompile(`<xdr:ext cx="\d+" cy="\d+"(?:\s*/>|></xdr:ext>)`),
	"aext":   regexp.MustCompile(`<a:ext cx="\d+" cy="\d+"(?:\s*/>|></a:ext>)`),
}

// exactAnchors sets the offset and size of each floating picture to the EMU it was read with; the Excel library works in whole pixels.
func exactAnchors(body []byte, tabs []*Grid) []byte {
	s := string(body)
	var b strings.Builder
	for {
		i := strings.Index(s, "<xdr:oneCellAnchor")
		if i < 0 {
			b.WriteString(s)
			break
		}
		j := strings.Index(s[i:], "</xdr:oneCellAnchor>")
		if j < 0 {
			b.WriteString(s)
			break
		}
		j += i + len("</xdr:oneCellAnchor>")
		blk := s[i:j]
		if m := anchorNameRE.FindStringSubmatch(blk); m != nil {
			ti, _ := strconv.Atoi(m[1])
			pi, _ := strconv.Atoi(m[2])
			if ti < len(tabs) && pi < len(tabs[ti].Pics) {
				p := tabs[ti].Pics[pi]
				blk = emuRE["colOff"].ReplaceAllString(blk, fmt.Sprintf("<xdr:colOff>%d</xdr:colOff>", p.X))
				blk = emuRE["rowOff"].ReplaceAllString(blk, fmt.Sprintf("<xdr:rowOff>%d</xdr:rowOff>", p.Y))
				blk = emuRE["xext"].ReplaceAllString(blk, fmt.Sprintf(`<xdr:ext cx="%d" cy="%d"/>`, p.CX, p.CY))
				blk = emuRE["aext"].ReplaceAllString(blk, fmt.Sprintf(`<a:ext cx="%d" cy="%d"/>`, p.CX, p.CY))
			}
		}
		b.WriteString(s[:i])
		b.WriteString(blk)
		s = s[j:]
	}
	return []byte(b.String())
}

var (
	picNameRE  = regexp.MustCompile(`name="hlpic-(\d+)-(\d+)"`)
	picEmbedRE = regexp.MustCompile(`r:embed="(rId\d+)"`)
)

// putRawPictures puts the real file of each svg, EMF and WMF picture over the one pixel stand-in the Excel library was given, and points the
// drawing at it under its own extension, so the file is written back byte for byte.
func putRawPictures(files map[string][]byte, names []string, tabs []*Grid) []string {
	for _, dn := range append([]string{}, names...) {
		if !strings.HasPrefix(dn, "xl/drawings/drawing") || !strings.HasSuffix(dn, ".xml") {
			continue
		}
		relName := "xl/drawings/_rels/" + path.Base(dn) + ".rels"
		rels := string(files[relName])
		changed := false
		for _, blk := range strings.Split(string(files[dn]), "<xdr:oneCellAnchor")[1:] {
			nm := picNameRE.FindStringSubmatch(blk)
			em := picEmbedRE.FindStringSubmatch(blk)
			if nm == nil || em == nil {
				continue
			}
			ti, _ := strconv.Atoi(nm[1])
			pi, _ := strconv.Atoi(nm[2])
			if ti >= len(tabs) || pi >= len(tabs[ti].Pics) {
				continue
			}
			m := dataPicture.FindStringSubmatch(tabs[ti].Pics[pi].U)
			if m == nil || !rawPicture(extOfMime(m[1])) {
				continue
			}
			data, err := base64.StdEncoding.DecodeString(m[2])
			if err != nil {
				continue
			}
			ext := extOfMime(m[1])
			rm := regexp.MustCompile(`<Relationship\s[^>]*?Id="` + em[1] + `"[^>]*?(?:/>|></Relationship>)`).FindString(rels)
			tm := regexp.MustCompile(`Target="([^"]+)"`).FindStringSubmatch(rm)
			if rm == "" || tm == nil {
				continue
			}
			old := path.Join("xl/drawings", tm[1])
			fresh := fmt.Sprintf("xl/media/hlraw%d-%d%s", ti, pi, ext)
			files[fresh] = data
			for i, n := range names {
				if n == old {
					names[i] = fresh
				}
			}
			delete(files, old)
			rels = strings.Replace(rels, rm, strings.Replace(rm, tm[1], "../media/"+path.Base(fresh), 1), 1)
			changed = true
			if ct := string(files["[Content_Types].xml"]); !strings.Contains(ct, `Extension="`+strings.TrimPrefix(ext, ".")+`"`) {
				files["[Content_Types].xml"] = []byte(strings.Replace(ct, "</Types>", `<Default Extension="`+strings.TrimPrefix(ext, ".")+`" ContentType="`+mimeOfExt(ext)+`"/></Types>`, 1))
			}
		}
		if changed {
			files[relName] = []byte(rels)
		}
	}
	return names
}
