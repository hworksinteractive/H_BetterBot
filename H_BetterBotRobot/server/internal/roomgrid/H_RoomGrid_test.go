package roomgrid

import (
	"math"
	"slices"
	"testing"
)

// unit is a 10 x 10 grid of 1 m cells with its corner at the world origin, so
// a cell (col, row) spans x col..col+1 and y 9-row..10-row.
var unit = Transform{Resolution: 1, Width: 10, Height: 10}

func block(m *Mask, fromCol, fromRow, toCol, toRow int) *Mask {
	for r := fromRow; r <= toRow; r++ {
		for c := fromCol; c <= toCol; c++ {
			m.add(c, r)
		}
	}
	return m
}

func count(m *Mask) int {
	n := 0
	for _, on := range m.on {
		if on {
			n++
		}
	}
	return n
}

func area(poly []float64) float64 {
	twice, n := 0.0, len(poly)/2 // shoelace
	for i := range n {
		k := (i + 1) % n
		twice += poly[2*i]*poly[2*k+1] - poly[2*k]*poly[2*i+1]
	}
	return math.Abs(twice) / 2
}

func TestTransformPlacesCells(t *testing.T) {
	tr := Transform{Resolution: 0.05, OriginX: -4.5, OriginY: -2.25, Width: 210, Height: 219}
	x, y := tr.center(17, 40)
	if col, row := tr.pixel(x, y); math.Abs(col-17.5) > 1e-9 || math.Abs(row-40.5) > 1e-9 {
		t.Errorf("center of (17, 40) maps back to (%v, %v)", col, row)
	}
	if x, y := tr.gridPoint(0, float64(tr.Height)); x != tr.OriginX || y != tr.OriginY {
		t.Errorf("bottom left corner is (%v, %v), want the origin", x, y)
	}
}

func TestRasterizeTakesCellsWithTheirCenterInside(t *testing.T) {
	m := CellsIn([]float64{2, 3, 5, 3, 5, 7, 2, 7}, unit)
	if n := count(m); n != 12 {
		t.Fatalf("a 3 x 4 m box covers %d cells, want 12", n)
	}
	// y 3..7 is rows 3..6, counted from the top
	if !m.has(2, 3) || !m.has(4, 6) || m.has(5, 3) || m.has(2, 2) || m.has(2, 7) {
		t.Error("the box covers the wrong cells")
	}
	if n := count(CellsIn([]float64{1, 1, 4, 4}, unit)); n != 0 {
		t.Errorf("two points cover %d cells", n)
	}
	if n := count(CellsIn([]float64{-5, -5, 20, -5, 20, 20, -5, 20}, unit)); n != 100 {
		t.Errorf("a polygon larger than the map covers %d cells, want all 100", n)
	}
}

func TestUnionTakesEveryCellOfOneSize(t *testing.T) {
	if Union() != nil || Union(nil, nil) != nil {
		t.Error("a union of nothing should be nil")
	}
	a := block(newMask(10, 10), 0, 0, 2, 2)
	b := block(newMask(10, 10), 2, 2, 4, 4)
	other := block(newMask(5, 5), 0, 0, 4, 4)
	u := Union(nil, a, other, b)
	if n := count(u); n != 17 {
		t.Errorf("union covers %d cells, want 17 (9 + 9, one shared; the 5 x 5 mask left out)", n)
	}
	if count(a) != 9 {
		t.Error("Union changed its input")
	}
}

func TestSplitByLineSidesFollowTheDirection(t *testing.T) {
	m := block(newMask(10, 10), 2, 0, 7, 9)
	// a line going north along x = 5: west of it is on its left
	left, right := SplitAlong(m, 5, 0, 5, 10, unit)
	if !left.has(4, 5) || left.has(5, 5) || !right.has(5, 5) || right.has(4, 5) {
		t.Error("cells landed on the wrong side")
	}
	if count(left) != 30 || count(right) != 30 {
		t.Errorf("split %d / %d, want 30 / 30", count(left), count(right))
	}
	// the same line going south swaps the sides
	l2, r2 := SplitAlong(m, 5, 10, 5, 0, unit)
	if !slices.Equal(l2.on, right.on) || !slices.Equal(r2.on, left.on) {
		t.Error("reversing the line should swap left and right")
	}
	// a cell whose center is on the line goes left
	l3, _ := SplitAlong(m, 4.5, 0, 4.5, 10, unit)
	if !l3.has(4, 0) {
		t.Error("a cell on the line should go left")
	}
}

func TestNeighborsShareASide(t *testing.T) {
	a := block(newMask(10, 10), 0, 0, 2, 2)
	b := block(newMask(10, 10), 3, 0, 5, 2) // side by side with a
	c := block(newMask(10, 10), 8, 7, 9, 9) // far away
	d := block(newMask(10, 10), 6, 3, 7, 4) // only a corner touches b
	e := block(newMask(10, 10), 9, 9, 9, 9) // inside c
	got := Neighbors([]*Mask{a, b, c, d, e, nil})
	want := [][]int{{1}, {0}, {4}, nil, {2}, nil}
	if !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("adjacency %v, want %v", got, want)
	}
}

func TestContourOfShapes(t *testing.T) {
	cases := []struct {
		name string
		mask *Mask
		want []float64
	}{
		{"one cell", block(newMask(10, 10), 1, 1, 1, 1), []float64{1, 9, 2, 9, 2, 8, 1, 8}},
		{"square", block(newMask(10, 10), 1, 1, 8, 8), []float64{1, 9, 9, 9, 9, 1, 1, 1}},
		{"L", func() *Mask {
			m := block(newMask(10, 10), 1, 1, 4, 8)
			return block(m, 5, 5, 8, 8)
		}(), []float64{1, 9, 5, 9, 5, 5, 9, 5, 9, 1, 1, 1}},
		{"hole is ignored", func() *Mask {
			m := block(newMask(10, 10), 1, 1, 8, 8)
			m.on[4*10+4], m.on[4*10+5] = false, false
			return m
		}(), []float64{1, 9, 9, 9, 9, 1, 1, 1}},
		{"bigger piece wins", func() *Mask {
			m := block(newMask(10, 10), 0, 0, 1, 1)
			return block(m, 4, 4, 8, 8)
		}(), []float64{4, 6, 9, 6, 9, 1, 4, 1}},
	}
	for _, c := range cases {
		if got := Outline(c.mask, unit); !slices.Equal(got, c.want) {
			t.Errorf("%s: contour %v, want %v", c.name, got, c.want)
		}
	}
	if Outline(nil, unit) != nil || Outline(newMask(10, 10), unit) != nil {
		t.Error("no cells should give no contour")
	}
}

func TestContourGoesRoundBothSidesOfAPinch(t *testing.T) {
	// one piece: two blocks that touch only at the corner (8, 8), joined by
	// an arm round the top right, so the piece's own cells meet diagonally
	m := block(newMask(20, 20), 2, 2, 7, 7)
	block(m, 8, 8, 13, 13)
	block(m, 8, 2, 15, 3)
	block(m, 14, 4, 15, 13)
	ring := outline(m)
	var flat []float64
	for _, q := range ring {
		x, y := Transform{Resolution: 1, Width: 20, Height: 20}.gridPoint(q.x, q.y)
		flat = append(flat, x, y)
	}
	back := CellsIn(flat, Transform{Resolution: 1, Width: 20, Height: 20})
	for i, on := range m.on {
		if on && !back.on[i] {
			t.Fatalf("the outline leaves out cell (%d, %d)", i%20, i/20)
		}
	}
	if len(Outline(m, Transform{Resolution: 1, Width: 20, Height: 20})) == 0 {
		t.Error("no contour for the piece")
	}
}

func TestContourOfATiltedRoom(t *testing.T) {
	// a 4 x 3 m room turned by 30 degrees, on a map of 5 cm cells
	tr := Transform{Resolution: 0.05, OriginX: -3.2, OriginY: -1.7, Width: 200, Height: 180}
	s, c := math.Sincos(math.Pi / 6)
	var room []float64
	for _, p := range [][2]float64{{-2, -1.5}, {2, -1.5}, {2, 1.5}, {-2, 1.5}} {
		room = append(room, 3.5+p[0]*c-p[1]*s, 2.8+p[0]*s+p[1]*c)
	}
	m := CellsIn(room, tr)
	shape := Outline(m, tr)
	cells := float64(count(m)) * tr.Resolution * tr.Resolution
	diff := math.Abs(area(shape)-cells) / cells
	t.Logf("%d cells, outline of %d corners, areas %.3f / %.3f m²", count(m), len(shape)/2, area(shape), cells)
	if diff > 0.03 {
		t.Errorf("outline encloses %.3f m², the cells %.3f m² (%.1f%% apart)", area(shape), cells, 100*diff)
	}
	if n, all := len(shape)/2, len(outline(m)); n > all/3 {
		t.Errorf("outline kept %d of %d corners, the stairs along the walls were not simplified", n, all)
	}
	// drawn back onto the map, the outline gives (nearly) the same cells
	back, both := CellsIn(shape, tr), 0
	for i := range m.on {
		if m.on[i] && back.on[i] {
			both++
		}
	}
	if lost, extra := count(m)-both, count(back)-both; lost+extra > count(m)/50 {
		t.Errorf("drawn back, the outline loses %d cells and adds %d of %d", lost, extra, count(m))
	}
}
