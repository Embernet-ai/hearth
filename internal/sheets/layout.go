package sheets

// Pic is a picture floating over the sheet, anchored on a cell the way Excel anchors one: the cell it hangs from, how far in from
// that cell's top left corner it starts, and how big it is, all in EMU (9525 to a pixel) so a file writes back the numbers it came with.
type Pic struct {
	R   int    `json:"r"`
	C   int    `json:"c"`
	X   int64  `json:"x,omitempty"`
	Y   int64  `json:"y,omitempty"`
	CX  int64  `json:"cx"`
	CY  int64  `json:"cy"`
	U   string `json:"u"`
	Alt string `json:"alt,omitempty"`
}

// EMUPerPixel is how many EMU make a pixel.
const EMUPerPixel = 9525

// pxOfChars is how wide Excel's column width, in characters of the default font, is on screen.
func pxOfChars(w float64) int { return int(w*7 + 0.5) }

// moveLayoutSizes keeps row heights, exact column widths and floating pictures with their rows and columns when some are
// inserted or deleted.
func (g *Grid) moveLayoutSizes(row bool, op Op) {
	shift := func(i int) (int, bool) {
		switch {
		case i < op.At:
			return i, true
		case op.T == "ins":
			return i + op.N, true
		case i < op.At+op.N:
			return 0, false
		}
		return i - op.N, true
	}
	if row && g.H != nil {
		h := map[int]float64{}
		for r, v := range g.H {
			if n, ok := shift(r); ok {
				h[n] = v
			}
		}
		g.H = h
	}
	if !row && g.Cw != nil {
		w := map[string]float64{}
		for k, v := range g.Cw {
			if i := ColIndex(k); i >= 0 {
				if n, ok := shift(i); ok {
					w[ColName(n)] = v
				}
			}
		}
		g.Cw = w
	}
	var out []Pic
	for _, p := range g.Pics {
		at := &p.C
		if row {
			at = &p.R
		}
		n, ok := shift(*at)
		if !ok {
			continue
		}
		*at = n
		out = append(out, p)
	}
	g.Pics = out
}
