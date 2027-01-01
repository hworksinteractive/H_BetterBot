package homeassistant

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/bot"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/passes"
)

// the robot's own mode in the rig, and a suction other than its 3
var (
	rigMode   = bot.CleanMode{Type: "sweep", FanLevel: 3, WaterLevel: 1, Times: 2}
	otherFan  = bot.FanSpeeds[0]
	otherWant = func() bot.CleanMode { m := rigMode; m.FanLevel, _ = bot.FanSpeedFromLabel(otherFan); return m }()
)

// Before the robot's mode is read, a change of one part builds on the robot's own mode, never on the default the
// apps show. No read, no change.
func TestAChangeBeforeTheFirstReadKeepsTheRobotsMode(t *testing.T) {
	r := newRig(t)
	b := r.hub()
	if b.CleanMode() != bot.DefaultMode() {
		t.Fatalf("before any read: %+v", b.CleanMode())
	}
	b.fanSpeed(otherFan)
	if got := b.CleanMode(); got != otherWant {
		t.Fatalf("after a fan speed change before the first read: %+v, want %+v", got, otherWant)
	}
	if _, bodies := r.take(); len(bodies) != 1 {
		t.Fatalf("%d function API calls, want the one mode change", len(bodies))
	}

	r = newRig(t)
	r.answer("/cc/db/print_clean_mode", "")
	b = r.hub()
	b.fanSpeed(otherFan)
	if _, bodies := r.take(); len(bodies) != 0 || b.CleanMode() != bot.DefaultMode() {
		t.Errorf("a change went out with the robot's mode unread: %q", bodies)
	}
	if err := b.choices()[1].pick(bot.WaterLevelOptions[2]); err == nil || !strings.Contains(err.Error(), "isn't known yet") {
		t.Errorf("a water change with the mode unread: %v", err)
	}
}

// A whole mode sent before the robot's own was read was built on the default: refused once, and that refusal reads
// the mode, so the next try goes through.
func TestAWholeModeBeforeTheFirstReadIsRefusedOnce(t *testing.T) {
	r := newRig(t)
	b := r.hub()
	if err := b.SetCleanMode(bot.DefaultMode()); err == nil || !strings.Contains(err.Error(), "only just been read") {
		t.Fatalf("a whole mode before the first read: %v", err)
	}
	if b.CleanMode() != rigMode {
		t.Fatalf("the refusal did not read the mode: %+v", b.CleanMode())
	}
	if err := b.SetCleanModePasses(otherWant, 2); err != nil || b.CleanMode() != otherWant {
		t.Fatalf("the next try: %v, %+v", err, b.CleanMode())
	}
	if _, bodies := r.take(); len(bodies) != 1 {
		t.Fatalf("%d function API calls, want 1", len(bodies))
	}
	if err := b.SetCleanModePasses(otherWant, 0); err == nil {
		t.Error("0 passes taken")
	}
}

// A clean started before the first read runs in the robot's mode, not the default.
func TestACleanBeforeTheFirstReadRunsInTheRobotsMode(t *testing.T) {
	b := newRig(t).hub()
	var ran bot.CleanMode
	var times int
	b.Clean = func(_ passes.Target, m bot.CleanMode, n int) error { ran, times = m, n; return nil }
	b.command("start")
	if ran != rigMode || times != 2 {
		t.Fatalf("the clean ran in %+v, %d passes; want the robot's %+v, 2", ran, times, rigMode)
	}
}

// Two changes at the same time, from the web page and from Home Assistant, both land.
func TestTwoChangesAtOnceBothLand(t *testing.T) {
	r := newRig(t)
	b := r.hub()
	b.syncMode()
	r.mu.Lock()
	r.slow = 50 * time.Millisecond
	r.mu.Unlock()
	high, _ := bot.WaterLevelFromLabel(bot.WaterLevelOptions[2])
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); b.fanSpeed(otherFan) }()
	go func() { defer wg.Done(); b.choices()[1].pick(bot.WaterLevelOptions[2]) }()
	wg.Wait()
	want := otherWant
	want.WaterLevel = high
	if got := b.CleanMode(); got != want {
		t.Errorf("after both: %+v, want %+v", got, want)
	}
}
