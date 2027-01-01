package homeassistant

import (
	"fmt"
	"strconv"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/robotsettings"
)

// The device settings (child lock, auto dry and the like) as entities: a toggle is a switch, a choice a select, a
// number a slider. They go over the local cloud, so without it there are none.
func (h *Hub) settings() []robotsettings.Setting {
	if h.sets.Local == nil {
		return nil
	}
	return robotsettings.List()
}

func settingComponent(k robotsettings.Kind) string {
	switch k {
	case robotsettings.KindToggle:
		return "switch"
	case robotsettings.KindChoice:
		return "select"
	}
	return "number"
}

func (h *Hub) settingEntity(t topics, s robotsettings.Setting) map[string]any {
	own := map[string]any{
		"command_topic": t.at("setting", s.Key, "set"),
		"state_topic":   t.at("setting", s.Key, "state"),
		"icon":          s.Icon,
	}
	switch s.Kind {
	case robotsettings.KindToggle:
		own["payload_on"], own["payload_off"] = "ON", "OFF"
	case robotsettings.KindChoice:
		own["options"] = s.OptionLabels()
	case robotsettings.KindNumber:
		own["min"], own["max"], own["mode"] = s.Min, s.Max, "slider"
	}
	return h.entity(t, s.Name, s.Key, own)
}

func (h *Hub) sendSettings() {
	if h.sets.Local == nil {
		return
	}
	now, _ := h.sets.Read() // a file that can't be read has no values to show; this runs every few seconds, so no log line
	t := h.link.Load().t
	for _, c := range now {
		h.publish(t.at("setting", c.Setting.Key, "state"), true, settingState(c))
	}
}

// settingState is the setting as its entity shows it.
func settingState(c robotsettings.Current) string {
	switch c.Setting.Kind {
	case robotsettings.KindToggle:
		return onOff(c.Value != 0)
	case robotsettings.KindChoice:
		if !c.Setting.Allows(c.Value) {
			return "None" // Home Assistant's word for "unknown"; it refuses a state that isn't one of the select's options
		}
		return c.Setting.LabelOf(c.Value)
	}
	return strconv.Itoa(c.Value)
}

// applySetting takes what the entity sent: ON / OFF, an option's label, a number.
func (h *Hub) applySetting(s robotsettings.Setting, payload string) error {
	var v int
	switch s.Kind {
	case robotsettings.KindToggle:
		if payload == "ON" {
			v = 1
		}
	case robotsettings.KindChoice:
		var ok bool
		if v, ok = s.ValueFor(payload); !ok {
			return fmt.Errorf("%q is not one of the options", payload)
		}
	default:
		var err error
		if v, err = strconv.Atoi(payload); err != nil {
			return err
		}
	}
	_, err := h.sets.Set(s.Key, v)
	return err
}
