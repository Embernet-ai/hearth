package slides

import (
	"archive/zip"
	"encoding/xml"
	"fmt"
	"math"
	"path"
	"regexp"
	"strconv"
	"strings"
)

// A PowerPoint file names most of its colours by theme slot (accent 1, text 1, background 2) with a lighter or darker shade, and keeps the actual
// colours in the theme. The reader below knows only plain colours, so each theme colour in a slide is first written out as the plain colour the theme
// gives it, the way PowerPoint would draw it.

type themePalette map[string]string // slot name to RRGGBB, with the master's map (bg1, tx1...) already applied

var (
	schemeRE = regexp.MustCompile(`(?s)<a:schemeClr\s+val="([A-Za-z0-9]+)"\s*(?:/>|>(.*?)</a:schemeClr>)`)
	sysRE    = regexp.MustCompile(`<a:sysClr\s+[^>]*?lastClr="([0-9A-Fa-f]{6})"[^>]*?(?:/>|>.*?</a:sysClr>)`)
	modRE    = regexp.MustCompile(`<a:(lumMod|lumOff|tint|shade|satMod|satOff|hueOff)\s+val="(-?[0-9]+)"\s*/>`)
	prstRE   = regexp.MustCompile(`<a:prstClr\s+val="([A-Za-z]+)"\s*(?:/>|>(.*?)</a:prstClr>)`)
)

var presetColors = map[string]string{"black": "000000", "white": "FFFFFF", "red": "FF0000", "green": "008000", "blue": "0000FF", "yellow": "FFFF00", "gray": "808080", "grey": "808080",
	"orange": "FFA500", "purple": "800080", "cyan": "00FFFF", "magenta": "FF00FF", "silver": "C0C0C0", "navy": "000080", "teal": "008080", "maroon": "800000", "lime": "00FF00", "olive": "808000",
	"darkBlue": "00008B", "darkRed": "8B0000", "darkGreen": "006400", "lightGray": "D3D3D3", "darkGray": "A9A9A9", "ltGray": "D3D3D3", "dkGray": "A9A9A9"}

// paletteFor reads the theme and the colour map of the master a slide's layout sits on.
func paletteFor(files map[string]*zip.File, spath string, srels map[string]xRel) themePalette {
	for _, r := range srels {
		if !strings.HasSuffix(r.Type, "/slideLayout") {
			continue
		}
		lpath := target(spath, r.Target)
		lrels, _ := readRels(files, path.Join(path.Dir(lpath), "_rels", path.Base(lpath)+".rels"))
		for _, mr := range lrels {
			if !strings.HasSuffix(mr.Type, "/slideMaster") {
				continue
			}
			mpath := target(lpath, mr.Target)
			return paletteOf(files, mpath)
		}
	}
	return nil
}

func paletteOf(files map[string]*zip.File, mpath string) themePalette {
	mb, err := readAll(files, mpath)
	if err != nil {
		return nil
	}
	mrels, _ := readRels(files, path.Join(path.Dir(mpath), "_rels", path.Base(mpath)+".rels"))
	var tpath string
	for _, r := range mrels {
		if strings.HasSuffix(r.Type, "/theme") {
			tpath = target(mpath, r.Target)
		}
	}
	if tpath == "" {
		return nil
	}
	tb, err := readAll(files, tpath)
	if err != nil {
		return nil
	}
	var doc struct {
		Scheme *struct {
			Slots []struct {
				XMLName xml.Name
				RGB     struct {
					Val string `xml:"val,attr"`
				} `xml:"srgbClr"`
				Sys struct {
					Last string `xml:"lastClr,attr"`
				} `xml:"sysClr"`
			} `xml:",any"`
		} `xml:"themeElements>clrScheme"`
	}
	if xml.Unmarshal(tb, &doc) != nil || doc.Scheme == nil {
		return nil
	}
	slot := map[string]string{}
	for _, s := range doc.Scheme.Slots {
		v := strings.ToUpper(s.RGB.Val)
		if v == "" {
			v = strings.ToUpper(s.Sys.Last)
		}
		if len(v) == 6 {
			slot[s.XMLName.Local] = v
		}
	}
	p := themePalette{}
	for k, v := range slot {
		p[k] = v
	}
	var cm struct {
		M struct {
			Attrs []xml.Attr `xml:",any,attr"`
		} `xml:"clrMap"`
	}
	if xml.Unmarshal(mb, &cm) == nil {
		for _, a := range cm.M.Attrs {
			if v, ok := slot[a.Value]; ok {
				p[a.Name.Local] = v
			}
		}
	}
	for k, def := range map[string]string{"bg1": "lt1", "tx1": "dk1", "bg2": "lt2", "tx2": "dk2"} {
		if _, ok := p[k]; !ok {
			p[k] = slot[def]
		}
	}
	return p
}

// plainColors rewrites every theme, system and named colour in a part as the plain colour it stands for.
func plainColors(b []byte, pal themePalette) []byte {
	s := string(b)
	if !strings.Contains(s, "schemeClr") && !strings.Contains(s, "sysClr") && !strings.Contains(s, "prstClr") {
		return b
	}
	s = sysRE.ReplaceAllString(s, `<a:srgbClr val="$1"/>`)
	s = prstRE.ReplaceAllStringFunc(s, func(m string) string {
		g := prstRE.FindStringSubmatch(m)
		base, ok := presetColors[g[1]]
		if !ok {
			return m
		}
		return `<a:srgbClr val="` + shaded(base, g[2]) + `"/>`
	})
	s = schemeRE.ReplaceAllStringFunc(s, func(m string) string {
		g := schemeRE.FindStringSubmatch(m)
		base, ok := pal[g[1]]
		if !ok {
			return m
		}
		return `<a:srgbClr val="` + shaded(base, g[2]) + `"/>`
	})
	return []byte(s)
}

// shaded applies the lighter and darker steps a colour carries (luminance, tint and shade) to a base colour.
func shaded(base, mods string) string {
	r, g, b := hexRGB(base)
	for _, m := range modRE.FindAllStringSubmatch(mods, -1) {
		v, _ := strconv.ParseFloat(m[2], 64)
		f := v / 100000
		switch m[1] {
		case "lumMod", "lumOff", "satMod", "satOff", "hueOff":
			h, sat, l := rgbToHSL(r, g, b)
			switch m[1] {
			case "lumMod":
				l *= f
			case "lumOff":
				l += f
			case "satMod":
				sat *= f
			case "satOff":
				sat += f
			case "hueOff":
				h = math.Mod(h+v/60000+360, 360)
			}
			r, g, b = hslToRGB(h, clamp01(sat), clamp01(l))
		case "tint":
			r, g, b = 255-(255-r)*f, 255-(255-g)*f, 255-(255-b)*f
		case "shade":
			r, g, b = r*f, g*f, b*f
		}
	}
	return fmt.Sprintf("%02X%02X%02X", byte(math.Round(clamp255(r))), byte(math.Round(clamp255(g))), byte(math.Round(clamp255(b))))
}

func hexRGB(h string) (float64, float64, float64) {
	if len(h) != 6 {
		return 0, 0, 0
	}
	v, _ := strconv.ParseUint(h, 16, 32)
	return float64(v >> 16 & 255), float64(v >> 8 & 255), float64(v & 255)
}

func clamp01(f float64) float64  { return math.Max(0, math.Min(1, f)) }
func clamp255(f float64) float64 { return math.Max(0, math.Min(255, f)) }

func rgbToHSL(r, g, b float64) (h, s, l float64) {
	r, g, b = r/255, g/255, b/255
	mx, mn := math.Max(r, math.Max(g, b)), math.Min(r, math.Min(g, b))
	l = (mx + mn) / 2
	if mx == mn {
		return 0, 0, l
	}
	d := mx - mn
	if l > 0.5 {
		s = d / (2 - mx - mn)
	} else {
		s = d / (mx + mn)
	}
	switch mx {
	case r:
		h = (g - b) / d
		if g < b {
			h += 6
		}
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	return h * 60, s, l
}

func hslToRGB(h, s, l float64) (float64, float64, float64) {
	if s == 0 {
		return l * 255, l * 255, l * 255
	}
	var q float64
	if l < 0.5 {
		q = l * (1 + s)
	} else {
		q = l + s - l*s
	}
	p := 2*l - q
	hue := func(t float64) float64 {
		t = math.Mod(t+1, 1)
		switch {
		case t < 1.0/6:
			return p + (q-p)*6*t
		case t < 0.5:
			return q
		case t < 2.0/3:
			return p + (q-p)*(2.0/3-t)*6
		}
		return p
	}
	hh := h / 360
	return hue(hh+1.0/3) * 255, hue(hh) * 255, hue(hh-1.0/3) * 255
}
