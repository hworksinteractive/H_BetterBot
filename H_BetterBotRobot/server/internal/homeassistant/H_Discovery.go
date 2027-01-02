package homeassistant

import (
	"strings"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/bot"
)

// topics is a robot's topic root, <base topic>/<device id>.
type topics string

func (t topics) at(path ...string) string { return string(t) + "/" + strings.Join(path, "/") }

// Home Assistant finds the entities by these retained configs and keeps them by their unique ids: a slug that
// changes strands the old entity until an empty payload is sent to its old topic.
func (h *Hub) announce() {
	l := h.link.Load()
	config := func(component, slug string) string {
		return l.settings.DiscoveryPrefix + "/" + component + "/" + h.cfg.DeviceID + "_" + slug + "/config"
	}
	h.publish(l.settings.DiscoveryPrefix+"/vacuum/"+h.cfg.DeviceID+"/config", true, h.vacuum(l.t))
	h.publish(config("binary_sensor", "problem"), true, h.entity(l.t, "Problem", "problem", map[string]any{
		"device_class":   "problem",
		"state_topic":    l.t.at("faults"),
		"value_template": "{{ value_json.problem }}",
		"payload_on":     "ON",
		"payload_off":    "OFF",
	}))
	h.publish(config("sensor", "fault"), true, h.entity(l.t, "Fault", "fault", map[string]any{
		"icon":                  "mdi:alert-circle-outline",
		"state_topic":           l.t.at("faults"),
		"value_template":        "{{ value_json.description }}",
		"json_attributes_topic": l.t.at("faults"),
	}))
	for _, e := range h.routines() {
		h.publish(config("button", e.slug), true, h.entity(l.t, e.name, e.slug, map[string]any{
			"command_topic": l.t.at("button", e.slug),
		}))
	}
	for _, c := range h.choices() {
		h.publish(config("select", c.slug), true, h.entity(l.t, c.name, c.slug, map[string]any{
			"command_topic": l.t.at("select", c.slug, "set"),
			"state_topic":   l.t.at("select", c.slug, "state"),
			"options":       c.options,
			"icon":          c.icon,
		}))
	}
	h.publish(config("switch", "mop_drying"), true, h.entity(l.t, "Mop Drying", "mop_drying", map[string]any{
		"command_topic": l.t.at("switch", "mop_drying", "set"),
		"state_topic":   l.t.at("switch", "mop_drying", "state"),
		"payload_on":    "ON",
		"payload_off":   "OFF",
		"icon":          "mdi:hair-dryer",
	}))
	for _, s := range h.settings() {
		h.publish(config(settingComponent(s.Kind), s.Key), true, h.settingEntity(l.t, s))
	}
}

// entity is an entity's config: its own fields and what every entity of the robot shares. A nil name takes the
// device's.
func (h *Hub) entity(t topics, name any, slug string, own map[string]any) map[string]any {
	c := map[string]any{
		"name":                  name,
		"unique_id":             h.cfg.DeviceID + "_" + slug,
		"availability_topic":    t.at("availability"),
		"payload_available":     "online",
		"payload_not_available": "offline",
		"device": map[string]any{
			"identifiers":  []string{h.cfg.DeviceID},
			"name":         h.cfg.RobotName,
			"manufacturer": "SwitchBot",
			"model":        h.cfg.Model + " (H Better Bot)",
		},
	}
	for k, v := range own {
		c[k] = v
	}
	return c
}

func (h *Hub) vacuum(t topics) map[string]any {
	return h.entity(t, nil, "vacuum", map[string]any{
		"schema":                       "state",
		"supported_features":           []string{"start", "stop", "pause", "return_home", "status", "locate", "clean_spot", "fan_speed", "send_command"},
		"command_topic":                t.at("command"),
		"payload_start":                "start",
		"payload_stop":                 "stop",
		"payload_pause":                "pause",
		"payload_return_to_base":       "return_to_base",
		"payload_locate":               "locate",
		"payload_clean_spot":           "clean_spot",
		"state_topic":                  t.at("state"),
		"set_fan_speed_topic":          t.at("set_fan_speed"),
		"fan_speed_list":               bot.FanSpeeds,
		"send_command_topic":           t.at("send_command"),
		"clean_segments_command_topic": t.at("clean_segments"),
		"json_attributes_topic":        t.at("attributes"),
	})
}
