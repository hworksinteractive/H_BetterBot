package localcloud

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/safefile"
)

// Device settings reach the robot as a propertySet, the message the SwitchBot cloud sends; control_center's own
// files can't be edited instead (property_table_cache.json is its outgoing queue, rewritten from its table). With
// the cloud off nothing remembers them for the robot, so they are stored here and sent again on every new session.

// settingsFile holds a map of property id to value.
const settingsFile = "properties.json"

var errNoSession = errors.New("the robot isn't connected to the local cloud: its settings can be changed here only while the SwitchBot cloud is off")

// Int reads a stored setting; one never set reads as def. A toggle reads as 0 or 1.
func (s *StandIn) Int(id, def int) int {
	switch v := s.settings.get(id).(type) {
	case float64:
		return int(v)
	case bool:
		if v {
			return 1
		}
		return 0
	}
	return def
}

// Bool reads a stored setting; one never set reads as def. A number reads as true when it isn't 0.
func (s *StandIn) Bool(id int, def bool) bool {
	switch v := s.settings.get(id).(type) {
	case bool:
		return v
	case float64:
		return v != 0
	}
	return def
}

// Put sends a setting to the robot and stores it once it was sent.
func (s *StandIn) Put(id int, v any) error {
	v, err := jsonShape(v)
	if err != nil {
		return err
	}
	s.putMu.Lock()
	defer s.putMu.Unlock()
	if err := s.publish(map[string]any{strconv.Itoa(id): v}); err != nil {
		return err
	}
	return s.settings.put(id, v)
}

// ForgetSettings drops every stored setting: the robot then keeps the ones it has.
func (s *StandIn) ForgetSettings() error {
	s.putMu.Lock()
	defer s.putMu.Unlock()
	return s.settings.clear()
}

// propertySet is the message as the SwitchBot cloud sends it (the fields in this order).
type propertySet struct {
	Code     int    `json:"code"`
	DeviceID string `json:"deviceID"`
	Payload  struct {
		Property  map[string]any `json:"property"`
		Seq       int            `json:"seq"`
		Timestamp int64          `json:"timestamp"`
	} `json:"payload"`
	Sign    string `json:"sign"`
	Version string `json:"version"`
}

// publish sends values to the robot's session on its propertySet topic (v1_1/<model>/<device id>/propertySet).
func (s *StandIn) publish(values map[string]any) error {
	s.mu.Lock()
	c, topic := s.session, s.topic
	if c == nil {
		s.mu.Unlock()
		return errNoSession
	}
	s.seq++
	m := propertySet{Code: 1, Version: "1.0"}
	m.Payload.Seq = s.seq
	s.mu.Unlock()

	if parts := strings.Split(topic, "/"); len(parts) >= 4 {
		m.DeviceID = parts[len(parts)-2]
	}
	m.Payload.Property = values
	m.Payload.Timestamp = time.Now().UnixMilli()
	body, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if err := s.send(c, publishFrame(topic, body)); err != nil {
		return fmt.Errorf("send the setting to the robot: %w", err)
	}
	return nil
}

// jsonShape gives v as it comes back from the stored file (numbers as float64), so a setting reads the same before
// and after a restart.
func jsonShape(v any) (any, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out any
	return out, json.Unmarshal(b, &out)
}

// store is the settings file.
type store struct {
	path string

	mu     sync.Mutex
	values map[string]any
}

// openStore reads the stored settings. A file that can't be read is moved aside and the stand-in starts with none:
// without the stand-in a robot with the cloud off can't clean at all.
func openStore(dir string, log *slog.Logger) *store {
	st := &store{path: filepath.Join(dir, settingsFile), values: map[string]any{}}
	data, err := os.ReadFile(st.path)
	if err == nil && len(data) > 0 {
		err = json.Unmarshal(data, &st.values)
	}
	if err != nil && !os.IsNotExist(err) {
		log.Error("local cloud: stored settings unreadable, moved aside", "file", st.path, "err", err)
		os.Rename(st.path, st.path+".broken")
		st.values = map[string]any{}
	}
	if st.values == nil {
		st.values = map[string]any{}
	}
	return st
}

func (st *store) get(id int) any {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.values[strconv.Itoa(id)]
}

func (st *store) all() map[string]any {
	st.mu.Lock()
	defer st.mu.Unlock()
	out := make(map[string]any, len(st.values))
	for k, v := range st.values {
		out[k] = v
	}
	return out
}

func (st *store) clear() error {
	st.mu.Lock()
	defer st.mu.Unlock()
	if err := os.Remove(st.path); err != nil && !os.IsNotExist(err) {
		return err
	}
	st.values = map[string]any{}
	return nil
}

func (st *store) put(id int, v any) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.values[strconv.Itoa(id)] = v
	data, err := json.MarshalIndent(st.values, "", "  ")
	if err != nil {
		return err
	}
	return safefile.Write(st.path, data, 0o600)
}
