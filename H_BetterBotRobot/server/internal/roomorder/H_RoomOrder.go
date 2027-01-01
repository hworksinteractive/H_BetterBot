// Package roomorder keeps the room order chosen by the user (the app and the web
// page share it). It is only a list of room ids in its own file: the map's
// labels.json belongs to the firmware and the SwitchBot app and is never touched.
package roomorder

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"sync"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/bot"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/safefile"
)

const (
	maxIDs   = 100
	maxIDLen = 64
)

type Store struct {
	Path string

	mu sync.Mutex
}

type file struct {
	IDs []string `json:"ids"`
}

// IDs is the saved order (nil if none was saved yet).
func (s *Store) IDs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := os.ReadFile(s.Path)
	if err != nil {
		return nil
	}
	var f file
	if json.Unmarshal(data, &f) != nil {
		return nil
	}
	return f.IDs
}

// Apply puts rooms in the saved order. Merges, splits and a new map change the
// ids, so saved ids that no longer exist are skipped and rooms the order has
// never seen keep their own order after the known ones.
func (s *Store) Apply(rooms []bot.Room) []bot.Room {
	return Order(rooms, s.IDs())
}

// Order is Apply without the file.
func Order(rooms []bot.Room, ids []string) []bot.Room {
	if len(ids) == 0 || len(rooms) < 2 {
		return rooms
	}
	out := make([]bot.Room, 0, len(rooms))
	used := make([]bool, len(rooms))
	for _, id := range ids {
		for i, r := range rooms {
			if !used[i] && r.ID == id {
				out = append(out, r)
				used[i] = true
				break
			}
		}
	}
	for i, r := range rooms {
		if !used[i] {
			out = append(out, r)
		}
	}
	return out
}

// Save stores a new order.
func (s *Store) Save(ids []string) error {
	if len(ids) > maxIDs {
		return fmt.Errorf("at most %d rooms", maxIDs)
	}
	for i, id := range ids {
		if id == "" || len(id) > maxIDLen {
			return errors.New("a room id is empty or too long")
		}
		if slices.Contains(ids[:i], id) {
			return fmt.Errorf("room %q is in the list twice", id)
		}
	}
	data, err := json.Marshal(file{IDs: ids})
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return safefile.Write(s.Path, data, 0o644)
}
