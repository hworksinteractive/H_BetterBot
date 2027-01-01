// Package roomgrid turns room outlines into cells of the map grid and back. The
// map page uses it to merge rooms, split a room along a line and find which
// rooms are neighbors; the outlines it returns are written to the robot's map.
package roomgrid

import (
	"math"
	"slices"
)

// Transform places the map's pixel grid in the world. Coordinates are metres;
// rows count down from the top of the image while world y counts up.
type Transform struct {
	Resolution float64 // metres per cell
	OriginX    float64 // world x of the grid's left edge
	OriginY    float64 // world y of the grid's bottom edge
	Width      int     // cells across
	Height     int     // cells down
}

// pixel is where a world point falls on the grid, in fractional cells.
func (t Transform) pixel(x, y float64) (col, row float64) {
	return (x - t.OriginX) / t.Resolution, float64(t.Height) - (y-t.OriginY)/t.Resolution
}

// center is the world point in the middle of a cell.
func (t Transform) center(col, row int) (x, y float64) {
	return t.OriginX + (float64(col)+0.5)*t.Resolution, t.OriginY + (float64(t.Height-row)-0.5)*t.Resolution
}

// gridPoint is the world point at a corner of the grid lines.
func (t Transform) gridPoint(col, row float64) (x, y float64) {
	return t.OriginX + col*t.Resolution, t.OriginY + (float64(t.Height)-row)*t.Resolution
}

// Mask is a set of cells on one map grid.
type Mask struct {
	w, h int
	on   []bool
}

func newMask(w, h int) *Mask {
	return &Mask{w: w, h: h, on: make([]bool, w*h)}
}

// has reports whether the cell is in the mask; cells off the grid never are.
func (m *Mask) has(col, row int) bool {
	return m != nil && col >= 0 && row >= 0 && col < m.w && row < m.h && m.on[row*m.w+col]
}

func (m *Mask) add(col, row int) {
	if col >= 0 && row >= 0 && col < m.w && row < m.h {
		m.on[row*m.w+col] = true
	}
}

// CellsIn returns the cells whose centers lie inside the polygon, given as
// a flat list of world x, y pairs. Fewer than three points cover nothing.
func CellsIn(poly []float64, t Transform) *Mask {
	m := newMask(t.Width, t.Height)
	if len(poly) < 6 {
		return m
	}
	// only cells under the polygon's bounding box can be inside it
	minX, maxX := poly[0], poly[0]
	minY, maxY := poly[1], poly[1]
	for i := 0; i+1 < len(poly); i += 2 {
		minX, maxX = min(minX, poly[i]), max(maxX, poly[i])
		minY, maxY = min(minY, poly[i+1]), max(maxY, poly[i+1])
	}
	left, bottom := t.pixel(minX, minY)
	right, top := t.pixel(maxX, maxY)
	fromCol, toCol := within(math.Floor(left), t.Width), within(math.Ceil(right), t.Width)
	fromRow, toRow := within(math.Floor(top), t.Height), within(math.Ceil(bottom), t.Height)
	for row := fromRow; row <= toRow; row++ {
		for col := fromCol; col <= toCol; col++ {
			if x, y := t.center(col, row); contains(poly, x, y) {
				m.add(col, row)
			}
		}
	}
	return m
}

// within turns a fractional cell index into a whole one on a grid of n cells.
func within(v float64, n int) int {
	return max(0, min(int(v), n-1))
}

// contains is the even-odd rule: a ray from the point crosses the outline an
// odd number of times when the point is inside.
func contains(poly []float64, x, y float64) bool {
	n := len(poly) / 2
	if n < 3 {
		return false
	}
	in := false
	for i, j := 0, n-1; i < n; j, i = i, i+1 {
		ax, ay := poly[2*i], poly[2*i+1]
		bx, by := poly[2*j], poly[2*j+1]
		if (ay > y) != (by > y) && x < (bx-ax)*(y-ay)/(by-ay)+ax {
			in = !in
		}
	}
	return in
}

// Union returns every cell that is in any of the masks. Masks of another size
// than the first one are left out; with no masks at all it returns nil.
func Union(masks ...*Mask) *Mask {
	var all *Mask
	for _, m := range masks {
		switch {
		case m == nil:
			continue
		case all == nil:
			all = newMask(m.w, m.h)
		case m.w != all.w || m.h != all.h:
			continue
		}
		for i, on := range m.on {
			all.on[i] = all.on[i] || on
		}
	}
	return all
}

// SplitAlong divides the mask's cells by the line from (x1, y1) to (x2, y2):
// left gets the cells left of it seen in the line's direction, and those on
// it; right gets the rest.
func SplitAlong(m *Mask, x1, y1, x2, y2 float64, t Transform) (left, right *Mask) {
	left, right = newMask(m.w, m.h), newMask(m.w, m.h)
	for row := range m.h {
		for col := range m.w {
			if !m.has(col, row) {
				continue
			}
			x, y := t.center(col, row)
			if (x2-x1)*(y-y1)-(y2-y1)*(x-x1) >= 0 {
				left.add(col, row)
			} else {
				right.add(col, row)
			}
		}
	}
	return left, right
}

// Neighbors lists, for each mask, the indexes of the masks that share or
// touch one of its cells (side by side, not only corner to corner), sorted.
// A mask with no neighbors gets nil.
func Neighbors(masks []*Mask) [][]int {
	neighbors := make([][]int, len(masks))
	for i, a := range masks {
		for j, b := range masks {
			if i != j && touch(a, b) {
				neighbors[i] = append(neighbors[i], j)
			}
		}
	}
	return neighbors
}

func touch(a, b *Mask) bool {
	if a == nil || b == nil {
		return false // a room with no cells
	}
	for row := range a.h {
		for col := range a.w {
			if a.has(col, row) && (b.has(col, row) || b.has(col+1, row) || b.has(col-1, row) ||
				b.has(col, row+1) || b.has(col, row-1)) {
				return true
			}
		}
	}
	return false
}

// Outline returns the outline of the mask's biggest connected piece as a flat
// list of world x, y pairs, simplified to within three quarters of a cell.
// An empty mask has no outline (nil).
func Outline(m *Mask, t Transform) []float64 {
	if m == nil {
		return nil
	}
	ring := outline(biggestPiece(m))
	if len(ring) < 3 {
		return nil
	}
	if simple := simplifyRing(ring, 0.75); len(simple) >= 3 {
		ring = simple
	}
	out := make([]float64, 0, 2*len(ring))
	for _, p := range ring {
		x, y := t.gridPoint(p.x, p.y)
		out = append(out, x, y)
	}
	return out
}

// biggestPiece keeps the largest group of cells joined side by side; on a tie
// the group found first, reading the grid row by row, wins.
func biggestPiece(m *Mask) *Mask {
	seen := make([]bool, len(m.on))
	var best []int
	for start, on := range m.on {
		if !on || seen[start] {
			continue
		}
		piece := []int{start}
		seen[start] = true
		for next := 0; next < len(piece); next++ {
			col, row := piece[next]%m.w, piece[next]/m.w
			for _, d := range [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
				c, r := col+d[0], row+d[1]
				if m.has(c, r) && !seen[r*m.w+c] {
					seen[r*m.w+c] = true
					piece = append(piece, r*m.w+c)
				}
			}
		}
		if len(piece) > len(best) {
			best = piece
		}
	}
	out := newMask(m.w, m.h)
	for _, i := range best {
		out.on[i] = true
	}
	return out
}

// point is a grid corner (column and row of the grid lines).
type point struct{ x, y float64 }

// outline walks around the piece along the grid lines, clockwise as seen on the
// image, keeping the piece on its right. It starts at the top left corner of
// the first cell, reading row by row, and records a corner wherever it turns.
// Where two cells of the piece touch only at a corner, it turns towards the
// piece, so the walk goes around both.
func outline(m *Mask) []point {
	start := slices.Index(m.on, true)
	if start < 0 {
		return nil
	}
	sc, sr := start%m.w, start/m.w
	// headings clockwise: east, south, west, north (rows grow downwards)
	steps := [4][2]int{{1, 0}, {0, 1}, {-1, 0}, {0, -1}}
	// the two cells ahead of a corner (col, row) for each heading: the one on
	// the left of the walk and the one on its right
	ahead := func(col, row, heading int) (leftCell, rightCell bool) {
		switch heading {
		case 0:
			return m.has(col, row-1), m.has(col, row)
		case 1:
			return m.has(col, row), m.has(col-1, row)
		case 2:
			return m.has(col-1, row), m.has(col-1, row-1)
		default:
			return m.has(col-1, row-1), m.has(col, row-1)
		}
	}
	var ring []point
	col, row, heading := sc, sr, 0
	for {
		col, row = col+steps[heading][0], row+steps[heading][1]
		l, r := ahead(col, row, heading)
		turn := heading
		switch {
		case l:
			turn = (heading + 3) % 4
		case r:
		default:
			turn = (heading + 1) % 4
		}
		if turn != heading {
			ring = append(ring, point{float64(col), float64(row)})
		}
		heading = turn
		if col == sc && row == sr && heading == 0 {
			break
		}
	}
	// start the ring at the walk's own start, the top left corner
	if i := slices.Index(ring, point{float64(sc), float64(sr)}); i > 0 {
		ring = append(ring[i:], ring[:i]...)
	}
	return ring
}

// simplifyRing drops corners that lie within eps of the line through their
// neighbors (Douglas-Peucker). A closed ring is cut in two at the corner
// farthest from the first one and each half is simplified on its own.
func simplifyRing(ring []point, eps float64) []point {
	far, farDist := 0, -1.0
	for i, p := range ring[1:] {
		if d := math.Hypot(p.x-ring[0].x, p.y-ring[0].y); d > farDist {
			far, farDist = i+1, d
		}
	}
	first := simplifyLine(ring[:far+1], eps)
	second := simplifyLine(append(slices.Clone(ring[far:]), ring[0]), eps)
	return append(first[:len(first)-1], second[:len(second)-1]...)
}

// simplifyLine keeps the two ends, and splits at the point farthest from the
// line between them while that point is more than eps away.
func simplifyLine(line []point, eps float64) []point {
	if len(line) <= 2 {
		return line
	}
	first, last := line[0], line[len(line)-1]
	split, worst := 0, 0.0
	for i, p := range line[1 : len(line)-1] {
		if d := distanceToLine(p, first, last); d > worst {
			split, worst = i+1, d
		}
	}
	if worst <= eps {
		return []point{first, last}
	}
	head := simplifyLine(line[:split+1], eps)
	return append(slices.Clone(head[:len(head)-1]), simplifyLine(line[split:], eps)...)
}

// distanceToLine is how far p is from the line through a and b (from a when
// they are the same point).
func distanceToLine(p, a, b point) float64 {
	dx, dy := b.x-a.x, b.y-a.y
	length := math.Hypot(dx, dy)
	if length == 0 {
		return math.Hypot(p.x-a.x, p.y-a.y)
	}
	return math.Abs(dx*(p.y-a.y)-dy*(p.x-a.x)) / length
}
