package sheets

import (
	"encoding/json"
	"strings"
)

// SPARKLINE and IMAGE answer with a value the page draws instead of writing: a small chart, or a picture. The value is
// text that starts with a private marker and holds the drawing's description as JSON, so everything that reads values
// (copy, export, other formulas) sees it as one text cell, and Show turns it into plain words wherever there is no
// way to draw it.

// Marker starts every drawn value.
const Marker = "\uE000"

// Drawn is what a SPARKLINE or IMAGE value describes.
type Drawn struct {
	T   string    `json:"t"`           // line, bar, column, winloss for a sparkline; image for a picture
	V   []float64 `json:"v,omitempty"` // the numbers of a sparkline
	C   string    `json:"c,omitempty"` // color
	N   string    `json:"n,omitempty"` // negative color
	Lo  *float64  `json:"lo,omitempty"`
	Hi  *float64  `json:"hi,omitempty"`
	W   float64   `json:"w,omitempty"` // line width
	U   string    `json:"u,omitempty"` // picture address
	M   int       `json:"m,omitempty"` // picture mode: 1 fit, 2 stretch, 3 original size, 4 custom size
	H   int       `json:"h,omitempty"`
	X   int       `json:"x,omitempty"`
	Alt string    `json:"alt,omitempty"`
}

// Show is a value as plain text: a drawn value becomes nothing for a sparkline and its address for a picture.
func Show(s string) string {
	if !strings.HasPrefix(s, Marker) {
		return s
	}
	var d Drawn
	if json.Unmarshal([]byte(s[len(Marker):]), &d) == nil && d.T == "image" {
		return d.U
	}
	return ""
}

// DrawnOf reads a drawn value; ok is false for any other text.
func DrawnOf(s string) (Drawn, bool) {
	var d Drawn
	if !strings.HasPrefix(s, Marker) || json.Unmarshal([]byte(s[len(Marker):]), &d) != nil {
		return d, false
	}
	return d, true
}

func drawn(d Drawn) Val {
	b, _ := json.Marshal(d)
	return txt(Marker + string(b))
}

func init() {
	r := registry
	r["SPARKLINE"] = func(e *Eval, n *node) Val {
		if len(n.args) < 1 || len(n.args) > 2 {
			return errv(ErrValue)
		}
		vs, _, _ := e.rng(n, 0)
		d := Drawn{T: "line", C: "#1c7ed6", N: "#d9480f", W: 1}
		for _, v := range vs {
			if v.K == 'e' {
				return v
			}
			if v.K == 'n' || v.K == 'b' {
				d.V = append(d.V, v.N)
			}
		}
		if len(n.args) == 2 {
			e.arr++
			ov := e.eval(n.args[1])
			e.arr--
			if ov.K == 'a' {
				for i := 0; i < ov.A.R; i++ {
					k := strings.ToLower(strings.TrimSpace(ov.A.at(i, 0).Text()))
					var val Val
					if ov.A.C > 1 {
						val = ov.A.at(i, 1)
					}
					switch k {
					case "charttype":
						t := strings.ToLower(val.Text())
						if t == "line" || t == "bar" || t == "column" || t == "winloss" {
							d.T = t
						}
					case "color", "color1", "linecolor", "color2":
						if k == "color2" {
							d.N = val.Text()
						} else {
							d.C = val.Text()
						}
					case "negcolor", "lowcolor":
						d.N = val.Text()
					case "linewidth":
						if val.K == 'n' {
							d.W = val.N
						}
					case "ymin":
						if val.K == 'n' {
							x := val.N
							d.Lo = &x
						}
					case "ymax":
						if val.K == 'n' {
							x := val.N
							d.Hi = &x
						}
					}
				}
			}
		}
		return drawn(d)
	}
	r["IMAGE"] = func(e *Eval, n *node) Val {
		if len(n.args) < 1 || len(n.args) > 4 {
			return errv(ErrValue)
		}
		u, er := e.fstr(n, 0)
		if er != "" {
			return errv(er)
		}
		u = strings.TrimSpace(u)
		// only addresses a page can safely show: https, or a data picture; nothing that runs
		if !(strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "data:image/")) {
			return errv(ErrValue)
		}
		d := Drawn{T: "image", U: u, M: 1}
		if len(n.args) > 1 {
			m, er := e.fnum(n, 1)
			if er != "" || m < 1 || m > 4 {
				return errv(ErrValue)
			}
			d.M = int(m)
		}
		if len(n.args) > 3 {
			h, e1 := e.fnum(n, 2)
			w, e2 := e.fnum(n, 3)
			if e1 != "" || e2 != "" {
				return errv(ErrValue)
			}
			d.H, d.X = int(h), int(w)
		}
		return drawn(d)
	}
}
