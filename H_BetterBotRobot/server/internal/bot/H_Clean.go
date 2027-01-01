package bot

import (
	"fmt"
	"slices"
)

// CleanMode is the clean mode record the robot keeps (the SwitchBot app writes
// the same one, with the same field names).
type CleanMode struct {
	Type       string `json:"type"`        // sweep, mop, sweep_mop or first_sweep_then_mop
	FanLevel   int    `json:"fan_level"`   // suction 1 - 4
	WaterLevel int    `json:"water_level"` // 1 - 5; 4 and 5 need our pump table
	Times      int    `json:"times"`       // passes the robot does itself: 1 or 2
}

// DefaultMode is vacuum and mop, standard suction, medium water, one pass: what shows until the robot's own
// mode has been read. Nothing is sent to the robot from it.
func DefaultMode() CleanMode {
	return CleanMode{Type: "sweep_mop", FanLevel: 2, WaterLevel: 2, Times: 1}
}

// Check refuses a mode the robot can't run, before it is stored as the robot's mode.
func (m CleanMode) Check() error {
	if _, ok := cleanTypes.label(m.Type); !ok {
		return fmt.Errorf("unknown clean type %q", m.Type)
	}
	for _, f := range []struct {
		what      string
		v, lo, hi int
	}{
		{"suction level", m.FanLevel, 1, 4},
		{"water level", m.WaterLevel, 1, 5},
		{"passes", m.Times, 1, RobotPassesMax},
	} {
		if f.v < f.lo || f.v > f.hi {
			return fmt.Errorf("%s %d is outside %d-%d", f.what, f.v, f.lo, f.hi)
		}
	}
	return nil
}

const (
	// RobotPassesMax is the most passes the robot runs in one task.
	RobotPassesMax = 2
	// PassesMax is the most passes offered; the ones above RobotPassesMax are repeated runs (package passes).
	PassesMax = 5
)

// The choices Home Assistant offers, each with the value the robot stores.
var (
	cleanTypes = choices[string]{
		{"Vacuum", "sweep"},
		{"Mop", "mop"},
		{"Vac and mop", "sweep_mop"},
		{"Vac then mop", "first_sweep_then_mop"},
	}
	// earlier names, still taken from a message sent straight over MQTT
	oldCleanTypeNames = map[string]string{"Vacuum and Mop": "sweep_mop", "Vacuum then Mop": "first_sweep_then_mop"}

	waterLevels = choices[int]{{"Low", 1}, {"Medium", 2}, {"High", 3}, {"Very high", 4}, {"Custom", 5}}

	CleanTypeOptions  = cleanTypes.labels()
	WaterLevelOptions = waterLevels.labels()
	PassesOptions     = []string{"1", "2", "3", "4", "5"}
)

// CleanTypeFromLabel is the stored clean type for its label.
func CleanTypeFromLabel(label string) (string, bool) {
	if v, ok := cleanTypes.value(label); ok {
		return v, true
	}
	v, ok := oldCleanTypeNames[label]
	return v, ok
}

// CleanTypeLabel is the label for a stored clean type. An unknown value shows
// as "Vac and mop", so Home Assistant always gets one of its own options.
func CleanTypeLabel(stored string) string {
	if l, ok := cleanTypes.label(stored); ok {
		return l
	}
	return "Vac and mop"
}

// WaterLevelFromLabel is the stored water level for its label.
func WaterLevelFromLabel(label string) (int, bool) { return waterLevels.value(label) }

// WaterLevelLabel is the label for a water level; an unknown level shows as "Low".
func WaterLevelLabel(level int) string {
	if l, ok := waterLevels.label(level); ok {
		return l
	}
	return "Low"
}

// PassesFromLabel is the number of passes for one of PassesOptions.
func PassesFromLabel(label string) (int, bool) {
	i := slices.Index(PassesOptions, label)
	return i + 1, i >= 0
}

// PassesLabel is the label for a number of passes, kept within 1 - PassesMax.
func PassesLabel(passes int) string {
	return PassesOptions[min(max(passes, 1), PassesMax)-1]
}

// choices pairs what Home Assistant shows with what the robot stores.
type choices[V comparable] []struct {
	name  string
	value V
}

func (c choices[V]) labels() []string {
	out := make([]string, len(c))
	for i, ch := range c {
		out[i] = ch.name
	}
	return out
}

func (c choices[V]) value(label string) (V, bool) {
	for _, ch := range c {
		if ch.name == label {
			return ch.value, true
		}
	}
	var zero V
	return zero, false
}

func (c choices[V]) label(value V) (string, bool) {
	for _, ch := range c {
		if ch.value == value {
			return ch.name, true
		}
	}
	return "", false
}
