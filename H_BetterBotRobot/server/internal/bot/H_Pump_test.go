package bot

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const stockTable = `{"mcu_params":[{"device_name":"x","peristaltic_pump":{"control_mode":1,"param":[
{"duty":0,"open_time":0,"close_time":0},
{"duty":200,"open_time":200,"close_time":40000},
{"duty":200,"open_time":200,"close_time":30000},
{"duty":200,"open_time":200,"close_time":50000},
{"duty":200,"open_time":200,"close_time":40000},
{"duty":200,"open_time":1200,"close_time":6000},
{"duty":200,"open_time":1200,"close_time":1200},
{"duty":200,"open_time":1200,"close_time":1200}]}}]}`

func writeTable(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "s20_mcu_param.json")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func tunedTable() string {
	s := strings.Replace(stockTable, `{"duty":200,"open_time":200,"close_time":50000}`, `{"duty":200,"open_time":300,"close_time":20000}`, 1)
	s = strings.Replace(s, `{"duty":200,"open_time":200,"close_time":40000},
{"duty":200,"open_time":1200`, `{"duty":200,"open_time":400,"close_time":15000},
{"duty":200,"open_time":1200`, 1)
	return strings.Replace(s, `{"duty":200,"open_time":1200,"close_time":6000}`, `{"duty":200,"open_time":600,"close_time":11000}`, 1)
}

func TestCheckWaterLevel(t *testing.T) {
	stock := writeTable(t, stockTable)
	tuned := writeTable(t, tunedTable())
	missing := filepath.Join(t.TempDir(), "nope.json")

	steps, err := ReadPumpTable(tuned)
	if err != nil || !PumpTableTuned(steps) {
		t.Fatalf("tuned table not recognized: %v %+v", err, steps)
	}
	if steps[1] != (PumpStep{200, 200, 40000}) {
		t.Fatalf("level 1 changed: %+v", steps[1])
	}

	for level := 1; level <= 5; level++ {
		if err := CheckWaterLevel(level, tuned); err != nil {
			t.Errorf("tuned table, level %d: %v", level, err)
		}
	}
	for _, p := range []string{stock, missing, writeTable(t, `{"mcu_params":[]}`), writeTable(t, "not json")} {
		for level := 1; level <= 3; level++ {
			if err := CheckWaterLevel(level, p); err != nil {
				t.Errorf("%s level %d should not need the table: %v", p, level, err)
			}
		}
		for level := 4; level <= 5; level++ {
			if err := CheckWaterLevel(level, p); !errors.Is(err, ErrPumpTable) {
				t.Errorf("%s level %d: want ErrPumpTable, got %v", p, level, err)
			}
		}
	}
}

func TestPumpTableTunedRule(t *testing.T) {
	base := func(l3, l4, l5 PumpStep) []PumpStep {
		return []PumpStep{{0, 0, 0}, {200, 200, 40000}, {200, 200, 30000}, l3, l4, l5, {200, 1200, 1200}, {200, 1200, 1200}}
	}
	cases := []struct {
		name  string
		steps []PumpStep
		want  bool
	}{
		{"first tune", base(PumpStep{200, 300, 20000}, PumpStep{200, 400, 15000}, PumpStep{200, 600, 11000}), true},
		{"custom pause under 6 s", base(PumpStep{200, 300, 20000}, PumpStep{200, 400, 10000}, PumpStep{200, 600, 5000}), false},
		{"stock", base(PumpStep{200, 200, 50000}, PumpStep{200, 200, 40000}, PumpStep{200, 1200, 6000}), false},
		{"very high wetter than the cap", base(PumpStep{200, 300, 10000}, PumpStep{200, 500, 5000}, PumpStep{200, 200, 8000}), false},
		{"top too wet", base(PumpStep{200, 300, 10000}, PumpStep{200, 500, 5000}, PumpStep{200, 1000, 1500}), false},
		{"harder than stock", base(PumpStep{200, 300, 20000}, PumpStep{255, 400, 10000}, PumpStep{200, 600, 5000}), false},
		{"not rising", base(PumpStep{200, 300, 20000}, PumpStep{200, 300, 20000}, PumpStep{200, 600, 5000}), false},
		{"zero pause", base(PumpStep{200, 300, 20000}, PumpStep{200, 400, 0}, PumpStep{200, 600, 5000}), false},
		{"short table", []PumpStep{{0, 0, 0}, {200, 200, 40000}}, false},
		{"custom drier than very high", base(PumpStep{200, 200, 10000}, PumpStep{200, 200, 8000}, PumpStep{200, 100, 20000}), true},
	}
	for _, c := range cases {
		if got := PumpTableTuned(c.steps); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestWaterLevelOutsideOneToFiveIsAlwaysRefused(t *testing.T) {
	tuned := writeTable(t, tunedTable())
	for _, level := range []int{-1, 0, 6, 7, 99} {
		if err := CheckWaterLevel(level, tuned); err == nil {
			t.Errorf("level %d accepted on a tuned table (6 / 7 are the soak entries)", level)
		}
	}
}

// A vendor file formatted the way the robot ships it: spaces, newlines and
// other MCU settings around the table must survive an edit byte for byte.
const prettyTable = `{
  "mcu_params": [
    {
      "device_name": "x",
      "fan": { "param": [1.5, 2.0] },
      "peristaltic_pump": {
        "control_mode": 1,
        "param": [
          { "duty": 0, "open_time": 0, "close_time": 0 },
          { "duty": 200, "open_time": 200, "close_time": 40000 },
          { "duty": 200, "open_time": 200, "close_time": 30000 },
          { "duty": 200, "open_time": 200, "close_time": 50000 },
          { "duty": 200, "open_time": 200, "close_time": 40000 },
          { "duty": 200, "open_time": 1200, "close_time": 6000 },
          { "duty": 200, "open_time": 1200, "close_time": 1200 },
          { "duty": 200, "open_time": 1200, "close_time": 1200 }
        ]
      },
      "sewage_pump": { "param": [{ "duty": 170, "open_time": 1, "close_time": 2 }] }
    }
  ]
}`

func TestEditPumpTableChangesOnlyTheGivenEntries(t *testing.T) {
	out, err := EditPumpTable([]byte(prettyTable), map[int]PumpStep{5: {200, 300, 9000}})
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(prettyTable, `{ "duty": 200, "open_time": 1200, "close_time": 6000 }`, `{ "duty": 200, "open_time": 300, "close_time": 9000 }`, 1)
	if string(out) != want {
		t.Fatalf("unexpected edit:\n%s", out)
	}
}

func TestExtraLevelsTuneTheStockTable(t *testing.T) {
	out, err := EditPumpTable([]byte(stockTable), ExtraLevels)
	if err != nil {
		t.Fatal(err)
	}
	steps, err := ParsePumpTable(out)
	if err != nil || !PumpTableTuned(steps) {
		t.Fatalf("stock + extra levels not tuned: %v %+v", err, steps)
	}
	if steps[1] != (PumpStep{200, 200, 40000}) || steps[2] != (PumpStep{200, 200, 30000}) || steps[6] != (PumpStep{200, 1200, 1200}) {
		t.Fatalf("an entry outside 3 - 5 changed: %+v", steps)
	}
	if steps[CustomLevel] != DefaultCustomStep {
		t.Fatalf("custom default: %+v", steps[CustomLevel])
	}
}

func TestEditPumpTableRefusesBrokenInput(t *testing.T) {
	missingKey := strings.Replace(stockTable, `{"duty":200,"open_time":1200,"close_time":6000}`, `{"duty":200,"open_time":1200,"close":6000}`, 1)
	for name, raw := range map[string]string{"not json": "nope", "no table": `{"mcu_params":[]}`, "missing key": missingKey} {
		if _, err := EditPumpTable([]byte(raw), map[int]PumpStep{5: DefaultCustomStep}); err == nil {
			t.Errorf("%s: edit accepted", name)
		}
	}
}

func TestValidateCustom(t *testing.T) {
	ok := [][2]int{{200, 6000}, {100, 6000}, {1000, 60000}, {1000, 10000}, {500, 9000}}
	bad := [][2]int{{50, 6000}, {1500, 60000}, {200, 5000}, {200, 61000}, {1000, 6000}, {300, 6000}}
	for _, c := range ok {
		if err := ValidateCustom(c[0], c[1]); err != nil {
			t.Errorf("%v refused: %v", c, err)
		}
	}
	for _, c := range bad {
		if err := ValidateCustom(c[0], c[1]); err == nil {
			t.Errorf("%v accepted", c)
		}
	}
}

// The water model must reproduce the tank tests it was fitted to.
func TestTankMinutesMatchTheTankTests(t *testing.T) {
	for _, c := range []struct {
		step     PumpStep
		min, max float64
	}{
		{PumpStep{200, 200, 3000}, 3.2, 3.8},
		{PumpStep{200, 500, 2000}, 2.0, 2.5},
		{DefaultCustomStep, 6.5, 7.2},
	} {
		if m := c.step.TankMinutes(); m < c.min || m > c.max {
			t.Errorf("%+v: %.2f min, want %.1f - %.1f", c.step, m, c.min, c.max)
		}
	}
	if (PumpStep{200, 300, 6000}).TankMinutes() >= MinTankMinutes {
		t.Error("a longer squirt at the same pause must use more water")
	}
}
