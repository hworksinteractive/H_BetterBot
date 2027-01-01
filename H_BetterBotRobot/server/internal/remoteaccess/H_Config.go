// Package remoteaccess keeps the robot reachable from a relay server without
// opening anything on the home router: one outbound chisel tunnel that lets the
// relay reach this robot's web API and nothing else, plus the upload of
// finished cleaning runs to relays that keep a run history.
package remoteaccess

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"

	"github.com/jpillora/chisel/share/settings"
)

// File is the login file the relay hands out per robot (tunnel.json, 0600).
// A new file is picked up on the next connect, or at once after Agent.Wake.
type File struct {
	TunnelURL   string `json:"tunnelUrl"`
	User        string `json:"user"`
	Password    string `json:"password"`
	Remote      string `json:"remote"`
	Fingerprint string `json:"fingerprint"`
	// Base is where runs are uploaded; the tunnel URL without "/tunnel" if empty.
	Base string `json:"base,omitempty"`
	// RelayURL and RelayKey are the relay's public address and access key, for
	// the connect link the apps scan (only relays set up from a setup text).
	RelayURL string `json:"relayUrl,omitempty"`
	RelayKey string `json:"relayKey,omitempty"`
}

// ErrNoFile means remote access is not set up on this robot.
var ErrNoFile = errors.New("not set up (no login file)")

// Load reads and checks the login file. The remote must be a reverse forward
// to a loopback port: that port is the only address the tunnel will ever dial.
func Load(path string) (File, *settings.Remote, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return File{}, nil, ErrNoFile
	}
	if err != nil {
		return File{}, nil, err
	}
	return parse(data)
}

// parse checks the login file's content.
func parse(data []byte) (File, *settings.Remote, error) {
	var f File
	if err := json.Unmarshal(data, &f); err != nil {
		return f, nil, fmt.Errorf("login file: %w", err)
	}
	if f.User == "" || f.Password == "" {
		return f, nil, errors.New("login file: user and password are required")
	}
	if err := checkURL(f.TunnelURL); err != nil {
		return f, nil, fmt.Errorf("login file tunnelUrl: %w", err)
	}
	if f.Base == "" {
		f.Base = strings.TrimSuffix(strings.TrimRight(f.TunnelURL, "/"), "/tunnel")
	}
	f.Base = strings.TrimRight(f.Base, "/")
	if err := checkURL(f.Base); err != nil {
		return f, nil, fmt.Errorf("login file base: %w", err)
	}
	// Without a pinned key any server that answers on that URL would get the tunnel.
	if fp, err := base64.StdEncoding.DecodeString(f.Fingerprint); err != nil || len(fp) != 32 {
		return f, nil, errors.New("login file: fingerprint must be the server's SHA256 key fingerprint (44 characters)")
	}
	r, err := settings.DecodeRemote(f.Remote)
	if err != nil {
		return f, nil, fmt.Errorf("login file remote: %w", err)
	}
	if !r.Reverse || r.Socks || r.UDPSocks || r.Stdio || r.RemoteProto != "tcp" {
		return f, nil, fmt.Errorf("login file remote %q: must be a reverse TCP forward (R:...)", f.Remote)
	}
	if ip := net.ParseIP(r.RemoteHost); ip == nil || !ip.IsLoopback() {
		return f, nil, fmt.Errorf("login file remote %q: the robot side must be a 127.0.0.1 port", f.Remote)
	}
	return f, r, nil
}

// checkURL allows https, and plain http only to this machine (tests).
func checkURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	switch {
	case u.Host == "":
		return errors.New("no host")
	case u.Scheme == "https":
		return nil
	case u.Scheme == "http" && isLoopbackHost(u.Hostname()):
		return nil
	}
	return errors.New("must be https")
}

func isLoopbackHost(h string) bool {
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}
