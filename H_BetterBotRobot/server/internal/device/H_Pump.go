package device

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/bot"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/safefile"
)

// The proof in H_PumpProof_test.go points these at fakes.
var (
	sweepbotUnit = "bringup.service" // runs sweepbot only; Restart=always
	sweepbotLog  = "/data/cache/log/sweepbot.log"
	pumpLoadWait = 30 * time.Second
	pumpStep     = func(string) {} // called after each step of a change
)

var (
	pumpMu       sync.Mutex
	pumpLoadedRe = regexp.MustCompile(`蠕动泵\s*(\d+)\s*档\s*duty:\s*(\d+),\s*open_time:\s*(\d+),\s*close_time:\s*(\d+)`)
	ErrPumpBusy  = errors.New("another pump table change is running")
	// The new table was not loaded; which of these follows says where the robot is now.
	ErrPumpReload      = errors.New("the robot did not load the new water settings; the previous ones are back")
	ErrPumpUnconfirmed = errors.New("the robot did not load the new water settings; the previous ones are back in place, but the robot has not confirmed loading them yet")
	ErrPumpRestore     = errors.New("the robot did not load the new water settings, and putting the previous ones back failed too: use Restore original")
)

const (
	pumpNoticeRestored = "The last change to the water settings was interrupted, so the robot went back to the settings it had before."
	pumpNoticeLeft     = "A change to the water settings was interrupted and the file is not one this app expects. Use Restore original to put the robot's own settings back."
)

// InstallPumpTable writes a new vendor MCU config and restarts sweepbot, the
// process that loads it. The first file is kept as <name>.orig and the
// current one as .<name>.prev; if sweepbot does not report every changed
// entry within pumpLoadWait the previous file is restored and loaded again.
// A marker beside the table (bot.PumpPendingPath) lives from just before
// the new file goes in until it is known to be loaded, so a change cut short
// by a crash or power cut is undone at the next start (RecoverPumpTable).
// Callers must only do this while the robot is docked and idle: sweepbot
// drives the motors and is restarted.
func (s *System) InstallPumpTable(path string, content []byte, changed map[int]bot.PumpStep) error {
	if !pumpMu.TryLock() {
		return ErrPumpBusy
	}
	defer pumpMu.Unlock()

	dir, base := filepath.Dir(path), filepath.Base(path)
	orig := filepath.Join(dir, base+".orig")
	prev := filepath.Join(dir, "."+base+".prev")
	next := filepath.Join(dir, "."+base+".new")
	marker := bot.PumpPendingPath(path)

	cur, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp("", "mcu-param-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(content); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}

	type step struct {
		name string
		cmd  []string
	}
	var steps []step
	if !exists(orig) {
		// the only copy of the robot's own table: whole on the disk before it gets its name
		steps = []step{
			{"orig copy", []string{"sudo", "cp", path, next}},
			{"orig sync", []string{"sync"}},
			{"orig", []string{"sudo", "mv", next, orig}},
		}
	}
	steps = append(steps,
		step{"prev", []string{"sudo", "cp", "-p", path, prev}},
		step{"new", []string{"sudo", "install", "-o", "root", "-g", "root", "-m", "0644", tmp.Name(), next}},
		step{"sync", []string{"sync"}},
	)
	for _, st := range steps {
		if err := runCmd(st.cmd[0], st.cmd[1:]...); err != nil {
			return err
		}
		pumpStep(st.name)
	}
	if err := safefile.Write(marker, []byte("old="+bot.SHA256(cur)+"\nnew="+bot.SHA256(content)+"\n"), 0o644); err != nil {
		return err
	}
	pumpStep("marker")
	if err := runCmd("sudo", "mv", "-f", next, path); err != nil {
		safefile.Remove(marker) // nothing was replaced
		return err
	}
	pumpStep("mv")
	s.lg.Info("pump table written, restarting sweepbot", "path", path, "changed", len(changed))

	if err := reloadSweepbot(changed); err != nil {
		s.lg.Warn("pump table not loaded, restoring the previous one", "err", err)
		if rerr := putPumpTableBack(prev, next, path); rerr != nil {
			return fmt.Errorf("%w (%v; restoring: %v)", ErrPumpRestore, err, rerr)
		}
		// The marker stays until the old table is seen loaded: while it is there,
		// Restore original works without the robot reporting docked.
		if rerr := reloadSweepbot(nil); rerr != nil {
			return fmt.Errorf("%w (%v)", ErrPumpUnconfirmed, err)
		}
		safefile.Remove(marker)
		return fmt.Errorf("%w (%v)", ErrPumpReload, err)
	}
	pumpStep("loaded")
	if err := safefile.Remove(marker); err != nil {
		s.lg.Warn("could not remove the pump change marker", "err", err)
	}
	s.setPumpNotice("")
	return nil
}

// putPumpTableBack installs prev over path the same way a change goes in.
func putPumpTableBack(prev, next, path string) error {
	if err := runCmd("sudo", "cp", "-p", prev, next); err != nil {
		return err
	}
	pumpStep("back-copy")
	if err := runCmd("sync"); err != nil {
		return err
	}
	if err := runCmd("sudo", "mv", "-f", next, path); err != nil {
		return err
	}
	pumpStep("back-mv")
	return runCmd("sync")
}

type pumpRecovery int

const (
	pumpClear   pumpRecovery = iota // the file is still the old one: only the marker goes
	pumpRestore                     // the new file is in: put the saved previous one back
	pumpLeave                       // a file we can't place: write nothing, keep the marker
)

// decidePumpRecovery picks what start-up does with a marker left behind, from
// the marker's old / new sha256 and the sha256 of the table and of .prev now.
func decidePumpRecovery(before, after, cur, prev string) pumpRecovery {
	switch {
	case before == "" || after == "":
		return pumpLeave
	case cur == before:
		return pumpClear
	case cur == after && prev == before:
		return pumpRestore
	}
	return pumpLeave
}

func parsePumpMarker(data []byte) (before, after string) {
	for _, line := range strings.Split(string(data), "\n") {
		if v, ok := strings.CutPrefix(line, "old="); ok {
			before = strings.TrimSpace(v)
		}
		if v, ok := strings.CutPrefix(line, "new="); ok {
			after = strings.TrimSpace(v)
		}
	}
	return before, after
}

// RecoverPumpTable runs once at start, before anything can start a clean. A
// change that was cut short is undone on disk only: no service is restarted
// (the robot may be cleaning), sweepbot reads the file at its own next start.
// A file it can't place is left alone, with the marker, so the extra levels
// stay off and Restore original works without the dock.
func (s *System) RecoverPumpTable(path string) {
	data, err := os.ReadFile(bot.PumpPendingPath(path))
	if err != nil {
		return
	}
	dir, base := filepath.Dir(path), filepath.Base(path)
	prev := filepath.Join(dir, "."+base+".prev")
	next := filepath.Join(dir, "."+base+".new")
	before, after := parsePumpMarker(data)
	switch decidePumpRecovery(before, after, bot.FileSHA256(path), bot.FileSHA256(prev)) {
	case pumpClear:
		safefile.Remove(bot.PumpPendingPath(path))
		s.lg.Info("an interrupted pump table change never reached the file; nothing to undo")
	case pumpRestore:
		if err := putPumpTableBack(prev, next, path); err != nil {
			s.setPumpNotice(pumpNoticeLeft)
			s.lg.Error("could not undo an interrupted pump table change", "err", err)
			return
		}
		safefile.Remove(bot.PumpPendingPath(path))
		s.setPumpNotice(pumpNoticeRestored)
		s.lg.Warn("an interrupted pump table change was undone; sweepbot loads the previous table at its next start")
	default:
		s.setPumpNotice(pumpNoticeLeft)
		s.lg.Error("a pump table change was interrupted and the file matches neither side; left as it is")
	}
}

// PumpStuck reports that Restore original may skip the docked check: a change
// was left half done, or sweepbot is not running. A crash loop shows sweepbot
// only part of the time, so a few looks are taken.
func (s *System) PumpStuck(path string) bool {
	if bot.PumpChangePending(path) {
		return true
	}
	for i := 0; i < 5; i++ {
		if exec.Command("pidof", "sweepbot").Run() != nil {
			return true
		}
		time.Sleep(300 * time.Millisecond)
	}
	return false
}

// PumpNotice is what the user should hear about the last pump table change, or "".
func (s *System) PumpNotice() string {
	s.pumpNoticeMu.Lock()
	defer s.pumpNoticeMu.Unlock()
	return s.pumpNotice
}

func (s *System) setPumpNotice(n string) {
	s.pumpNoticeMu.Lock()
	s.pumpNotice = n
	s.pumpNoticeMu.Unlock()
}

// reloadSweepbot restarts sweepbot and waits until its log shows the pump
// table it loaded. With want set, every entry in it must match.
func reloadSweepbot(want map[int]bot.PumpStep) error {
	offset := logSize(sweepbotLog)
	if err := runCmd("sudo", "systemctl", "restart", sweepbotUnit); err != nil {
		return err
	}
	deadline := time.Now().Add(pumpLoadWait)
	for time.Now().Before(deadline) {
		time.Sleep(time.Second)
		loaded := loadedPumpSteps(readLogFrom(sweepbotLog, offset))
		if len(loaded) == 0 {
			continue
		}
		ok := true
		for slot, step := range want {
			if got, seen := loaded[slot]; !seen || got != step {
				ok = false
			}
		}
		if ok && exec.Command("pidof", "sweepbot").Run() == nil {
			return nil
		}
	}
	return fmt.Errorf("sweepbot did not report the pump table within %s", pumpLoadWait)
}

func logSize(path string) int64 {
	out, err := exec.Command("sudo", "stat", "-c", "%s", path).Output()
	if err != nil {
		return 0
	}
	n, _ := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
	return n
}

// readLogFrom returns what was appended after offset; a log that was rotated
// (now shorter than offset) is read from the start.
func readLogFrom(path string, offset int64) string {
	if logSize(path) < offset {
		offset = 0
	}
	out, err := exec.Command("sudo", "tail", "-c", "+"+strconv.FormatInt(offset+1, 10), path).Output()
	if err != nil {
		return ""
	}
	return string(out)
}

func loadedPumpSteps(log string) map[int]bot.PumpStep {
	steps := map[int]bot.PumpStep{}
	for _, m := range pumpLoadedRe.FindAllStringSubmatch(log, -1) {
		slot, _ := strconv.Atoi(m[1])
		duty, _ := strconv.Atoi(m[2])
		on, _ := strconv.Atoi(m[3])
		off, _ := strconv.Atoi(m[4])
		steps[slot] = bot.PumpStep{Duty: duty, OnMs: on, OffMs: off}
	}
	return steps
}
