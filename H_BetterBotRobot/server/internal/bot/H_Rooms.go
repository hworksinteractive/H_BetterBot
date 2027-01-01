package bot

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// Room is one room of the current map.
type Room struct {
	ID   string `json:"id"` // ROOM_ followed by a number
	Name string `json:"name"`
}

// Rooms lists the current map's rooms with the names given in the app. When
// the labels file is missing, broken or has no rooms, the room ids come from
// the map database instead, each named after its id.
func (r *Robot) Rooms() ([]Room, error) {
	if rooms := roomsFromLabels(labelsPath); len(rooms) > 0 {
		return rooms, nil
	}
	out, err := r.term.Ask(nodePrintMap)
	if err != nil {
		return nil, err
	}
	var dump struct {
		RoomIDs []string `json:"rooms_set"`
	}
	if !FirstJSON(out, &dump) {
		return nil, fmt.Errorf("the robot's map answer makes no sense: %q", out)
	}
	rooms := make([]Room, 0, len(dump.RoomIDs))
	for _, id := range dump.RoomIDs {
		rooms = append(rooms, Room{ID: id, Name: id}) // the database has no names
	}
	return rooms, nil
}

// roomsFromLabels reads the rooms out of the labels file (it also lists other
// labels, such as zones); nil when there is nothing usable.
func roomsFromLabels(path string) []Room {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var f struct {
		Labels []Room `json:"data"`
	}
	if json.Unmarshal(raw, &f) != nil {
		return nil
	}
	var rooms []Room
	for _, l := range f.Labels {
		if !strings.HasPrefix(l.ID, "ROOM_") {
			continue
		}
		if l.Name == "" {
			l.Name = l.ID
		}
		rooms = append(rooms, l)
	}
	return rooms
}
