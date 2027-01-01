package robotsettings

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
)

// OnTheRobot is the file the robot's controller keeps its settings in. It also holds the Wi-Fi password and
// SwitchBot's keys: only the values List names ever leave it.
const OnTheRobot = "/data/control_center/db/setting.json"

var (
	// ErrLocked: with the SwitchBot cloud on, the robot takes its settings from there only.
	ErrLocked = errors.New("The robot's settings are locked while the SwitchBot cloud is on. Change them in the SwitchBot app.")
	// ErrUnknown: there is no setting with that key.
	ErrUnknown = errors.New("The robot has no such setting.")
)

// Robot is the settings of the robot this program runs on.
type Robot struct {
	File     string      // OnTheRobot
	Local    Props       // the local cloud; nil when it isn't running
	CloudOff func() bool // whether the robot listens to the local cloud instead of SwitchBot's
}

// Current is a setting with its value now.
type Current struct {
	Setting Setting
	Value   int
}

// Locked says whether the settings can only be changed in the SwitchBot app.
func (r *Robot) Locked() bool { return r.Local == nil || !r.CloudOff() }

// Read is every setting this robot has: as its own file says, and with the cloud off as last changed here, which the
// robot may not have written down yet.
func (r *Robot) Read() ([]Current, error) {
	data, err := os.ReadFile(r.File)
	if err != nil {
		return nil, err
	}
	var file map[string]any
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, err
	}
	locked := r.Locked()
	now := []Current{}
	for _, s := range List() {
		stored, ok := asNumber(file[s.File])
		if !ok {
			continue
		}
		if s.Kind == KindToggle {
			stored = shown(stored != 0, s.flipped)
		}
		s.Default = stored
		if !locked {
			stored = s.Value(r.Local)
		}
		now = append(now, Current{s, stored})
	}
	return now, nil
}

// Set changes a setting and returns it as it is then.
func (r *Robot) Set(key string, v int) (Current, error) {
	all := List()
	i := slices.IndexFunc(all, func(s Setting) bool { return s.Key == key })
	if i < 0 {
		return Current{}, ErrUnknown
	}
	if r.Locked() {
		return Current{}, ErrLocked
	}
	s := all[i]
	if err := s.Store(r.Local, v); err != nil {
		return Current{}, err
	}
	return Current{s, s.Value(r.Local)}, nil
}

func asNumber(v any) (int, bool) {
	switch v := v.(type) {
	case float64:
		return int(v), true
	case bool:
		return shown(v, false), true
	}
	return 0, false
}

// shown is a stored switch as 0 or 1.
func shown(stored, flipped bool) int {
	if stored == flipped {
		return 0
	}
	return 1
}
