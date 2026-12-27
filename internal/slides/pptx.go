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

const notesMasterXML = hdr + `<p:notesMaster ` + nsA + ` ` + nsR + ` ` + nsP + `><p:cSld><p:bg><p:bgRef idx="1001"><a:schemeClr val="bg1"/></p:bgRef></p:bg><p:spTree>` + emptyTree + `<p:sp><p:nvSpPr><p:cNvPr id="2" name="Slide Image Placeholder 1"/><p:cNvSpPr><a:spLocks noGrp="1" noRot="1" noChangeAspect="1"/></p:cNvSpPr><p:nvPr><p:ph type="sldImg" idx="2"/></p:nvPr></p:nvSpPr><p:spPr><a:xfrm><a:off x="685800" y="1143000"/><a:ext cx="5486400" cy="3086100"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></p:spPr></p:sp><p:sp><p:nvSpPr><p:cNvPr id="3" name="Notes Placeholder 2"/><p:cNvSpPr><a:spLocks noGrp="1"/></p:cNvSpPr><p:nvPr><p:ph type="body" sz="quarter" idx="3"/></p:nvPr></p:nvSpPr><p:spPr><a:xfrm><a:off x="685800" y="4400550"/><a:ext cx="5486400" cy="3600450"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></p:spPr><p:txBody><a:bodyPr/><a:lstStyle/><a:p><a:endParaRPr lang="en-US"/></a:p></p:txBody></p:sp></p:spTree></p:cSld><p:clrMap bg1="lt1" tx1="dk1" bg2="lt2" tx2="dk2" accent1="accent1" accent2="accent2" accent3="accent3" accent4="accent4" accent5="accent5" accent6="accent6" hlink="hlink" folHlink="folHlink"/></p:notesMaster>`

// notesXML is one slide's speaker notes as a notes page.
func notesXML(notes string) string {
	var paras strings.Builder
	for _, ln := range strings.Split(notes, "\n") {
		if ln == "" {
			paras.WriteString(`<a:p><a:endParaRPr lang="en-US"/></a:p>`)
			continue
		}
		paras.WriteString(`<a:p><a:r><a:rPr lang="en-US"/><a:t>` + esc(ln) + `</a:t></a:r></a:p>`)
	}
	return hdr + `<p:notes ` + nsA + ` ` + nsR + ` ` + nsP + `><p:cSld><p:spTree>` + emptyTree + `<p:sp><p:nvSpPr><p:cNvPr id="2" name="Slide Image Placeholder 1"/><p:cNvSpPr><a:spLocks noGrp="1" noRot="1" noChangeAspect="1"/></p:cNvSpPr><p:nvPr><p:ph type="sldImg"/></p:nvPr></p:nvSpPr><p:spPr/></p:sp><p:sp><p:nvSpPr><p:cNvPr id="3" name="Notes Placeholder 2"/><p:cNvSpPr><a:spLocks noGrp="1"/></p:cNvSpPr><p:nvPr><p:ph type="body" idx="1"/></p:nvPr></p:nvSpPr><p:spPr/><p:txBody><a:bodyPr/><a:lstStyle/>` + paras.String() + `</p:txBody></p:sp></p:spTree></p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:notes>`
}

func rels(items ...[3]string) string {
	var b strings.Builder
	b.WriteString(hdr + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`)
	for _, it := range items {
		if strings.HasPrefix(it[2], "ext:") {
			fmt.Fprintf(&b, `<Relationship Id="%s" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/%s" Target="%s" TargetMode="External"/>`, it[0], it[1], esc(it[2][4:]))
			continue
		}
		fmt.Fprintf(&b, `<Relationship Id="%s" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/%s" Target="%s"/>`, it[0], it[1], it[2])
	}
	b.WriteString(`</Relationships>`)
	return b.String()
}

// PPTX writes the deck as a PowerPoint file. Text, shapes, pictures, backgrounds, connectors and speaker notes come across.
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
	hasNotes := false
	for i, s := range d.Slides {
		n := i + 1
		fmt.Fprintf(&ct, `<Override PartName="/ppt/slides/slide%d.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.slide+xml"/>`, n)
		fmt.Fprintf(&presRels, `<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slide" Target="slides/slide%d.xml"/>`, n+2, n)
		fmt.Fprintf(&pres, `<p:sldId id="%d" r:id="rId%d"/>`, 255+n, n+2)
		var sb strings.Builder
		show := ""
		if s.Skip {
			show = ` show="0"`
		}
		sb.WriteString(hdr + `<p:sld ` + nsA + ` ` + nsR + ` ` + nsP + show + `><p:cSld>`)
		srels := [][3]string{{"rId1", "slideLayout", "../slideLayouts/slideLayout1.xml"}}
		// linkXML is the click link of a shape or picture: an address (an external relationship) or a jump to another slide
		linkXML := func(e El) string {
			if e.Link == "" {
				return ""
			}
			rid := fmt.Sprintf("rId%d", len(srels)+1)
			if id, ok := strings.CutPrefix(e.Link, "#slide:"); ok {
				for j, o := range d.Slides {
					if o.ID == id {
						srels = append(srels, [3]string{rid, "slide", fmt.Sprintf("slide%d.xml", j+1)})
						return `<a:hlinkClick r:id="` + rid + `" action="ppaction://hlinksldjump"/>`
					}
				}
				return ""
			}
			if !(strings.HasPrefix(e.Link, "http://") || strings.HasPrefix(e.Link, "https://") || strings.HasPrefix(e.Link, "mailto:")) {
				return ""
			}
			srels = append(srels, [3]string{rid, "hyperlink", "ext:" + e.Link})
			return `<a:hlinkClick r:id="` + rid + `"/>`
		}
		if bg := bgXML(s, func(mime string, data []byte) string {
			ext := map[string]string{"image/png": "png", "image/jpeg": "jpeg", "image/gif": "gif"}[mime]
			if ext == "" {
				return ""
			}
			name := fmt.Sprintf("bg-%d.%s", n, ext)
			if putBytes("ppt/media/"+name, data) != nil {
				return ""
			}
			rid := fmt.Sprintf("rId%d", len(srels)+1)
			srels = append(srels, [3]string{rid, "image", "../media/" + name})
			return rid
		}); bg != "" {
			sb.WriteString(bg)
		}
		sb.WriteString(`<p:spTree>` + emptyTree)
		shapeID := map[string]int{}
		for k, e := range s.Els {
			shapeID[e.ID] = k + 2
		}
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
				fmt.Fprintf(&sb, `<p:pic><p:nvPicPr><p:cNvPr id="%d" name="Picture %d"%s>%s</p:cNvPr><p:cNvPicPr><a:picLocks noChangeAspect="1"/></p:cNvPicPr><p:nvPr/></p:nvPicPr><p:blipFill><a:blip r:embed="%s">%s</a:blip>%s<a:stretch><a:fillRect/></a:stretch></p:blipFill><p:spPr>%s<a:prstGeom prst="%s"><a:avLst/></a:prstGeom></p:spPr></p:pic>`, id, id, descr(e), linkXML(e), rid, duotoneXML(e.Rc), srcRect(e.Cr), xfrmOf(e, scale), maskGeom(e.Mask))
			case "table":
				fmt.Fprintf(&sb, `%s`, tableXML(e, id, scale))
			case "elbow", "curve":
				ln := fmt.Sprintf(`<a:ln w="%d"><a:solidFill><a:srgbClr val="%s"/></a:solidFill>`, emu(max(1, e.SW)*scale), hex6(orStr(e.Stroke, "#000000")))
				if e.Dash != "" {
					ln += map[string]string{"dash": `<a:prstDash val="dash"/>`, "dot": `<a:prstDash val="sysDot"/>`}[e.Dash]
				}
				if e.AT {
					ln += `<a:headEnd type="triangle"/>`
				}
				if e.AH {
					ln += `<a:tailEnd type="triangle"/>`
				}
				ln += `</a:ln>`
				prst := "bentConnector3"
				if e.T == "curve" {
					prst = "curvedConnector3"
				}
				links := ""
				if sid, ok := shapeID[e.CA]; ok && e.CA != "" {
					links += fmt.Sprintf(`<a:stCxn id="%d" idx="%d"/>`, sid, siteIdx(s.Els, e.CA, e.CAS))
				}
				if sid, ok := shapeID[e.CB]; ok && e.CB != "" {
					links += fmt.Sprintf(`<a:endCxn id="%d" idx="%d"/>`, sid, siteIdx(s.Els, e.CB, e.CBS))
				}
				fmt.Fprintf(&sb, `<p:cxnSp><p:nvCxnSpPr><p:cNvPr id="%d" name="Connector %d"%s/><p:cNvCxnSpPr>%s</p:cNvCxnSpPr><p:nvPr/></p:nvCxnSpPr><p:spPr>%s<a:prstGeom prst="%s"><a:avLst/></a:prstGeom>%s</p:spPr></p:cxnSp>`, id, id, descr(e), links, connXfrm(e, scale), prst, ln)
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
				fmt.Fprintf(&sb, `<p:sp><p:nvSpPr><p:cNvPr id="%d" name="Shape %d"%s>%s</p:cNvPr><p:cNvSpPr%s/><p:nvPr/></p:nvSpPr><p:spPr>%s<a:prstGeom prst="%s"><a:avLst/></a:prstGeom>%s%s</p:spPr>`, id, id, descr(e), linkXML(e), box, off, geom, fill, line)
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
					fmt.Fprintf(&sb, `<a:p><a:pPr algn="%s"%s>%s%s%s</a:pPr>`, algn, bulletInd(e, scale), lineSpacing(e), paraSpacing(e, scale), bullet(e))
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
						switch v.BL {
						case "sup":
							attrs += ` baseline="30000"`
						case "sub":
							attrs += ` baseline="-25000"`
						}
						color := "000000"
						if v.C != "" {
							color = hex6(v.C)
						}
						// a word that links to an address keeps its link
						fmt.Fprintf(&sb, `<a:r><a:rPr%s><a:solidFill><a:srgbClr val="%s"/></a:solidFill>%s%s</a:rPr><a:t>%s</a:t></a:r>`, attrs, color, fontFace(v), linkXML(v), esc(sg.Text))
					}
					sb.WriteString(`</a:p>`)
				}
				sb.WriteString(`</p:txBody></p:sp>`)
			}
		}
		sb.WriteString(`</p:spTree></p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:sld>`)
		if strings.TrimSpace(s.Notes) != "" {
			srels = append(srels, [3]string{fmt.Sprintf("rId%d", len(srels)+1), "notesSlide", fmt.Sprintf("../notesSlides/notesSlide%d.xml", n)})
			fmt.Fprintf(&ct, `<Override PartName="/ppt/notesSlides/notesSlide%d.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.notesSlide+xml"/>`, n)
			if err := put(fmt.Sprintf("ppt/notesSlides/notesSlide%d.xml", n), notesXML(s.Notes)); err != nil {
				return nil, err
			}
			if err := put(fmt.Sprintf("ppt/notesSlides/_rels/notesSlide%d.xml.rels", n), rels([3]string{"rId1", "notesMaster", "../notesMasters/notesMaster1.xml"}, [3]string{"rId2", "slide", fmt.Sprintf("../slides/slide%d.xml", n)})); err != nil {
				return nil, err
			}
			hasNotes = true
		}
		if err := put(fmt.Sprintf("ppt/slides/slide%d.xml", n), sb.String()); err != nil {
			return nil, err
		}
		if err := put(fmt.Sprintf("ppt/slides/_rels/slide%d.xml.rels", n), rels(srels...)); err != nil {
			return nil, err
		}
	}
	extra := map[string]string{}
	if hasNotes {
		ct.WriteString(`<Override PartName="/ppt/notesMasters/notesMaster1.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.notesMaster+xml"/><Override PartName="/ppt/theme/theme2.xml" ContentType="application/vnd.openxmlformats-officedocument.theme+xml"/>`)
		fmt.Fprintf(&presRels, `<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/notesMaster" Target="notesMasters/notesMaster1.xml"/>`, len(d.Slides)+3)
		extra["ppt/notesMasters/notesMaster1.xml"] = notesMasterXML
		extra["ppt/notesMasters/_rels/notesMaster1.xml.rels"] = rels([3]string{"rId1", "theme", "../theme/theme2.xml"})
		extra["ppt/theme/theme2.xml"] = themeXML
	}
	ct.WriteString(`</Types>`)
	presRels.WriteString(`</Relationships>`)
	fmt.Fprintf(&pres, `</p:sldIdLst><p:sldSz cx="%d" cy="%d"/><p:notesSz cx="6858000" cy="9144000"/></p:presentation>`, emu(float64(d.W)), emu(float64(d.H)))
	for name, body := range extra {
		if err := put(name, body); err != nil {
			return nil, err
		}
	}
	presXML := pres.String()
	if hasNotes {
		presXML = strings.Replace(presXML, `</p:sldMasterIdLst><p:sldIdLst>`, fmt.Sprintf(`</p:sldMasterIdLst><p:notesMasterIdLst><p:notesMasterId r:id="rId%d"/></p:notesMasterIdLst><p:sldIdLst>`, len(d.Slides)+3), 1)
	}
	for name, body := range extra {
		if err := put(name, body); err != nil {
			return nil, err
		}
	}
	for name, body := range map[string]string{
		"[Content_Types].xml":                          ct.String(),
		"_rels/.rels":                                  rels([3]string{"rId1", "officeDocument", "ppt/presentation.xml"}),
		"ppt/presentation.xml":                         presXML,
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
	Mode   string `xml:"TargetMode,attr"`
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
		St *struct {
			ID  string `xml:"id,attr"`
			Idx int    `xml:"idx,attr"`
		} `xml:"cNvCxnSpPr>stCxn"`
		End *struct {
			ID  string `xml:"id,attr"`
			Idx int    `xml:"idx,attr"`
		} `xml:"cNvCxnSpPr>endCxn"`
	} `xml:"nvCxnSpPr"`
	SP struct {
		Geom *struct {
			Prst string `xml:"prst,attr"`
		} `xml:"prstGeom"`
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

// xHlink is a click link on a whole shape or picture: a web or mail address, or a jump to another slide.
type xHlink struct {
	RID    string `xml:"id,attr"`
	Action string `xml:"action,attr"`
}

type xSp struct {
	NV struct {
		C struct {
			ID    string  `xml:"id,attr"`
			Descr string  `xml:"descr,attr"`
			Hl    *xHlink `xml:"hlinkClick"`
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
				Algn   string `xml:"algn,attr"`
				MarL   int64  `xml:"marL,attr"`
				Indent int64  `xml:"indent,attr"`
				Bef    *struct {
					Pts struct {
						Val int `xml:"val,attr"`
					} `xml:"spcPts"`
				} `xml:"spcBef"`
				Aft *struct {
					Pts struct {
						Val int `xml:"val,attr"`
					} `xml:"spcPts"`
				} `xml:"spcAft"`
				Sp *struct {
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
					Bsl int    `xml:"baseline,attr"`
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
					Hl *xHlink `xml:"hlinkClick"`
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
			ID    string  `xml:"id,attr"`
			Descr string  `xml:"descr,attr"`
			Hl    *xHlink `xml:"hlinkClick"`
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
	Show string `xml:"show,attr"`
	Bg   struct {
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
		if pal := paletteFor(files, spath, srels); pal != nil {
			sb = plainColors(sb, pal)
		}
		layoutPart := ""
		layout := map[string]xXfrm{} // placeholder boxes from this slide's layout, then its master
		for _, r := range srels {
			if strings.HasSuffix(r.Type, "/slideLayout") {
				lpath := target(spath, r.Target)
				layoutPart = lpath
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
		slide := Slide{ID: "s" + strconv.Itoa(si+1), Els: []El{}, Skip: sl.Show == "0"}
		// hl turns a click link on a shape or picture into ours: an address, or a jump to another slide of this file
		hl := func(h *xHlink) string {
			if h == nil {
				return ""
			}
			r, ok := srels[h.RID]
			if !ok {
				return ""
			}
			if strings.Contains(h.Action, "hlinksldjump") {
				for j, other := range pres.IDs {
					if o, ok := prels[other.RID]; ok && target("ppt/presentation.xml", o.Target) == target(spath, r.Target) {
						return "#slide:s" + strconv.Itoa(j+1)
					}
				}
				return ""
			}
			if l := strings.TrimSpace(r.Target); strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://") || strings.HasPrefix(l, "mailto:") {
				return l
			}
			return ""
		}
		if sl.Bg.Solid != nil && len(sl.Bg.Solid.C.Val) == 6 {
			slide.Bg = "#" + strings.ToLower(sl.Bg.Solid.C.Val)
		}
		n := 0
		ids := map[string]string{} // the file's shape ids to ours, so a connector finds the shapes it joins
		type link struct {
			id, side string
		}
		type cxnEnds struct{ a, b link }
		pending := map[string]cxnEnds{}
		sideOf := func(el []El, id string, idx int) string {
			ell := false
			for _, e := range el {
				if e.ID == id && e.T == "ellipse" {
					ell = true
				}
			}
			if ell {
				idx /= 2
			}
			return map[int]string{0: "t", 1: "l", 2: "b", 3: "r"}[idx]
		}
		var walk func(data []byte)
		walk = func(data []byte) {
			dec := xml.NewDecoder(bytes.NewReader(data))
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
				case "grpSp":
					var g struct {
						Pr struct {
							X *struct {
								Off struct {
									X int64 `xml:"x,attr"`
									Y int64 `xml:"y,attr"`
								} `xml:"off"`
								Ext struct {
									CX int64 `xml:"cx,attr"`
									CY int64 `xml:"cy,attr"`
								} `xml:"ext"`
								ChOff struct {
									X int64 `xml:"x,attr"`
									Y int64 `xml:"y,attr"`
								} `xml:"chOff"`
								ChExt struct {
									CX int64 `xml:"cx,attr"`
									CY int64 `xml:"cy,attr"`
								} `xml:"chExt"`
							} `xml:"xfrm"`
						} `xml:"grpSpPr"`
						Inner string `xml:",innerxml"`
					}
					if dec.DecodeElement(&g, &st) != nil {
						continue
					}
					from := len(slide.Els)
					walk([]byte(g.Inner))
					if x := g.Pr.X; x != nil && x.ChExt.CX > 0 && x.ChExt.CY > 0 {
						sx, sy := float64(x.Ext.CX)/float64(x.ChExt.CX), float64(x.Ext.CY)/float64(x.ChExt.CY)
						gid := "g" + strconv.Itoa(len(d.Slides)+1) + "_" + strconv.Itoa(from)
						for i := from; i < len(slide.Els); i++ {
							e := &slide.Els[i]
							e.X = round1((float64(x.Off.X) + (e.X/k-float64(x.ChOff.X))*sx) * k)
							e.Y = round1((float64(x.Off.Y) + (e.Y/k-float64(x.ChOff.Y))*sy) * k)
							e.W, e.H = max(1, round1(e.W*sx)), max(1, round1(e.H*sy))
							if e.G == "" {
								e.G = gid
							}
						}
					}
				case "sp":
					var sp xSp
					if dec.DecodeElement(&sp, &st) != nil {
						continue
					}
					e, ok := spToEl(sp, layout, k, hl)
					if !ok {
						continue
					}
					n++
					e.ID = "e" + strconv.Itoa(n)
					e.Link = hl(sp.NV.C.Hl)
					ids[sp.NV.C.ID] = e.ID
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
					if g := cx.SP.Geom; g != nil && (strings.HasPrefix(g.Prst, "bentConnector") || strings.HasPrefix(g.Prst, "curvedConnector")) {
						e.T = "elbow"
						if strings.HasPrefix(g.Prst, "curved") {
							e.T = "curve"
						}
						if x := cx.SP.Xfrm; x.Rot == 5400000 || x.Rot == 16200000 {
							// a connector that leaves up or down is stored turned a quarter; ours is stored upright with its first leg vertical
							cxp, cyp := float64(x.Off.X)+float64(x.Ext.CX)/2, float64(x.Off.Y)+float64(x.Ext.CY)/2
							e.W, e.H = max(1, round1(float64(x.Ext.CY)*k)), max(1, round1(float64(x.Ext.CX)*k))
							e.X, e.Y = round1((cxp-float64(x.Ext.CY)/2)*k), round1((cyp-float64(x.Ext.CX)/2)*k)
							flipV := x.FlipV == "1" || x.FlipV == "true"
							e.Rot, e.CAS = 0, "b"
							if x.Rot == 5400000 {
								e.FX, e.FY = !flipV, false
							} else {
								e.FX, e.FY = flipV, true
							}
						}
					}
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
					if cx.NV.St != nil || cx.NV.End != nil {
						var ce cxnEnds
						if cx.NV.St != nil {
							ce.a = link{cx.NV.St.ID, fmt.Sprint(cx.NV.St.Idx)}
						}
						if cx.NV.End != nil {
							ce.b = link{cx.NV.End.ID, fmt.Sprint(cx.NV.End.Idx)}
						}
						pending[e.ID] = ce
					}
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
					ids[pic.NV.C.ID] = "e" + strconv.Itoa(n)
					pe := El{ID: "e" + strconv.Itoa(n), T: "img", X: round1(float64(x.Off.X) * k), Y: round1(float64(x.Off.Y) * k), W: round1(float64(x.Ext.CX) * k), H: round1(float64(x.Ext.CY) * k), Src: src, Alt: pic.NV.C.Descr, Link: hl(pic.NV.C.Hl)}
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
					if err := dec.DecodeElement(&gf, &st); err != nil || gf.Xfrm == nil {
						skipped++
						continue
					}
					if len(gf.Tbl.Rows) == 0 {
						// a chart: its numbers are in the chart part the frame points to
						if r, ok := srels[gf.Chart.ID]; ok && gf.Chart.ID != "" {
							if cb, err := readAll(files, target(spath, r.Target)); err == nil {
								if snap, ok := chartSnapFrom(cb); ok {
									js, _ := json.Marshal(snap)
									n++
									if len(slide.Els) < maxEls {
										slide.Els = append(slide.Els, El{ID: "e" + strconv.Itoa(n), T: "chart", X: round1(float64(gf.Xfrm.Off.X) * k), Y: round1(float64(gf.Xfrm.Off.Y) * k), W: max(1, round1(float64(gf.Xfrm.Ext.CX)*k)), H: max(1, round1(float64(gf.Xfrm.Ext.CY)*k)), Snap: string(js), Alt: snap.Title})
										continue
									}
								}
							}
						}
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
		}
		walk(sb)
		for id, ce := range pending {
			for i := range slide.Els {
				if slide.Els[i].ID != id {
					continue
				}
				if a, ok := ids[ce.a.id]; ok && ce.a.id != "" {
					var idx int
					fmt.Sscan(ce.a.side, &idx)
					slide.Els[i].CA, slide.Els[i].CAS = a, sideOf(slide.Els, a, idx)
				}
				if b, ok := ids[ce.b.id]; ok && ce.b.id != "" {
					var idx int
					fmt.Sscan(ce.b.side, &idx)
					slide.Els[i].CB, slide.Els[i].CBS = b, sideOf(slide.Els, b, idx)
				}
			}
		}
		for _, r := range srels {
			if strings.HasSuffix(r.Type, "/notesSlide") {
				if nb, err := readAll(files, target(spath, r.Target)); err == nil {
					slide.Notes = notesText(nb)
				}
			}
		}
		slide.Src, slide.Lay = spath, layoutPart
		slide.SH = slideHash(slide)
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

// notesText reads the speaker notes out of a notes page: the paragraphs of its body placeholder.
func notesText(b []byte) string {
	var n struct {
		Sps []struct {
			PH *struct {
				Type string `xml:"type,attr"`
			} `xml:"nvSpPr>nvPr>ph"`
			Paras []struct {
				Runs []struct {
					T string `xml:"t"`
				} `xml:"r"`
			} `xml:"txBody>p"`
		} `xml:"cSld>spTree>sp"`
	}
	if xml.Unmarshal(b, &n) != nil {
		return ""
	}
	var lines []string
	for _, sp := range n.Sps {
		if sp.PH == nil || sp.PH.Type != "body" {
			continue
		}
		for _, p := range sp.Paras {
			var l strings.Builder
			for _, r := range p.Runs {
				l.WriteString(r.T)
			}
			lines = append(lines, l.String())
		}
	}
	t := strings.TrimRight(strings.Join(lines, "\n"), "\n")
	if len(t) > 20000 {
		t = t[:20000]
	}
	return t
}

// chartSnapFrom reads a chart part's cached numbers: a bar, line or pie chart with its series, labels and title.
func chartSnapFrom(b []byte) (ChartSnap, bool) {
	type pts struct {
		V []struct {
			Idx int    `xml:"idx,attr"`
			V   string `xml:"v"`
		} `xml:"pt"`
	}
	type ser struct {
		Tx struct {
			V string `xml:"strRef>strCache>pt>v"`
		} `xml:"tx"`
		CatS pts `xml:"cat>strRef>strCache"`
		CatN pts `xml:"cat>numRef>numCache"`
		Val  pts `xml:"val>numRef>numCache"`
	}
	var c struct {
		Title []string `xml:"chart>title>tx>rich>p>r>t"`
		Bar   []ser    `xml:"chart>plotArea>barChart>ser"`
		Line  []ser    `xml:"chart>plotArea>lineChart>ser"`
		Area  []ser    `xml:"chart>plotArea>areaChart>ser"`
		Pie   []ser    `xml:"chart>plotArea>pieChart>ser"`
		Dough []ser    `xml:"chart>plotArea>doughnutChart>ser"`
	}
	if xml.Unmarshal(b, &c) != nil {
		return ChartSnap{}, false
	}
	typ, sers := "bar", c.Bar
	switch {
	case len(c.Bar) > 0:
	case len(c.Line) > 0:
		typ, sers = "line", c.Line
	case len(c.Area) > 0:
		typ, sers = "line", c.Area
	case len(c.Pie) > 0:
		typ, sers = "pie", c.Pie
	case len(c.Dough) > 0:
		typ, sers = "pie", c.Dough
	default:
		return ChartSnap{}, false
	}
	if len(sers) > 12 {
		sers = sers[:12]
	}
	snap := ChartSnap{Type: typ, Title: strings.Join(c.Title, "")}
	cats := sers[0].CatS
	if len(cats.V) == 0 {
		cats = sers[0].CatN
	}
	n := 0
	for _, s := range sers {
		for _, p := range s.Val.V {
			n = max(n, p.Idx+1)
		}
	}
	n = min(n, 200)
	if n == 0 {
		return ChartSnap{}, false
	}
	snap.Labels = make([]string, n)
	for _, p := range cats.V {
		if p.Idx >= 0 && p.Idx < n {
			snap.Labels[p.Idx] = p.V
		}
	}
	for i, s := range sers {
		vals := make([]float64, n)
		for _, p := range s.Val.V {
			if p.Idx >= 0 && p.Idx < n {
				vals[p.Idx], _ = strconv.ParseFloat(p.V, 64)
			}
		}
		name := s.Tx.V
		if name == "" {
			name = fmt.Sprintf("Series %d", i+1)
		}
		snap.Series = append(snap.Series, struct {
			Name string    `json:"name"`
			V    []float64 `json:"v"`
		}{name, vals})
	}
	if !validSnapStruct(snap) {
		return ChartSnap{}, false
	}
	return snap, true
}

func validSnapStruct(c ChartSnap) bool {
	js, err := json.Marshal(c)
	return err == nil && validSnap(string(js))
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

func spToEl(sp xSp, layout map[string]xXfrm, k float64, runLink func(*xHlink) string) (El, bool) {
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
		} else if sp.NV.PH.Type == "" || sp.NV.PH.Type == "obj" {
			// A content placeholder (<p:ph idx="1"/>) takes its box from the layout's placeholder of the same idx, which in turn takes it from the master's
			// body. The layout rarely repeats the box, so the master's body is where it is found. Without this the slide's body text was dropped.
			for _, key := range []string{"body|" + sp.NV.PH.Idx, "body|", "body|1"} {
				if v, ok := layout[key]; ok {
					xf = &v
					break
				}
			}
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
					got = append(got, gotRun{off, off + n, r.RPr.Sz, r.RPr.B == "1" || r.RPr.B == "true", r.RPr.I == "1" || r.RPr.I == "true", r.RPr.U != "" && r.RPr.U != "none", r.RPr.St != "" && r.RPr.St != "noStrike", col, plainFont(r.RPr.Lat.Face), blOf(r.RPr.Bsl), runLink(r.RPr.Hl)})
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
			ptx := func(v int) float64 { return round1(float64(v) / 100 / 0.75 * k * emuPerPx) }
			if p.PPr.Bef != nil && e.PB == 0 {
				e.PB = math.Min(400, ptx(p.PPr.Bef.Pts.Val))
			}
			if p.PPr.Aft != nil && e.PA == 0 {
				e.PA = math.Min(400, ptx(p.PPr.Aft.Pts.Val))
			}
			if e.LI == 0 && e.FI == 0 && (p.PPr.MarL != 0 || p.PPr.Indent != 0) {
				marL, ind := p.PPr.MarL, p.PPr.Indent
				if p.PPr.BuChar != nil || p.PPr.BuNum != nil {
					marL, ind = marL-342900, ind+342900
				}
				e.LI = math.Max(0, math.Min(400, round1(float64(marL)*k)))
				e.FI = math.Max(-400, math.Min(400, round1(float64(ind)*k)))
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

// blOf reads a run's baseline shift: above the line is superscript, below it subscript.
func blOf(v int) string {
	switch {
	case v > 0:
		return "sup"
	case v < 0:
		return "sub"
	}
	return ""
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

func bulletInd(e El, scale float64) string {
	marL, ind := emu(e.LI*scale), emu(e.FI*scale)
	if e.List != "" {
		marL, ind = marL+342900, ind-342900
	}
	if marL == 0 && ind == 0 {
		return ""
	}
	return fmt.Sprintf(` marL="%d" indent="%d"`, marL, ind)
}

// paraSpacing is the space before and after each paragraph, in hundredths of a point.
func paraSpacing(e El, scale float64) string {
	out := ""
	if e.PB > 0 {
		out += fmt.Sprintf(`<a:spcBef><a:spcPts val="%d"/></a:spcBef>`, int(math.Round(e.PB*scale*75)))
	}
	if e.PA > 0 {
		out += fmt.Sprintf(`<a:spcAft><a:spcPts val="%d"/></a:spcAft>`, int(math.Round(e.PA*scale*75)))
	}
	return out
}

// siteIdx is the connection site of a shape a connector side meets: rectangles number top, left, bottom, right; ellipses have eight.
func siteIdx(els []El, id, side string) int {
	ell := false
	for _, e := range els {
		if e.ID == id && e.T == "ellipse" {
			ell = true
		}
	}
	i := map[string]int{"t": 0, "l": 1, "b": 2, "r": 3}[side]
	if side == "" {
		i = 3
	}
	if ell {
		return i * 2
	}
	return i
}

// connXfrm places a connector. PowerPoint draws a bent connector sideways first; one that leaves up or down is turned a quarter and flipped to match.
func connXfrm(e El, scale float64) string {
	if !e.VerticalFirst() {
		return xfrmOf(e, scale)
	}
	cx, cy := e.X+e.W/2, e.Y+e.H/2
	rot, flipV := 5400000, !e.FX
	if e.FY {
		rot, flipV = 16200000, e.FX
	}
	fv := ""
	if flipV {
		fv = ` flipV="1"`
	}
	return fmt.Sprintf(`<a:xfrm rot="%d"%s><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm>`, rot, fv, emu((cx-e.H/2)*scale), emu((cy-e.W/2)*scale), emu(e.H*scale), emu(e.W*scale))
}

// duotones are the pairs of colors a recolor maps a picture's dark and light to.
var duotones = map[string][2]string{"sepia": {"3B2410", "F2DDB5"}, "invert": {"FFFFFF", "000000"}, "blue": {"0B2A55", "BFD9FF"}, "red": {"4A0B0B", "FFC9C9"}, "green": {"0B3D1C", "C9F2D3"}, "purple": {"2E0B4A", "E3C9FF"}, "warm": {"4A2A0B", "FFE3C0"}, "cool": {"0B2A4A", "D2ECFF"}}

func duotoneXML(rc string) string {
	d, ok := duotones[rc]
	if !ok {
		return ""
	}
	return `<a:duotone><a:srgbClr val="` + d[0] + `"/><a:srgbClr val="` + d[1] + `"/></a:duotone>`
}

// bgXML writes a slide's background: a color, a gradient between two, or a picture. addImage stores a picture and returns its relationship id.
func bgXML(s Slide, addImage func(mime string, data []byte) string) string {
	if s.BgImg != "" {
		if mime, data, ok := dataURL(s.BgImg); ok {
			if rid := addImage(mime, data); rid != "" {
				return `<p:bg><p:bgPr><a:blipFill dpi="0" rotWithShape="1"><a:blip r:embed="` + rid + `"/><a:stretch><a:fillRect/></a:stretch></a:blipFill><a:effectLst/></p:bgPr></p:bg>`
			}
		}
	}
	if s.Bg != "" && s.Bg2 != "" && (s.BgK == "linear" || s.BgK == "radial") {
		shade := `<a:lin ang="` + strconv.Itoa(int(math.Round(s.BgA*60000))) + `" scaled="0"/>`
		if s.BgK == "radial" {
			shade = `<a:path path="circle"><a:fillToRect l="50000" t="50000" r="50000" b="50000"/></a:path>`
		}
		return fmt.Sprintf(`<p:bg><p:bgPr><a:gradFill rotWithShape="1"><a:gsLst><a:gs pos="0"><a:srgbClr val="%s"/></a:gs><a:gs pos="100000"><a:srgbClr val="%s"/></a:gs></a:gsLst>%s</a:gradFill><a:effectLst/></p:bgPr></p:bg>`, hex6(s.Bg), hex6(s.Bg2), shade)
	}
	if s.Bg != "" {
		return fmt.Sprintf(`<p:bg><p:bgPr><a:solidFill><a:srgbClr val="%s"/></a:solidFill><a:effectLst/></p:bgPr></p:bg>`, hex6(s.Bg))
	}
	return ""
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
	Xfrm  *xXfrm `xml:"xfrm"`
	Chart struct {
		ID string `xml:"id,attr"`
	} `xml:"graphic>graphicData>chart"`
	Tbl struct {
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
				TcPr struct {
					Anchor string `xml:"anchor,attr"`
					Fill   struct {
						Val string `xml:"val,attr"`
					} `xml:"solidFill>srgbClr"`
					LnL struct {
						W    int64     `xml:"w,attr"`
						No   *struct{} `xml:"noFill"`
						Fill struct {
							Val string `xml:"val,attr"`
						} `xml:"solidFill>srgbClr"`
						Dash struct {
							Val string `xml:"val,attr"`
						} `xml:"prstDash"`
					} `xml:"lnL"`
				} `xml:"tcPr"`
			} `xml:"tc"`
			H int64 `xml:"h,attr"`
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
			if v := "#" + strings.ToLower(c.TcPr.Fill.Val); len(v) == 7 && colorRE.MatchString(v) && !(t.Head && len(t.Rows) == 0) {
				if t.FL == nil {
					t.FL = map[string]string{}
				}
				t.FL[fmt.Sprintf("%d,%d", len(t.Rows), i)] = v
			}
			if a := map[string]string{"t": "t", "ctr": "m", "b": "b"}[c.TcPr.Anchor]; a != "" {
				if t.VA == nil {
					t.VA = map[string]string{}
				}
				t.VA[fmt.Sprintf("%d,%d", len(t.Rows), i)] = a
			}
			if len(t.Rows) == 0 && i == 0 { // the first cell's left line stands for the table's borders
				l := c.TcPr.LnL
				if l.No != nil {
					zero := 0.0
					t.BW = &zero
				} else if l.Fill.Val != "" {
					if v := "#" + strings.ToLower(l.Fill.Val); colorRE.MatchString(v) {
						t.BC = v
					}
					if l.W > 0 && k > 0 {
						bw := math.Max(0.5, math.Min(12, round1(float64(l.W)*k)))
						t.BW = &bw
					}
					t.BD = map[string]string{"sysDot": "dot", "dot": "dot", "dash": "dash", "sysDash": "dash"}[l.Dash.Val]
				}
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
	if n := len(f.Tbl.Rows); n == len(t.Rows) && n > 0 {
		var sum float64
		for _, r := range f.Tbl.Rows {
			sum += math.Max(1, float64(r.H))
		}
		uniform := true
		for _, r := range f.Tbl.Rows {
			if math.Abs(math.Max(1, float64(r.H))-sum/float64(n)) > sum/float64(n)*0.02 {
				uniform = false
			}
		}
		if !uniform {
			for _, r := range f.Tbl.Rows {
				t.RH = append(t.RH, math.Round(math.Max(1, float64(r.H))/sum*10000)/100)
			}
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
	bcol, bw, bdash := t.borders(orStr(e.Stroke, "#868e96"))
	line := hex6(bcol)
	var rsum float64
	for range t.Rows {
		rsum++
	}
	if len(t.RH) == len(t.Rows) {
		rsum = 0
		for _, h := range t.RH {
			rsum += h
		}
	}
	for ri, r := range t.Rows {
		rh := 1.0
		if len(t.RH) == len(t.Rows) {
			rh = t.RH[ri]
		}
		fmt.Fprintf(&sb, `<a:tr h="%d">`, emu(e.H*scale*rh/rsum))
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
			anchor := ""
			if v := t.VA[fmt.Sprintf("%d,%d", ri, ci)]; v != "" {
				anchor = ` anchor="` + map[string]string{"t": "t", "m": "ctr", "b": "b"}[v] + `"`
			}
			fmt.Fprintf(&sb, `</a:txBody><a:tcPr%s>`, anchor)
			for _, side := range []string{"lnL", "lnR", "lnT", "lnB"} {
				if bw <= 0 {
					fmt.Fprintf(&sb, `<a:%s w="0"><a:noFill/></a:%s>`, side, side)
					continue
				}
				dash := ""
				if bdash == "dot" || bdash == "dash" {
					dash = `<a:prstDash val="` + map[string]string{"dot": "sysDot", "dash": "dash"}[bdash] + `"/>`
				}
				fmt.Fprintf(&sb, `<a:%s w="%d"><a:solidFill><a:srgbClr val="%s"/></a:solidFill>%s</a:%s>`, side, emu(bw*scale), line, dash, side)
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
	bl      string
	link    string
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
		if g.bl != "" {
			r.BL, any = g.bl, true
		}
		if g.link != "" {
			r.Link, any = g.link, true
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
	return eq(a.B, b.B) && eq(a.I, b.I) && eq(a.U, b.U) && eq(a.St, b.St) && a.C == b.C && a.Size == b.Size && a.Font == b.Font && a.BL == b.BL && a.Link == b.Link
}

// dominant is the run style that covers the most text.
func dominant(got []gotRun) (gotRun, bool) {
	best, bestN := gotRun{}, 0
	for _, g := range got {
		n := 0
		for _, h := range got {
			if h.sz == g.sz && h.b == g.b && h.i == g.i && h.u == g.u && h.st == g.st && h.c == g.c && h.font == g.font && h.bl == g.bl && h.link == g.link {
				n += h.e - h.s
			}
		}
		if n > bestN {
			best, bestN = g, n
		}
	}
	return best, bestN > 0
}
