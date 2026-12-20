package slides

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Polygon shapes beyond the first few: each is a set of points in a 100 by 100 box, drawn in the browser, in the server's SVG and written to pptx and odp as a preset shape.
var shapeDefs = []struct{ ID, Prst, ODF, Pts string }{
	{"pent", "pentagon", "pentagon", "50.0,0.0 97.6,34.5 79.4,90.5 20.6,90.5 2.4,34.5"},
	{"hex", "hexagon", "hexagon", "25,0 75,0 100,50 75,100 25,100 0,50"},
	{"oct", "octagon", "octagon", "30,0 70,0 100,30 100,70 70,100 30,100 0,70 0,30"},
	{"plus", "plus", "cross", "35,0 65,0 65,35 100,35 100,65 65,65 65,100 35,100 35,65 0,65 0,35 35,35"},
	{"chev", "chevron", "chevron", "0,0 70,0 100,50 70,100 0,100 30,50"},
	{"uarrow", "upArrow", "up-arrow", "25,100 25,40 0,40 50,0 100,40 75,40 75,100"},
	{"darrow", "downArrow", "down-arrow", "25,0 75,0 75,60 100,60 50,100 0,60 25,60"},
	{"lrarrow", "leftRightArrow", "left-right-arrow", "0,50 30,0 30,25 70,25 70,0 100,50 70,100 70,75 30,75 30,100"},
	{"trap", "trapezoid", "trapezoid", "20,0 80,0 100,100 0,100"},
	{"para", "parallelogram", "parallelogram", "25,0 100,0 75,100 0,100"},
	{"rtri", "rtTriangle", "right-triangle", "0,0 100,100 0,100"},
	{"star4", "star4", "star4", "50.0,0.0 64.1,35.9 100.0,50.0 64.1,64.1 50.0,100.0 35.9,64.1 0.0,50.0 35.9,35.9"},
	{"star6", "star6", "star6", "50.0,0.0 64.0,25.8 93.3,25.0 78.0,50.0 93.3,75.0 64.0,74.2 50.0,100.0 36.0,74.2 6.7,75.0 22.0,50.0 6.7,25.0 36.0,25.8"},
	{"call", "wedgeRectCallout", "rectangular-callout", "0,0 100,0 100,75 40,75 20,100 25,75 0,75"},
}

func init() {
	for _, d := range shapeDefs {
		ElTypes[d.ID] = true
		prstTypes[d.Prst] = d.ID
		odpGeom[d.ID] = d.ODF
	}
}

// geomOf is the pptx preset shape name for a shape type, empty for one that is a plain rectangle.
func geomOf(t string) string {
	if g := map[string]string{"ellipse": "ellipse", "round": "roundRect", "tri": "triangle", "diamond": "diamond", "star": "star5", "rarrow": "rightArrow", "larrow": "leftArrow"}[t]; g != "" {
		return g
	}
	for _, d := range shapeDefs {
		if d.ID == t {
			return d.Prst
		}
	}
	return ""
}

// polyPoints returns an SVG points list for a polygon shape type, scaled to the item's box.
func polyPoints(t string, x, y, w, h float64) string {
	base := map[string]string{"tri": "50,0 100,100 0,100", "diamond": "50,0 100,50 50,100 0,50", "rarrow": "0,25 60,25 60,0 100,50 60,100 60,75 0,75", "larrow": "100,25 40,25 40,0 0,50 40,100 40,75 100,75"}[t]
	if t == "star" {
		var sp []string
		for i := 0; i < 10; i++ {
			r := 50.0
			if i%2 == 1 {
				r = 19
			}
			a := -math.Pi/2 + float64(i)*math.Pi/5
			sp = append(sp, fmt.Sprintf("%.1f,%.1f", 50+r*math.Cos(a), 52+r*math.Sin(a)))
		}
		base = strings.Join(sp, " ")
	}
	for _, d := range shapeDefs {
		if d.ID == t {
			base = d.Pts
		}
	}
	if base == "" {
		return ""
	}
	var out []string
	for _, p := range strings.Fields(base) {
		xy := strings.Split(p, ",")
		px, _ := strconv.ParseFloat(xy[0], 64)
		py, _ := strconv.ParseFloat(xy[1], 64)
		out = append(out, fnum(x+px*w/100)+","+fnum(y+py*h/100))
	}
	return strings.Join(out, " ")
}
