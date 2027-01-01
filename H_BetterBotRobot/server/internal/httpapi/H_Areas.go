package httpapi

import (
	"errors"
	"fmt"
	"math"
)

// AreaCleaning asks for a zone clean. Each area is a flat [x,y,…] polygon in
// world metres, the same frame as the map's room and zone geometry.
type AreaCleaning struct {
	Areas [][]float64 `json:"areas"`
	// Mode is left out to clean in the saved mode.
	Mode *Mode `json:"mode,omitempty"`
}

const (
	maxCleanAreas   = 10
	maxAreaVertices = 32
	minAreaM2       = 0.04 // 20 x 20 cm, smaller than the robot itself
	maxAreaM2       = 400
)

// areaPolygons validates the request's areas and converts them to the
// [][][2]float64 shape CleanAreas takes. A bad area is refused here rather than
// handed to the firmware.
func areaPolygons(areas [][]float64) ([][][2]float64, error) {
	if len(areas) == 0 {
		return nil, fmt.Errorf("no areas")
	}
	if len(areas) > maxCleanAreas {
		return nil, fmt.Errorf("at most %d areas", maxCleanAreas)
	}
	out := make([][][2]float64, len(areas))
	for i, flat := range areas {
		poly, err := polygon(flat)
		if err != nil {
			return nil, fmt.Errorf("area %d: %w", i+1, err)
		}
		a := math.Abs(shoelace(poly))
		if a < minAreaM2 {
			return nil, fmt.Errorf("area %d is too small (%.2f m²)", i+1, a)
		}
		if a > maxAreaM2 {
			return nil, fmt.Errorf("area %d is too large (%.0f m²)", i+1, a)
		}
		out[i] = poly
	}
	return out, nil
}

// polygon is a flat [x,y,…] list as points, refused when it isn't one.
func polygon(flat []float64) ([][2]float64, error) {
	if len(flat)%2 != 0 || len(flat) < 6 {
		return nil, errors.New("need at least 3 [x,y] points")
	}
	if len(flat) > 2*maxAreaVertices {
		return nil, fmt.Errorf("more than %d points", maxAreaVertices)
	}
	poly := make([][2]float64, len(flat)/2)
	for j := range poly {
		x, y := flat[2*j], flat[2*j+1]
		if math.IsNaN(x) || math.IsNaN(y) || math.IsInf(x, 0) || math.IsInf(y, 0) {
			return nil, errors.New("invalid coordinate")
		}
		poly[j] = [2]float64{x, y}
	}
	return poly, nil
}

func shoelace(p [][2]float64) float64 {
	var s float64
	for i := range p {
		j := (i + 1) % len(p)
		s += p[i][0]*p[j][1] - p[j][0]*p[i][1]
	}
	return s / 2
}
