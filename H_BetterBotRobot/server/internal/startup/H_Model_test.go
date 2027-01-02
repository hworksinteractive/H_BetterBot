package startup

import (
	"os"
	"path/filepath"
	"testing"
)

// factoryFiles makes a robot's factory folder; an empty text leaves that file out.
func factoryFiles(t *testing.T, name, serial string) string {
	t.Helper()
	dir := t.TempDir()
	for file, text := range map[string]string{"model": name, "sn": serial} {
		if text == "" {
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestWhichRobotThisIs(t *testing.T) {
	for _, c := range []struct {
		name, model, serial, label, mcuFile string
	}{
		{"our S20", "W-S20\n", "SU3123\n", "S20", "s20_mcu_param.json"},
		{"S20 Pro", "W-S20PRO\n", "", "S20", "s20_mcu_param.json"},
		{"S20 Mini", "W-S20MINI\n", "", "S20", "s20mini_mcu_param.json"},
		{"S10", "W-S10\n", "", "S10", "s10_mcu_param.json"},
		{"S10 Plus", "W-S10PLUS", "", "S10", "s10_mcu_param.json"},
		{"the model file wins over the serial number", "W-S20\n", "SU1123\n", "S20", "s20_mcu_param.json"},
		{"S10 without a model file", "", "SU1123\n", "S10", "s10_mcu_param.json"},
		{"S20 Mini without a model file", "", "SU5123\n", "S20", "s20mini_mcu_param.json"},
		{"another robot of theirs", "S-K20\n", "SU1123\n", "S20", "s20_mcu_param.json"},
		{"a serial number we don't know", "", "XX", "S20", "s20_mcu_param.json"},
		{"no factory files", "", "", "S20", "s20_mcu_param.json"},
	} {
		got := readModel(factoryFiles(t, c.model, c.serial))
		if got.label != c.label || got.mcuFile != c.mcuFile {
			t.Errorf("%s: %+v, want %s with %s", c.name, got, c.label, c.mcuFile)
		}
	}
}

// What a stick wrote up to 1.7.2, on every robot.
const oldStick = `,"deviceId":"switchbot_s20","deviceName":"SwitchBot S20"`

func TestNameIDAndWaterFileFollowTheModel(t *testing.T) {
	const mcu = "/opt/wlab/sweepbot/config/mcu/"
	for _, c := range []struct {
		what          string
		m             model
		config        string
		name, id, mcu string
	}{
		{"a new S20", s20, "", "SwitchBot S20", "switchbot_s20", mcu + "s20_mcu_param.json"},
		{"an S20 from before", s20, oldStick, "SwitchBot S20", "switchbot_s20", mcu + "s20_mcu_param.json"},
		{"a new S10", s10, "", "SwitchBot S10", "switchbot_s10", mcu + "s10_mcu_param.json"},
		{"an S10 from before keeps its id", s10, oldStick, "SwitchBot S10", "switchbot_s20", mcu + "s10_mcu_param.json"},
		{"an own name stays", s10, `,"deviceName":"Kitchen","mcuParamPath":"/x.json"`, "Kitchen", "switchbot_s10", "/x.json"},
	} {
		got, err := read(configWith(t, "", c.config), c.m)
		if err != nil {
			t.Errorf("%s: %v", c.what, err)
			continue
		}
		if got.RobotName != c.name || got.DeviceID != c.id || got.MCUParamPath != c.mcu || got.Model != c.m.label {
			t.Errorf("%s: %q %q %q %q", c.what, got.RobotName, got.DeviceID, got.MCUParamPath, got.Model)
		}
		if got.MQTTClientID != "hbetterbot-"+c.id {
			t.Errorf("%s: client id %q", c.what, got.MQTTClientID)
		}
	}
}
