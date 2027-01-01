package httpapi

import (
	"cmp"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/go-fuego/fuego"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/controller"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/roomgrid"
)

// Map is the whole map: the picture (a PNG data URL), where it sits in the world, the rooms and the zones.
// Polygons are flat [x, y, ...] lists in world metres; Resolution and the origin place them over the picture.
type Map struct {
	UUID       string    `json:"uuid"`
	Resolution float64   `json:"resolution"`
	OriginX    float64   `json:"originX"`
	OriginY    float64   `json:"originY"`
	Width      int       `json:"width"`
	Height     int       `json:"height"`
	Picture    string    `json:"imagePng"`
	Rooms      []MapRoom `json:"rooms"`
	Zones      []Zone    `json:"zones"`
}

type MapRoom struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	ColorType int       `json:"colorType"`
	Graph     []int     `json:"graph"`
	Geometry  []float64 `json:"geometry"`
	// Floor is one of FloorMaterials, "" when the robot has none for the room.
	Floor string `json:"floor"`
}

// Zone is a carpet, no_mop or no_go zone, or the dock (base, read only: its geometry is an [x, y, angle] pose).
type Zone struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Kind     string    `json:"kind"`
	Geometry []float64 `json:"geometry"`
}

// Trail is the path of the clean under way, or of the last one, in the map's world metres.
type Trail struct {
	Points  []float64 `json:"points"`
	Actions []int     `json:"actions"` // one per point: 1 edge lap, 2 lines, others driving
	Running bool      `json:"running"` // false = the last finished run
	RunID   string    `json:"runId,omitempty"`
	Started int64     `json:"started,omitempty"` // unix ms
	Seconds int       `json:"seconds,omitempty"`
}

type ZoneNew struct {
	Kind     string    `json:"kind"`
	Name     string    `json:"name"`
	Geometry []float64 `json:"geometry"`
}

// ZoneChange moves, resizes or renames a zone: an empty field keeps what the zone has.
type ZoneChange struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Geometry []float64 `json:"geometry"`
}

type ZoneId struct {
	ID string `json:"id"`
}

type RoomName struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type RoomFloor struct {
	ID    string `json:"id"`
	Floor string `json:"floor"`
}

type RoomsMerge struct {
	IDs  []string `json:"ids"`
	Name string   `json:"name"`
}

// RoomSplit cuts a room along the line through two points (x1, y1, x2, y2 in world metres); NewName names
// the new half.
type RoomSplit struct {
	ID      string     `json:"id"`
	Line    [4]float64 `json:"line"`
	NewName string     `json:"newName"`
}

// FloorMaterials are the floors the robot's planner knows: planks along the map's x or y (it lays its lines along
// them), tile, tatami. The SwitchBot app calls them Wooden floor 1 / 2, Tile, Tatami.
var FloorMaterials = []string{"wood_floor_h", "wood_floor_v", "ceramic", "tatami"}

// errNoMap is a robot that never cleaned: it has no map files yet, and the apps say so.
var errNoMap = fuego.NotFoundError{Title: "No map yet", Detail: "No map yet. The robot makes it on its first clean."}

func (rt routes) mapEditor(api *fuego.Server) {
	fuego.Get(api, "/map", noBody(rt.mapNow), fuego.OptionOperationID("getMap"))
	// the run under way, or the last finished one once the robot has deleted its own track
	fuego.Get(api, "/map/trail", noBody(func() (Trail, error) {
		out := Trail{Points: []float64{}, Actions: []int{}}
		if rt.d.Runs != nil {
			if run, running := rt.d.Runs.Live(); run != nil {
				out = Trail{Points: run.Points, Actions: run.Actions, Running: running, RunID: run.ID, Started: run.Started, Seconds: run.Seconds}
			}
		}
		return out, nil
	}), fuego.OptionOperationID("getTrail"))
	fuego.Get(api, "/history", noBody(func() ([]HistoryRun, error) {
		out := []HistoryRun{}
		if rt.d.Runs != nil {
			for _, r := range rt.d.Runs.List() {
				out = append(out, runOut(r))
			}
		}
		return out, nil
	}), fuego.OptionOperationID("listHistory"))
	fuego.Get(api, "/history/{id}", func(c fuego.ContextNoBody) (HistoryRun, error) {
		if rt.d.Runs != nil {
			if run, ok := rt.d.Runs.Get(c.PathParam("id")); ok {
				return runOut(*run), nil
			}
		}
		return HistoryRun{}, fuego.NotFoundError{Title: "no such run"}
	}, fuego.OptionOperationID("getHistoryRun"))

	// the planner lays its lines along the planks, in an area clean too
	fuego.Put(api, "/map/rooms/floor", withBody(func(in RoomFloor) (OK, error) {
		if !slices.Contains(FloorMaterials, in.Floor) {
			return OK{}, badInput("unknown floor %q", in.Floor)
		}
		return rt.editRoom(in.ID, func(r *controller.LabelRoom) { r.GroundMaterial = in.Floor })
	}), fuego.OptionOperationID("setRoomFloor"))
	fuego.Put(api, "/map/rooms/name", withBody(func(in RoomName) (OK, error) {
		return rt.editRoom(in.ID, func(r *controller.LabelRoom) { r.Name = in.Name })
	}), fuego.OptionOperationID("renameRoom"))
	fuego.Post(api, "/map/rooms/merge", withBody(rt.mergeRooms), fuego.OptionOperationID("mergeRooms"))
	fuego.Post(api, "/map/rooms/split", withBody(rt.splitRoom), fuego.OptionOperationID("splitRoom"))

	fuego.Post(api, "/map/zones", withBody(rt.addZone), fuego.OptionOperationID("addZone"))
	fuego.Post(api, "/map/zones/change", withBody(func(in ZoneChange) (OK, error) {
		if len(in.Geometry) > 0 {
			if err := checkZone(in.Geometry); err != nil {
				return OK{}, err
			}
		}
		return rt.editZones(in.ID, func(m controller.MapZone) (controller.MapZone, bool) {
			if len(in.Geometry) > 0 {
				m.Geometry = in.Geometry
			}
			if in.Name != "" {
				m.Name = in.Name
			}
			return m, true
		})
	}), fuego.OptionOperationID("changeZone"))
	fuego.Post(api, "/map/zones/remove", withBody(func(in ZoneId) (OK, error) {
		return rt.editZones(in.ID, func(m controller.MapZone) (controller.MapZone, bool) { return m, false })
	}), fuego.OptionOperationID("removeZone"))
}

// badInput is a failure the caller caused (an unknown room, a line that misses the room): a 400 with the reason.
func badInput(format string, args ...any) error {
	return fuego.BadRequestError{Detail: fmt.Sprintf(format, args...)}
}

func (rt routes) mapNow() (Map, error) {
	missing := func(err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return errNoMap
		}
		return err
	}
	labels, err := controller.LoadLabels(rt.d.MapFolder)
	if err != nil {
		return Map{}, missing(err)
	}
	meta, err := controller.LoadMapFrame(rt.d.MapFolder)
	if err != nil {
		return Map{}, missing(err)
	}
	png, err := controller.MapPNG(rt.d.MapFolder)
	if err != nil {
		return Map{}, missing(err)
	}
	out := Map{
		UUID:       labels.UUID,
		Resolution: meta.Resolution,
		OriginX:    meta.OriginX,
		OriginY:    meta.OriginY,
		Width:      meta.Width,
		Height:     meta.Height,
		Picture:    "data:image/png;base64," + base64.StdEncoding.EncodeToString(png),
		Rooms:      make([]MapRoom, 0, len(labels.Data)),
	}
	for _, r := range labels.Data {
		floor, _ := r.GroundMaterial.(string)
		out.Rooms = append(out.Rooms, MapRoom{ID: r.ID, Name: r.Name, ColorType: r.ColorType, Graph: r.Graph, Geometry: r.Geometry, Floor: floor})
	}
	// the dock is a marker too, so a robot's map has this file; without it the map shows no zones
	if markers, err := controller.LoadZones(rt.d.MapFolder); err == nil {
		for _, z := range markers.Data {
			out.Zones = append(out.Zones, Zone{ID: z.ID, Name: z.Name, Kind: controller.ZoneKind(z.ID), Geometry: z.Geometry})
		}
	}
	return out, nil
}

// editRoom changes the room with the id and sends the rooms. Nothing changes shape, so the robot's own room graph
// stays: it can differ from ours where rooms only touch at a corner.
func (rt routes) editRoom(id string, change func(*controller.LabelRoom)) (OK, error) {
	labels, err := controller.LoadLabels(rt.d.MapFolder)
	if err != nil {
		return OK{}, err
	}
	found := false
	for i := range labels.Data {
		if labels.Data[i].ID == id {
			change(&labels.Data[i])
			found = true
		}
	}
	if !found {
		return OK{}, badInput("room %q not found", id)
	}
	return rt.sendRooms(labels, nil)
}

// mergeRooms joins the rooms into the first of them in the map's order, which keeps its id, color and floor.
func (rt routes) mergeRooms(in RoomsMerge) (OK, error) {
	if len(in.IDs) < 2 {
		return OK{}, badInput("pick two rooms or more to merge")
	}
	labels, grid, err := rt.roomsAndGrid()
	if err != nil {
		return OK{}, err
	}
	var joined, others []controller.LabelRoom
	for _, r := range labels.Data {
		if slices.Contains(in.IDs, r.ID) {
			joined = append(joined, r)
		} else {
			others = append(others, r)
		}
	}
	if len(joined) != len(in.IDs) {
		return OK{}, badInput("some rooms not found")
	}
	masks := make([]*roomgrid.Mask, len(joined))
	for i, r := range joined {
		masks[i] = roomgrid.CellsIn(r.Geometry, grid)
	}
	shape := roomgrid.Outline(roomgrid.Union(masks...), grid)
	if len(shape) < 6 {
		return OK{}, badInput("the merged room came out empty")
	}
	first := joined[0]
	labels.Data = append(others, reshaped(first, shape, first.ID, cmp.Or(in.Name, first.Name), first.ColorType))
	return rt.sendRooms(labels, &grid)
}

// splitRoom cuts a room in two along a line. The first half keeps the room; the second is a new room with the
// next free id, another color and the same floor (both halves lie on the same planks).
func (rt routes) splitRoom(in RoomSplit) (OK, error) {
	labels, grid, err := rt.roomsAndGrid()
	if err != nil {
		return OK{}, err
	}
	var room *controller.LabelRoom
	var others []controller.LabelRoom
	for i := range labels.Data {
		if labels.Data[i].ID == in.ID {
			room = &labels.Data[i]
		} else {
			others = append(others, labels.Data[i])
		}
	}
	if room == nil {
		return OK{}, badInput("room %q not found", in.ID)
	}
	a, b := roomgrid.SplitAlong(roomgrid.CellsIn(room.Geometry, grid), in.Line[0], in.Line[1], in.Line[2], in.Line[3], grid)
	shapeA, shapeB := roomgrid.Outline(a, grid), roomgrid.Outline(b, grid)
	if len(shapeA) < 6 || len(shapeB) < 6 {
		return OK{}, badInput("the line doesn't cut the room in two")
	}
	labels.Data = append(others,
		reshaped(*room, shapeA, room.ID, room.Name, room.ColorType),
		reshaped(*room, shapeB, freeRoomID(labels.Data), cmp.Or(in.NewName, room.Name+" 2"), (room.ColorType+1)%5)) // the robot's 5 room colors
	return rt.sendRooms(labels, &grid)
}

// reshaped is a room with a new outline; its graph is worked out again before the rooms are sent.
func reshaped(from controller.LabelRoom, shape []float64, id, name string, color int) controller.LabelRoom {
	return controller.LabelRoom{ColorType: color, Geometry: shape, Graph: []int{}, GroundMaterial: from.GroundMaterial, ID: id, Name: name, Type: "polygon"}
}

// freeRoomID is ROOM_ and the number after the highest in use.
func freeRoomID(rooms []controller.LabelRoom) string {
	highest := 0
	for _, r := range rooms {
		if num, ok := strings.CutPrefix(r.ID, "ROOM_"); ok {
			if n, err := strconv.Atoi(num); err == nil {
				highest = max(highest, n)
			}
		}
	}
	return fmt.Sprintf("ROOM_%03d", highest+1)
}

func (rt routes) roomsAndGrid() (controller.LabelSet, roomgrid.Transform, error) {
	labels, err := controller.LoadLabels(rt.d.MapFolder)
	if err != nil {
		return labels, roomgrid.Transform{}, err
	}
	meta, err := controller.LoadMapFrame(rt.d.MapFolder)
	if err != nil {
		return labels, roomgrid.Transform{}, err
	}
	return labels, roomgrid.Transform{Resolution: meta.Resolution, OriginX: meta.OriginX, OriginY: meta.OriginY, Width: meta.Width, Height: meta.Height}, nil
}

// sendRooms backs the rooms file up and sends the new rooms to the robot. With the grid (new shapes) it works out
// again which rooms touch. Home Assistant gets the new names at once.
func (rt routes) sendRooms(labels controller.LabelSet, grid *roomgrid.Transform) (OK, error) {
	if grid != nil {
		masks := make([]*roomgrid.Mask, len(labels.Data))
		for i, r := range labels.Data {
			masks[i] = roomgrid.CellsIn(r.Geometry, *grid)
		}
		for i, touching := range roomgrid.Neighbors(masks) {
			labels.Data[i].Graph = []int{}
			if touching != nil {
				labels.Data[i].Graph = touching
			}
		}
	}
	// newer firmware keeps the map id only in mapinfo.json
	mapID := labels.UUID
	if mapID == "" {
		id, err := controller.LoadMapID(rt.d.MapFolder)
		if err != nil {
			return OK{}, fmt.Errorf("map id: %w", err)
		}
		mapID = id
	}
	if err := controller.SaveLabelsCopy(rt.d.MapFolder); err != nil {
		return OK{}, fmt.Errorf("keeping a copy of the rooms file: %w", err)
	}
	if err := rt.d.Commands.SendLabels(labels, mapID); err != nil {
		return OK{}, err
	}
	if rt.d.MQTT != nil {
		rt.d.MQTT.RoomsEdited()
	}
	return done(nil)
}

// zoneNames are the names a new zone gets when it is sent without one.
var zoneNames = map[string]string{"carpet": "Carpet", "no_mop": "No-Mop Zone", "no_go": "No-Go Zone"}

// checkZone keeps a broken outline out of the robot's zone file. A small zone may stay: only a clean needs room for
// the robot.
func checkZone(outline []float64) error {
	if len(outline) < 6 {
		return badInput("zone needs at least 3 points")
	}
	points, err := polygon(outline)
	if err != nil {
		return badInput("zone: %s", err)
	}
	if size := math.Abs(shoelace(points)); size == 0 || size > maxAreaM2 {
		return badInput("zone: %.0f m² is no size for a zone", size)
	}
	return nil
}

func (rt routes) addZone(in ZoneNew) (OK, error) {
	if err := checkZone(in.Geometry); err != nil {
		return OK{}, err
	}
	markers, err := controller.LoadZones(rt.d.MapFolder)
	if err != nil {
		return OK{}, err
	}
	id, err := controller.FreeZoneID(markers, in.Kind)
	if err != nil {
		return OK{}, badInput("%s", err)
	}
	name := cmp.Or(in.Name, zoneNames[in.Kind], "Zone")
	markers.Data = append(markers.Data, controller.MapZone{Geometry: in.Geometry, ID: id, Name: name, Type: "polygon", RotateAngle: []byte("null")})
	return rt.sendZones(markers)
}

// editZones gives every zone with the id to change, which returns it changed, or false to delete it. The dock and
// markers we don't know stay as the robot made them.
func (rt routes) editZones(id string, change func(controller.MapZone) (controller.MapZone, bool)) (OK, error) {
	markers, err := controller.LoadZones(rt.d.MapFolder)
	if err != nil {
		return OK{}, err
	}
	kept := markers.Data[:0]
	found := false
	for _, m := range markers.Data {
		if m.ID == id {
			if _, ours := zoneNames[controller.ZoneKind(id)]; !ours {
				return OK{}, badInput("%q isn't a zone, so it can't be changed", id)
			}
			found = true
			var keep bool
			if m, keep = change(m); !keep {
				continue
			}
		}
		kept = append(kept, m)
	}
	if !found {
		return OK{}, badInput("zone %q not found", id)
	}
	markers.Data = kept
	return rt.sendZones(markers)
}

func (rt routes) sendZones(markers controller.ZoneSet) (OK, error) {
	mapID, err := controller.LoadMapID(rt.d.MapFolder)
	if err != nil {
		return OK{}, err
	}
	if err := controller.SaveZonesCopy(rt.d.MapFolder); err != nil {
		return OK{}, fmt.Errorf("keeping a copy of the zones file: %w", err)
	}
	return done(rt.d.Commands.SendZones(markers, mapID))
}
