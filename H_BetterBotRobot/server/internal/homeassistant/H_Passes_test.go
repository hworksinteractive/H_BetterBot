package homeassistant

import (
	"os"
	"path/filepath"
	"testing"
)

// Passes above 2 are kept here and the robot gets 2; they count only while the robot's mode says 2, so a change
// in the SwitchBot app wins.
func TestPassesAboveTwo(t *testing.T) {
	r := newRig(t)
	r.cfg.PassesPath = filepath.Join(t.TempDir(), "passes")
	b := r.hub()
	b.syncMode()
	if err := b.choices()[2].pick("4"); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(r.cfg.PassesPath); string(data) != "4\n" || b.Passes() != 4 || b.CleanMode().Times != 2 {
		t.Fatalf("4 passes: file %q, passes %d, the robot's %d", data, b.Passes(), b.CleanMode().Times)
	}
	if err := b.choices()[2].pick("1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(r.cfg.PassesPath); !os.IsNotExist(err) || b.Passes() != 1 {
		t.Fatalf("back to 1: file %v, passes %d", err, b.Passes())
	}

	// kept from before, the robot set to once in the SwitchBot app meanwhile
	os.WriteFile(r.cfg.PassesPath, []byte("5\n"), 0o644)
	r.answer("/cc/db/print_clean_mode", `{"type":"sweep","fan_level":3,"water_level":1,"times":1}`+"\r\n# ")
	b = r.hub()
	b.syncMode()
	if _, err := os.Stat(r.cfg.PassesPath); b.Passes() != 1 || !os.IsNotExist(err) {
		t.Errorf("the robot on once: passes %d, file %v", b.Passes(), err)
	}
}

func TestABadPassesFileCountsAsNone(t *testing.T) {
	for _, content := range []string{"9", "2", "x", "", "-3"} {
		path := filepath.Join(t.TempDir(), "passes")
		os.WriteFile(path, []byte(content), 0o644)
		if n := savedPasses(path); n != 0 {
			t.Errorf("%q: %d", content, n)
		}
	}
	if savedPasses(filepath.Join(t.TempDir(), "missing")) != 0 || savedPasses("") != 0 {
		t.Error("no file")
	}
}
