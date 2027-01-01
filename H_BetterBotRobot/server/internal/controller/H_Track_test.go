package controller

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func trackFile(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "track.json")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// Entries are [x, y, angle, ms, segment, action]; a robot standing still keeps
// logging the same spot, which the trail shows once.
func TestTrackShowsEachSpotOnce(t *testing.T) {
	tr, err := ReadTrack(trackFile(t, `[
		[1.0, 2.0, 0.1, 1000, 0, 3],
		[1.2, 2.0, 0.1, 2000, 1, 26],
		[1.2, 2.0, 0.3, 3000, 1, 26],
		[1.4, 2.1, 0.3, 4000, 2, 2],
		[1.4, 2.1, 0.3, 9000, 2, 6]
	]`))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(tr.Points, []float64{1.0, 2.0, 1.2, 2.0, 1.4, 2.1}) || !slices.Equal(tr.Actions, []int{3, 26, 2}) {
		t.Errorf("points %v, actions %v", tr.Points, tr.Actions)
	}
	if tr.LastMs != 9000 || tr.MoveMs != 4000 {
		t.Errorf("last %d ms, moved last at %d ms; want 9000 and 4000", tr.LastMs, tr.MoveMs)
	}
}

func TestTrackEntriesMayBeShort(t *testing.T) {
	tr, err := ReadTrack(trackFile(t, `[[5], [1, 1], [2, 2, 0.5], [3, 3, 0, 700]]`))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(tr.Points, []float64{1, 1, 2, 2, 3, 3}) || !slices.Equal(tr.Actions, []int{0, 0, 0}) || tr.LastMs != 700 {
		t.Errorf("points %v, actions %v, last %d", tr.Points, tr.Actions, tr.LastMs)
	}
}

func TestNoTrackFileMeansNoTask(t *testing.T) {
	tr, err := ReadTrack(filepath.Join(t.TempDir(), "track.json"))
	if err != nil || len(tr.Points) != 0 {
		t.Errorf("a missing trail gave %v, %v", tr.Points, err)
	}
}

// While a task runs the robot appends to the file, so the array is still open
// and its last entry may be half written.
func TestTrackWhileTheRobotWritesIt(t *testing.T) {
	for body, spots := range map[string]int{
		"[\n[0,0,0,10,1,3],\n[0.5,0,0,20,1,3],\n":      2,
		"[\n[0,0,0,10,1,3],\n[0.5,0,0,20,1,3],\n[1,0,": 2,
		"[\n[0,0,0,10,1,3]":                            1,
		"[\n":                                          0,
		"  ":                                           0,
	} {
		tr, err := ReadTrack(trackFile(t, body))
		if err != nil || len(tr.Actions) != spots {
			t.Errorf("%q: %d spots, %v; want %d", body, len(tr.Actions), err, spots)
		}
	}
	if _, err := ReadTrack(trackFile(t, "not a trail")); err == nil {
		t.Error("a file that is no trail at all should be an error")
	}
}
