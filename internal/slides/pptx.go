package slides

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"path"
	"strconv"
	"strings"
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
			id := k + 2
			off := fmt.Sprintf(`<a:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm>`, emu(e.X*scale), emu(e.Y*scale), emu(e.W*scale), emu(e.H*scale))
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
				fmt.Fprintf(&sb, `<p:pic><p:nvPicPr><p:cNvPr id="%d" name="Picture %d"/><p:cNvPicPr><a:picLocks noChangeAspect="1"/></p:cNvPicPr><p:nvPr/></p:nvPicPr><p:blipFill><a:blip r:embed="%s"/><a:stretch><a:fillRect/></a:stretch></p:blipFill><p:spPr>%s<a:prstGeom prst="rect"><a:avLst/></a:prstGeom></p:spPr></p:pic>`, id, id, rid, off)
			default:
				geom := "rect"
				if e.T == "ellipse" {
					geom = "ellipse"
				}
				fill := `<a:noFill/>`
				if e.Fill != "" {
					fill = fmt.Sprintf(`<a:solidFill><a:srgbClr val="%s"/></a:solidFill>`, hex6(e.Fill))
				}
				line := `<a:ln><a:noFill/></a:ln>`
				if e.Stroke != "" && e.SW > 0 {
					line = fmt.Sprintf(`<a:ln w="%d"><a:solidFill><a:srgbClr val="%s"/></a:solidFill></a:ln>`, emu(e.SW*scale), hex6(e.Stroke))
				}
				box := ""
				if e.T == "text" {
					box = ` txBox="1"`
				}
				fmt.Fprintf(&sb, `<p:sp><p:nvSpPr><p:cNvPr id="%d" name="Shape %d"/><p:cNvSpPr%s/><p:nvPr/></p:nvSpPr><p:spPr>%s<a:prstGeom prst="%s"><a:avLst/></a:prstGeom>%s%s</p:spPr>`, id, id, box, off, geom, fill, line)
				sb.WriteString(`<p:txBody><a:bodyPr wrap="square" lIns="91440" tIns="45720" rIns="91440" bIns="45720" rtlCol="0" anchor="t"/><a:lstStyle/>`)
				algn := map[string]string{"c": "ctr", "r": "r"}[e.Al]
				if algn == "" {
					algn = "l"
				}
				size := e.Size
				if size == 0 {
					size = 24
				}
				lines := strings.Split(e.Text, "\n")
				for _, ln := range lines {
					fmt.Fprintf(&sb, `<a:p><a:pPr algn="%s"/>`, algn)
					if ln != "" {
						attrs := fmt.Sprintf(` lang="en-US" sz="%d"`, int(math.Round(size*scale*75)))
						if e.B {
							attrs += ` b="1"`
						}
						if e.I {
							attrs += ` i="1"`
						}
						if e.U {
							attrs += ` u="sng"`
						}
						colour := "000000"
						if e.C != "" {
							colour = hex6(e.C)
						}
						fmt.Fprintf(&sb, `<a:r><a:rPr%s><a:solidFill><a:srgbClr val="%s"/></a:solidFill></a:rPr><a:t>%s</a:t></a:r>`, attrs, colour, esc(ln))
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
}

type xXfrm struct {
	Off struct {
		X int64 `xml:"x,attr"`
		Y int64 `xml:"y,attr"`
	} `xml:"off"`
	Ext struct {
		CX int64 `xml:"cx,attr"`
		CY int64 `xml:"cy,attr"`
	} `xml:"ext"`
}

type xSp struct {
	NV struct {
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
		} `xml:"ln"`
	} `xml:"spPr"`
	Body *struct {
		Paras []struct {
			PPr struct {
				Algn string `xml:"algn,attr"`
			} `xml:"pPr"`
			Runs []struct {
				RPr struct {
					Sz   int    `xml:"sz,attr"`
					B    string `xml:"b,attr"`
					I    string `xml:"i,attr"`
					U    string `xml:"u,attr"`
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
	Blip struct {
		Embed string `xml:"embed,attr"`
	} `xml:"blipFill>blip"`
	SP struct {
		Xfrm *xXfrm `xml:"xfrm"`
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
				slide.Els = append(slide.Els, El{ID: "e" + strconv.Itoa(n), T: "img", X: round1(float64(x.Off.X) * k), Y: round1(float64(x.Off.Y) * k), W: round1(float64(x.Ext.CX) * k), H: round1(float64(x.Ext.CY) * k), Src: src})
			case "graphicFrame":
				skipped++
				_ = dec.Skip()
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
	}
	al := ""
	if sp.Body != nil {
		for _, p := range sp.Body.Paras {
			var line strings.Builder
			for _, r := range p.Runs {
				line.WriteString(r.T)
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
					}{r.RPr.Sz, r.RPr.B == "1" || r.RPr.B == "true", r.RPr.I == "1" || r.RPr.I == "true", r.RPr.U != "" && r.RPr.U != "none", c}
				}
			}
			for _, f := range p.Fields {
				line.WriteString(f.T)
			}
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
	}
	if sp.SP.Ln != nil && sp.SP.Ln.Solid != nil && len(sp.SP.Ln.Solid.C.Val) == 6 {
		e.Stroke = "#" + strings.ToLower(sp.SP.Ln.Solid.C.Val)
		e.SW = max(1, round1(float64(sp.SP.Ln.W)*k))
	}
	if sp.SP.Geom != nil && body == "" {
		e.T = "rect"
		if sp.SP.Geom.Prst == "ellipse" {
			e.T = "ellipse"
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
		}
	}
	return e, true
}
