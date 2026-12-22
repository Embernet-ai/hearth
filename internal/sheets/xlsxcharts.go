//go:build !(js && wasm)

package sheets

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"path"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

// Charts travel through xlsx files the way Google Sheets carries them: a Download as xlsx holds each chart as a real
// Excel chart over the same cells, and an xlsx that holds charts opens with them drawn (support.google.com/docs/answer/6000292
// lists charts among what Sheets keeps when you open an Excel file).

// chartKinds maps Hearth chart types onto the Excel chart types excelize writes.
var chartKinds = map[string]excelize.ChartType{
	"bar": excelize.Col, "stackcol": excelize.ColStacked, "stackcol100": excelize.ColPercentStacked,
	"hbar": excelize.Bar, "stackhbar": excelize.BarStacked,
	"line": excelize.Line, "smooth": excelize.Line,
	"area": excelize.Area, "stackarea": excelize.AreaStacked,
	"pie": excelize.Pie, "donut": excelize.Doughnut, "scatter": excelize.Scatter, "radar": excelize.Radar,
}

// writeCharts puts each chart of the tab that Excel has a kind for into the sheet, over the same range, to the right of its data.
func (g *Grid) writeCharts(f *excelize.File, sheet string) error {
	q := "'" + strings.ReplaceAll(sheet, "'", "''") + "'!"
	for _, c := range g.Charts {
		kind, ok := chartKinds[c.Type]
		if !ok {
			continue
		}
		rs := parseRanges(c.Range)
		if len(rs) != 1 || rs[0].c2 <= rs[0].c1 || rs[0].r2 <= rs[0].r1 {
			continue
		}
		r := rs[0]
		abs := func(row, col int) string {
			n, _ := excelize.CoordinatesToCellName(col+1, row+1, true)
			return n
		}
		var series []excelize.ChartSeries
		for col := r.c1 + 1; col <= r.c2; col++ {
			s := excelize.ChartSeries{
				Name:       q + abs(r.r1, col),
				Categories: q + abs(r.r1+1, r.c1) + ":" + abs(r.r2, r.c1),
				Values:     q + abs(r.r1+1, col) + ":" + abs(r.r2, col),
			}
			if i := col - r.c1 - 1; i < len(c.Colors) && c.Colors[i] != "" {
				s.Fill = excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{strings.TrimPrefix(c.Colors[i], "#")}}
			}
			series = append(series, s)
		}
		ch := &excelize.Chart{Type: kind, Series: series, Legend: excelize.ChartLegend{Position: "bottom"}}
		if c.Title != "" {
			ch.Title = excelize.ChartTitle{Paragraph: []excelize.RichTextRun{{Text: c.Title}}}
		}
		if c.XTitle != "" {
			ch.XAxis.Title = excelize.ChartTitle{Paragraph: []excelize.RichTextRun{{Text: c.XTitle}}}
		}
		if c.YTitle != "" {
			ch.YAxis.Title = excelize.ChartTitle{Paragraph: []excelize.RichTextRun{{Text: c.YTitle}}}
		}
		at, _ := excelize.CoordinatesToCellName(r.c2+3, r.r1+1)
		if err := f.AddChart(sheet, at, ch); err != nil {
			return err
		}
	}
	return nil
}

// ---- reading ---------------------------------------------------------------------------------------------------------------------------------

type xmlRef struct {
	F string `xml:",chardata"`
}

type xmlSer struct {
	Tx struct {
		Ref xmlRef `xml:"strRef>f"`
	} `xml:"tx"`
	Cat struct {
		Str xmlRef `xml:"strRef>f"`
		Num xmlRef `xml:"numRef>f"`
	} `xml:"cat"`
	Val struct {
		Ref xmlRef `xml:"numRef>f"`
	} `xml:"val"`
	XVal struct {
		Ref xmlRef `xml:"numRef>f"`
	} `xml:"xVal"`
	YVal struct {
		Ref xmlRef `xml:"numRef>f"`
	} `xml:"yVal"`
	Fill struct {
		Color struct {
			V string `xml:"val,attr"`
		} `xml:"solidFill>srgbClr"`
	} `xml:"spPr"`
}

type xmlPlot struct {
	XMLName xml.Name
	BarDir  struct {
		V string `xml:"val,attr"`
	} `xml:"barDir"`
	Grouping struct {
		V string `xml:"val,attr"`
	} `xml:"grouping"`
	Ser []xmlSer `xml:"ser"`
}

type xmlChartDoc struct {
	Title struct {
		T []string `xml:"tx>rich>p>r>t"`
	} `xml:"chart>title"`
	Area struct {
		Plots []xmlPlot `xml:",any"`
	} `xml:"chart>plotArea"`
}

type xmlAnchors struct {
	Anchors []struct {
		Chart struct {
			ID string `xml:"id,attr"`
		} `xml:"graphicFrame>graphic>graphicData>chart"`
	} `xml:",any"`
}

type xmlRels struct {
	Rel []struct {
		ID     string `xml:"Id,attr"`
		Type   string `xml:"Type,attr"`
		Target string `xml:"Target,attr"`
	} `xml:"Relationship"`
}

func zipText(zr *zip.Reader, name string) []byte {
	name = strings.TrimPrefix(name, "/")
	for _, f := range zr.File {
		if f.Name == name {
			rc, err := f.Open()
			if err != nil {
				return nil
			}
			defer rc.Close()
			b, _ := io.ReadAll(io.LimitReader(rc, 8<<20))
			return b
		}
	}
	return nil
}

func relsOf(zr *zip.Reader, part string) map[string]string {
	dir, base := path.Split(part)
	var rels xmlRels
	_ = xml.Unmarshal(zipText(zr, dir+"_rels/"+base+".rels"), &rels)
	out := map[string]string{}
	for _, r := range rels.Rel {
		t := r.Target
		if strings.HasPrefix(t, "/") {
			t = strings.TrimPrefix(t, "/")
		} else {
			t = path.Clean(dir + t)
		}
		out[r.ID] = t
	}
	return out
}

// readCharts reads the charts of an xlsx file into the tabs they sit on. A chart over cells of its own sheet comes in as a
// Hearth chart over the block those cells make; one over other sheets is left out.
func readCharts(data []byte, tabs map[string]*Grid) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return
	}
	var wb struct {
		Sheets []struct {
			Name string `xml:"name,attr"`
			RID  string `xml:"id,attr"`
		} `xml:"sheets>sheet"`
	}
	if xml.Unmarshal(zipText(zr, "xl/workbook.xml"), &wb) != nil {
		return
	}
	wrels := relsOf(zr, "xl/workbook.xml")
	n := 0
	for _, sh := range wb.Sheets {
		g := tabs[sh.Name]
		part := wrels[sh.RID]
		if g == nil || part == "" {
			continue
		}
		var drawingID string
		var sx struct {
			Drawing struct {
				ID string `xml:"id,attr"`
			} `xml:"drawing"`
		}
		_ = xml.Unmarshal(zipText(zr, part), &sx)
		drawingID = sx.Drawing.ID
		srels := relsOf(zr, part)
		dpart := srels[drawingID]
		if dpart == "" {
			continue
		}
		var da xmlAnchors
		_ = xml.Unmarshal(zipText(zr, dpart), &da)
		drels := relsOf(zr, dpart)
		for _, a := range da.Anchors {
			cpart := drels[a.Chart.ID]
			if cpart == "" || len(g.Charts) >= 40 {
				continue
			}
			if c, ok := readChart(zipText(zr, cpart), sh.Name); ok {
				n++
				c.ID = "x" + strconv.Itoa(n)
				g.Charts = append(g.Charts, c)
			}
		}
	}
}

// refBlock turns 'Sheet'!$B$2:$B$6 into a rect when it names the given sheet.
func refBlock(ref, sheet string) (rect, bool) {
	ref = strings.TrimSpace(ref)
	i := strings.LastIndex(ref, "!")
	if i < 0 {
		return rect{}, false
	}
	name := strings.ReplaceAll(strings.Trim(ref[:i], "'"), "''", "'")
	if name != sheet {
		return rect{}, false
	}
	rs := parseRanges(ref[i+1:])
	if len(rs) != 1 {
		return rect{}, false
	}
	return rs[0], true
}

func readChart(data []byte, sheet string) (Chart, bool) {
	var doc xmlChartDoc
	if xml.Unmarshal(data, &doc) != nil || len(doc.Area.Plots) == 0 {
		return Chart{}, false
	}
	var p *xmlPlot
	typ := ""
	for i := range doc.Area.Plots {
		pl := &doc.Area.Plots[i]
		switch pl.XMLName.Local {
		case "barChart":
			col := pl.BarDir.V != "bar"
			switch pl.Grouping.V {
			case "stacked":
				typ = map[bool]string{true: "stackcol", false: "stackhbar"}[col]
			case "percentStacked":
				if col {
					typ = "stackcol100"
				} else {
					typ = "stackhbar"
				}
			default:
				typ = map[bool]string{true: "bar", false: "hbar"}[col]
			}
		case "bar3DChart":
			typ = "bar"
		case "lineChart", "line3DChart":
			typ = "line"
		case "areaChart", "area3DChart":
			typ = "area"
			if pl.Grouping.V == "stacked" {
				typ = "stackarea"
			}
		case "pieChart", "pie3DChart":
			typ = "pie"
		case "doughnutChart":
			typ = "donut"
		case "scatterChart":
			typ = "scatter"
		case "radarChart":
			typ = "radar"
		}
		if typ != "" {
			p = pl
			break
		}
	}
	if p == nil || len(p.Ser) == 0 {
		return Chart{}, false
	}
	var box *rect
	grow := func(r rect) {
		if box == nil {
			x := r
			box = &x
			return
		}
		box.r1, box.c1, box.r2, box.c2 = min(box.r1, r.r1), min(box.c1, r.c1), max(box.r2, r.r2), max(box.c2, r.c2)
	}
	var colors []string
	for _, s := range p.Ser {
		for _, ref := range []string{s.Tx.Ref.F, s.Cat.Str.F, s.Cat.Num.F, s.Val.Ref.F, s.XVal.Ref.F, s.YVal.Ref.F} {
			if ref == "" {
				continue
			}
			r, ok := refBlock(ref, sheet)
			if !ok {
				return Chart{}, false
			}
			grow(r)
		}
		if s.Fill.Color.V != "" {
			colors = append(colors, "#"+strings.ToLower(s.Fill.Color.V))
		} else {
			colors = append(colors, "")
		}
	}
	if box == nil || box.c2 <= box.c1 || box.r2 <= box.r1 {
		return Chart{}, false
	}
	c := Chart{Type: typ, Range: Addr(box.r1, box.c1) + ":" + Addr(box.r2, box.c2), Title: strings.Join(doc.Title.T, "")}
	for _, x := range colors {
		if x != "" && hexColor.MatchString(x) {
			c.Colors = colors
			break
		}
	}
	if !c.valid() {
		c.Colors, c.Title = nil, ""
	}
	return c, true
}
