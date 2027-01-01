package httpapi

import (
	"bytes"
	"errors"
	"fmt"
	"os"

	"github.com/go-fuego/fuego"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/bot"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/device"
)

// PumpInstaller writes a new vendor pump table and makes the robot load it.
type PumpInstaller interface {
	InstallPumpTable(path string, content []byte, changed map[int]bot.PumpStep) error
	// PumpStuck: a change was left half done or the motor service is down, so
	// Restore original can't wait for the robot to report docked.
	PumpStuck(path string) bool
	// PumpNotice is a sentence about a change undone at start, or "".
	PumpNotice() string
}

// waterLevels describes every water level the robot offers right now, read
// from its pump table. Very high and Custom only exist once the extra levels
// are installed.
func waterLevels(d Parts) Water {
	steps, err := bot.ReadPumpTable(d.PumpTablePath)
	out := Water{
		Tuned:  err == nil && bot.PumpTableTuned(steps) && !bot.PumpChangePending(d.PumpTablePath),
		Levels: []WaterLevel{},
		Custom: CustomWater{
			MinOnMs: bot.CustomMinOnMs, MaxOnMs: bot.CustomMaxOnMs,
			MinOffMs: bot.CustomMinOffMs, MaxOffMs: bot.CustomMaxOffMs,
			MinTankMinutes: bot.MinTankMinutes,
			SquirtUnits:    bot.SquirtUnits, OpenUnitsPerSecond: bot.OpenUnitsPerSecond, TankUnits: bot.TankUnits,
		},
	}
	if d.Pump != nil {
		out.Notice = d.Pump.PumpNotice()
	}
	top := 3
	if out.Tuned {
		top = bot.CustomLevel
		out.Custom.Level = bot.CustomLevel
		out.Custom.OnMs, out.Custom.OffMs = steps[bot.CustomLevel].OnMs, steps[bot.CustomLevel].OffMs
	}
	for level := 1; level <= top; level++ {
		l := WaterLevel{Level: level, Label: bot.WaterLevelLabel(level)}
		if err == nil {
			l.OnMs, l.OffMs = steps[level].OnMs, steps[level].OffMs
		}
		out.Levels = append(out.Levels, l)
	}
	return out
}

// changePumpTable edits the given entries of the robot's pump table and has
// the robot load it. sweepbot restarts in the process, so this is refused
// unless the robot rests on the dock with nothing running.
func changePumpTable(d Parts, edits map[int]bot.PumpStep) (Water, error) {
	if d.Pump == nil || d.Docked == nil {
		return Water{}, errors.New("pump table changes are not available on this robot")
	}
	if !d.Docked() {
		return Water{}, fuego.ConflictError{Title: "Dock the robot first: the water settings can only change while it rests on the dock."}
	}
	if bot.PumpChangePending(d.PumpTablePath) {
		return Water{}, fuego.ConflictError{Title: "A change to the water settings was interrupted. Use Restore original first."}
	}
	raw, err := os.ReadFile(d.PumpTablePath)
	if err != nil {
		return Water{}, err
	}
	orig, err := os.ReadFile(d.PumpTablePath + ".orig")
	if errors.Is(err, os.ErrNotExist) {
		orig, err = nil, nil
	}
	if err != nil {
		return Water{}, err
	}
	if bot.CheckPumpTableKnown(raw, orig) != nil {
		return Water{}, fuego.ConflictError{Title: "This robot's water settings file is not one this app knows (another firmware?), so the extra water levels can't be changed."}
	}
	next, err := bot.EditPumpTable(raw, edits)
	if err != nil {
		return Water{}, err
	}
	if err := d.Pump.InstallPumpTable(d.PumpTablePath, next, edits); err != nil {
		if errors.Is(err, device.ErrPumpBusy) {
			return Water{}, fuego.ConflictError{Title: err.Error()}
		}
		return Water{}, err
	}
	if d.Logger != nil {
		d.Logger.Info("pump table changed", "entries", len(edits))
	}
	return waterLevels(d), nil
}

// restoreOriginalWater puts back the pump table the robot came with, kept as
// <name>.orig the first time the table was changed. A stored water level the
// stock table no longer offers is lowered to High so mop runs still start.
// It is the way out of a change left half done, so then it needs no dock.
func restoreOriginalWater(d Parts) (Water, error) {
	orig, err := os.ReadFile(d.PumpTablePath + ".orig")
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return waterLevels(d), nil // never changed: the original is what is installed
		}
		return Water{}, err
	}
	if _, err := bot.ParsePumpTable(orig); err != nil {
		return Water{}, fmt.Errorf("the saved original water settings are unreadable: %w", err)
	}
	pending := bot.PumpChangePending(d.PumpTablePath)
	if cur, err := os.ReadFile(d.PumpTablePath); err == nil && bytes.Equal(cur, orig) && !pending {
		return waterLevels(d), nil
	}
	if d.Pump == nil || d.Docked == nil {
		return Water{}, errors.New("pump table changes are not available on this robot")
	}
	if !d.Docked() && !d.Pump.PumpStuck(d.PumpTablePath) {
		return Water{}, fuego.ConflictError{Title: "Dock the robot first: the water settings can only change while it rests on the dock."}
	}
	if err := d.Pump.InstallPumpTable(d.PumpTablePath, orig, nil); err != nil {
		if errors.Is(err, device.ErrPumpBusy) {
			return Water{}, fuego.ConflictError{Title: err.Error()}
		}
		return Water{}, err
	}
	if d.MQTT != nil {
		if m := d.MQTT.CleanMode(); m.WaterLevel > 3 {
			m.WaterLevel = 3
			if err := d.MQTT.SetCleanMode(m); err != nil && d.Logger != nil {
				d.Logger.Warn("could not lower the stored water level after restoring the pump table", "err", err)
			}
		}
	}
	if d.Logger != nil {
		d.Logger.Info("original pump table restored")
	}
	return waterLevels(d), nil
}
