package bot

import (
	"encoding/json"
	"slices"
	"strings"
)

// State is one reading of the robot.
type State struct {
	HAState        string // cleaning, docked, paused, idle, returning or error
	Battery        int    // percent, -1 when unknown
	FanSpeed       string // one of FanSpeeds, "" when unknown
	RunState       string // control_center's own name for what it is doing, e.g. "Sleeping"
	WorkingStatus  int    // the working status number (property 1010), 0 when unknown
	CloudConnected bool   // connected to the SwitchBot cloud
	Charging       bool
	Docked         bool     // on the base, charging or not
	ErrorCode      int      // 1 for a suction motor fault, else 0
	FaultsRead     bool     // false when the faults couldn't be read, so Faults says nothing
	Faults         []string // the active fault names, sorted, e.g. "RollBrushStucked"
	ErrorCodes     []int    // the robot's error code numbers, sorted
}

// StatusDryingMop is the working status while the base dries the mop.
const StatusDryingMop = 20

// FanSpeeds are the suction levels 1 - 4 by name.
var FanSpeeds = []string{"Quiet", "Standard", "Strong", "Max"}

// FanSpeedLabel is the label for suction level 1 - 4; any other level gives "".
func FanSpeedLabel(level int) string {
	if level < 1 || level > len(FanSpeeds) {
		return ""
	}
	return FanSpeeds[level-1]
}

// FanSpeedFromLabel is the suction level for one of FanSpeeds.
func FanSpeedFromLabel(label string) (int, bool) {
	i := slices.Index(FanSpeeds, label)
	return i + 1, i >= 0
}

// brainPrint is the part of /cc/brain/print we read.
type brainPrint struct {
	Status struct {
		Battery      *int   `json:"battery_percent"`
		FanLevel     *int   `json:"fan_level"`
		RunningState string `json:"curr_running_state"`
		Charging     bool   `json:"is_charging"`
		OnBase       bool   `json:"is_on_base"`
		OnChargeBase bool   `json:"is_on_charge_base"`
		FanFault     bool   `json:"is_fan_fault"`
	} `json:"status"`
	Faults     map[string][]string `json:"faults"`         // fault names grouped by part
	ErrorCodes json.RawMessage     `json:"error_code_set"` // usually a list of numbers, sometimes null
}

func (d brainPrint) fill(st *State) {
	s := d.Status
	if s.Battery != nil {
		st.Battery = *s.Battery
	}
	if s.FanLevel != nil {
		st.FanSpeed = FanSpeedLabel(*s.FanLevel)
	}
	st.RunState = s.RunningState
	st.Charging = s.Charging
	st.Docked = s.Charging || s.OnBase || s.OnChargeBase
	if s.FanFault {
		st.ErrorCode = 1 // the only error code we report
	}
	st.FaultsRead = true // even when none are active
	for _, names := range d.Faults {
		st.Faults = append(st.Faults, names...)
	}
	slices.Sort(st.Faults)
	if json.Unmarshal(d.ErrorCodes, &st.ErrorCodes) != nil {
		st.ErrorCodes = nil
	}
	slices.Sort(st.ErrorCodes)
}

// iotPrint is the part of /cc/iot/print we read.
type iotPrint struct {
	Service struct {
		State int `json:"state"`
	} `json:"srv"`
	Cloud struct {
		Connected bool `json:"is_connected"`
	} `json:"cloud_conn"`
}

// FirstJSON decodes the first JSON object in a terminal answer; log lines can
// come before and after it.
func FirstJSON(answer string, v any) bool {
	i := strings.IndexByte(answer, '{')
	return i >= 0 && json.NewDecoder(strings.NewReader(answer[i:])).Decode(v) == nil
}

// haState is the state Home Assistant and the apps show. The working status
// number decides; without it the run state's name is read for clues; an idle
// robot on its base counts as docked.
func (st State) haState() string {
	s := "idle"
	switch {
	case st.WorkingStatus != 0:
		s = stateByWorkingStatus[st.WorkingStatus]
	case st.RunState != "":
		s = stateFromRunState(st.RunState)
	}
	if s == "" {
		s = "idle"
	}
	if s == "idle" && (st.Charging || st.Docked) {
		s = "docked"
	}
	return s
}

// stateByWorkingStatus maps the working status numbers; anything not listed is
// idle. Only 21 (asleep) has been seen on a robot; the rest follow the vendor's list.
var stateByWorkingStatus = map[int]string{
	2: "docked", 3: "docked", 36: "docked",
	4: "cleaning", 5: "cleaning", 6: "cleaning", 8: "cleaning", 9: "cleaning", 10: "cleaning", 26: "cleaning", 35: "cleaning",
	11: "paused", 32: "paused",
	14: "returning", 15: "returning", 24: "returning", 29: "returning", 37: "returning",
	13: "error",
}

// runStateClues are word parts of run state names, checked in this order, so
// "PauseCleaning" counts as paused rather than cleaning.
var runStateClues = []struct {
	state string
	parts []string
}{
	{"error", []string{"fault", "error"}},
	{"paused", []string{"pause"}},
	{"returning", []string{"back", "return", "recharg"}},
	{"cleaning", []string{"sweep", "mop", "clean", "explor", "wetting", "mark"}},
	{"docked", []string{"charg", "dock"}},
}

func stateFromRunState(name string) string {
	lower := strings.ToLower(name)
	for _, clue := range runStateClues {
		for _, part := range clue.parts {
			if strings.Contains(lower, part) {
				return clue.state
			}
		}
	}
	return "idle"
}
