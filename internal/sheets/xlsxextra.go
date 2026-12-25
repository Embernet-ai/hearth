//go:build !(js && wasm)

package sheets

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"regexp"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

// What an xlsx carries beyond cells and looks: the named ranges and named functions as defined names (a named function is
// a LAMBDA, as Excel writes one), the answer of every formula next to it so a sheet on manual calculation opens with the
// numbers Calculate gave it, the workbook's calculation mode, and a hidden sheet that holds the parts Excel has no place
// for (slicers and timeline views) so Hearth brings them back when the file is opened again.

const metaSheet = "_hearth"

type xlsxMeta struct {
	Funcs []NamedFunc `json:"funcs,omitempty"`
	Names []Named     `json:"names,omitempty"`
	Tabs  []xlsxTab   `json:"tabs,omitempty"`
}

type xlsxTab struct {
	Slicers   []Slicer   `json:"slicers,omitempty"`
	Timelines []Timeline `json:"timelines,omitempty"`
}

func (root *Grid) writeWorkbookExtras(f *excelize.File) error {
	tabs := root.All()
	scope := func(rng string) string {
		if strings.Contains(rng, "!") {
			return rng
		}
		return "'" + strings.ReplaceAll(excelSheetName(root.TabName()), "'", "''") + "'!" + absRange(rng)
	}
	for _, n := range root.Names {
		if err := f.SetDefinedName(&excelize.DefinedName{Name: n.Name, RefersTo: scope(n.Range)}); err != nil {
			continue // a name Excel will not take stays in the hidden sheet below
		}
	}
	for _, fn := range root.Funcs {
		_ = f.SetDefinedName(&excelize.DefinedName{Name: fn.Name, RefersTo: lambdaOf(fn), Comment: fn.Desc})
	}
	calc := root.Settings != nil && root.Settings.Calc == "manual"
	mode, full := "auto", !calc
	if calc {
		mode = "manual"
	}
	if err := f.SetCalcProps(&excelize.CalcPropsOptions{CalcMode: &mode, FullCalcOnLoad: &full}); err != nil {
		return err
	}
	meta := xlsxMeta{Funcs: root.Funcs, Names: root.Names}
	any := len(root.Funcs) > 0 || len(root.Names) > 0
	for _, t := range tabs {
		meta.Tabs = append(meta.Tabs, xlsxTab{Slicers: t.Slicers, Timelines: t.Timelines})
		if len(t.Slicers) > 0 || len(t.Timelines) > 0 {
			any = true
		}
	}
	if !any {
		return nil
	}
	raw, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	if _, err := f.NewSheet(metaSheet); err != nil {
		return err
	}
	s := string(raw)
	for i := 0; len(s) > 0; i++ {
		n := min(len(s), 30000)
		for n < len(s) && n > 0 && s[n]&0xC0 == 0x80 { // do not cut a character
			n--
		}
		if err := f.SetCellStr(metaSheet, "A"+strconv.Itoa(i+1), s[:n]); err != nil {
			return err
		}
		s = s[n:]
	}
	return f.SetSheetVisible(metaSheet, false, true)
}

var absRE = regexp.MustCompile(`\$?([A-Za-z]{1,3})\$?(\d+)`)

func absRange(r string) string {
	return absRE.ReplaceAllString(strings.ToUpper(r), "$$$1$$$2")
}

// lambdaOf is a named function as the defined name Excel keeps a LAMBDA in.
func lambdaOf(fn NamedFunc) string {
	body := fn.Body
	for _, a := range fn.Args {
		body = regexp.MustCompile(`\b`+regexp.QuoteMeta(a)+`\b`).ReplaceAllString(body, "_xlpm."+a)
	}
	args := make([]string, 0, len(fn.Args)+1)
	for _, a := range fn.Args {
		args = append(args, "_xlpm."+a)
	}
	return "_xlfn.LAMBDA(" + strings.Join(append(args, body), ",") + ")"
}

// readWorkbookExtras brings back what writeWorkbookExtras kept in the hidden sheet.
func readWorkbookExtras(f *excelize.File, root *Grid) {
	rows, err := f.GetRows(metaSheet)
	if err != nil || len(rows) == 0 {
		return
	}
	var sb strings.Builder
	for _, r := range rows {
		if len(r) > 0 {
			sb.WriteString(r[0])
		}
	}
	var m xlsxMeta
	if json.Unmarshal([]byte(sb.String()), &m) != nil {
		return
	}
	root.Funcs, root.Names = m.Funcs, m.Names
	for i, t := range root.All() {
		if i < len(m.Tabs) {
			t.Slicers, t.Timelines = m.Tabs[i].Slicers, m.Tabs[i].Timelines
		}
	}
}

var formulaCellRE = regexp.MustCompile(`<c r="([A-Z]+[0-9]+)"([^>]*?) t="str"><f>`)

// withAnswers writes the answer of each formula into its cell, in the sheet files of an xlsx made by XLSX (sheet1.xml is the
// first tab), so a program that does not calculate, or a workbook on manual calculation, shows the numbers.
func withAnswers(data []byte, tabs []*Grid, ts *tabSet) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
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
		if strings.HasPrefix(zf.Name, "xl/worksheets/sheet") && strings.HasSuffix(zf.Name, ".xml") {
			n, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(zf.Name, "xl/worksheets/sheet"), ".xml"))
			if n >= 1 && n <= len(tabs) {
				body = answerCells(body, tabs[n-1], ts.eval(tabs[n-1]))
			}
		}
		w, err := zw.CreateHeader(&zip.FileHeader{Name: zf.Name, Method: zip.Deflate})
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(body); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func answerCells(body []byte, g *Grid, e *Eval) []byte {
	s := string(body)
	var b strings.Builder
	for {
		loc := formulaCellRE.FindStringSubmatchIndex(s)
		if loc == nil {
			b.WriteString(s)
			break
		}
		addr, attrs := s[loc[2]:loc[3]], s[loc[4]:loc[5]]
		end := strings.Index(s[loc[1]:], "</f>")
		if end < 0 {
			b.WriteString(s)
			break
		}
		fend := loc[1] + end + len("</f>")
		rest := s[fend:]
		tail := strings.TrimPrefix(rest, "<v></v>")
		v := e.Cell(addr)
		typ, val := "", ""
		switch v.K {
		case 'n':
			val = strconv.FormatFloat(v.N, 'g', -1, 64)
		case 'b':
			typ, val = ` t="b"`, map[bool]string{true: "1", false: "0"}[v.N != 0]
		case 'e':
			typ, val = ` t="e"`, xmlEsc(v.S)
		case 's':
			typ, val = ` t="str"`, xmlEsc(v.S)
		}
		b.WriteString(s[:loc[0]])
		b.WriteString(`<c r="` + addr + `"` + attrs + typ + `>` + s[loc[1]-len("<f>"):fend])
		if val != "" || v.K == 's' {
			b.WriteString("<v>" + val + "</v>")
		}
		s = tail
	}
	return []byte(b.String())
}
