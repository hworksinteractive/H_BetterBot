package homeassistant

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/bot"
)

var burst = []time.Duration{500 * time.Millisecond, time.Second, 2 * time.Second, 3 * time.Second} // a var for the tests

// sendBurst sends the state now and a few more times over the next seconds, so what a command did shows in Home
// Assistant before the next poll. While one burst runs, another only sends now.
func (h *Hub) sendBurst() {
	h.sendState()
	if h.burstOn.CompareAndSwap(false, true) {
		go h.burstLater(burst)
	}
}

func (h *Hub) burstLater(waits []time.Duration) {
	for _, w := range waits {
		time.Sleep(w)
		h.sendState()
	}
	h.burstOn.Store(false)
}

// sendState reads the robot and sends its state, attributes and faults and the state of every entity.
func (h *Hub) sendState() {
	h.pubMu.Lock()
	defer h.pubMu.Unlock()
	t := h.link.Load().t
	if !h.BrokerUp() {
		return // nobody to tell: the robot isn't read for nothing
	}
	st, _ := h.robot.Read() // never fails: what it can't read stays unknown
	h.publish(t.at("availability"), true, "online")

	state := map[string]any{"state": h.state.Show(st.HAState)}
	if pct := st.Battery; pct >= 0 { // -1: not read
		state["battery_level"] = pct
	}
	// the mode's suction, not the level the robot reports idle: a poll would undo the choice in Home Assistant
	if speed := bot.FanSpeedLabel(h.CleanMode().FanLevel); speed != "" {
		state["fan_speed"] = speed
	}
	if rooms := h.roomsNow(); len(rooms) > 0 {
		segments := map[string]string{}
		for _, r := range rooms {
			segments[r.ID] = r.Name
		}
		state["segments"] = segments
	}
	h.publish(t.at("state"), false, state)

	extra := map[string]any{
		"error_code":      st.ErrorCode,
		"working_status":  st.WorkingStatus,
		"cloud_connected": st.CloudConnected,
		"charging":        st.Charging,
	}
	if run := st.RunState; run != "" {
		extra["run_state"] = run
	}
	h.publish(t.at("attributes"), false, extra)
	if st.FaultsRead {
		h.publish(t.at("faults"), false, faultReportOf(st))
	}

	for _, c := range h.choices() {
		h.publish(t.at("select", c.slug, "state"), true, c.current())
	}
	h.publish(t.at("switch", "mop_drying", "state"), true, h.dryingState(st.WorkingStatus))
	h.sendSettings()
}

// roomsNow is the rooms from the map labels (the map editor's, so a rename shows at once), else the robot's own.
func (h *Hub) roomsNow() []bot.Room {
	if h.rooms != nil {
		if rooms := h.rooms(); len(rooms) > 0 {
			return rooms
		}
	}
	rooms, err := h.robot.Rooms()
	if err != nil {
		h.lg.Warn("could not read the rooms from the robot", "err", err)
	}
	return rooms
}

func (h *Hub) dryingState(workingStatus int) string {
	return onOff(h.drying.Show(workingStatus == bot.StatusDryingMop))
}

func onOff(on bool) string {
	if on {
		return "ON"
	}
	return "OFF"
}

// faultReport goes to the faults topic; the problem sensor and the fault sensor both read it.
type faultReport struct {
	Problem     string   `json:"problem"`
	Description string   `json:"description"`
	Faults      []string `json:"faults"`
	ErrorCodes  []int    `json:"error_codes"`
}

const (
	faultNone = "None"
	stateMax  = 255 // Home Assistant refuses a longer state
)

func faultReportOf(st bot.State) faultReport {
	problems := st.Problems()
	p := faultReport{
		Problem:     onOff(len(problems) > 0),
		Description: faultNone,
		Faults:      append([]string{}, st.Faults...),
		ErrorCodes:  append([]int{}, st.ErrorCodes...),
	}
	if len(problems) > 0 {
		var said []string
		for _, problem := range problems {
			said = append(said, problem.Says)
		}
		p.Description = fitState(strings.Join(said, ", "))
	}
	return p
}

// fitState cuts s to Home Assistant's state length, on a character boundary, with an ellipsis.
func fitState(s string) string {
	if len(s) > stateMax {
		const more = "…"
		end := stateMax - len(more)
		for end > 0 && !utf8.RuneStart(s[end]) {
			end--
		}
		s = s[:end] + more
	}
	return s
}
