package homeassistant

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/robotsettings"
)

// Every entity is announced retained, belongs to the robot's device, lives under its topic root and listens where
// the hub subscribed. The vacuum keeps a null name (it takes the device's).
func TestEveryEntityIsAnnounced(t *testing.T) {
	b := newRig(t).hub()
	c := connected(t, b)
	subscribed := c.topics()
	configs := 0
	for topic, s := range c.published() {
		if !strings.HasSuffix(topic, "/config") {
			continue
		}
		configs++
		var cfg map[string]any
		if err := json.Unmarshal([]byte(s.payload), &cfg); err != nil || !s.retained || s.qos != 1 {
			t.Fatalf("%s: retained %v qos %d %v", topic, s.retained, s.qos, err)
		}
		device, _ := cfg["device"].(map[string]any)
		if device["model"] != "S20 (H Better Bot)" || device["name"] != "S20" || !strings.HasPrefix(cfg["unique_id"].(string), "switchbot_s20_") {
			t.Errorf("%s: device %v, unique id %v", topic, device, cfg["unique_id"])
		}
		for key, v := range cfg {
			if strings.HasSuffix(key, "_topic") && !strings.HasPrefix(v.(string), "hbetterbot/switchbot_s20/") {
				t.Errorf("%s: %s = %v", topic, key, v)
			}
		}
		if cmd, ok := cfg["command_topic"].(string); ok && !slices.Contains(subscribed, cmd) {
			t.Errorf("%s: nobody listens on %s", topic, cmd)
		}
	}
	if want := 1 + 2 + 6 + 3 + 1 + len(robotsettings.List()); configs != want {
		t.Errorf("%d entities announced, want %d", configs, want)
	}

	c = connected(t, newRig(t).hub())
	vacuum := c.published()["homeassistant/vacuum/switchbot_s20/config"].payload
	if !strings.Contains(vacuum, `"name":null`) || !strings.Contains(vacuum, `"unique_id":"switchbot_s20_vacuum"`) {
		t.Errorf("vacuum: %s", vacuum)
	}
}

// A select takes only its own options, so a value the list doesn't have goes out as Home Assistant's "unknown".
func TestTheStateOfAChoice(t *testing.T) {
	for _, s := range robotsettings.List() {
		if s.Key == "dust_freq" {
			if known, other := settingState(robotsettings.Current{Setting: s, Value: 1}), settingState(robotsettings.Current{Setting: s, Value: 45}); known != "75 min" || other != "None" {
				t.Errorf("75 min goes out as %q, 45 min as %q", known, other)
			}
		}
	}
}

// Without the local cloud there are no device settings to show.
func TestNoLocalCloudNoSettings(t *testing.T) {
	r := newRig(t)
	b := New(r.cfg, r.robot, r.api, &robotsettings.Robot{}, testRooms, quiet())
	configs := 0
	for topic := range connected(t, b).published() {
		if strings.HasSuffix(topic, "/config") {
			configs++
		}
		if strings.Contains(topic, "setting") {
			t.Errorf("announced %s", topic)
		}
	}
	// the vacuum, its buttons and sensors are still all there, only the robot settings are missing
	if configs != 13 {
		t.Errorf("%d discovery configs without the local cloud, want 13", configs)
	}
}
