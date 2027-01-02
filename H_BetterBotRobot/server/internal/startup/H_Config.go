// Package startup holds the server's settings: built-in defaults for the robot, an optional JSON file over them (for
// a developer's own setup) and, over both, the MQTT connection saved from the web page.
package startup

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/safefile"
)

type Settings struct {
	DeviceID  string `json:"deviceId"`
	RobotName string `json:"deviceName"`
	Model     string `json:"-"` // S10 or S20, read from the robot

	TerminalAddr string        `json:"robotAddr"`
	DialMS       int           `json:"robotDialTimeoutMs"`
	ReadIdleMS   int           `json:"robotReadIdleMs"`
	PollMS       int           `json:"pollIntervalMs"`
	DialTimeout  time.Duration `json:"-"`
	ReadIdle     time.Duration `json:"-"`
	PollEvery    time.Duration `json:"-"`

	// Home Assistant over MQTT; no broker = off. An empty client id becomes hbetterbot-<device id>.
	BrokerURL    string `json:"mqttBroker"`
	MQTTUsername string `json:"mqttUsername"`
	MQTTPassword string `json:"mqttPassword"`
	MQTTClientID string `json:"mqttClientId"`
	HAPrefix     string `json:"discoveryPrefix"`
	BaseTopic    string `json:"baseTopic"`

	// SwitchBot's files we read or edit.
	MapFolder    string `json:"mapDir"`
	TrailFile    string `json:"trackPath"`
	MCUParamPath string `json:"mcuParamPath"`

	// Ours, all in the overlay layer a factory reset clears.
	Listen            string `json:"webAddr"`
	WebStatic         string `json:"webStatic"`
	BinPath           string `json:"binPath"`
	LogDir            string `json:"logDir"`
	SavedMQTTFile     string `json:"runtimePath"`       // the MQTT settings saved from the web page
	AuthPath          string `json:"authPath"`          // the password
	LocalCloudDir     string `json:"localCloudDir"`     // the stand-in for SwitchBot's cloud
	RunsDir           string `json:"runsDir"`           // cleaning history
	TunnelPath        string `json:"tunnelPath"`        // the relay login; no file = remote access off
	RemoteOptionsPath string `json:"remoteOptionsPath"` // camera / driving from away
	RoomOrderPath     string `json:"roomOrderPath"`
	RobotIDPath       string `json:"robotIdPath"` // made once; the apps check it before sending a saved login
	PassesPath        string `json:"passesPath"`  // 3 or more passes; the firmware itself keeps only 1 or 2

	// AllowPublicClients lets public addresses reach the robot directly (off: home network, VPN and the relay only).
	AllowPublicClients bool `json:"allowPublicClients"`
	// AllowCloudOff lets the page turn the SwitchBot cloud off (false: it can only be turned back on).
	AllowCloudOff bool `json:"allowCloudOff"`
	// AllowUnsignedUpdates installs uploads without the project's signature, also older versions (for people who
	// build the server themselves). Off: signed releases only, never older than the running one.
	AllowUnsignedUpdates bool `json:"allowUnsignedUpdates"`
	// AllowTerminalCommands lets Home Assistant's send_command run any line on the robot's terminal, so whoever can
	// publish to the broker can too (off: only the vacuum's own commands).
	AllowTerminalCommands bool `json:"allowTerminalCommands"`
}

// MQTT holds the connection fields the web page can change, saved to SavedMQTTFile. The client id isn't on
// the page; it is saved so that it never changes under a broker that knows the robot by it.
type MQTT struct {
	Broker          string `json:"mqttBroker"`
	Username        string `json:"mqttUsername"`
	Password        string `json:"mqttPassword"`
	BaseTopic       string `json:"baseTopic"`
	DiscoveryPrefix string `json:"discoveryPrefix"`
	ClientID        string `json:"mqttClientId"`
}

// home is the program's folder on the robot, in the layer a factory reset clears.
const home = "/opt/wlab/sweepbot/hbetterbot/"

// factory is where SwitchBot keeps what was written at the factory: the model and the serial number.
const factory = "/meta"

// shipped is the setup of this model as SwitchBot ships it, with our files in home.
func shipped(m model) Settings {
	return Settings{
		DeviceID:          m.id,
		RobotName:         "SwitchBot " + m.label,
		Model:             m.label,
		TerminalAddr:      "127.0.0.1:50000",
		DialMS:            5000,
		ReadIdleMS:        400,
		PollMS:            10000,
		BrokerURL:         "tcp://127.0.0.1:1883",
		HAPrefix:          "homeassistant",
		BaseTopic:         "hbetterbot",
		MapFolder:         "/data/map_server/map",
		TrailFile:         "/data/control_center/current_task/track.json",
		MCUParamPath:      "/opt/wlab/sweepbot/config/mcu/" + m.mcuFile,
		Listen:            ":8080",
		WebStatic:         home + "web",
		BinPath:           home + "hbetterbot",
		LogDir:            home + "logs",
		SavedMQTTFile:     home + "runtime.json",
		AuthPath:          home + "auth.json",
		LocalCloudDir:     home + "localcloud",
		RunsDir:           home + "runs",
		TunnelPath:        home + "tunnel.json",
		RemoteOptionsPath: home + "remote_options.json",
		RoomOrderPath:     home + "room_order.json",
		RobotIDPath:       home + "robot_id",
		PassesPath:        home + "passes",
		AllowCloudOff:     true,
	}
}

// Read starts from the robot's own model, applies the JSON file at path (none when path is empty), then the saved
// MQTT settings.
func Read(path string) (Settings, error) {
	return read(path, readModel(factory))
}

func read(path string, m model) (Settings, error) {
	cfg := shipped(m)
	if path != "" {
		file, err := os.ReadFile(path)
		if err != nil {
			return cfg, fmt.Errorf("reading the config file: %w", err)
		}
		if err := decodeStrict(file, &cfg); err != nil {
			return cfg, fmt.Errorf("the config file isn't valid: %w", err)
		}
	}
	// The sticks up to 1.7.2 wrote this name on every robot. The id they wrote stays: Home Assistant knows the robot by it.
	if cfg.RobotName == "SwitchBot S20" {
		cfg.RobotName = "SwitchBot " + m.label
	}
	if saved, err := ReadSavedMQTT(cfg.SavedMQTTFile); err == nil {
		cfg.UseMQTT(saved)
	}
	ms := func(n int) time.Duration { return time.Duration(n) * time.Millisecond }
	cfg.DialTimeout, cfg.ReadIdle, cfg.PollEvery = ms(cfg.DialMS), ms(cfg.ReadIdleMS), ms(cfg.PollMS)
	cfg.DeviceID = cleanID(cfg.DeviceID)
	cfg.MQTTClientID = cmp.Or(cfg.MQTTClientID, "hbetterbot-"+cfg.DeviceID)
	if cfg.DeviceID == "" {
		return cfg, errors.New("deviceId is required")
	}
	if cfg.TerminalAddr == "" {
		return cfg, errors.New("robotAddr is required")
	}
	if cfg.DialMS <= 0 || cfg.ReadIdleMS <= 0 || cfg.PollMS <= 0 {
		return cfg, errors.New("robotDialTimeoutMs, robotReadIdleMs and pollIntervalMs must be above 0")
	}
	return cfg, nil
}

// decodeStrict reads JSON into v and refuses a key v doesn't have, so a misspelt or outdated file fails at once
// instead of being half read.
func decodeStrict(data []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func (c Settings) MQTT() MQTT {
	return MQTT{Broker: c.BrokerURL, Username: c.MQTTUsername, Password: c.MQTTPassword,
		BaseTopic: c.BaseTopic, DiscoveryPrefix: c.HAPrefix, ClientID: c.MQTTClientID}
}

// UseMQTT takes the broker and login as they are; a blank topic, prefix or client id keeps the one in use.
func (c *Settings) UseMQTT(s MQTT) {
	c.BrokerURL, c.MQTTUsername, c.MQTTPassword = s.Broker, s.Username, s.Password
	c.BaseTopic = cmp.Or(s.BaseTopic, c.BaseTopic)
	c.HAPrefix = cmp.Or(s.DiscoveryPrefix, c.HAPrefix)
	c.MQTTClientID = cmp.Or(s.ClientID, c.MQTTClientID)
}

// ReadSavedMQTT reads the MQTT settings saved from the web page as they are in the file.
func ReadSavedMQTT(path string) (MQTT, error) {
	var saved MQTT
	if path == "" {
		return saved, errors.New("there is no file for saved MQTT settings")
	}
	file, err := os.ReadFile(path)
	if err == nil {
		err = decodeStrict(file, &saved)
	}
	return saved, err
}

// SaveMQTT writes the MQTT settings from the web page, readable by this program only (they hold the password).
func SaveMQTT(path string, s MQTT) error {
	if path == "" {
		return errors.New("there is no file for saved MQTT settings")
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return safefile.Write(path, data, 0o600)
}

// cleanID keeps a-z and 0-9 (lowercased) and turns everything else into _, for MQTT topics and entity ids.
func cleanID(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return '_'
	}, strings.ToLower(s))
}
