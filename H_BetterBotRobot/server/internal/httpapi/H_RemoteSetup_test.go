package httpapi

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/remoteaccess"
)

// The System page takes a relay's setup text, shows the connect link with the
// relay in it, and turns remote access off again.
func TestRemoteSetupFromTheSystemPage(t *testing.T) {
	tunnel := filepath.Join(t.TempDir(), "tunnel.json")
	agent := &remoteaccess.Agent{Path: tunnel, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	srv, d := newRigWith(t, func(d *Parts) {
		d.Remote, d.TunnelPath, d.RobotName = agent, tunnel, "S20"
	})
	token := signedIn(t, d)
	key := strings.Repeat("ab", 32)
	data, _ := json.Marshal(map[string]any{
		"v": 1, "relayUrl": "https://relay.example.com", "relayKey": key,
		"tunnelUrl": "https://relay.example.com/tunnel", "user": "robot", "password": strings.Repeat("cd", 32),
		"remote": "R:0.0.0.0:41000:127.0.0.1:8080", "fingerprint": base64.StdEncoding.EncodeToString(make([]byte, 32)),
	})
	text := remoteaccess.SetupPrefix + base64.RawURLEncoding.EncodeToString(data)

	body, _ := json.Marshal(AwaySetup{Text: "not a setup text"})
	if rec := call(t, srv.Mux, "POST", "/api/home/away/setup", string(body), token); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad text: got %d", rec.Code)
	}
	// A text that would tunnel to another port on the robot (its control port) is refused.
	other, _ := json.Marshal(map[string]any{
		"v": 1, "relayUrl": "https://relay.example.com", "relayKey": key,
		"tunnelUrl": "https://relay.example.com/tunnel", "user": "robot", "password": strings.Repeat("cd", 32),
		"remote": "R:0.0.0.0:41000:127.0.0.1:50000", "fingerprint": base64.StdEncoding.EncodeToString(make([]byte, 32)),
	})
	body, _ = json.Marshal(AwaySetup{Text: remoteaccess.SetupPrefix + base64.RawURLEncoding.EncodeToString(other)})
	if rec := call(t, srv.Mux, "POST", "/api/home/away/setup", string(body), token); rec.Code != http.StatusBadRequest {
		t.Fatalf("a tunnel to port 50000: got %d, want 400", rec.Code)
	}
	if _, err := os.Stat(tunnel); !os.IsNotExist(err) {
		t.Fatal("a refused setup text left a login file")
	}

	body, _ = json.Marshal(AwaySetup{Text: text})
	if rec := call(t, srv.Mux, "POST", "/api/home/away/setup", string(body), token); rec.Code != http.StatusOK {
		t.Fatalf("setup: got %d %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(tunnel); err != nil {
		t.Fatalf("no login file after setup: %v", err)
	}

	rec := call(t, srv.Mux, "GET", "/api/home/away/link", "", token)
	var link AwayLink
	if err := json.Unmarshal(rec.Body.Bytes(), &link); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("connect link: %d %s", rec.Code, rec.Body)
	}
	u, err := url.Parse(link.Link)
	if err != nil || u.Scheme != "hbetterbot" || u.Query().Get("key") != key || u.Query().Get("remote") != "https://relay.example.com" ||
		!strings.HasPrefix(u.Query().Get("home"), "http://") || strings.Contains(link.Link, "password") {
		t.Fatalf("connect link %q", link.Link)
	}

	if rec := call(t, srv.Mux, "POST", "/api/home/away/off", "", token); rec.Code != http.StatusOK {
		t.Fatalf("off: got %d", rec.Code)
	}
	if _, err := os.Stat(tunnel); !os.IsNotExist(err) {
		t.Fatal("the login file is still there after turning remote access off")
	}
	rec = call(t, srv.Mux, "GET", "/api/home/away/link", "", token)
	var local AwayLink // a fresh value: remote is omitempty, decoding into link would keep the old one
	if err := json.Unmarshal(rec.Body.Bytes(), &local); err != nil || local.Remote != "" || strings.Contains(local.Link, "key=") {
		t.Fatalf("connect link without a relay: %q", local.Link)
	}
}
