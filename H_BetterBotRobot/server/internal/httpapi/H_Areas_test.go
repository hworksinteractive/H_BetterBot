package httpapi

import (
	"math"
	"testing"
)

func TestAreaPolygons(t *testing.T) {
	rect := []float64{1, 1, 2.5, 1, 2.5, 2, 1, 2}
	polys, err := areaPolygons([][]float64{rect})
	if err != nil {
		t.Fatalf("rect: %v", err)
	}
	if len(polys) != 1 || len(polys[0]) != 4 || polys[0][2] != [2]float64{2.5, 2} {
		t.Fatalf("rect converted wrong: %v", polys)
	}

	bad := map[string][][]float64{
		"none":       {},
		"odd":        {{1, 1, 2, 2, 3}},
		"two points": {{1, 1, 2, 2}},
		"tiny":       {{0, 0, 0.1, 0, 0.1, 0.1, 0, 0.1}},
		"huge":       {{0, 0, 30, 0, 30, 30, 0, 30}},
		"nan":        {{0, 0, math.NaN(), 0, 1, 1}},
		"flat":       {{0, 0, 1, 1, 2, 2}},
	}
	for name, areas := range bad {
		if _, err := areaPolygons(areas); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}

	many := make([][]float64, maxCleanAreas+1)
	for i := range many {
		many[i] = rect
	}
	if _, err := areaPolygons(many); err == nil {
		t.Errorf("more than %d areas accepted", maxCleanAreas)
	}
}
