package homeassistant

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/bot"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/passes"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/safefile"
)

// pumpChangeTime is longer than a change of the pump table ever takes, its way back included.
const pumpChangeTime = 5 * time.Minute

// CleanMode is the mode last read from the robot, a change just sent standing in until the robot reports it.
// Before the first read it is the default the apps show.
func (h *Hub) CleanMode() bot.CleanMode {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.mode
}

// Passes is what a clean runs: the passes above 2 while the robot's mode says 2, else the mode's own 1 or 2.
func (h *Hub) Passes() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.custom > 0 && h.mode.Times == bot.RobotPassesMax {
		return h.custom
	}
	return h.mode.Times
}

// SetCleanMode puts a whole mode on the robot (the web page).
func (h *Hub) SetCleanMode(m bot.CleanMode) error {
	if err := h.wholeModeAllowed(); err != nil {
		return err
	}
	return h.setMode(func(bot.CleanMode) bot.CleanMode { return m }, 0)
}

// SetCleanModePasses puts a whole mode and its passes on the robot: it gets 2 at most, the rest is kept here.
func (h *Hub) SetCleanModePasses(m bot.CleanMode, n int) error {
	if n < 1 || n > bot.PassesMax {
		return fmt.Errorf("passes %d is outside 1-%d", n, bot.PassesMax)
	}
	if err := h.wholeModeAllowed(); err != nil {
		return err
	}
	return h.setMode(func(bot.CleanMode) bot.CleanMode { return m }, n)
}

// wholeModeAllowed refuses a whole mode sent before the robot's own was read: it was built on the default and
// would overwrite what the robot is set to. The refusal reads the mode, so the next try goes through.
func (h *Hub) wholeModeAllowed() error {
	h.mu.Lock()
	known := h.known
	h.mu.Unlock()
	if known {
		return nil
	}
	if _, err := h.knownMode(); err != nil {
		return err
	}
	return errors.New("the robot's clean mode has only just been read: check it and set it again")
}

// setMode is the one way a mode change reaches the robot. change builds the new mode on the robot's own, which is
// read first while it isn't known (no read, no change); passes 1 - 5 sets the passes too, 0 leaves them. One change
// at a time, so two made together (the web page and Home Assistant) never undo each other.
func (h *Hub) setMode(change func(bot.CleanMode) bot.CleanMode, passes int) error {
	h.modeMu.Lock()
	defer h.modeMu.Unlock()
	cur, err := h.knownMode()
	if err != nil {
		return err
	}
	m := change(cur)
	if passes > 0 {
		m.Times = min(passes, bot.RobotPassesMax)
	}
	if err := bot.CheckModeWater(m, h.cfg.MCUParamPath); err != nil {
		return err
	}
	if err := h.api.StoreMode(m); err != nil {
		return fmt.Errorf("could not send the clean mode: %w", err)
	}
	h.modeWant.Sent(m) // before the cache: a poll in between keeps showing the change
	h.mu.Lock()
	h.mode = m
	customWas := h.custom
	if passes > 0 {
		h.custom = 0
		if passes > bot.RobotPassesMax {
			h.custom = passes
		}
	}
	custom := h.custom
	h.mu.Unlock()
	if custom != customWas {
		h.savePasses(custom)
	}
	h.sendState()
	return nil
}

// knownMode is the robot's mode, read from it while it hasn't been yet.
func (h *Hub) knownMode() (bot.CleanMode, error) {
	h.mu.Lock()
	m, known := h.mode, h.known
	h.mu.Unlock()
	if known {
		return m, nil
	}
	read, err := h.robot.ReadMode()
	if err != nil {
		return bot.CleanMode{}, fmt.Errorf("the robot's clean mode isn't known yet: %w", err)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.known {
		h.mode, h.known = read, true
	}
	return h.mode, nil
}

// syncMode takes the robot's own mode, so a change made in the SwitchBot app or before a restart shows here.
// Passes above 2 end once the robot no longer says 2.
func (h *Hub) syncMode() {
	read, err := h.robot.ReadMode()
	if err != nil {
		h.lg.Warn("could not read the clean mode", "err", err)
		return
	}
	m := h.modeWant.Show(read)
	h.mu.Lock()
	h.mode, h.known = m, true
	dropped := h.custom > 0 && m.Times != bot.RobotPassesMax
	if dropped {
		h.custom = 0
	}
	h.mu.Unlock()
	if dropped {
		h.savePasses(0)
	}
	h.lowerUntunedWater(read)
}

// lowerUntunedWater puts a stored Very high or Custom back to High once the pump table can't be trusted with it: a
// firmware update or reset brings the stock table back, whose entry 5 squirts 1.2 s every 6 s, and runs started from
// the SwitchBot app or its schedules use the stored level without our checks.
func (h *Hub) lowerUntunedWater(read bot.CleanMode) {
	if read.WaterLevel <= 3 || !h.api.Ready() {
		return
	}
	now := time.Now().UnixNano()
	if last := h.waterChecked.Load(); now-last < int64(time.Minute) || !h.waterChecked.CompareAndSwap(last, now) {
		return
	}
	refused := bot.CheckWaterLevel(read.WaterLevel, h.cfg.MCUParamPath)
	if refused == nil {
		return
	}
	// a table being changed is marked pending as well, for a minute or two; only a change cut short leaves an old mark
	if mark, err := os.Stat(bot.PumpPendingPath(h.cfg.MCUParamPath)); err == nil && time.Since(mark.ModTime()).Abs() < pumpChangeTime {
		return
	}
	if err := h.setMode(func(m bot.CleanMode) bot.CleanMode { m.WaterLevel = 3; return m }, 0); err != nil {
		h.lg.Warn("could not lower the stored water level", "err", err)
		return
	}
	h.lg.Warn("stored water level lowered to High", "why", refused)
}

// start begins a clean in the robot's mode, never the default: the mode is read first while it isn't known.
func (h *Hub) start(t passes.Target) error {
	if _, err := h.knownMode(); err != nil {
		return err
	}
	mode, n := h.CleanMode(), h.Passes()
	switch {
	case h.Clean != nil:
		return h.Clean(t, mode, n)
	case len(t.Rooms) > 0:
		return h.api.CleanRooms(t.Rooms, mode)
	case len(t.Areas) > 0:
		return h.api.CleanAreas(t.Areas, mode)
	default:
		return h.api.CleanWholeMap(mode)
	}
}

// savedPasses reads the passes above 2 kept from before; anything else counts as none.
func savedPasses(path string) int {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || n <= bot.RobotPassesMax || n > bot.PassesMax {
		return 0
	}
	return n
}

func (h *Hub) savePasses(n int) {
	if h.cfg.PassesPath == "" {
		return
	}
	var err error
	if n > 0 {
		err = safefile.Write(h.cfg.PassesPath, []byte(strconv.Itoa(n)+"\n"), 0o644)
	} else {
		err = safefile.Remove(h.cfg.PassesPath)
	}
	if err != nil {
		h.lg.Warn("could not save the passes", "err", err)
	}
}
