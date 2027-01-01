package controller

import (
	"bytes"
	"encoding/json"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/bot"
)

type call struct {
	funcID int
	params string
	action string
}

// recording is an API whose commands land in calls instead of the robot.
func recording(t *testing.T) (*API, *[]call) {
	t.Helper()
	var calls []call
	a := New(nil)
	send := sender(func(funcID int, params map[string]any) error {
		b, err := json.Marshal(params)
		calls = append(calls, call{funcID: funcID, params: string(b)})
		return err
	})
	a.send.Store(&send)
	a.Watch(func(c Command) { calls = append(calls, call{funcID: -c.FuncID, action: c.Action}) })
	return a, &calls
}

// The bytes the controller gets for every command. They must never change by
// accident: the robot has only ever been sent exactly these.
func TestCommandsSendTheRobotsShapes(t *testing.T) {
	mode := bot.CleanMode{Type: "sweep_mop", FanLevel: 3, WaterLevel: 2, Times: 2}
	m := `{"type":"sweep_mop","fan_level":3,"water_level":2,"times":2}`
	a, calls := recording(t)
	cases := []struct {
		name   string
		send   func() error
		funcID int
		action string
		params string
	}{
		{"clean all", func() error { return a.CleanWholeMap(mode) }, 1001, "clean_all",
			`{"0":"clean_all","1":{"force_order":false,"mode":` + m + `}}`},
		{"clean rooms", func() error { return a.CleanRooms([]string{"3", "1"}, mode) }, 1001, "clean_rooms",
			`{"0":"clean_rooms","1":{"force_order":true,"mode":` + m + `,"rooms":[{"mode":` + m + `,"room_id":"3"},{"mode":` + m + `,"room_id":"1"}]}}`},
		{"clean areas", func() error { return a.CleanAreas([][][2]float64{{{0, 0}, {1.5, 0}, {1.5, -2}}}, mode) }, 1001, "clean_areas",
			`{"0":"clean_areas","1":{"areas":[{"mode":` + m + `,"polygon":[[0,0],[1.5,0],[1.5,-2]]}],"force_order":false,"mode":` + m + `}}`},
		{"spot", func() error { return a.CleanHere(mode) }, 1001, "clean_here", `{"0":"clean_here","1":{"mode":` + m + `}}`},
		{"pause", a.Pause, 1009, "pause", `{"0":"pause"}`},
		{"resume", a.Resume, 1009, "resume", `{"0":"resume"}`},
		{"stop", a.Stop, 1009, "stop", `{"0":"stop"}`},
		{"dock", a.Dock, 1022, "", `{}`},
		{"locate", a.Locate, 1019, "", `{}`},
		{"keep mode", func() error { return a.StoreMode(mode) }, 1043, "", `{"0":` + m + `}`},
		{"dry the mop", func() error { return a.Station(StationDryOn) }, 1039, "2", `{"0":2}`},
	}
	for _, c := range cases {
		*calls = nil
		if err := c.send(); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		want := []call{{funcID: -c.funcID, action: c.action}, {funcID: c.funcID, params: c.params}}
		if len(*calls) != 2 || (*calls)[0] != want[0] || (*calls)[1] != want[1] {
			t.Errorf("%s:\n got  %+v\n want %+v", c.name, *calls, want)
		}
	}
	*calls = nil
	if a.CleanRooms(nil, mode) == nil || a.CleanAreas(nil, mode) == nil || len(*calls) != 0 {
		t.Error("an empty room or area list should be refused before anything is sent")
	}
}

func TestMapFilesGoAsTextWithTheMapID(t *testing.T) {
	a, calls := recording(t)
	l := LabelSet{Data: []LabelRoom{{ID: "1", Name: "Hall", Geometry: []float64{0, 0, 1, 0, 1, 1}, Graph: []int{}}}}
	sentAs := func() (string, string) {
		var p map[string]string
		if err := json.Unmarshal([]byte((*calls)[len(*calls)-1].params), &p); err != nil {
			t.Fatal(err)
		}
		return p["0"], p["1"]
	}
	if err := a.SendLabels(l, "map-7"); err != nil {
		t.Fatal(err)
	}
	body, id := sentAs()
	want := `{"data":[{"colorType":0,"geometry":[0,0,1,0,1,1],"graph":[],"groundMaterial":null,"id":"1","name":"Hall","type":""}]}`
	if body != want || id != "map-7" || (*calls)[0].action != "" || (*calls)[1].funcID != FuncUpdateLabels {
		t.Errorf("labels went as %s for %s", body, id)
	}
	l.UUID = "own"
	a.SendLabels(l, "map-7")
	if _, id := sentAs(); id != "own" {
		t.Errorf("labels with their own uuid went to map %q", id)
	}
	l.UUID = ""
	if a.SendLabels(l, "") == nil {
		t.Error("labels without any map id were sent")
	}
	if err := a.SendZones(ZoneSet{Data: []MapZone{{ID: "PROHIBIT_000", Type: "polygon", Geometry: []float64{0, 0, 1, 1}}}}, "map-7"); err != nil {
		t.Fatal(err)
	}
	if body, id := sentAs(); body != `{"data":[{"geometry":[0,0,1,1],"id":"PROHIBIT_000","name":"","type":"polygon"}]}` || id != "map-7" {
		t.Errorf("markers went as %s for %s", body, id)
	}
	if a.SendZones(ZoneSet{}, "") == nil {
		t.Error("markers without a map id were sent")
	}
}

func TestAStopNobodyCouldSendIsStillHeard(t *testing.T) {
	a := New(nil)
	var heard string
	a.Watch(func(c Command) { heard = c.Action })
	if err := a.Stop(); !errors.Is(err, ErrNotReady) || heard != "stop" {
		t.Errorf("Stop before the controller answered: %v, watcher heard %q", err, heard)
	}
}

func mapDir(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestReadingTheMapFiles(t *testing.T) {
	dir := mapDir(t, map[string]string{
		"labels.json":  `{"data":[{"id":"1","graph":null},{"id":"2","graph":[0]}]}`,
		"markers.json": `{"data":[{"id":"NOWASH_004"},{"id":"NOWASH_x"},{"id":"PROHIBIT_001"},{"id":"COMBINED_BASE","type":"pose"}]}`,
		"mapinfo.json": `{"uuid":"abc"}`,
		"map.json":     `{"resolution":0.05,"origin":[-7.8,-4.3,0],"image":"map.pgm"}`,
		"map.pgm":      "P5\n# by hand\n3 2\n255\n\x00\x40\x80\xc0\xfe\xff",
	})
	l, err := LoadLabels(dir)
	if err != nil || l.Data[0].Graph == nil || len(l.Data[1].Graph) != 1 {
		t.Errorf("labels %+v, %v", l, err)
	}
	m, err := LoadZones(dir)
	if err != nil || len(m.Data) != 4 {
		t.Fatalf("markers %+v, %v", m, err)
	}
	for kind, want := range map[string]string{"no_mop": "NOWASH_005", "no_go": "PROHIBIT_002", "carpet": "BLACK_CARPET_000"} {
		if id, err := FreeZoneID(m, kind); id != want || err != nil {
			t.Errorf("next %s id %q, %v; want %s", kind, id, err, want)
		}
	}
	if _, err := FreeZoneID(m, "base"); err == nil {
		t.Error("a new dock marker should be refused")
	}
	for id, want := range map[string]string{"NOWASH_004": "no_mop", "COMBINED_BASE": "base", "BLACK_CARPET_1": "carpet", "PROHIBIT_9": "no_go", "ROOM_1": "other"} {
		if got := ZoneKind(id); got != want {
			t.Errorf("kind of %s = %s, want %s", id, got, want)
		}
	}
	if id, err := LoadMapID(dir); id != "abc" || err != nil {
		t.Errorf("map id %q, %v", id, err)
	}
	meta, err := LoadMapFrame(dir)
	if err != nil || meta != (MapFrame{Resolution: 0.05, OriginX: -7.8, OriginY: -4.3, Width: 3, Height: 2}) {
		t.Errorf("meta %+v, %v", meta, err)
	}
	data, err := MapPNG(dir)
	if err != nil || !strings.HasPrefix(string(data), "\x89PNG") {
		t.Errorf("png of %d bytes, %v", len(data), err)
	}
	if err := SaveLabelsCopy(dir); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "labels.json.hbb.bak")); !strings.Contains(string(b), `"graph":[0]`) {
		t.Error("the labels backup is not a copy of the file")
	}
}

func TestBrokenMapImagesAreRefused(t *testing.T) {
	for name, pgm := range map[string]string{
		"text graymap":  "P2\n3 2\n255\n0 0 0 0 0 0",
		"16 bit":        "P5\n3 2\n65535\n",
		"no size":       "P5\n0 2\n255\n",
		"huge":          "P5\n100000 100000\n255\n",
		"cut short":     "P5\n3 2\n255\n\x00",
		"header ends":   "P5\n3",
		"empty":         "",
		"comment ended": "P5\n# no line end",
	} {
		dir := mapDir(t, map[string]string{"map.json": `{"resolution":0.05,"origin":[0,0]}`, "map.pgm": pgm})
		if _, err := MapPNG(dir); err == nil {
			t.Errorf("%s: read as a map image", name)
		}
	}
	for name, doc := range map[string]string{
		"no whole origin":   `{"resolution":0.05,"origin":[1]}`,
		"no resolution":     `{"origin":[0,0]}`,
		"an image above":    `{"resolution":0.05,"origin":[0,0],"image":"../map.pgm"}`,
		"an image below":    `{"resolution":0.05,"origin":[0,0],"image":"old/map.pgm"}`,
		"an absolute image": `{"resolution":0.05,"origin":[0,0],"image":"/map.pgm"}`,
		"the folder":        `{"resolution":0.05,"origin":[0,0],"image":".."}`,
	} {
		if _, err := LoadMapFrame(mapDir(t, map[string]string{"map.json": doc, "map.pgm": "P5\n1 1\n255\n\x00"})); err == nil {
			t.Errorf("%s: map.json was accepted", name)
		}
	}
}

// The page draws the image in the frame's size, so both must come from the file map.json names.
func TestTheMapImageIsTheOneMapJSONNames(t *testing.T) {
	dir := mapDir(t, map[string]string{
		"map.json":    `{"resolution":0.05,"origin":[0,0],"image":"refined.pgm"}`,
		"map.pgm":     "P5\n1 1\n255\n\x00",
		"refined.pgm": "P5\n3 2\n255\n\x00\x40\x80\xc0\xfe\xff",
	})
	frame, err := LoadMapFrame(dir)
	if err != nil {
		t.Fatal(err)
	}
	data, err := MapPNG(dir)
	if err != nil {
		t.Fatal(err)
	}
	drawn, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || frame.Width != 3 || drawn.Width != frame.Width || drawn.Height != frame.Height {
		t.Errorf("frame %dx%d, image %dx%d (%v)", frame.Width, frame.Height, drawn.Width, drawn.Height, err)
	}
}

// A clean Allow refuses goes nowhere, whichever way it was started, and a watcher doesn't hear of it: what the robot
// does meanwhile goes on.
func TestARefusedCleanGoesNowhere(t *testing.T) {
	a, calls := recording(t)
	refusal := errors.New("not that wet")
	a.Allow = func(m bot.CleanMode) error {
		if m.WaterLevel > 3 {
			return refusal
		}
		return nil
	}
	starts := map[string]func(bot.CleanMode) error{
		"all":   a.CleanWholeMap,
		"rooms": func(m bot.CleanMode) error { return a.CleanRooms([]string{"1"}, m) },
		"areas": func(m bot.CleanMode) error { return a.CleanAreas([][][2]float64{{{0, 0}, {1, 0}, {1, 1}}}, m) },
		"spot":  a.CleanHere,
	}
	for name, start := range starts {
		*calls = nil
		if err := start(bot.CleanMode{Type: "mop", WaterLevel: 5}); !errors.Is(err, refusal) || len(*calls) != 0 {
			t.Errorf("%s: %v, calls %+v", name, err, *calls)
		}
		if err := start(bot.CleanMode{Type: "mop", WaterLevel: 3}); err != nil || len(*calls) != 2 {
			t.Errorf("%s, allowed: %v, calls %+v", name, err, *calls)
		}
	}
}
