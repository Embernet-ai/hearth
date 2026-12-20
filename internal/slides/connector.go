package slides

import "math"

// A connector is a line that bends: an elbow (straight pieces with right angles) or a curve. Its box runs from the start to the end, flipped by fx and
// fy as a line is. When it is attached to shapes (ca and cb name them, cas and cbs the side), the page moves the ends with the shapes, so the box
// here is always where the ends are now.

// IsConnector says whether the item is an elbow or curved connector.
func (e El) IsConnector() bool { return e.T == "elbow" || e.T == "curve" }

// VerticalFirst says whether a connector leaves its start going up or down, not sideways.
func (e El) VerticalFirst() bool { return e.CAS == "t" || e.CAS == "b" }

// ConnectorEnds is the start and end of a connector in slide coordinates.
func (e El) ConnectorEnds() (x1, y1, x2, y2 float64) {
	x1, y1, x2, y2 = e.X, e.Y, e.X+e.W, e.Y+e.H
	if e.FX {
		x1, x2 = x2, x1
	}
	if e.FY {
		y1, y2 = y2, y1
	}
	return
}

// ConnectorPath is the points a connector goes through: three straight pieces for an elbow, and for a curve the start, two control points and the
// end of one cubic curve.
func (e El) ConnectorPath() [][2]float64 {
	x1, y1, x2, y2 := e.ConnectorEnds()
	if e.T == "curve" {
		if e.VerticalFirst() {
			ym := (y1 + y2) / 2
			return [][2]float64{{x1, y1}, {x1, ym}, {x2, ym}, {x2, y2}}
		}
		xm := (x1 + x2) / 2
		return [][2]float64{{x1, y1}, {xm, y1}, {xm, y2}, {x2, y2}}
	}
	if e.VerticalFirst() {
		ym := (y1 + y2) / 2
		return [][2]float64{{x1, y1}, {x1, ym}, {x2, ym}, {x2, y2}}
	}
	xm := (x1 + x2) / 2
	return [][2]float64{{x1, y1}, {xm, y1}, {xm, y2}, {x2, y2}}
}

// Anchor is where a side of an item is: its top, right, bottom or left middle, turned with the item.
func Anchor(e El, side string) (float64, float64) {
	cx, cy := e.X+e.W/2, e.Y+e.H/2
	x, y := cx, cy
	switch side {
	case "t":
		y = e.Y
	case "b":
		y = e.Y + e.H
	case "l":
		x = e.X
	default:
		x = e.X + e.W
	}
	if e.Rot != 0 {
		a := e.Rot * math.Pi / 180
		dx, dy := x-cx, y-cy
		x, y = cx+dx*math.Cos(a)-dy*math.Sin(a), cy+dx*math.Sin(a)+dy*math.Cos(a)
	}
	return x, y
}
