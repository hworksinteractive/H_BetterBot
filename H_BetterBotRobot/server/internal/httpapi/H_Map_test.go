package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/controller"
)

// seedMap writes a small map: a 5 x 5 m picture at 5 cm, its corner at the world's origin, two rooms one
// above the other, Living (ROOM_001) below and Kitchen (ROOM_002) above, the dock and the map's id.
func seedMap(t *testing.T, dir string) {
	t.Helper()
	const side = 100
	putFile(t, filepath.Join(dir, "map.pgm"), append([]byte(fmt.Sprintf("P5\n%d %d\n255\n", side, side)), make([]byte, side*side)...))
	putFile(t, filepath.Join(dir, "map.json"), []byte(`{"image":"map.pgm","resolution":0.05,"origin":[0,0,0]}`))
	room := func(id, name string, y0, y1 float64) controller.LabelRoom {
		return controller.LabelRoom{ID: id, Name: name, Type: "polygon", Graph: []int{}, Geometry: []float64{0.5, y0, 4.5, y0, 4.5, y1, 0.5, y1}}
	}
	labels, err := json.Marshal(controller.LabelSet{
		UUID: "5f0c2a6e-0000-4000-8000-000000000001",
		Data: []controller.LabelRoom{room("ROOM_001", "Living", 0.5, 2.5), room("ROOM_002", "Kitchen", 2.5, 4.5)},
	})
	if err != nil {
		t.Fatal(err)
	}
	putFile(t, filepath.Join(dir, "labels.json"), labels)
	// the dock (a pose, read only) and a small no-go zone
	markers, err := json.Marshal(controller.ZoneSet{Data: []controller.MapZone{
		{ID: "COMBINED_BASE_001", Name: "Base", Type: "point", Geometry: []float64{1, 1, 0}},
		{ID: "PROHIBIT_000", Name: "Bowl", Type: "polygon", Geometry: []float64{2, 2, 2.1, 2, 2.1, 2.1, 2, 2.1}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	putFile(t, filepath.Join(dir, "markers.json"), markers)
	putFile(t, filepath.Join(dir, "mapinfo.json"), []byte(`{"uuid":"5f0c2a6e-0000-4000-8000-000000000001"}`))
}

func putFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func signedIn(t *testing.T, d Parts) string {
	t.Helper()
	token, err := d.newToken()
	if err != nil {
		t.Fatal(err)
	}
	return token
}

// A robot that never cleaned answers 404 with a sentence the apps show; once it has a map, the picture, where it
// sits and the rooms.
func TestTheMap(t *testing.T) {
	srv, d := newRig(t)
	token := signedIn(t, d)
	if rec := ask(srv, "GET", "/api/map", "", token); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "No map yet. The robot makes it on its first clean.") {
		t.Errorf("no map: %d %s", rec.Code, rec.Body.String())
	}
	seedMap(t, d.MapFolder)
	rec := ask(srv, "GET", "/api/map", "", token)
	var m Map
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("with a map: %d %s", rec.Code, rec.Body.String())
	}
	if m.Width != 100 || m.Height != 100 || m.Resolution != 0.05 || !strings.HasPrefix(m.Picture, "data:image/png;base64,") ||
		len(m.Rooms) != 2 || m.Rooms[1].Name != "Kitchen" || len(m.Zones) != 2 || m.Zones[0].Kind != "base" {
		t.Errorf("map %+v", m)
	}
}

// A map edit the caller got wrong is a 400 with the reason, and nothing reaches the robot.
func TestMapEditsThatAreRefused(t *testing.T) {
	srv, d := newRig(t)
	seedMap(t, d.MapFolder)
	token := signedIn(t, d)
	for _, c := range []struct{ name, method, path, body, why string }{
		{"a split line beside the room", "POST", "/api/map/rooms/split", `{"id":"ROOM_001","line":[9,9,9,10]}`, "doesn't cut the room in two"},
		{"a split of no room", "POST", "/api/map/rooms/split", `{"id":"ROOM_404","line":[2,0,2,5]}`, `room \"ROOM_404\" not found`},
		{"a merge of one room", "POST", "/api/map/rooms/merge", `{"ids":["ROOM_001"]}`, "two rooms or more"},
		{"a merge with no such room", "POST", "/api/map/rooms/merge", `{"ids":["ROOM_001","ROOM_404"]}`, "some rooms not found"},
		{"a zone of two points", "POST", "/api/map/zones", `{"kind":"no_go","geometry":[0,0,1,1]}`, "at least 3 points"},
		{"a zone of no known kind", "POST", "/api/map/zones", `{"kind":"lava","geometry":[1,1,2,1,2,2]}`, "unknown zone kind"},
		{"a zone with half a point", "POST", "/api/map/zones", `{"kind":"no_go","geometry":[1,1,2,1,2,2,1]}`, "at least 3 [x,y] points"},
		{"a zone of no size", "POST", "/api/map/zones", `{"kind":"no_go","geometry":[1,1,2,1,2,1,1,1]}`, "no size for a zone"},
		{"a zone larger than a home", "POST", "/api/map/zones", `{"kind":"no_go","geometry":[0,0,50,0,50,50,0,50]}`, "no size for a zone"},
		{"a zone moved to half a point", "POST", "/api/map/zones/change", `{"id":"PROHIBIT_000","geometry":[1,1,2,1,2,2,1]}`, "at least 3 [x,y] points"},
		{"a zone moved to two points", "POST", "/api/map/zones/change", `{"id":"PROHIBIT_000","geometry":[1,1,2,1]}`, "at least 3 points"},
		{"the dock moved", "POST", "/api/map/zones/change", `{"id":"COMBINED_BASE_001","geometry":[1,1,2,1,2,2]}`, "can't be changed"},
		{"the dock removed", "POST", "/api/map/zones/remove", `{"id":"COMBINED_BASE_001"}`, "can't be changed"},
		{"no such zone", "POST", "/api/map/zones/remove", `{"id":"PROHIBIT_404"}`, "not found"},
		{"a rename of no room", "PUT", "/api/map/rooms/name", `{"id":"ROOM_404","name":"Hall"}`, "not found"},
		{"a floor the planner doesn't know", "PUT", "/api/map/rooms/floor", `{"id":"ROOM_001","floor":"marble"}`, "unknown floor"},
		{"a floor for no room", "PUT", "/api/map/rooms/floor", `{"id":"ROOM_404","floor":"tatami"}`, "not found"},
	} {
		rec := ask(srv, c.method, c.path, c.body, token)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), c.why) {
			t.Errorf("%s: %d %s", c.name, rec.Code, rec.Body.String())
		}
	}
	if baks, _ := filepath.Glob(filepath.Join(d.MapFolder, "*.bak")); len(baks) > 0 {
		t.Errorf("a refused edit backed up %v", baks)
	}
}

// An edit that is right gets as far as the robot: the rooms file is backed up first, and a robot still starting
// answers 503 with its sentence.
func TestARightEditReachesTheRobot(t *testing.T) {
	srv, d := newRig(t)
	seedMap(t, d.MapFolder)
	token := signedIn(t, d)
	for _, c := range []struct{ path, body string }{
		{"/api/map/rooms/split", `{"id":"ROOM_001","line":[2.5,0,2.5,5]}`},
		{"/api/map/rooms/merge", `{"ids":["ROOM_002","ROOM_001"],"name":"Ground floor"}`},
	} {
		if rec := postAs(t, srv, c.path, c.body, token); rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "still starting") {
			t.Errorf("%s: %d %s", c.path, rec.Code, rec.Body.String())
		}
	}
	for _, c := range []struct{ path, body string }{
		{"/api/map/zones", `{"kind":"no_go","geometry":[1,1,2,1,2,2]}`},
		{"/api/map/zones/change", `{"id":"PROHIBIT_000","name":"Dog bowl"}`},
		{"/api/map/zones/change", `{"id":"PROHIBIT_000","name":"Dog bowl","geometry":[2,2,2.1,2,2.1,2.1,2,2.1]}`},
		{"/api/map/zones/remove", `{"id":"PROHIBIT_000"}`},
	} {
		if rec := postAs(t, srv, c.path, c.body, token); rec.Code != http.StatusServiceUnavailable {
			t.Errorf("%s %s: %d %s", c.path, c.body, rec.Code, rec.Body.String())
		}
	}
	for _, f := range []string{"labels.json.hbb.bak", "markers.json.hbb.bak"} {
		if _, err := os.Stat(filepath.Join(d.MapFolder, f)); err != nil {
			t.Errorf("not backed up before it was sent: %v", err)
		}
	}
}

// Every failure says why: fuego would answer a plain error with "{}".
func TestAFailureSaysWhy(t *testing.T) {
	srv, d := newRig(t)
	rec := postAs(t, srv, "/api/map/rooms/split", `{"id":"ROOM_001","line":[2,0,2,5]}`, signedIn(t, d))
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "labels.json") {
		t.Errorf("no rooms file: %d %s", rec.Code, rec.Body.String())
	}
}

// A new room takes the number after the highest in use, whatever else is in the list.
func TestANewRoomsID(t *testing.T) {
	rooms := []controller.LabelRoom{{ID: "ROOM_002"}, {ID: "ROOM_017"}, {ID: "KITCHEN"}, {ID: "ROOM_x"}}
	if got := freeRoomID(rooms); got != "ROOM_018" {
		t.Errorf("got %s", got)
	}
	if got := freeRoomID(nil); got != "ROOM_001" {
		t.Errorf("no rooms: %s", got)
	}
}
