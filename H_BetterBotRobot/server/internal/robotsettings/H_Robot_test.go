package robotsettings

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// robot is one whose settings file holds content, with the SwitchBot cloud off or on.
func robot(t *testing.T, content string, cloudOff bool) (*Robot, store) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "setting.json")
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	local := store{}
	return &Robot{File: file, Local: local, CloudOff: func() bool { return cloudOff }}, local
}

// values are the settings as they read, by key.
func values(t *testing.T, r *Robot) map[string]int {
	t.Helper()
	now, err := r.Read()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]int{}
	for _, c := range now {
		out[c.Setting.Key] = c.Value
	}
	return out
}

// The robot's own file, with values of every kind; the rest of it is nobody's business.
const onRobot = `{"is_dust_collection_enable": true, "is_ai_enabled": false, "is_enable_key": true, "smart_drying_mode": 4,
	"ai_aggresive_mode": true, "volume": 60, "wifi_data": {"passwd": "secret"}}`

func TestReadsTheRobotsOwnFile(t *testing.T) {
	r, _ := robot(t, onRobot, false)
	want := map[string]int{"auto_empty": 1, "ai_obstacle": 0, "child_lock": 0, "dry_duration": 4, "ai_mode": 1, "volume": 60}
	got := values(t, r)
	if len(got) != len(want) {
		t.Errorf("read %v, want only the ones in the file", got)
	}
	for key, v := range want {
		if got[key] != v {
			t.Errorf("%s reads %d, want %d", key, got[key], v)
		}
	}
	now, _ := r.Read()
	if !slices.IsSortedFunc(now, func(a, b Current) int { return place(a) - place(b) }) {
		t.Error("not in the list's order")
	}
}

func place(c Current) int {
	return slices.IndexFunc(List(), func(s Setting) bool { return s.Key == c.Setting.Key })
}

// With the cloud off a change shows at once, whatever the robot's file still says; with the cloud on what was set
// here once means nothing.
func TestAChangeHereCountsOnlyWithTheCloudOff(t *testing.T) {
	r, local := robot(t, onRobot, true)
	for key, v := range map[string]int{"child_lock": 1, "volume": 20, "dry_duration": 2} {
		if c, err := r.Set(key, v); err != nil || c.Value != v {
			t.Fatalf("%s: %v %v", key, c.Value, err)
		}
	}
	if got := values(t, r); got["child_lock"] != 1 || got["volume"] != 20 || got["dry_duration"] != 2 || got["auto_empty"] != 1 {
		t.Errorf("cloud off: %v", got)
	}
	if local[1057] != false {
		t.Errorf("child lock went out as %v", local[1057])
	}
	r.CloudOff = func() bool { return false }
	if got := values(t, r); got["child_lock"] != 0 || got["volume"] != 60 || got["dry_duration"] != 4 {
		t.Errorf("cloud on again: %v", got)
	}
}

func TestSetRefuses(t *testing.T) {
	on, sentOn := robot(t, onRobot, false)
	if _, err := on.Set("volume", 20); !errors.Is(err, ErrLocked) || len(sentOn) != 0 {
		t.Errorf("cloud on: %v, sent %v", err, sentOn)
	}
	off, sentOff := robot(t, onRobot, true)
	if _, err := off.Set("wifi_data", 1); !errors.Is(err, ErrUnknown) {
		t.Errorf("no such setting: %v", err)
	}
	if _, err := off.Set("dry_duration", 9); err == nil {
		t.Error("9 h of drying was taken")
	}
	if len(sentOff) != 0 {
		t.Errorf("a refused change went out: %v", sentOff)
	}
	off.Local = nil
	if _, err := off.Set("volume", 20); !errors.Is(err, ErrLocked) {
		t.Errorf("without the local cloud: %v", err)
	}
}

func TestAFileThatCannotBeRead(t *testing.T) {
	broken, _ := robot(t, `{"volume": `, true)
	missing := &Robot{File: filepath.Join(t.TempDir(), "none.json"), Local: store{}, CloudOff: func() bool { return true }}
	for _, r := range []*Robot{broken, missing} {
		if now, err := r.Read(); err == nil {
			t.Errorf("read %v", now)
		}
	}
}
