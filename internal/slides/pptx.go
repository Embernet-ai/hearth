package slides

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"path"
	"strconv"
	"strings"
	"unicode/utf16"
)

const emuPerPx = 9525 // a 1280 by 720 slide is 12192000 by 6858000 EMU, the 16:9 size PowerPoint calls widescreen

func esc(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func emu(px float64) int64 { return int64(math.Round(px * emuPerPx)) }

func hex6(c string) string { return strings.ToUpper(strings.TrimPrefix(c, "#")) }

const (
	nsA = `xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"`
	nsR = `xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"`
	nsP = `xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main"`
	hdr = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"
)

const themeXML = hdr + `<a:theme ` + nsA + ` name="Hearth"><a:themeElements><a:clrScheme name="Hearth"><a:dk1><a:srgbClr val="000000"/></a:dk1><a:lt1><a:srgbClr val="FFFFFF"/></a:lt1><a:dk2><a:srgbClr val="1F2937"/></a:dk2><a:lt2><a:srgbClr val="F3F4F6"/></a:lt2><a:accent1><a:srgbClr val="1C7ED6"/></a:accent1><a:accent2><a:srgbClr val="D9480F"/></a:accent2><a:accent3><a:srgbClr val="2F9E44"/></a:accent3><a:accent4><a:srgbClr val="AE3EC9"/></a:accent4><a:accent5><a:srgbClr val="E67700"/></a:accent5><a:accent6><a:srgbClr val="0B7285"/></a:accent6><a:hlink><a:srgbClr val="1C7ED6"/></a:hlink><a:folHlink><a:srgbClr val="5F3DC4"/></a:folHlink></a:clrScheme><a:fontScheme name="Hearth"><a:majorFont><a:latin typeface="Calibri"/><a:ea typeface=""/><a:cs typeface=""/></a:majorFont><a:minorFont><a:latin typeface="Calibri"/><a:ea typeface=""/><a:cs typeface=""/></a:minorFont></a:fontScheme><a:fmtScheme name="Hearth"><a:fillStyleLst><a:solidFill><a:schemeClr val="phClr"/></a:solidFill><a:solidFill><a:schemeClr val="phClr"/></a:solidFill><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:fillStyleLst><a:lnStyleLst><a:ln w="6350"><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:ln><a:ln w="12700"><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:ln><a:ln w="19050"><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:ln></a:lnStyleLst><a:effectStyleLst><a:effectStyle><a:effectLst/></a:effectStyle><a:effectStyle><a:effectLst/></a:effectStyle><a:effectStyle><a:effectLst/></a:effectStyle></a:effectStyleLst><a:bgFillStyleLst><a:solidFill><a:schemeClr val="phClr"/></a:solidFill><a:solidFill><a:schemeClr val="phClr"/></a:solidFill><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:bgFillStyleLst></a:fmtScheme></a:themeElements></a:theme>`

const emptyTree = `<p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="0" cy="0"/><a:chOff x="0" y="0"/><a:chExt cx="0" cy="0"/></a:xfrm></p:grpSpPr>`

const masterXML = hdr + `<p:sldMaster ` + nsA + ` ` + nsR + ` ` + nsP + `><p:cSld><p:bg><p:bgRef idx="1001"><a:schemeClr val="bg1"/></p:bgRef></p:bg><p:spTree>` + emptyTree + `</p:spTree></p:cSld><p:clrMap bg1="lt1" tx1="dk1" bg2="lt2" tx2="dk2" accent1="accent1" accent2="accent2" accent3="accent3" accent4="accent4" accent5="accent5" accent6="accent6" hlink="hlink" folHlink="folHlink"/><p:sldLayoutIdLst><p:sldLayoutId id="2147483649" r:id="rId1"/></p:sldLayoutIdLst></p:sldMaster>`

const layoutXML = hdr + `<p:sldLayout ` + nsA + ` ` + nsR + ` ` + nsP + ` type="blank" preserve="1"><p:cSld name="Blank"><p:spTree>` + emptyTree + `</p:spTree></p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:sldLayout>`

func rels(items ...[3]string) string {
	var b strings.Builder
	b.WriteString(hdr + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`)
	for _, it := range items {
		fmt.Fprintf(&b, `<Relationship Id="%s" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/%s" Target="%s"/>`, it[0], it[1], it[2])
	}
	b.WriteString(`</Relationships>`)
	return b.String()
}

// PPTX writes the deck as a PowerPoint file. Text, shapes, pictures and backgrounds come across; speaker notes stay in Hearth.
func (d *Deck) PPTX() ([]byte, error) {
	d = d.Baked()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	put := func(name, body string) error {
		w, err := zw.Create(name)
		if err != nil {
			return err
		}
		_, err = io.WriteString(w, body)
		return err
	}
	putBytes := func(name string, b []byte) error {
		w, err := zw.Create(name)
		if err != nil {
			return err
		}
		_, err = w.Write(b)
		return err
	}
	scale := float64(d.W) / Width
	var ct strings.Builder
	ct.WriteString(hdr + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Default Extension="png" ContentType="image/png"/><Default Extension="jpeg" ContentType="image/jpeg"/><Default Extension="gif" ContentType="image/gif"/>`)
	ct.WriteString(`<Override PartName="/ppt/presentation.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.presentation.main+xml"/><Override PartName="/ppt/slideMasters/slideMaster1.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.slideMaster+xml"/><Override PartName="/ppt/slideLayouts/slideLayout1.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.slideLayout+xml"/><Override PartName="/ppt/theme/theme1.xml" ContentType="application/vnd.openxmlformats-officedocument.theme+xml"/>`)
	var pres, presRels strings.Builder
	presRels.WriteString(hdr + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slideMaster" Target="slideMasters/slideMaster1.xml"/><Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/theme" Target="theme/theme1.xml"/>`)
	pres.WriteString(hdr + `<p:presentation ` + nsA + ` ` + nsR + ` ` + nsP + `><p:sldMasterIdLst><p:sldMasterId id="2147483648" r:id="rId1"/></p:sldMasterIdLst><p:sldIdLst>`)
	for i, s := range d.Slides {
		n := i + 1
		fmt.Fprintf(&ct, `<Override PartName="/ppt/slides/slide%d.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.slide+xml"/>`, n)
		fmt.Fprintf(&presRels, `<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slide" Target="slides/slide%d.xml"/>`, n+2, n)
		fmt.Fprintf(&pres, `<p:sldId id="%d" r:id="rId%d"/>`, 255+n, n+2)
		var sb strings.Builder
		sb.WriteString(hdr + `<p:sld ` + nsA + ` ` + nsR + ` ` + nsP + `><p:cSld>`)
		if s.Bg != "" {
			fmt.Fprintf(&sb, `<p:bg><p:bgPr><a:solidFill><a:srgbClr val="%s"/></a:solidFill><a:effectLst/></p:bgPr></p:bg>`, hex6(s.Bg))
		}
		sb.WriteString(`<p:spTree>` + emptyTree)
		srels := [][3]string{{"rId1", "slideLayout", "../slideLayouts/slideLayout1.xml"}}
		for k, e := range s.Els {
			e = mediaText(e)
			id := k + 2
			switch e.T {
			case "img":
				mime, data, ok := dataURL(e.Src)
				if !ok {
					continue
				}
				ext := map[string]string{"image/png": "png", "image/jpeg": "jpeg", "image/gif": "gif"}[mime]
				if ext == "" {
					continue
				}
				name := fmt.Sprintf("image-%d-%d.%s", n, k, ext)
				if err := putBytes("ppt/media/"+name, data); err != nil {
					return nil, err
				}
				rid := fmt.Sprintf("rId%d", len(srels)+1)
				srels = append(srels, [3]string{rid, "image", "../media/" + name})
				fmt.Fprintf(&sb, `<p:pic><p:nvPicPr><p:cNvPr id="%d" name="Picture %d"%s/><p:cNvPicPr><a:picLocks noChangeAspect="1"/></p:cNvPicPr><p:nvPr/></p:nvPicPr><p:blipFill><a:blip r:embed="%s"/>%s<a:stretch><a:fillRect/></a:stretch></p:blipFill><p:spPr>%s<a:prstGeom prst="%s"><a:avLst/></a:prstGeom></p:spPr></p:pic>`, id, id, descr(e), rid, srcRect(e.Cr), xfrmOf(e, scale), maskGeom(e.Mask))
			case "table":
				fmt.Fprintf(&sb, `%s`, tableXML(e, id, scale))
			case "line", "arrow":
				ln := fmt.Sprintf(`<a:ln w="%d"><a:solidFill><a:srgbClr val="%s"/></a:solidFill>`, emu(max(1, e.SW)*scale), hex6(orStr(e.Stroke, "#000000")))
				if e.Dash != "" {
					ln += map[string]string{"dash": `<a:prstDash val="dash"/>`, "dot": `<a:prstDash val="sysDot"/>`}[e.Dash]
				}
				if e.AT {
					ln += `<a:headEnd type="triangle"/>`
				}
				if e.AH || e.T == "arrow" && !e.AT {
					ln += `<a:tailEnd type="triangle"/>`
				}
				ln += `</a:ln>`
				fmt.Fprintf(&sb, `<p:cxnSp><p:nvCxnSpPr><p:cNvPr id="%d" name="Line %d"%s/><p:cNvCxnSpPr/><p:nvPr/></p:nvCxnSpPr><p:spPr>%s<a:prstGeom prst="line"><a:avLst/></a:prstGeom>%s</p:spPr></p:cxnSp>`, id, id, descr(e), xfrmOf(e, scale), ln)
			default:
				geom := geomOf(e.T)
				if geom == "" {
					geom = "rect"
				}
				off := xfrmOf(e, scale)
				fill := `<a:noFill/>`
				if e.Fill != "" {
					fill = fmt.Sprintf(`<a:solidFill><a:srgbClr val="%s">%s</a:srgbClr></a:solidFill>`, hex6(e.Fill), alpha(e.Op))
					if e.GK != "" && e.Fill2 != "" {
						shade := `<a:lin ang="` + strconv.Itoa(int(math.Round(e.GA*60000))) + `" scaled="0"/>`
						if e.GK == "radial" {
							shade = `<a:path path="circle"><a:fillToRect l="50000" t="50000" r="50000" b="50000"/></a:path>`
						}
						fill = fmt.Sprintf(`<a:gradFill rotWithShape="1"><a:gsLst><a:gs pos="0"><a:srgbClr val="%s">%s</a:srgbClr></a:gs><a:gs pos="100000"><a:srgbClr val="%s">%s</a:srgbClr></a:gs></a:gsLst>%s</a:gradFill>`, hex6(e.Fill), alpha(e.Op), hex6(e.Fill2), alpha(e.Op), shade)
					}
				}
				line := `<a:ln><a:noFill/></a:ln>`
				if e.Stroke != "" && e.SW > 0 {
					line = fmt.Sprintf(`<a:ln w="%d"><a:solidFill><a:srgbClr val="%s"/></a:solidFill>%s</a:ln>`, emu(e.SW*scale), hex6(e.Stroke), map[string]string{"dash": `<a:prstDash val="dash"/>`, "dot": `<a:prstDash val="sysDot"/>`}[e.Dash])
				}
				box := ""
				if e.T == "text" {
					box = ` txBox="1"`
				}
				fmt.Fprintf(&sb, `<p:sp><p:nvSpPr><p:cNvPr id="%d" name="Shape %d"%s/><p:cNvSpPr%s/><p:nvPr/></p:nvSpPr><p:spPr>%s<a:prstGeom prst="%s"><a:avLst/></a:prstGeom>%s%s</p:spPr>`, id, id, descr(e), box, off, geom, fill, line)
				sb.WriteString(`<p:txBody><a:bodyPr wrap="square" lIns="91440" tIns="45720" rIns="91440" bIns="45720" rtlCol="0" anchor="` + anchorOf(e) + `">` + map[bool]string{true: `<a:normAutofit/>`, false: ""}[e.Fit == "shrink"] + `</a:bodyPr><a:lstStyle/>`)
				algn := map[string]string{"c": "ctr", "r": "r"}[e.Al]
				if algn == "" {
					algn = "l"
				}
				size := e.Size
				if size == 0 {
					size = 24
				}
				for _, segs := range e.Segments() {
					fmt.Fprintf(&sb, `<a:p><a:pPr algn="%s"%s>%s%s</a:pPr>`, algn, bulletInd(e), lineSpacing(e), bullet(e))
					for _, sg := range segs {
						if sg.Text == "" {
							continue
						}
						v := sg.El
						sz := v.Size
						if sz == 0 {
							sz = 24
						}
						attrs := fmt.Sprintf(` lang="en-US" sz="%d"`, int(math.Round(sz*scale*75)))
						if v.B {
							attrs += ` b="1"`
						}
						if v.I {
							attrs += ` i="1"`
						}
						if v.U {
							attrs += ` u="sng"`
						}
						if v.St {
							attrs += ` strike="sngStrike"`
						}
						color := "000000"
						if v.C != "" {
							color = hex6(v.C)
						}
						fmt.Fprintf(&sb, `<a:r><a:rPr%s><a:solidFill><a:srgbClr val="%s"/></a:solidFill>%s</a:rPr><a:t>%s</a:t></a:r>`, attrs, color, fontFace(v), esc(sg.Text))
					}
					sb.WriteString(`</a:p>`)
				}
				sb.WriteString(`</p:txBody></p:sp>`)
			}
		}
		sb.WriteString(`</p:spTree></p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:sld>`)
		if err := put(fmt.Sprintf("ppt/slides/slide%d.xml", n), sb.String()); err != nil {
			return nil, err
		}
		if err := put(fmt.Sprintf("ppt/slides/_rels/slide%d.xml.rels", n), rels(srels...)); err != nil {
			return nil, err
		}
	}
	ct.WriteString(`</Types>`)
	presRels.WriteString(`</Relationships>`)
	fmt.Fprintf(&pres, `</p:sldIdLst><p:sldSz cx="%d" cy="%d"/><p:notesSz cx="6858000" cy="9144000"/></p:presentation>`, emu(float64(d.W)), emu(float64(d.H)))
	for name, body := range map[string]string{
		"[Content_Types].xml":                          ct.String(),
		"_rels/.rels":                                  rels([3]string{"rId1", "officeDocument", "ppt/presentation.xml"}),
		"ppt/presentation.xml":                         pres.String(),
		"ppt/_rels/presentation.xml.rels":              presRels.String(),
		"ppt/slideMasters/slideMaster1.xml":            masterXML,
		"ppt/slideMasters/_rels/slideMaster1.xml.rels": rels([3]string{"rId1", "slideLayout", "../slideLayouts/slideLayout1.xml"}, [3]string{"rId2", "theme", "../theme/theme1.xml"}),
		"ppt/slideLayouts/slideLayout1.xml":            layoutXML,
		"ppt/slideLayouts/_rels/slideLayout1.xml.rels": rels([3]string{"rId1", "slideMaster", "../slideMasters/slideMaster1.xml"}),
		"ppt/theme/theme1.xml":                         themeXML,
	} {
		if err := put(name, body); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func dataURL(s string) (mime string, data []byte, ok bool) {
	rest, found := strings.CutPrefix(s, "data:")
	if !found {
		return "", nil, false
	}
	meta, b64, found := strings.Cut(rest, ",")
	if !found || !strings.HasSuffix(meta, ";base64") {
		return "", nil, false
	}
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return "", nil, false
	}
	return strings.TrimSuffix(meta, ";base64"), raw, true
}

// ---- reading a PowerPoint file ----

type xRel struct {
	ID     string `xml:"Id,attr"`
	Type   string `xml:"Type,attr"`
	Target string `xml:"Target,attr"`
}

type xColor struct {
	Val string `xml:"val,attr"`
}

type xFill struct {
	Solid *struct {
		C xColor `xml:"srgbClr"`
	} `xml:"solidFill"`
	NoFill *struct{} `xml:"noFill"`
	Grad   *struct {
		Stops []struct {
			C xColor `xml:"srgbClr"`
		} `xml:"gsLst>gs"`
		Lin *struct {
			Ang int64 `xml:"ang,attr"`
		} `xml:"lin"`
		Path *struct{} `xml:"path"`
	} `xml:"gradFill"`
}

type xXfrm struct {
	Rot   int64  `xml:"rot,attr"`
	FlipH string `xml:"flipH,attr"`
	FlipV string `xml:"flipV,attr"`
	Off   struct {
		X int64 `xml:"x,attr"`
		Y int64 `xml:"y,attr"`
	} `xml:"off"`
	Ext struct {
		CX int64 `xml:"cx,attr"`
		CY int64 `xml:"cy,attr"`
	} `xml:"ext"`
}

// xCxn is a straight line or connector.
type xCxn struct {
	NV struct {
		C struct {
			Descr string `xml:"descr,attr"`
		} `xml:"cNvPr"`
	} `xml:"nvCxnSpPr"`
	SP struct {
		Xfrm *xXfrm `xml:"xfrm"`
		Ln   *struct {
			W int64 `xml:"w,attr"`
			xFill
			Dash *struct {
				Val string `xml:"val,attr"`
			} `xml:"prstDash"`
			Head *struct {
				Type string `xml:"type,attr"`
			} `xml:"headEnd"`
			Tail *struct {
				Type string `xml:"type,attr"`
			} `xml:"tailEnd"`
		} `xml:"ln"`
	} `xml:"spPr"`
}

type xSp struct {
	NV struct {
		C struct {
			Descr string `xml:"descr,attr"`
		} `xml:"cNvPr"`
		PH *struct {
			Type string `xml:"type,attr"`
			Idx  string `xml:"idx,attr"`
		} `xml:"nvPr>ph"`
	} `xml:"nvSpPr"`
	SP struct {
		Xfrm *xXfrm `xml:"xfrm"`
		Geom *struct {
			Prst string `xml:"prst,attr"`
		} `xml:"prstGeom"`
		xFill
		Ln *struct {
			W int64 `xml:"w,attr"`
			xFill
			Dash *struct {
				Val string `xml:"val,attr"`
			} `xml:"prstDash"`
		} `xml:"ln"`
	} `xml:"spPr"`
	Body *struct {
		Pr struct {
			Anchor string    `xml:"anchor,attr"`
			Shrink *struct{} `xml:"normAutofit"`
		} `xml:"bodyPr"`
		Paras []struct {
			PPr struct {
				Algn string `xml:"algn,attr"`
				Sp   *struct {
					Pct struct {
						Val int `xml:"val,attr"`
					} `xml:"spcPct"`
				} `xml:"lnSpc"`
				BuChar *struct{} `xml:"buChar"`
				BuNum  *struct{} `xml:"buAutoNum"`
			} `xml:"pPr"`
			Runs []struct {
				RPr struct {
					Sz  int    `xml:"sz,attr"`
					B   string `xml:"b,attr"`
					I   string `xml:"i,attr"`
					U   string `xml:"u,attr"`
					St  string `xml:"strike,attr"`
					Lat struct {
						Face string `xml:"typeface,attr"`
					} `xml:"latin"`
					Fill struct {
						C xColor `xml:"srgbClr"`
					} `xml:"solidFill"`
				} `xml:"rPr"`
				T string `xml:"t"`
			} `xml:"r"`
			Fields []struct {
				T string `xml:"t"`
			} `xml:"fld"`
			Breaks []struct{} `xml:"br"`
		} `xml:"p"`
	} `xml:"txBody"`
}

type xPic struct {
	NV struct {
		C struct {
			Descr string `xml:"descr,attr"`
		} `xml:"cNvPr"`
	} `xml:"nvPicPr"`
	Blip struct {
		Embed string `xml:"embed,attr"`
	} `xml:"blipFill>blip"`
	Src *struct {
		LS string `xml:"l,attr"`
		TS string `xml:"t,attr"`
		RS string `xml:"r,attr"`
		BS string `xml:"b,attr"`
	} `xml:"blipFill>srcRect"`
	SP struct {
		Xfrm *xXfrm `xml:"xfrm"`
		Geom *struct {
			Prst string `xml:"prst,attr"`
		} `xml:"prstGeom"`
	} `xml:"spPr"`
}

type xSlide struct {
	Bg struct {
		Solid *struct {
			C xColor `xml:"srgbClr"`
		} `xml:"bgPr>solidFill"`
	} `xml:"cSld>bg"`
}

func readRels(files map[string]*zip.File, name string) (map[string]xRel, error) {
	out := map[string]xRel{}
	f := files[name]
	if f == nil {
		return out, nil
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	var doc struct {
		R []xRel `xml:"Relationship"`
	}
	if err := xml.NewDecoder(rc).Decode(&doc); err != nil {
		return nil, err
	}
	for _, r := range doc.R {
		out[r.ID] = r
	}
	return out, nil
}

func readAll(files map[string]*zip.File, name string) ([]byte, error) {
	f := files[name]
	if f == nil {
		return nil, fmt.Errorf("slides: the file has no %s", name)
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, 64<<20))
}

func target(from, t string) string {
	if strings.HasPrefix(t, "/") {
		return strings.TrimPrefix(t, "/")
	}
	return path.Clean(path.Join(path.Dir(from), t))
}

// FromPPTX reads a PowerPoint file. It brings text, shapes, pictures and backgrounds; what it cannot read (tables, charts, SmartArt,
// animations) is left out and counted in the notes it returns.
func FromPPTX(data []byte) (*Deck, []string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, nil, errors.New("slides: that is not a PowerPoint file")
	}
	files := map[string]*zip.File{}
	for _, f := range zr.File {
		files[f.Name] = f
	}
	pb, err := readAll(files, "ppt/presentation.xml")
	if err != nil {
		return nil, nil, err
	}
	var pres struct {
		Size struct {
			CX int64 `xml:"cx,attr"`
			CY int64 `xml:"cy,attr"`
		} `xml:"sldSz"`
		IDs []struct {
			RID string `xml:"id,attr"`
		} `xml:"sldIdLst>sldId"`
	}
	if err := xml.Unmarshal(pb, &pres); err != nil {
		return nil, nil, err
	}
	prels, err := readRels(files, "ppt/_rels/presentation.xml.rels")
	if err != nil {
		return nil, nil, err
	}
	if pres.Size.CX < 1 || pres.Size.CY < 1 {
		pres.Size.CX, pres.Size.CY = 12192000, 6858000
	}
	// everything is placed on a canvas 1280 wide, whatever the file's own size
	k := float64(Width) / float64(pres.Size.CX)
	d := &Deck{V: 1, W: Width, H: int(math.Round(float64(pres.Size.CY) * k))}
	var notes []string
	skipped := 0
	pictureTooBig := 0
	for si, sid := range pres.IDs {
		rel, ok := prels[sid.RID]
		if !ok {
			continue
		}
		if len(d.Slides) >= maxSlides {
			notes = append(notes, "Only the first 300 slides were brought in.")
			break
		}
		spath := target("ppt/presentation.xml", rel.Target)
		sb, err := readAll(files, spath)
		if err != nil {
			return nil, nil, err
		}
		srels, _ := readRels(files, path.Join(path.Dir(spath), "_rels", path.Base(spath)+".rels"))
		layout := map[string]xXfrm{} // placeholder boxes from this slide's layout, then its master
		for _, r := range srels {
			if strings.HasSuffix(r.Type, "/slideLayout") {
				lpath := target(spath, r.Target)
				collectPlaceholders(files, lpath, layout)
				lrels, _ := readRels(files, path.Join(path.Dir(lpath), "_rels", path.Base(lpath)+".rels"))
				for _, mr := range lrels {
					if strings.HasSuffix(mr.Type, "/slideMaster") {
						collectPlaceholders(files, target(lpath, mr.Target), layout)
					}
				}
			}
		}
		var sl xSlide
		_ = xml.Unmarshal(sb, &sl)
		slide := Slide{ID: "s" + strconv.Itoa(si+1), Els: []El{}}
		if sl.Bg.Solid != nil && len(sl.Bg.Solid.C.Val) == 6 {
			slide.Bg = "#" + strings.ToLower(sl.Bg.Solid.C.Val)
		}
		dec := xml.NewDecoder(bytes.NewReader(sb))
		n := 0
		for {
			tok, err := dec.Token()
			if err != nil {
				break
			}
			st, ok := tok.(xml.StartElement)
			if !ok {
				continue
			}
			switch st.Name.Local {
			case "sp":
				var sp xSp
				if dec.DecodeElement(&sp, &st) != nil {
					continue
				}
				e, ok := spToEl(sp, layout, k)
				if !ok {
					continue
				}
				n++
				e.ID = "e" + strconv.Itoa(n)
				if len(slide.Els) < maxEls {
					slide.Els = append(slide.Els, e)
				}
			case "cxnSp":
				var cx xCxn
				if dec.DecodeElement(&cx, &st) != nil || cx.SP.Xfrm == nil {
					continue
				}
				e := El{T: "line", X: round1(float64(cx.SP.Xfrm.Off.X) * k), Y: round1(float64(cx.SP.Xfrm.Off.Y) * k), W: max(1, round1(float64(cx.SP.Xfrm.Ext.CX)*k)), H: max(1, round1(float64(cx.SP.Xfrm.Ext.CY)*k)), Alt: cx.NV.C.Descr, Stroke: "#000000", SW: 3}
				e.Rot, e.FX, e.FY = rotOf(cx.SP.Xfrm)
				if l := cx.SP.Ln; l != nil {
					if l.W > 0 {
						e.SW = max(1, round1(float64(l.W)*k))
					}
					if l.Solid != nil && len(l.Solid.C.Val) == 6 {
						e.Stroke = "#" + strings.ToLower(l.Solid.C.Val)
					}
					if l.Dash != nil {
						e.Dash = dashOf(l.Dash.Val)
					}
					e.AH = l.Tail != nil && l.Tail.Type != "" && l.Tail.Type != "none"
					e.AT = l.Head != nil && l.Head.Type != "" && l.Head.Type != "none"
				}
				n++
				e.ID = "e" + strconv.Itoa(n)
				if len(slide.Els) < maxEls {
					slide.Els = append(slide.Els, e)
				}
			case "pic":
				var pic xPic
				if dec.DecodeElement(&pic, &st) != nil {
					continue
				}
				r, ok := srels[pic.Blip.Embed]
				if !ok || pic.SP.Xfrm == nil {
					continue
				}
				img, err := readAll(files, target(spath, r.Target))
				if err != nil {
					continue
				}
				mime := map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif"}[strings.ToLower(path.Ext(r.Target))]
				src := "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(img)
				if mime == "" || len(src) > maxPictureBytes {
					pictureTooBig++
					continue
				}
				x := pic.SP.Xfrm
				n++
				pe := El{ID: "e" + strconv.Itoa(n), T: "img", X: round1(float64(x.Off.X) * k), Y: round1(float64(x.Off.Y) * k), W: round1(float64(x.Ext.CX) * k), H: round1(float64(x.Ext.CY) * k), Src: src, Alt: pic.NV.C.Descr}
				pe.Rot, pe.FX, pe.FY = rotOf(x)
				if pic.Src != nil {
					pe.Cr = cropOf(pic.Src.LS, pic.Src.TS, pic.Src.RS, pic.Src.BS)
				}
				if pic.SP.Geom != nil {
					for m, g := range map[string]string{"ellipse": "ellipse", "round": "roundRect", "tri": "triangle", "diamond": "diamond", "star": "star5"} {
						if g == pic.SP.Geom.Prst {
							pe.Mask = m
						}
					}
				}
				if len(slide.Els) < maxEls {
					slide.Els = append(slide.Els, pe)
				}
			case "graphicFrame":
				var gf xFrame
				if err := dec.DecodeElement(&gf, &st); err != nil || len(gf.Tbl.Rows) == 0 || gf.Xfrm == nil {
					skipped++
					continue
				}
				n++
				te := tableEl(gf, k)
				te.ID = "e" + strconv.Itoa(n)
				if len(slide.Els) < maxEls && te.Tbl != "" {
					slide.Els = append(slide.Els, te)
				} else {
					skipped++
				}
			}
		}
		d.Slides = append(d.Slides, slide)
	}
	if len(d.Slides) == 0 {
		return nil, nil, errors.New("slides: that file has no slides in it")
	}
	if skipped > 0 {
		notes = append(notes, fmt.Sprintf("%d tables, charts or diagrams were left out; Hearth reads text, shapes and pictures.", skipped))
	}
	if pictureTooBig > 0 {
		notes = append(notes, fmt.Sprintf("%d pictures were too large or in a format Hearth does not read and were left out.", pictureTooBig))
	}
	return d, notes, nil
}

func round1(f float64) float64 { return math.Round(f*10) / 10 }

func collectPlaceholders(files map[string]*zip.File, name string, into map[string]xXfrm) {
	b, err := readAll(files, name)
	if err != nil {
		return
	}
	dec := xml.NewDecoder(bytes.NewReader(b))
	for {
		tok, err := dec.Token()
		if err != nil {
			return
		}
		if st, ok := tok.(xml.StartElement); ok && st.Name.Local == "sp" {
			var sp xSp
			if dec.DecodeElement(&sp, &st) != nil || sp.NV.PH == nil || sp.SP.Xfrm == nil {
				continue
			}
			key := sp.NV.PH.Type + "|" + sp.NV.PH.Idx
			if _, have := into[key]; !have { // the layout comes first and wins over the master
				into[key] = *sp.SP.Xfrm
			}
		}
	}
}

func spToEl(sp xSp, layout map[string]xXfrm, k float64) (El, bool) {
	var xf *xXfrm
	if sp.SP.Xfrm != nil {
		xf = sp.SP.Xfrm
	} else if sp.NV.PH != nil {
		if v, ok := layout[sp.NV.PH.Type+"|"+sp.NV.PH.Idx]; ok {
			xf = &v
		} else if v, ok := layout[sp.NV.PH.Type+"|"]; ok {
			xf = &v
		} else if v, ok := layout["|"+sp.NV.PH.Idx]; ok {
			xf = &v
		}
	}
	if xf == nil {
		return El{}, false
	}
	var text []string
	var first *struct {
		Sz   int
		B, I bool
		U    bool
		C    string
		St   bool
		Font string
	}
	al := ""
	var got []gotRun
	off := 0
	if sp.Body != nil {
		for _, p := range sp.Body.Paras {
			var line strings.Builder
			for _, r := range p.Runs {
				line.WriteString(r.T)
				if n := len(utf16.Encode([]rune(r.T))); n > 0 {
					col := ""
					if len(r.RPr.Fill.C.Val) == 6 {
						col = "#" + strings.ToLower(r.RPr.Fill.C.Val)
					}
					got = append(got, gotRun{off, off + n, r.RPr.Sz, r.RPr.B == "1" || r.RPr.B == "true", r.RPr.I == "1" || r.RPr.I == "true", r.RPr.U != "" && r.RPr.U != "none", r.RPr.St != "" && r.RPr.St != "noStrike", col, plainFont(r.RPr.Lat.Face)})
					off += n
				}
				if first == nil && r.T != "" {
					c := ""
					if len(r.RPr.Fill.C.Val) == 6 {
						c = "#" + strings.ToLower(r.RPr.Fill.C.Val)
					}
					first = &struct {
						Sz   int
						B, I bool
						U    bool
						C    string
						St   bool
						Font string
					}{r.RPr.Sz, r.RPr.B == "1" || r.RPr.B == "true", r.RPr.I == "1" || r.RPr.I == "true", r.RPr.U != "" && r.RPr.U != "none", c, r.RPr.St != "" && r.RPr.St != "noStrike", plainFont(r.RPr.Lat.Face)}
				}
			}
			for _, f := range p.Fields {
				line.WriteString(f.T)
				off += len(utf16.Encode([]rune(f.T)))
			}
			off++ // the line break
			text = append(text, line.String())
			if al == "" {
				switch p.PPr.Algn {
				case "ctr":
					al = "c"
				case "r":
					al = "r"
				}
			}
		}
	}
	e := El{T: "text", X: round1(float64(xf.Off.X) * k), Y: round1(float64(xf.Off.Y) * k), W: max(1, round1(float64(xf.Ext.CX)*k)), H: max(1, round1(float64(xf.Ext.CY)*k)), Al: al}
	body := strings.TrimRight(strings.Join(text, "\n"), "\n")
	hasFill := sp.SP.Solid != nil && len(sp.SP.Solid.C.Val) == 6
	if hasFill {
		e.Fill = "#" + strings.ToLower(sp.SP.Solid.C.Val)
	} else if g := sp.SP.Grad; g != nil && len(g.Stops) >= 2 && len(g.Stops[0].C.Val) == 6 && len(g.Stops[len(g.Stops)-1].C.Val) == 6 {
		hasFill = true
		e.Fill = "#" + strings.ToLower(g.Stops[0].C.Val)
		e.Fill2 = "#" + strings.ToLower(g.Stops[len(g.Stops)-1].C.Val)
		if g.Path != nil {
			e.GK = "radial"
		} else {
			e.GK = "linear"
			if g.Lin != nil {
				e.GA = math.Mod(float64(g.Lin.Ang)/60000, 360)
			}
		}
	}
	if sp.SP.Ln != nil && sp.SP.Ln.Solid != nil && len(sp.SP.Ln.Solid.C.Val) == 6 {
		e.Stroke = "#" + strings.ToLower(sp.SP.Ln.Solid.C.Val)
		e.SW = max(1, round1(float64(sp.SP.Ln.W)*k))
	}
	if sp.SP.Geom != nil && prstTypes[sp.SP.Geom.Prst] != "" {
		e.T = prstTypes[sp.SP.Geom.Prst]
	} else if sp.SP.Geom != nil && body == "" {
		e.T = "rect"
		if t, ok := prstTypes[sp.SP.Geom.Prst]; ok {
			e.T = t
		}
	}
	if sp.SP.Xfrm != nil {
		e.Rot, e.FX, e.FY = rotOf(sp.SP.Xfrm)
	}
	e.Alt = sp.NV.C.Descr
	if sp.SP.Ln != nil && sp.SP.Ln.Dash != nil {
		e.Dash = dashOf(sp.SP.Ln.Dash.Val)
	}
	if sp.Body != nil {
		if sp.Body.Pr.Shrink != nil {
			e.Fit = "shrink"
		}
		switch sp.Body.Pr.Anchor {
		case "ctr":
			e.VA = "m"
		case "b":
			e.VA = "b"
		}
		for _, p := range sp.Body.Paras {
			if p.PPr.BuChar != nil {
				e.List = "ul"
			} else if p.PPr.BuNum != nil {
				e.List = "ol"
			}
			if p.PPr.Sp != nil && p.PPr.Sp.Pct.Val > 0 && e.LS == 0 {
				e.LS = math.Round(float64(p.PPr.Sp.Pct.Val)/100000*1.2*100) / 100
			}
		}
	}
	if body == "" && !hasFill && e.Stroke == "" {
		return El{}, false // an empty placeholder
	}
	if body != "" {
		e.Text = body
		e.Size = 24
		if first != nil {
			if first.Sz > 0 {
				// points on the file's own slide, to pixels on ours
				e.Size = math.Max(6, math.Min(400, round1(float64(first.Sz)/100/0.75*k*emuPerPx)))
			}
			e.B, e.I, e.U, e.C = first.B, first.I, first.U, first.C
			e.St, e.Font = first.St, first.Font
		}
		// the item's own style is the one most of its text has; runs carry the rest
		if dom, ok := dominant(got); ok {
			if dom.sz > 0 {
				e.Size = math.Max(6, math.Min(400, round1(float64(dom.sz)/100/0.75*k*emuPerPx)))
			}
			e.B, e.I, e.U, e.St, e.C, e.Font = dom.b, dom.i, dom.u, dom.st, dom.c, dom.font
		}
		e.Runs = runsFrom(got, e, k)
	}
	return e, true
}

func orStr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// descr is a shape's text for a screen reader, in the file's own attribute.
func descr(e El) string {
	if e.Alt == "" {
		return ""
	}
	return ` descr="` + esc(e.Alt) + `"`
}

// xfrmOf places an item, turned and flipped as it is on the slide.
func xfrmOf(e El, scale float64) string {
	attrs := ""
	if e.Rot != 0 {
		attrs += fmt.Sprintf(` rot="%d"`, int(math.Round(math.Mod(e.Rot+360, 360)*60000)))
	}
	if e.FX {
		attrs += ` flipH="1"`
	}
	if e.FY {
		attrs += ` flipV="1"`
	}
	return fmt.Sprintf(`<a:xfrm%s><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm>`, attrs, emu(e.X*scale), emu(e.Y*scale), emu(e.W*scale), emu(e.H*scale))
}

func alpha(op float64) string {
	if op <= 0 || op >= 1 {
		return ""
	}
	return fmt.Sprintf(`<a:alpha val="%d"/>`, int(math.Round(op*100000)))
}

func anchorOf(e El) string {
	switch e.VA {
	case "m":
		return "ctr"
	case "b":
		return "b"
	}
	return "t"
}

func lineSpacing(e El) string {
	if e.LS <= 0 {
		return ""
	}
	return fmt.Sprintf(`<a:lnSpc><a:spcPct val="%d"/></a:lnSpc>`, int(math.Round(e.LS*100000/1.2)))
}

func bullet(e El) string {
	switch e.List {
	case "ul":
		return `<a:buFont typeface="Arial"/><a:buChar char="&#8226;"/>`
	case "ol":
		return `<a:buFont typeface="+mj-lt"/><a:buAutoNum type="arabicPeriod"/>`
	}
	return ""
}

func bulletInd(e El) string {
	if e.List == "" {
		return ""
	}
	return ` marL="342900" indent="-342900"`
}

func fontFace(e El) string {
	if e.Font == "" {
		return ""
	}
	return `<a:latin typeface="` + esc(e.Font) + `"/>`
}

var prstTypes = map[string]string{"ellipse": "ellipse", "roundRect": "round", "triangle": "tri", "diamond": "diamond", "star5": "star", "rightArrow": "rarrow", "leftArrow": "larrow"}

func rotOf(x *xXfrm) (rot float64, fx, fy bool) {
	rot = math.Round(float64(x.Rot)/60000*10) / 10
	if rot > 180 {
		rot -= 360
	}
	return rot, x.FlipH == "1" || x.FlipH == "true", x.FlipV == "1" || x.FlipV == "true"
}

func dashOf(v string) string {
	switch v {
	case "dash", "lgDash", "dashDot", "lgDashDot", "sysDash":
		return "dash"
	case "sysDot", "dot", "sysDashDot":
		return "dot"
	}
	return ""
}

// plainFont keeps a font name the deck accepts; theme names such as +mj-lt are dropped.
func plainFont(f string) string {
	if fontRE.MatchString(f) {
		return f
	}
	return ""
}

// srcRect is a picture's crop, written in thousandths of a percent.
func srcRect(cr string) string {
	if cr == "" {
		return ""
	}
	p := strings.Split(cr, ",")
	if len(p) != 4 {
		return ""
	}
	var v [4]int
	for i := range p {
		f, _ := strconv.ParseFloat(p[i], 64)
		v[i] = int(math.Round(f * 100000))
	}
	return fmt.Sprintf(`<a:srcRect l="%d" t="%d" r="%d" b="%d"/>`, v[0], v[1], v[2], v[3])
}

func maskGeom(m string) string {
	if g := map[string]string{"ellipse": "ellipse", "round": "roundRect", "tri": "triangle", "diamond": "diamond", "star": "star5"}[m]; g != "" {
		return g
	}
	return "rect"
}

func cropOf(l, t, r, b string) string {
	f := func(s string) float64 {
		n, _ := strconv.Atoi(s)
		return math.Max(0, math.Min(0.9, float64(n)/100000))
	}
	v := [4]float64{f(l), f(t), f(r), f(b)}
	if v == [4]float64{} || v[0]+v[2] > 0.9 || v[1]+v[3] > 0.9 {
		return ""
	}
	return fmt.Sprintf("%g,%g,%g,%g", v[0], v[1], v[2], v[3])
}

// xFrame is a graphic frame; a table is the one kind Hearth reads.
type xFrame struct {
	Xfrm *xXfrm `xml:"xfrm"`
	Tbl  struct {
		Pr struct {
			First string `xml:"firstRow,attr"`
		} `xml:"tblPr"`
		Cols []struct {
			W int64 `xml:"w,attr"`
		} `xml:"tblGrid>gridCol"`
		Rows []struct {
			Cells []struct {
				GridSpan int    `xml:"gridSpan,attr"`
				RowSpan  int    `xml:"rowSpan,attr"`
				HMerge   string `xml:"hMerge,attr"`
				VMerge   string `xml:"vMerge,attr"`
				Paras    []struct {
					Runs []struct {
						Pr struct {
							Sz int `xml:"sz,attr"`
						} `xml:"rPr"`
						T string `xml:"t"`
					} `xml:"r"`
				} `xml:"txBody>p"`
				Fill struct {
					Val string `xml:"val,attr"`
				} `xml:"tcPr>solidFill>srgbClr"`
			} `xml:"tc"`
		} `xml:"tr"`
	} `xml:"graphic>graphicData>tbl"`
}

func tableEl(f xFrame, k float64) El {
	var t Table
	size := 20.0
	t.Head = f.Tbl.Pr.First == "1" || f.Tbl.Pr.First == "true"
	cols := len(f.Tbl.Cols)
	if cols == 0 && len(f.Tbl.Rows) > 0 {
		cols = len(f.Tbl.Rows[0].Cells)
	}
	if cols < 1 || cols > maxTblCols || len(f.Tbl.Rows) > maxTblRows {
		return El{}
	}
	for _, r := range f.Tbl.Rows {
		row := make([]string, cols)
		for i, c := range r.Cells {
			if i >= cols {
				break
			}
			var lines []string
			for _, p := range c.Paras {
				var sb strings.Builder
				for _, run := range p.Runs {
					sb.WriteString(run.T)
					if run.Pr.Sz > 0 && size == 20 {
						size = math.Max(6, math.Min(400, round1(float64(run.Pr.Sz)/100/0.75*k*emuPerPx)))
					}
				}
				lines = append(lines, sb.String())
			}
			if v := "#" + strings.ToLower(c.Fill.Val); len(v) == 7 && colorRE.MatchString(v) && !(t.Head && len(t.Rows) == 0) {
				if t.FL == nil {
					t.FL = map[string]string{}
				}
				t.FL[fmt.Sprintf("%d,%d", len(t.Rows), i)] = v
			}
			row[i] = strings.TrimRight(strings.Join(lines, "\n"), "\n")
			if len(row[i]) > maxTblCell {
				row[i] = row[i][:maxTblCell]
			}
		}
		t.Rows = append(t.Rows, row)
		var mrow [][4]int
		for i, c := range r.Cells {
			if i < cols && (c.GridSpan > 1 || c.RowSpan > 1) {
				mrow = append(mrow, [4]int{len(t.Rows) - 1, i, max(1, c.RowSpan), max(1, c.GridSpan)})
			}
		}
		t.MG = append(t.MG, mrow...)
	}
	for i, m := range t.MG { // a span that runs off the table is cut to it
		m[2], m[3] = min(m[2], len(t.Rows)-m[0]), min(m[3], cols-m[1])
		t.MG[i] = m
	}
	if !validMerges(t.MG, len(t.Rows), cols) {
		t.MG = nil
	}
	if len(f.Tbl.Cols) == cols {
		var sum float64
		for _, c := range f.Tbl.Cols {
			sum += math.Max(1, float64(c.W))
		}
		for _, c := range f.Tbl.Cols {
			t.CW = append(t.CW, math.Round(math.Max(1, float64(c.W))/sum*10000)/100)
		}
	}
	b, _ := json.Marshal(t)
	if !validTable(string(b)) {
		return El{}
	}
	x := f.Xfrm
	return El{T: "table", X: round1(float64(x.Off.X) * k), Y: round1(float64(x.Off.Y) * k), W: max(1, round1(float64(x.Ext.CX)*k)), H: max(1, round1(float64(x.Ext.CY)*k)), Size: size, Tbl: string(b)}
}

func tableXML(e El, id int, scale float64) string {
	t, err := ParseTable(e.Tbl)
	if err != nil || len(t.Rows) == 0 {
		return ""
	}
	cols := len(t.Rows[0])
	total := 0.0
	cw := t.CW
	if len(cw) != cols {
		cw = make([]float64, cols)
		for i := range cw {
			cw[i] = 1
		}
	}
	for _, w := range cw {
		total += w
	}
	size := e.Size
	if size == 0 {
		size = 20
	}
	var sb strings.Builder
	head := ""
	if t.Head {
		head = ` firstRow="1"`
	}
	fmt.Fprintf(&sb, `<p:graphicFrame><p:nvGraphicFramePr><p:cNvPr id="%d" name="Table %d"%s/><p:cNvGraphicFramePr><a:graphicFrameLocks noGrp="1"/></p:cNvGraphicFramePr><p:nvPr/></p:nvGraphicFramePr><p:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></p:xfrm><a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/table"><a:tbl><a:tblPr%s/><a:tblGrid>`, id, id, descr(e), emu(e.X*scale), emu(e.Y*scale), emu(e.W*scale), emu(e.H*scale), head)
	for _, w := range cw {
		fmt.Fprintf(&sb, `<a:gridCol w="%d"/>`, emu(e.W*scale*w/total))
	}
	sb.WriteString(`</a:tblGrid>`)
	line := hex6(orStr(e.Stroke, "#868e96"))
	rowH := emu(e.H * scale / float64(len(t.Rows)))
	for ri, r := range t.Rows {
		fmt.Fprintf(&sb, `<a:tr h="%d">`, rowH)
		for ci, c := range r {
			span := ""
			if m, opens, covered := t.mergeAt(ri, ci); opens {
				if m[3] > 1 {
					span += fmt.Sprintf(` gridSpan="%d"`, m[3])
				}
				if m[2] > 1 {
					span += fmt.Sprintf(` rowSpan="%d"`, m[2])
				}
			} else if covered {
				for _, g := range t.MG {
					if ri >= g[0] && ri < g[0]+g[2] && ci >= g[1] && ci < g[1]+g[3] {
						if ci > g[1] {
							span += ` hMerge="1"`
						}
						if ri > g[0] {
							span += ` vMerge="1"`
						}
					}
				}
			}
			fmt.Fprintf(&sb, `<a:tc%s><a:txBody><a:bodyPr/><a:lstStyle/>`, span)
			for _, ln := range strings.Split(c, "\n") {
				sb.WriteString(`<a:p>`)
				if ln != "" {
					attrs := fmt.Sprintf(` lang="en-US" sz="%d"`, int(math.Round(size*scale*75)))
					if t.Head && ri == 0 {
						attrs += ` b="1"`
					}
					fmt.Fprintf(&sb, `<a:r><a:rPr%s><a:solidFill><a:srgbClr val="%s"/></a:solidFill>%s</a:rPr><a:t>%s</a:t></a:r>`, attrs, hex6(orStr(e.C, "#000000")), fontFace(e), esc(ln))
				}
				sb.WriteString(`</a:p>`)
			}
			fill := `<a:noFill/>`
			if t.Head && ri == 0 {
				fill = `<a:solidFill><a:srgbClr val="` + hex6(orStr(e.Fill, "#e9ecef")) + `"/></a:solidFill>`
			}
			if cf := t.FL[fmt.Sprintf("%d,%d", ri, ci)]; cf != "" {
				fill = `<a:solidFill><a:srgbClr val="` + hex6(cf) + `"/></a:solidFill>`
			}
			sb.WriteString(`</a:txBody><a:tcPr>`)
			for _, side := range []string{"lnL", "lnR", "lnT", "lnB"} {
				fmt.Fprintf(&sb, `<a:%s w="12700"><a:solidFill><a:srgbClr val="%s"/></a:solidFill></a:%s>`, side, line, side)
			}
			sb.WriteString(fill + `</a:tcPr></a:tc>`)
		}
		sb.WriteString(`</a:tr>`)
	}
	sb.WriteString(`</a:tbl></a:graphicData></a:graphic></p:graphicFrame>`)
	return sb.String()
}

// gotRun is one run of text as a file has it, with its position in the whole text.
type gotRun struct {
	s, e    int
	sz      int
	b, i, u bool
	st      bool
	c, font string
}

// runsFrom keeps the stretches whose style differs from the item's own, which is the first run's.
func runsFrom(got []gotRun, base El, k float64) []Run {
	var out []Run
	for _, g := range got {
		r := Run{S: g.s, E: g.e}
		any := false
		if g.b != base.B {
			r.B, any = &g.b, true
		}
		if g.i != base.I {
			r.I, any = &g.i, true
		}
		if g.u != base.U {
			r.U, any = &g.u, true
		}
		if g.st != base.St {
			r.St, any = &g.st, true
		}
		if g.c != "" && g.c != base.C {
			r.C, any = g.c, true
		}
		if g.font != "" && g.font != base.Font {
			r.Font, any = g.font, true
		}
		if g.sz > 0 {
			if px := math.Max(6, math.Min(400, round1(float64(g.sz)/100/0.75*k*emuPerPx))); math.Abs(px-base.Size) > 0.5 {
				r.Size, any = px, true
			}
		}
		if any && g.e <= 20000 && len(out) < maxRuns {
			// a run that matches the one before it joins it
			if n := len(out); n > 0 && out[n-1].E == r.S && sameRun(out[n-1], r) {
				out[n-1].E = r.E
			} else {
				out = append(out, r)
			}
		}
	}
	return out
}

func sameRun(a, b Run) bool {
	eq := func(x, y *bool) bool { return (x == nil && y == nil) || (x != nil && y != nil && *x == *y) }
	return eq(a.B, b.B) && eq(a.I, b.I) && eq(a.U, b.U) && eq(a.St, b.St) && a.C == b.C && a.Size == b.Size && a.Font == b.Font
}

// dominant is the run style that covers the most text.
func dominant(got []gotRun) (gotRun, bool) {
	best, bestN := gotRun{}, 0
	for _, g := range got {
		n := 0
		for _, h := range got {
			if h.sz == g.sz && h.b == g.b && h.i == g.i && h.u == g.u && h.st == g.st && h.c == g.c && h.font == g.font {
				n += h.e - h.s
			}
		}
		if n > bestN {
			best, bestN = g, n
		}
	}
	return best, bestN > 0
}
