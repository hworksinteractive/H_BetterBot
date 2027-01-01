package bot

import (
	"fmt"
	"sync"
	"time"
)

// Robot reads the robot's state over the terminal and runs the few commands
// the function API has no call for; everything else goes through controller.
type Robot struct {
	term *Client
	// CloudOff says the SwitchBot cloud is switched off: the link the robot then reports is the one to the local cloud.
	// Set it before the first read; nil = never off.
	CloudOff func() bool

	lastMu sync.Mutex
	last   State // the last one read whole, and when
	lastAt time.Time
}

// New returns a Robot that talks through term.
func New(term *Client) *Robot {
	return &Robot{term: term}
}

// Explore makes the robot drive around and build a new map.
func (r *Robot) Explore() error { return r.run(nodeExplore) }

// WaterBaseCharge, MarkWaterBase and FillHumidifier start the base station
// routines of the same names.
func (r *Robot) WaterBaseCharge() error { return r.run(nodeWaterBaseCharge) }
func (r *Robot) MarkWaterBase() error   { return r.run(nodeMarkWaterBase) }
func (r *Robot) FillHumidifier() error  { return r.run(nodeFillHumidifier) }

func (r *Robot) run(node string) error {
	_, err := r.term.Ask(node)
	return err
}

// Command sends any terminal command and returns its printed answer.
func (r *Robot) Command(line string) (string, error) {
	return r.term.Ask(line)
}

// ReadMode reads the clean mode the robot keeps. It is always read fresh:
// the SwitchBot app and controller write the same record, so a copy held here
// would go stale.
func (r *Robot) ReadMode() (CleanMode, error) {
	var mode CleanMode
	out, err := r.term.Ask(nodePrintCleanMode)
	if err == nil && (!FirstJSON(out, &mode) || mode.Type == "") {
		err = fmt.Errorf("the robot's clean mode answer makes no sense: %q", out)
	}
	if err != nil {
		return CleanMode{}, err
	}
	return mode, nil
}

// Read reads the robot's state. Each dump is read on its own; one that fails
// leaves its fields unknown instead of failing the whole read.
func (r *Robot) Read() (State, error) {
	st := State{Battery: -1}
	if out, err := r.term.Ask(nodePrintBrain); err == nil {
		var brain brainPrint
		if FirstJSON(out, &brain) {
			brain.fill(&st)
		}
	}
	if out, err := r.term.Ask(nodePrintIot); err == nil {
		var iot iotPrint
		if FirstJSON(out, &iot) {
			st.WorkingStatus = iot.Service.State
			st.CloudConnected = iot.Cloud.Connected && (r.CloudOff == nil || !r.CloudOff())
		}
	}
	st.HAState = st.haState()
	if st.FaultsRead {
		r.lastMu.Lock()
		r.last, r.lastAt = st, time.Now()
		r.lastMu.Unlock()
	}
	return st, nil // never an error: what failed stays unknown
}

// Recent is the last state read whole, if that is no longer than maxAge ago. A read takes the robot up to 3 s, too long
// for somebody waiting for the controls.
func (r *Robot) Recent(maxAge time.Duration) (State, bool) {
	r.lastMu.Lock()
	defer r.lastMu.Unlock()
	return r.last, !r.lastAt.IsZero() && time.Since(r.lastAt) <= maxAge
}
