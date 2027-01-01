package remoteaccess

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jpillora/chisel/share/settings"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/safefile"
)

// SetupPrefix starts the one-line setup text a relay prints for its robot.
const SetupPrefix = "HBB1."

// ParseSetup decodes a relay's setup text: the tunnel login (the tunnel.json
// fields) plus the relay's own address and key.
func ParseSetup(text string) (File, error) {
	text = strings.Join(strings.Fields(text), "")
	if !strings.HasPrefix(text, SetupPrefix) {
		return File{}, fmt.Errorf("that is not a relay setup text (it starts with %s)", SetupPrefix)
	}
	data, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(text, SetupPrefix))
	if err != nil {
		return File{}, errors.New("the setup text is damaged: copy it again in one piece")
	}
	var s struct {
		V int `json:"v"`
		File
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return File{}, errors.New("the setup text is damaged: copy it again in one piece")
	}
	if s.V != 1 {
		return File{}, fmt.Errorf("setup text version %d is not supported by this robot software", s.V)
	}
	if err := checkURL(s.RelayURL); err != nil {
		return File{}, fmt.Errorf("relay address: %w", err)
	}
	if k, err := hex.DecodeString(s.RelayKey); err != nil || len(k) < 16 {
		return File{}, errors.New("the relay key in the setup text is missing or too short")
	}
	return s.File, nil
}

// CheckTarget refuses a login whose tunnel would reach anything on the robot
// but its web API on webPort. A setup text comes from outside the robot, and a
// tunnel to another local port (the robot's control port, MQTT) would hand
// the relay a way in with no password in front.
func CheckTarget(f File, webPort string) error {
	r, err := settings.DecodeRemote(f.Remote)
	if err != nil {
		return fmt.Errorf("the tunnel in the setup text is unreadable: %w", err)
	}
	if r.RemotePort != webPort {
		return fmt.Errorf("the setup text points the tunnel at port %s, but this robot's web page is on port %s", r.RemotePort, webPort)
	}
	return nil
}

// Install checks a login file the way the agent will read it, then puts it in
// place (0600, replacing any older one).
func Install(path string, f File) error {
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	if _, _, err := parse(data); err != nil {
		return err
	}
	return safefile.Write(path, append(data, '\n'), 0o600)
}

// Remove turns remote access off by deleting the login file.
func Remove(path string) error { return safefile.Remove(path) }
