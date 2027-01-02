package startup

import (
	"os"
	"path/filepath"
	"strings"
)

// model is what differs between the robots this program knows.
type model struct {
	label   string // on screen and in Home Assistant
	id      string // the device id of a new install
	mcuFile string // the motor and pump settings the robot loads, under config/mcu
}

var (
	s10 = model{"S10", "switchbot_s10", "s10_mcu_param.json"}
	s20 = model{"S20", "switchbot_s20", "s20_mcu_param.json"}

	// The names and files of SwitchBot's own start script (setup.sh, firmware 1.1.074). We have only an S20.
	models = map[string]model{
		"W-S10":     s10,
		"W-S10PLUS": s10,
		"W-S20":     s20,
		"W-S20PRO":  s20,
		"W-S20MINI": {"S20", "switchbot_s20", "s20mini_mcu_param.json"},
	}
	// Without a model file that script goes by the serial number's first three characters.
	serials = map[string]model{
		"SU1": s10,
		"SU2": s10,
		"SU3": s20,
		"SU4": s20,
		"SU5": models["W-S20MINI"],
	}
)

// readModel tells which robot this is from the factory files in dir; one it doesn't know is taken for an S20.
// The board's own name (/sys/devices/platform/hw_version/model) is no help: on our S20 it says W-S10PLUS.
func readModel(dir string) model {
	name, err := os.ReadFile(filepath.Join(dir, "model"))
	if err == nil {
		if m, ok := models[strings.TrimSpace(string(name))]; ok {
			return m
		}
		return s20
	}
	serial, _ := os.ReadFile(filepath.Join(dir, "sn"))
	if len(serial) >= 3 {
		if m, ok := serials[string(serial[:3])]; ok {
			return m
		}
	}
	return s20
}
