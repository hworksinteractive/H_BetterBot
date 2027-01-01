package httpapi

import (
	"time"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/device"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/lastrun"
)

// The API's own copies of types other packages also keep on disk, send to Home Assistant or upload to the relay:
// a key changed here changes only what the apps see. Where the fields match, Go converts between the two
// directly (tags don't count), so a field added on one side alone stops the build.

// HistoryRun is one finished or running cleaning task.
type HistoryRun struct {
	ID      string    `json:"id"`
	Device  string    `json:"device"`
	MapID   string    `json:"mapId"`
	Started int64     `json:"started"` // unix ms
	Ended   int64     `json:"ended"`   // unix ms, 0 while running
	Seconds int       `json:"seconds"`
	AreaM2  float64   `json:"areaM2"`
	Mode    RunMode   `json:"mode"`
	Points  []float64 `json:"points"`  // flat x,y in map metres
	Actions []int     `json:"actions"` // one per point
}

// RunMode is the mode a run started with.
type RunMode struct {
	Type       string `json:"type"`
	FanLevel   int    `json:"suction"`
	WaterLevel int    `json:"water"`
	Times      int    `json:"times"`
}

func runOut(r lastrun.Run) HistoryRun {
	return HistoryRun{ID: r.ID, Device: r.Device, MapID: r.MapID, Started: r.Started, Ended: r.Ended, Seconds: r.Seconds,
		AreaM2: r.AreaM2, Mode: RunMode(r.Mode), Points: r.Points, Actions: r.Actions}
}

// PassesProgress is a clean of 3 passes or more under way.
type PassesProgress struct {
	Total       int    `json:"total"`
	Done        int    `json:"done"`
	Running     int    `json:"running"`
	Waiting     string `json:"waiting,omitempty"`
	NeedBattery int    `json:"needBattery,omitempty"`
}

type Cloud struct {
	Enabled   bool `json:"enabled"`
	Connected bool `json:"connected"`
	Bound     bool `json:"bound"`
}

type Ssh struct {
	Enabled bool `json:"enabled"`
	// Until is when an open one closes by itself.
	Until time.Time `json:"until,omitempty,omitzero"`
	Keys  []SshKey  `json:"keys"`
}

type SshKey struct {
	Type    string `json:"type"`
	Key     string `json:"key"`
	Comment string `json:"comment"`
}

func sshOut(s device.SSHState) Ssh {
	out := Ssh{Enabled: s.Enabled, Until: s.Until, Keys: make([]SshKey, 0, len(s.Keys))}
	for _, k := range s.Keys {
		out.Keys = append(out.Keys, SshKey(k))
	}
	return out
}

// Away is the relay tunnel's status.
type Away struct {
	State      string    `json:"state"` // off, connecting, connected, waiting
	Since      time.Time `json:"since"`
	Server     string    `json:"server,omitempty"`
	Error      string    `json:"error,omitempty"`
	Retry      time.Time `json:"retry,omitempty,omitzero"`
	RunsSynced time.Time `json:"runsSynced,omitempty,omitzero"`
	RunsSent   int       `json:"runsSent"`
	RunsError  string    `json:"runsError,omitempty"`
	RunsOff    bool      `json:"runsOff,omitempty"`
}

// AwayOptions is what callers from outside the home may do.
type AwayOptions struct {
	Camera bool `json:"camera"`
	Drive  bool `json:"drive"`
}

// Software is the software update's state.
type Software struct {
	CurrentVersion  string    `json:"current"`
	LatestVersion   string    `json:"latest"`
	UpdateAvailable bool      `json:"available"`
	State           string    `json:"state"` // idle, applying, error
	Error           string    `json:"error,omitempty"`
	CheckedAt       time.Time `json:"lastChecked"`
	OnlineUpdates   bool      `json:"online"`
	CheckError      string    `json:"checkError,omitempty"`
	ReleaseURL      string    `json:"releaseUrl,omitempty"`
}
