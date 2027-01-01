package controller

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
)

// Track is control_center's pose trail for the running task. On disk each entry
// is [x, y, theta, ms, segment, action]; Points is the positions flattened to
// [x,y,x,y,…] world metres (the frame of room and zone geometry) and Actions
// holds one action code per point. Seen on the S20: 3 driving to the work, 26
// entering it, 1 edge lap, 2 back-and-forth lines, 5 heading home, 6 docking.
type Track struct {
	Points  []float64
	Actions []int
	LastMs  int64 // the newest entry's time since the task started
	MoveMs  int64 // the time of the last entry that moved (the robot keeps logging at the station)
}

// ReadTrack reads the trail. Consecutive duplicate positions (the robot holding
// still) are dropped. A missing file means no task is running, not an error.
func ReadTrack(path string) (Track, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Track{}, nil
	}
	if err != nil {
		return Track{}, err
	}
	var rows [][]float64
	if err := json.Unmarshal(data, &rows); err != nil {
		// The robot appends while the task runs, so the array is usually still
		// open: cut back to the last whole entry and close it.
		trimmed := bytes.TrimSpace(data)
		if bytes.Equal(trimmed, []byte("[")) || len(trimmed) == 0 {
			return Track{}, nil
		}
		i := bytes.LastIndexByte(trimmed, ']')
		if i < 0 {
			return Track{}, err
		}
		closed := append(append([]byte{}, trimmed[:i+1]...), ']')
		if json.Unmarshal(closed, &rows) != nil {
			return Track{}, err
		}
	}
	t := Track{Points: make([]float64, 0, len(rows)*2), Actions: make([]int, 0, len(rows))}
	for _, p := range rows {
		if len(p) < 2 { // not a position
			continue
		}
		if len(p) >= 4 {
			t.LastMs = int64(p[3])
		}
		if n := len(t.Points); n >= 2 && t.Points[n-2] == p[0] && t.Points[n-1] == p[1] {
			continue
		}
		if len(p) >= 4 {
			t.MoveMs = int64(p[3])
		}
		action := 0
		if len(p) >= 6 {
			action = int(p[5])
		}
		t.Points = append(t.Points, p[0], p[1])
		t.Actions = append(t.Actions, action)
	}
	return t, nil
}
