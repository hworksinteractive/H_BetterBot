package roomorder

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/bot"
)

func ids(rooms []bot.Room) []string {
	out := make([]string, len(rooms))
	for i, r := range rooms {
		out[i] = r.ID
	}
	return out
}

func rooms(idList ...string) []bot.Room {
	out := make([]bot.Room, len(idList))
	for i, id := range idList {
		out[i] = bot.Room{ID: id, Name: "name " + id}
	}
	return out
}

func TestOrderMergesWithTheMap(t *testing.T) {
	for _, c := range []struct {
		name       string
		rooms      []bot.Room
		saved, out []string
	}{
		{"nothing saved", rooms("A", "B", "C"), nil, []string{"A", "B", "C"}},
		{"custom order", rooms("A", "B", "C"), []string{"C", "A", "B"}, []string{"C", "A", "B"}},
		{"a room merged away", rooms("A", "C"), []string{"C", "B", "A"}, []string{"C", "A"}},
		{"a new room (split / remapped) goes after", rooms("A", "B", "C", "D"), []string{"B", "A"}, []string{"B", "A", "C", "D"}},
		{"a whole new map", rooms("X", "Y"), []string{"A", "B"}, []string{"X", "Y"}},
	} {
		if got := ids(Order(c.rooms, c.saved)); !reflect.DeepEqual(got, c.out) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.out)
		}
	}
}

func TestSaveAndApplyAcrossARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "room_order.json")
	s := &Store{Path: path}
	if got := ids(s.Apply(rooms("A", "B"))); !reflect.DeepEqual(got, []string{"A", "B"}) {
		t.Fatalf("no file: %v", got)
	}
	if err := s.Save([]string{"B", "A"}); err != nil {
		t.Fatal(err)
	}
	again := &Store{Path: path} // a new process
	if got := ids(again.Apply(rooms("A", "B"))); !reflect.DeepEqual(got, []string{"B", "A"}) {
		t.Fatalf("after a restart: %v", got)
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Fatal("temp file left behind")
	}
}

func TestSaveRefusesBadLists(t *testing.T) {
	s := &Store{Path: filepath.Join(t.TempDir(), "room_order.json")}
	for name, list := range map[string][]string{
		"twice":    {"A", "A"},
		"empty id": {""},
		"long id":  {strings.Repeat("x", 65)},
		"too many": make([]string, 101),
	} {
		if err := s.Save(list); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
