package startup

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func file(t *testing.T, name, text string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// A config file that points the runtime settings at runtime (or nowhere) and adds extra.
func configWith(t *testing.T, runtime, extra string) string {
	return file(t, "config.json", fmt.Sprintf(`{"runtimePath":%q%s}`, runtime, extra))
}

func TestDefaultsOnARobot(t *testing.T) {
	c, err := Read(configWith(t, "", ""))
	if err != nil {
		t.Fatal(err)
	}
	if c.BaseTopic != "hbetterbot" || c.MQTTClientID != "hbetterbot-switchbot_s20" || c.HAPrefix != "homeassistant" {
		t.Errorf("MQTT names %q %q %q", c.BaseTopic, c.MQTTClientID, c.HAPrefix)
	}
	if c.DialTimeout != 5*time.Second || c.ReadIdle != 400*time.Millisecond || c.PollEvery != 10*time.Second {
		t.Errorf("times %v %v %v", c.DialTimeout, c.ReadIdle, c.PollEvery)
	}
	if !c.AllowCloudOff || c.AllowUnsignedUpdates || c.AllowTerminalCommands || c.AllowPublicClients {
		t.Errorf("what is allowed %+v", c)
	}
	if c.TerminalAddr != "127.0.0.1:50000" || c.Listen != ":8080" || c.RunsDir != "/opt/wlab/sweepbot/hbetterbot/runs" {
		t.Errorf("addresses / paths %q %q %q", c.TerminalAddr, c.Listen, c.RunsDir)
	}
}

func TestTheFileOverridesAndIDsAreCleaned(t *testing.T) {
	c, err := Read(configWith(t, "", `,"deviceId":"Küche Bot-2","pollIntervalMs":250,"allowCloudOff":false`))
	if err != nil {
		t.Fatal(err)
	}
	if c.DeviceID != "k_che_bot_2" || c.MQTTClientID != "hbetterbot-k_che_bot_2" {
		t.Errorf("device id %q, client id %q", c.DeviceID, c.MQTTClientID)
	}
	if c.PollEvery != 250*time.Millisecond || c.AllowCloudOff {
		t.Errorf("poll %v, cloud off %v", c.PollEvery, c.AllowCloudOff)
	}
	c, _ = Read(configWith(t, "", `,"mqttClientId":"mine"`))
	if c.MQTTClientID != "mine" {
		t.Errorf("a client id from the file became %q", c.MQTTClientID)
	}
}

func TestSavedMQTTSettingsWin(t *testing.T) {
	rt := file(t, "runtime.json", `{"mqttBroker":"tcp://ha:1883","mqttUsername":"u","mqttPassword":"p","baseTopic":"home/robot","discoveryPrefix":""}`)
	c, err := Read(configWith(t, rt, `,"baseTopic":"from_file"`))
	if err != nil {
		t.Fatal(err)
	}
	if c.BrokerURL != "tcp://ha:1883" || c.MQTTUsername != "u" || c.MQTTPassword != "p" || c.BaseTopic != "home/robot" {
		t.Errorf("saved settings not used: %+v", c.MQTT())
	}
	if c.HAPrefix != "homeassistant" {
		t.Errorf("a blank saved prefix replaced the one in use: %q", c.HAPrefix)
	}
	// a blank broker saved from the page turns Home Assistant off
	off := file(t, "off.json", `{"mqttBroker":"","baseTopic":"x"}`)
	if c, _ := Read(configWith(t, off, "")); c.BrokerURL != "" {
		t.Errorf("broker %q after saving none", c.BrokerURL)
	}
}

// The file's keys are this program's own: a file with keys it doesn't know (a typo, an outdated file)
// is refused at the start, never half read; a runtime file like that is left out like a broken one.
func TestOutdatedKeysAreRefused(t *testing.T) {
	if _, err := Read(file(t, "old.json", `{"device_id":"switchbot_s20","web_static":"/x"}`)); err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Errorf("a file with old keys: %v", err)
	}
	old := file(t, "runtime.json", `{"mqtt_broker":"tcp://ha:1883","base_topic":"house"}`)
	if c, err := Read(configWith(t, old, "")); err != nil || c.BrokerURL != "tcp://127.0.0.1:1883" || c.BaseTopic != "hbetterbot" {
		t.Errorf("a runtime file with old keys: %v, broker %q topic %q", err, c.BrokerURL, c.BaseTopic)
	}
}

func TestLoadRefuses(t *testing.T) {
	for _, c := range []struct {
		name, path, err string
	}{
		{"missing file", filepath.Join(t.TempDir(), "none.json"), "reading the config file"},
		{"broken file", file(t, "bad.json", `{"deviceId":`), "isn't valid"},
		{"no device id", configWith(t, "", `,"deviceId":""`), "deviceId is required"},
		{"no robot", configWith(t, "", `,"robotAddr":""`), "robotAddr is required"},
		{"no poll interval", configWith(t, "", `,"pollIntervalMs":0`), "must be above 0"},
		{"a negative timeout", configWith(t, "", `,"robotDialTimeoutMs":-1`), "must be above 0"},
	} {
		if _, err := Read(c.path); err == nil || !strings.Contains(err.Error(), c.err) {
			t.Errorf("%s: error %v, want %q", c.name, err, c.err)
		}
	}
	// a broken runtime file is ignored: the robot still starts, with Home Assistant as the file left it
	rt := file(t, "runtime.json", `{"mqttBroker":`)
	if c, err := Read(configWith(t, rt, "")); err != nil || c.BrokerURL != "tcp://127.0.0.1:1883" {
		t.Errorf("broken runtime file: %v, broker %q", err, c.BrokerURL)
	}
}

func TestSaveRuntimeRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "runtime.json")
	s := MQTT{Broker: "tcp://ha:1883", Username: "ü", Password: `p"w`, BaseTopic: "hbetterbot", DiscoveryPrefix: "ha", ClientID: "c"}
	if err := SaveMQTT(p, s); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadSavedMQTT(p); err != nil || got != s {
		t.Errorf("read back %+v %v", got, err)
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v: the file holds the MQTT password", fi.Mode().Perm())
	}
	if left, _ := filepath.Glob(p + "*"); len(left) != 1 {
		t.Errorf("files left beside it: %v", left)
	}
	if SaveMQTT("", s) == nil {
		t.Error("saved without a path")
	}
	if _, err := ReadSavedMQTT(""); err == nil {
		t.Error("read without a path")
	}
}
