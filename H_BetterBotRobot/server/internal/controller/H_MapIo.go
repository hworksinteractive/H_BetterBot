package controller

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// The map files map_server keeps for the active map, all in one directory.
const (
	labelsFile  = "labels.json"
	markersFile = "markers.json"
	mapFile     = "map.json"
	mapInfoFile = "mapinfo.json"
	mapImage    = "map.pgm"
)

// LabelRoom is one room of labels.json. Geometry is its outline as a flat
// x, y list in world metres; Graph lists its neighbors as indexes into Data.
// The fields keep the order of the file, which is sent back as it is.
type LabelRoom struct {
	ColorType      int       `json:"colorType"`
	Geometry       []float64 `json:"geometry"`
	Graph          []int     `json:"graph"`
	GroundMaterial any       `json:"groundMaterial"`
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	Type           string    `json:"type"`
}

// LabelSet is every room of the map. An edit sends the whole set back. Firmware
// v1.1.074 writes no uuid or version, and an edit must not add them.
type LabelSet struct {
	Data    []LabelRoom `json:"data"`
	UUID    string      `json:"uuid,omitempty"`
	Version string      `json:"version,omitempty"`
}

// MapZone is one entry of markers.json: a zone (Type "polygon", a rectangle as
// a flat x, y list) or the dock (Type "pose", x, y, angle). What kind of zone
// it is shows only in the start of its ID.
type MapZone struct {
	Geometry    []float64       `json:"geometry"`
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Type        string          `json:"type"`
	RotateAngle json.RawMessage `json:"rotateAngle,omitempty"`
}

// ZoneSet is every zone of the map.
type ZoneSet struct {
	Data []MapZone `json:"data"`
}

// MapFrame places the map image in the world (from map.json) and gives its size.
type MapFrame struct {
	Resolution float64 `json:"resolution"`
	OriginX    float64 `json:"origin_x"`
	OriginY    float64 `json:"origin_y"`
	Width      int     `json:"width"`
	Height     int     `json:"height"`
}

// zoneKinds are the zones a user can draw, with the ID prefix the robot uses.
var zoneKinds = []struct{ kind, prefix string }{
	{"carpet", "BLACK_CARPET"},
	{"no_mop", "NOWASH"},
	{"no_go", "PROHIBIT"},
}

const basePrefix = "COMBINED_BASE"

// ZoneKind tells a zone's kind from its ID: carpet, no_mop, no_go, base
// (the dock) or other.
func ZoneKind(id string) string {
	for _, z := range zoneKinds {
		if strings.HasPrefix(id, z.prefix) {
			return z.kind
		}
	}
	if strings.HasPrefix(id, basePrefix) {
		return "base"
	}
	return "other"
}

// zonePrefix is the ID prefix of a zone kind a user can draw.
func zonePrefix(kind string) (string, bool) {
	for _, z := range zoneKinds {
		if z.kind == kind {
			return z.prefix, true
		}
	}
	return "", false
}

// FreeZoneID is the ID for a new zone of the kind, one above the highest number
// in use, as PROHIBIT_003. A gap left by a deleted zone stays.
func FreeZoneID(zones ZoneSet, kind string) (string, error) {
	prefix, ok := zonePrefix(kind)
	if !ok {
		return "", fmt.Errorf("unknown zone kind %q", kind)
	}
	next := 0
	for _, z := range zones.Data {
		if num, ok := strings.CutPrefix(z.ID, prefix+"_"); ok {
			if n, err := strconv.Atoi(num); err == nil {
				next = max(next, n+1)
			}
		}
	}
	return fmt.Sprintf("%s_%03d", prefix, next), nil
}

func readJSON[T any](mapDir, name string) (T, error) {
	var v T
	data, err := os.ReadFile(filepath.Join(mapDir, name))
	if err == nil {
		err = json.Unmarshal(data, &v)
	}
	return v, err
}

// LoadLabels reads the rooms. A room without neighbors gets an empty Graph,
// never nil, so it goes back to the robot as [] and not null.
func LoadLabels(mapDir string) (LabelSet, error) {
	set, err := readJSON[LabelSet](mapDir, labelsFile)
	for i, r := range set.Data {
		if r.Graph == nil {
			set.Data[i].Graph = []int{}
		}
	}
	return set, err
}

// LoadZones reads the zones.
func LoadZones(mapDir string) (ZoneSet, error) {
	return readJSON[ZoneSet](mapDir, markersFile)
}

// LoadMapID reads the active map's id from mapinfo.json.
func LoadMapID(mapDir string) (string, error) {
	info, err := readJSON[struct {
		UUID string `json:"uuid"`
	}](mapDir, mapInfoFile)
	return info.UUID, err
}

// SaveLabelsCopy and SaveZonesCopy copy the file next to itself before an edit,
// replacing the copy of the edit before. There is no way back in the app: to
// undo by hand, copy the .bak over the file on the robot.
func SaveLabelsCopy(mapDir string) error { return backup(mapDir, labelsFile) }
func SaveZonesCopy(mapDir string) error  { return backup(mapDir, markersFile) }

func backup(mapDir, name string) error {
	data, err := os.ReadFile(filepath.Join(mapDir, name))
	if err == nil {
		err = os.WriteFile(filepath.Join(mapDir, name+".hbb.bak"), data, 0o644)
	}
	return err
}

// SendLabels sends every room. The robot refuses the set unless it names
// the active map: the labels' own uuid when the file has one, else mapID
// (from mapinfo.json).
func (a *API) SendLabels(l LabelSet, mapID string) error {
	id := l.UUID
	if id == "" {
		id = mapID
	}
	if id == "" {
		return errors.New("map id unknown: neither labels.json nor mapinfo.json has a uuid")
	}
	return a.sendFile(FuncUpdateLabels, l, id)
}

// SendZones sends every zone, with the active map's id.
func (a *API) SendZones(zones ZoneSet, mapID string) error {
	if mapID != "" {
		return a.sendFile(FuncUpdateMarker, zones, mapID)
	}
	return errors.New("map id unknown: the zones can't be sent")
}

// sendFile sends a whole map file: its JSON as text in "0", the map id in "1".
func (a *API) sendFile(funcID int, file any, mapID string) error {
	body, err := json.Marshal(file)
	if err != nil {
		return err
	}
	return a.call(funcID, "", map[string]any{"0": string(body), "1": mapID})
}

// mapDoc is the part of map.json we read.
type mapDoc struct {
	Resolution float64   `json:"resolution"`
	Origin     []float64 `json:"origin"`
	Image      string    `json:"image"`
}

// loadMapDoc reads map.json and gives the path of the image it names, map.pgm when it names none. Only a file
// beside map.json is taken.
func loadMapDoc(mapDir string) (doc mapDoc, imagePath string, err error) {
	if doc, err = readJSON[mapDoc](mapDir, mapFile); err != nil {
		return doc, "", err
	}
	name := cmp.Or(doc.Image, mapImage)
	if name != filepath.Base(name) || !filepath.IsLocal(name) {
		return doc, "", fmt.Errorf("map.json names %q as its image, not a file beside it", name)
	}
	return doc, filepath.Join(mapDir, name), nil
}

// LoadMapFrame reads where the map sits (map.json) and its size (the image's header).
func LoadMapFrame(mapDir string) (MapFrame, error) {
	doc, imagePath, err := loadMapDoc(mapDir)
	if err != nil {
		return MapFrame{}, err
	}
	if len(doc.Origin) < 2 {
		return MapFrame{}, errors.New("map.json has no x, y origin")
	}
	if doc.Resolution <= 0 {
		return MapFrame{}, errors.New("map.json has no resolution")
	}
	w, h, _, err := readPGM(imagePath, false)
	if err != nil {
		return MapFrame{}, err
	}
	return MapFrame{Resolution: doc.Resolution, OriginX: doc.Origin[0], OriginY: doc.Origin[1], Width: w, Height: h}, nil
}

// MapPNG is the map image as a PNG for the web page.
func MapPNG(mapDir string) ([]byte, error) {
	_, imagePath, err := loadMapDoc(mapDir)
	if err != nil {
		return nil, err
	}
	w, h, pix, err := readPGM(imagePath, true)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := png.Encode(&out, &image.Gray{Pix: pix, Stride: w, Rect: image.Rect(0, 0, w, h)}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// maxMapSide bounds the image a header may announce (the S20's maps are a few
// hundred cells across), so a broken file can't ask for gigabytes.
const maxMapSide = 8192

// readPGM reads a binary graymap (P5, 8 bits): a text header of magic, width,
// height and maximum, then one byte per cell. Header comments (#) are skipped.
func readPGM(path string, withPixels bool) (w, h int, pix []byte, err error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, nil, err
	}
	defer f.Close()
	r := bufio.NewReader(f)
	var head [4]string
	for i := range head {
		if head[i], err = pgmToken(r); err != nil {
			return 0, 0, nil, err
		}
	}
	w, _ = strconv.Atoi(head[1])
	h, _ = strconv.Atoi(head[2])
	most, _ := strconv.Atoi(head[3])
	switch {
	case head[0] != "P5":
		return 0, 0, nil, fmt.Errorf("unsupported pgm magic %q", head[0])
	case w <= 0 || h <= 0 || w > maxMapSide || h > maxMapSide || most != 255:
		return 0, 0, nil, fmt.Errorf("bad pgm header %dx%d max %d", w, h, most)
	}
	if withPixels {
		pix = make([]byte, w*h)
		_, err = io.ReadFull(r, pix)
	}
	return w, h, pix, err
}

// pgmToken reads one header word and the single blank after it.
func pgmToken(r *bufio.Reader) (string, error) {
	var word []byte
	for {
		c, err := r.ReadByte()
		switch {
		case err != nil:
			return "", err
		case c == '#':
			if _, err := r.ReadString('\n'); err != nil {
				return "", err
			}
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			if len(word) > 0 {
				return string(word), nil
			}
		default:
			word = append(word, c)
		}
	}
}
