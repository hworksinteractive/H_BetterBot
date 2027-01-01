package homeassistant

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/bot"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/controller"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/passes"
)

// routine is something the robot does on its own that Home Assistant can start with a button.
type routine struct {
	slug, name string
	press      func() error
}

// Mop wash and dust collection go over the robot's function API, so control_center runs the whole routine; the
// others are plain terminal commands.
func (h *Hub) routines() []routine {
	r := h.robot
	return []routine{
		{"mop_wash", "Mop Wash", func() error { return h.api.Station(controller.StationWashMop) }},
		{"dust_collect", "Dust Collection", func() error { return h.api.Station(controller.StationEmptyDust) }},
		{"explore", "Explore / Build Map", r.Explore},
		{"water_base_charge", "Water Base Charge", r.WaterBaseCharge},
		{"mark_water_base", "Mark Water Base", r.MarkWaterBase},
		{"fill_humidifier", "Fill Humidifier", r.FillHumidifier},
	}
}

// choice is a part of the clean mode Home Assistant shows as a select.
type choice struct {
	slug, name, icon string
	options          []string
	current          func() string
	pick             func(option string) error
}

func (h *Hub) choices() []choice {
	return []choice{
		{
			slug: "clean_type", name: "Clean Type", icon: "mdi:broom", options: bot.CleanTypeOptions,
			current: func() string { return bot.CleanTypeLabel(h.CleanMode().Type) },
			pick: func(o string) error {
				wire, ok := bot.CleanTypeFromLabel(o)
				if !ok {
					return fmt.Errorf("clean type %q is not an option", o)
				}
				return h.setMode(func(m bot.CleanMode) bot.CleanMode { m.Type = wire; return m }, 0)
			},
		},
		{
			slug: "water_level", name: "Water Level", icon: "mdi:water", options: bot.WaterLevelOptions,
			current: func() string { return bot.WaterLevelLabel(h.CleanMode().WaterLevel) },
			pick: func(o string) error {
				level, ok := bot.WaterLevelFromLabel(o)
				if !ok {
					return fmt.Errorf("water level %q is not an option", o)
				}
				return h.setMode(func(m bot.CleanMode) bot.CleanMode { m.WaterLevel = level; return m }, 0)
			},
		},
		{
			slug: "passes", name: "Passes", icon: "mdi:repeat", options: bot.PassesOptions,
			current: func() string { return bot.PassesLabel(h.Passes()) },
			pick: func(o string) error {
				n, ok := bot.PassesFromLabel(o)
				if !ok {
					return fmt.Errorf("passes %q is not an option", o)
				}
				return h.setMode(func(m bot.CleanMode) bot.CleanMode { return m }, n)
			},
		},
	}
}

// subscribe listens on every command topic of the link, in the order the entities are announced.
func (h *Hub) subscribe(l *link) {
	h.on(l, l.t.at("command"), func(p []byte) { h.command(string(p)) })
	h.on(l, l.t.at("set_fan_speed"), func(p []byte) { h.fanSpeed(string(p)) })
	h.on(l, l.t.at("send_command"), h.sendCommand)
	h.on(l, l.t.at("clean_segments"), h.cleanSegments)
	for _, e := range h.routines() {
		h.on(l, l.t.at("button", e.slug), func([]byte) {
			if err := e.press(); err != nil {
				h.lg.Error("routine failed", "routine", e.name, "err", err)
			}
			h.sendBurst()
		})
	}
	for _, c := range h.choices() {
		h.on(l, l.t.at("select", c.slug, "set"), func(p []byte) {
			if err := c.pick(string(p)); err != nil {
				h.lg.Error("select failed", "select", c.name, "option", string(p), "err", err)
			}
		})
	}
	h.on(l, l.t.at("switch", "mop_drying", "set"), func(p []byte) { h.mopDrying(string(p) == "ON") })
	for _, s := range h.settings() {
		h.on(l, l.t.at("setting", s.Key, "set"), func(p []byte) {
			if err := h.applySetting(s, string(p)); err != nil {
				h.lg.Error("setting failed", "setting", s.Name, "err", err)
				return
			}
			h.sendSettings()
		})
	}
}

// command runs the vacuum entity's buttons. What a command changes shows at once, until the robot reports it.
func (h *Hub) command(cmd string) {
	if !h.api.Ready() {
		h.lg.Error("vacuum command ignored: the robot's controller isn't answering yet", "command", cmd)
		return
	}
	actions := map[string]struct {
		do   func() error
		want string
	}{
		"start":          {func() error { return h.start(passes.Target{}) }, "cleaning"},
		"pause":          {h.api.Pause, "paused"},
		"stop":           {h.api.Stop, "idle"},
		"return_to_base": {h.api.Dock, "returning"},
		"locate":         {h.api.Locate, ""},
		"clean_spot":     {h.cleanSpot, "cleaning"},
	}
	a, ok := actions[cmd]
	err := fmt.Errorf("no vacuum command %q", cmd)
	if ok {
		err = a.do()
	}
	if err != nil {
		h.lg.Error("vacuum command failed", "command", cmd, "err", err)
	} else if a.want != "" {
		h.state.Sent(a.want)
	}
	h.sendBurst()
}

// cleanSpot cleans around the robot in its mode (read first while it isn't known).
func (h *Hub) cleanSpot() error {
	if _, err := h.knownMode(); err != nil {
		return err
	}
	return h.api.CleanHere(h.CleanMode())
}

// fanSpeed is the vacuum entity's suction, saved in the robot's mode.
func (h *Hub) fanSpeed(speed string) {
	level, ok := bot.FanSpeedFromLabel(speed)
	if !ok {
		h.lg.Error("fan speed not recognized", "speed", speed)
		return
	}
	if err := h.setMode(func(m bot.CleanMode) bot.CleanMode { m.FanLevel = level; return m }, 0); err != nil {
		h.lg.Error("could not change the fan speed", "speed", speed, "err", err)
	}
}

// sendCommand takes Home Assistant's vacuum.send_command, {"command": ..., "params": ...}, or a bare line:
//
//	segment_clean / room_clean / clean_rooms: params ["ROOM_001", ...]
//	clean_area / clean_areas / zone_clean:    params {"polygon": [[x, y], ...]} or [[x, y], ...]
//
// Any other command is a line for the robot's terminal, which can do anything the firmware can: it runs only with
// allowTerminalCommands set in the config file.
func (h *Hub) sendCommand(payload []byte) {
	var call struct {
		Command string          `json:"command"`
		Params  json.RawMessage `json:"params"`
	}
	if json.Unmarshal(payload, &call) != nil || call.Command == "" {
		h.terminal(string(payload))
		return
	}
	switch call.Command {
	case "segment_clean", "room_clean", "clean_rooms":
		var rooms []string
		if err := json.Unmarshal(call.Params, &rooms); err != nil || len(rooms) == 0 {
			h.lg.Error("room clean: params are not a room list", "raw", string(call.Params), "err", err)
			return
		}
		h.cleanTarget(passes.Target{Rooms: rooms}, "room clean")
	case "clean_area", "clean_areas", "zone_clean":
		area, err := polygon(call.Params)
		if err != nil {
			h.lg.Error("area clean: params hold no area", "raw", string(call.Params), "err", err)
			return
		}
		h.cleanTarget(passes.Target{Areas: [][][2]float64{area}}, "area clean")
	default:
		h.terminal(call.Command)
	}
}

// cleanSegments is the vacuum entity's room clean: a JSON list of room ids, ["ROOM_001", "ROOM_002"].
func (h *Hub) cleanSegments(payload []byte) {
	var rooms []string
	if err := json.Unmarshal(payload, &rooms); err != nil || len(rooms) == 0 {
		h.lg.Error("segment clean: payload is not a room list", "raw", string(payload), "err", err)
		return
	}
	h.cleanTarget(passes.Target{Rooms: rooms}, "segment clean")
}

func (h *Hub) cleanTarget(t passes.Target, what string) {
	if err := h.start(t); err != nil {
		h.lg.Error(what+" failed", "err", err)
	} else {
		h.state.Sent("cleaning")
	}
	h.sendBurst()
}

// polygon reads {"polygon": [[x, y], ...]} or a bare [[x, y], ...].
func polygon(raw json.RawMessage) ([][2]float64, error) {
	var obj struct {
		Polygon [][2]float64 `json:"polygon"`
	}
	if json.Unmarshal(raw, &obj) == nil && len(obj.Polygon) >= 3 {
		return obj.Polygon, nil
	}
	var bare [][2]float64
	if json.Unmarshal(raw, &bare) == nil && len(bare) >= 3 {
		return bare, nil
	}
	return nil, errors.New("params hold no polygon of 3 points or more")
}

func (h *Hub) terminal(cmd string) {
	if !h.cfg.AllowTerminalCommands {
		h.lg.Warn("terminal command refused: allowTerminalCommands is off", "command", cmd)
		return
	}
	reply, err := h.robot.Command(cmd)
	if err != nil {
		h.lg.Error("terminal command failed", "command", cmd, "err", err)
		return
	}
	h.lg.Info("terminal command ran", "command", cmd, "output", reply)
}

// mopDrying starts or stops the base station's mop drying.
func (h *Hub) mopDrying(on bool) {
	if !h.api.Ready() {
		h.lg.Error("mop drying ignored: the robot's controller isn't answering yet")
		return
	}
	step := controller.StationDryOff
	if on {
		step = controller.StationDryOn
	}
	if err := h.api.Station(step); err != nil {
		h.lg.Error("could not switch mop drying", "on", on, "err", err)
		return
	}
	h.drying.Sent(on)
	h.sendBurst()
}
