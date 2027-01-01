package bot

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// The mop water comes from a peristaltic pump the MCU pulses from a table in the
// vendor config (startup.Settings.MCUParamPath); water level N picks entry N (seen on the
// bus for 1, 2, 3 and 5). In the stock table High squirts less often than
// Medium and entries 4 / 5 are not mopping levels, so 4 and 5 are only allowed
// once the extra levels are installed. Entries 6 and 7 are the start-of-run
// soak and are never a water level.

type PumpStep struct {
	Duty  int `json:"duty"`
	OnMs  int `json:"open_time"`
	OffMs int `json:"close_time"`
}

// Share is the fraction of time the pump runs at this step.
func (s PumpStep) Share() float64 {
	if s.OnMs+s.OffMs <= 0 {
		return 0
	}
	return float64(s.OnMs) / float64(s.OnMs+s.OffMs)
}

// Water use, fitted to tank tests on a real S20: a full tank lasted about
// 3.5 min of mopping at 0.2 s every 3 s and about 2.25 min at 0.5 s every 2 s.
// The pump spends roughly the same water on spin-up whatever the squirt length,
// so how often it squirts matters more than how long each squirt lasts.
const (
	SquirtUnits        = 1.0  // water per squirt, however short
	OpenUnitsPerSecond = 0.84 // extra water per second the pump stays open
	TankUnits          = 77.0 // a full tank
)

// UnitsPerMinute is how fast a step uses water, in the units above.
func (s PumpStep) UnitsPerMinute() float64 {
	if s.OnMs+s.OffMs <= 0 {
		return 0
	}
	squirts := 60000 / float64(s.OnMs+s.OffMs)
	return squirts * (SquirtUnits + OpenUnitsPerSecond*float64(s.OnMs)/1000)
}

// TankMinutes estimates how many minutes of mopping a full tank lasts.
func (s PumpStep) TankMinutes() float64 {
	if r := s.UnitsPerMinute(); r > 0 {
		return TankUnits / r
	}
	return 0
}

const (
	maxPumpDuty = 200 // the vendor's own drive strength for every level

	// CustomLevel is the water level whose table entry the user sets directly.
	CustomLevel = 5
	// Custom limits. No setting may be wetter than DefaultCustomStep, the
	// wettest step we mop with ourselves (a full tank in about 7 minutes).
	CustomMinOnMs  = 100
	CustomMaxOnMs  = 1000
	CustomMinOffMs = 6000
	CustomMaxOffMs = 60000
)

var (
	ErrPumpTable   = errors.New("needs the extra water levels installed on the robot")
	ErrPumpUnknown = errors.New("this robot's water settings file is not one this app knows (another firmware?), so the extra water levels can't be changed")
	errNoPumpData  = errors.New("no peristaltic pump table")

	// KnownStockPumpTables are the sha256 of the stock MCU files we have read,
	// with the firmware they came with. Tuning edits only these, or our own
	// edit of one.
	KnownStockPumpTables = map[string]string{
		"64bf2ee98b23fba47f6a66d1e2b02d494ac0deb45fd00bc4adb24852827c5e28": "1.1.074",
	}

	// ExtraLevels is what "install the extra water levels" writes: High and
	// Very high become real steps up from Medium, Custom starts at 0.2 s every 6 s.
	ExtraLevels = map[int]PumpStep{
		3:           {Duty: maxPumpDuty, OnMs: 200, OffMs: 10000},
		4:           {Duty: maxPumpDuty, OnMs: 200, OffMs: 8000},
		CustomLevel: DefaultCustomStep,
	}
	DefaultCustomStep = PumpStep{Duty: maxPumpDuty, OnMs: 200, OffMs: 6000}

	// MinTankMinutes is the wettest any level may be, as tank time.
	MinTankMinutes = DefaultCustomStep.TankMinutes()
)

func ReadPumpTable(path string) ([]PumpStep, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ParsePumpTable(data)
}

func ParsePumpTable(data []byte) ([]PumpStep, error) {
	var f struct {
		MCUParams []struct {
			Peristaltic struct {
				Param []PumpStep `json:"param"`
			} `json:"peristaltic_pump"`
		} `json:"mcu_params"`
	}
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, err
	}
	if len(f.MCUParams) == 0 || len(f.MCUParams[0].Peristaltic.Param) < 6 {
		return nil, errNoPumpData
	}
	return f.MCUParams[0].Peristaltic.Param, nil
}

// PumpTableTuned reports whether the extra levels are installed: High gives more
// water than Medium and Very high more than High, no level from Medium up drives
// the pump harder than stock or is wetter than the cap, and Custom is within its
// limits. The stock table fails: its entry 5 squirts 1.2 s every 6 s.
func PumpTableTuned(steps []PumpStep) bool {
	if len(steps) < 6 {
		return false
	}
	for i := 2; i <= CustomLevel; i++ {
		s := steps[i]
		if s.Duty <= 0 || s.Duty > maxPumpDuty || s.OnMs <= 0 || s.OffMs <= 0 {
			return false
		}
		if s.TankMinutes() < MinTankMinutes-1e-9 {
			return false
		}
		if i > 2 && i < CustomLevel && s.Share() <= steps[i-1].Share() {
			return false
		}
	}
	return ValidateCustom(steps[CustomLevel].OnMs, steps[CustomLevel].OffMs) == nil
}

// ValidateCustom checks a Custom step before it is written to the robot.
func ValidateCustom(onMs, offMs int) error {
	if onMs < CustomMinOnMs || onMs > CustomMaxOnMs {
		return fmt.Errorf("the squirt must be %.1f - %.1f s", float64(CustomMinOnMs)/1000, float64(CustomMaxOnMs)/1000)
	}
	if offMs < CustomMinOffMs || offMs > CustomMaxOffMs {
		return fmt.Errorf("the pause must be %d - %d s", CustomMinOffMs/1000, CustomMaxOffMs/1000)
	}
	if m := (PumpStep{OnMs: onMs, OffMs: offMs}).TankMinutes(); m < MinTankMinutes-1e-9 {
		return fmt.Errorf("too wet: a full tank would last about %.1f min of mopping, the limit is %.1f min; use a shorter squirt or a longer pause", m, MinTankMinutes)
	}
	return nil
}

var (
	pumpKeyRe = map[string]*regexp.Regexp{
		"duty":       regexp.MustCompile(`("duty"\s*:\s*)-?\d+`),
		"open_time":  regexp.MustCompile(`("open_time"\s*:\s*)-?\d+`),
		"close_time": regexp.MustCompile(`("close_time"\s*:\s*)-?\d+`),
	}
)

// PumpPendingPath is the marker that sits beside the table while a change is
// on its way in: it names the file before and after the change by sha256.
func PumpPendingPath(table string) string {
	return filepath.Join(filepath.Dir(table), "."+filepath.Base(table)+".pending")
}

// PumpChangePending reports a change that was not seen through. Very high and
// Custom stay off until Restore original or the next good change.
func PumpChangePending(table string) bool {
	_, err := os.Stat(PumpPendingPath(table))
	return err == nil
}

// FileSHA256 is the hex sha256 of a file's bytes, "" when it can't be read.
func FileSHA256(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return SHA256(data)
}

func SHA256(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// CheckPumpTableKnown allows a change only to a file we know: the stock file
// of a known firmware, or our own edit of it (orig = the saved stock copy,
// nil if there is none yet), where only entries 3 - 5 differ.
func CheckPumpTableKnown(cur, orig []byte) error {
	if _, ok := KnownStockPumpTables[SHA256(cur)]; ok {
		return nil
	}
	if orig == nil {
		return ErrPumpUnknown
	}
	if _, ok := KnownStockPumpTables[SHA256(orig)]; !ok {
		return ErrPumpUnknown
	}
	steps, err := ParsePumpTable(cur)
	if err != nil {
		return ErrPumpUnknown
	}
	ours := map[int]PumpStep{}
	for i := 3; i <= CustomLevel; i++ {
		ours[i] = steps[i]
	}
	if redone, err := EditPumpTable(orig, ours); err != nil || !bytes.Equal(redone, cur) {
		return ErrPumpUnknown
	}
	return nil
}

// checkPumpEdit is the last guard before a step is written: only entries 3 - 5,
// never harder than stock, never wetter than the cap.
func checkPumpEdit(idx int, s PumpStep) error {
	switch {
	case idx < 3 || idx > CustomLevel:
		return fmt.Errorf("pump table entry %d is not one we change", idx)
	case s.Duty < 1 || s.Duty > maxPumpDuty:
		return fmt.Errorf("pump table entry %d: duty %d is outside 1 - %d", idx, s.Duty, maxPumpDuty)
	case s.OnMs < CustomMinOnMs || s.OnMs > CustomMaxOnMs:
		return fmt.Errorf("pump table entry %d: open time %d ms is outside %d - %d", idx, s.OnMs, CustomMinOnMs, CustomMaxOnMs)
	case s.OffMs < CustomMinOffMs || s.OffMs > CustomMaxOffMs:
		return fmt.Errorf("pump table entry %d: close time %d ms is outside %d - %d", idx, s.OffMs, CustomMinOffMs, CustomMaxOffMs)
	case s.TankMinutes() < MinTankMinutes-1e-9:
		return fmt.Errorf("pump table entry %d is wetter than the cap", idx)
	}
	return nil
}

// EditPumpTable returns the vendor config with only the given entries changed.
// The file is edited in place as text so every other byte (other MCU settings,
// key order, number formatting) stays exactly as the vendor wrote it; the
// result is parsed again and compared before it is returned.
func EditPumpTable(raw []byte, edits map[int]PumpStep) ([]byte, error) {
	for idx, step := range edits {
		if err := checkPumpEdit(idx, step); err != nil {
			return nil, err
		}
	}
	before, err := ParsePumpTable(raw)
	if err != nil {
		return nil, err
	}
	s := string(raw)
	start := strings.Index(s, `"peristaltic_pump"`)
	if start < 0 {
		return nil, errNoPumpData
	}
	p := strings.Index(s[start:], `"param"`)
	if p < 0 {
		return nil, errNoPumpData
	}
	pos := start + p
	open := strings.IndexByte(s[pos:], '[')
	if open < 0 {
		return nil, errNoPumpData
	}
	pos += open + 1

	var out strings.Builder
	last := 0
	for idx := 0; idx < len(before); idx++ {
		objStart := strings.IndexByte(s[pos:], '{')
		if end := strings.IndexByte(s[pos:], ']'); objStart < 0 || (end >= 0 && end < objStart) {
			return nil, fmt.Errorf("pump table entry %d not found", idx)
		}
		objStart += pos
		objEnd := strings.IndexByte(s[objStart:], '}')
		if objEnd < 0 {
			return nil, fmt.Errorf("pump table entry %d is not closed", idx)
		}
		objEnd += objStart + 1
		if step, ok := edits[idx]; ok {
			obj := s[objStart:objEnd]
			for key, val := range map[string]int{"duty": step.Duty, "open_time": step.OnMs, "close_time": step.OffMs} {
				re := pumpKeyRe[key]
				if !re.MatchString(obj) {
					return nil, fmt.Errorf("pump table entry %d has no %s", idx, key)
				}
				v := strconv.Itoa(val)
				obj = re.ReplaceAllString(obj, "${1}"+v)
			}
			out.WriteString(s[last:objStart])
			out.WriteString(obj)
			last = objEnd
		}
		pos = objEnd
	}
	out.WriteString(s[last:])
	result := []byte(out.String())

	after, err := ParsePumpTable(result)
	if err != nil {
		return nil, fmt.Errorf("edited pump table does not parse: %w", err)
	}
	if len(after) != len(before) {
		return nil, errors.New("edited pump table changed length")
	}
	for i := range before {
		want := before[i]
		if e, ok := edits[i]; ok {
			want = e
		}
		if after[i] != want {
			return nil, fmt.Errorf("pump table entry %d did not come out as intended", i)
		}
	}
	return result, nil
}

// CheckModeWater checks a mode's water level; vacuum only never pumps, so a
// stored extra level never blocks switching to it.
func CheckModeWater(m CleanMode, path string) error {
	if m.Type == "sweep" {
		return nil
	}
	return CheckWaterLevel(m.WaterLevel, path)
}

// CheckWaterLevel refuses Very high and Custom unless the extra levels are installed.
func CheckWaterLevel(level int, path string) error {
	if level < 1 || level > 5 {
		return fmt.Errorf("water level %d is outside 1-5", level)
	}
	if level <= 3 {
		return nil
	}
	if PumpChangePending(path) {
		return fmt.Errorf("water level %d %w (a change to the water settings was interrupted: use Restore original)", level, ErrPumpTable)
	}
	steps, err := ReadPumpTable(path)
	if err != nil {
		return fmt.Errorf("water level %d %w (can't read it: %v)", level, ErrPumpTable, err)
	}
	if !PumpTableTuned(steps) {
		return fmt.Errorf("water level %d %w", level, ErrPumpTable)
	}
	return nil
}
