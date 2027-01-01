package httpapi

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/robotsettings"
)

// sentSettings is the local cloud: what the robot was sent, by property.
type sentSettings map[int]any

func (s sentSettings) Put(id int, v any) error { s[id] = v; return nil }

func (s sentSettings) Int(id, def int) int {
	if v, ok := s[id].(int); ok {
		return v
	}
	return def
}

func (s sentSettings) Bool(id int, def bool) bool {
	if v, ok := s[id].(bool); ok {
		return v
	}
	return def
}

// The robot's file as it is (values made up): the secrets in it must never come out.
const settingsFile = `{"is_dust_collection_enable": true, "smart_drying_mode": 4, "auto_dust_collection_freq": 45, "carpet_clean_mode": 1, "is_enable_key": true, "volume": 60,
	"wifi_data": {"passwd": "secret-pass", "ssid": "home"}, "bind_data": {"key_file": "/data/bind/certs/private.key"}}`

func TestRobotSettings(t *testing.T) {
	file := filepath.Join(t.TempDir(), "setting.json")
	if err := os.WriteFile(file, []byte(settingsFile), 0o600); err != nil {
		t.Fatal(err)
	}
	cloudOff, sent := false, sentSettings{}
	srv, d := newRigWith(t, func(d *Parts) {
		d.Settings = &robotsettings.Robot{File: file, Local: sent, CloudOff: func() bool { return cloudOff }}
	})
	token := signedIn(t, d)
	read := func() map[string]RobotSetting {
		t.Helper()
		rec := ask(srv, "GET", "/api/robot/settings", "", token)
		var list []RobotSetting
		if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list) != 6 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		for _, secret := range []string{"secret-pass", "private.key", "ssid"} {
			if strings.Contains(rec.Body.String(), secret) {
				t.Fatalf("%s came out", secret)
			}
		}
		out := map[string]RobotSetting{}
		for _, s := range list {
			out[s.Key] = s
		}
		return out
	}
	change := func(key, body string) int { return ask(srv, "PUT", "/api/robot/settings/"+key, body, token).Code }

	now := read()
	if s := now["auto_empty"]; !s.On || !s.Locked || s.Name != "Auto-Empty Dust" || s.Kind != "toggle" {
		t.Errorf("auto empty %+v", s)
	}
	if s := now["dry_duration"]; s.Value != "4 h" || len(s.Options) != 3 {
		t.Errorf("drying %+v", s)
	}
	if s := now["dust_freq"]; s.Value != "45 min" || len(s.Options) != 4 || s.Options[3].Value != 45 {
		t.Errorf("a value of the robot's own %+v", s)
	}
	if s := now["volume"]; s.Number != 60 || s.Max != 100 || now["child_lock"].On {
		t.Errorf("volume %+v, child lock %+v", s, now["child_lock"])
	}
	if code := change("volume", `{"value":20}`); code != http.StatusConflict || len(sent) != 0 {
		t.Errorf("with the SwitchBot cloud on: %d, sent %v", code, sent)
	}

	cloudOff = true
	for _, c := range []struct {
		key, body string
		want      int
	}{
		{"child_lock", `{"value":1}`, http.StatusOK},
		{"dry_duration", `{"value":2}`, http.StatusOK},
		{"dry_duration", `{"value":7}`, http.StatusBadRequest},
		{"volume", `{"value":101}`, http.StatusBadRequest},
		{"volume", `{"level":1}`, http.StatusBadRequest},
		{"wifi_data", `{"value":1}`, http.StatusNotFound},
	} {
		if code := change(c.key, c.body); code != c.want {
			t.Errorf("%s %s: %d, want %d", c.key, c.body, code, c.want)
		}
	}
	if now := read(); !now["child_lock"].On || now["dry_duration"].Value != "2 h" || now["volume"].Number != 60 || now["volume"].Locked {
		t.Errorf("after the changes: %+v", now)
	}
	if len(sent) != 2 || sent[1057] != false || sent[1069] != 2 {
		t.Errorf("sent %v", sent)
	}
}
