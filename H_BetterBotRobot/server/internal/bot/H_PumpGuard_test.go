package bot

import (
	"errors"
	"os"
	"strings"
	"testing"
)

// knowStock makes the compact stockTable a known stock file for one test.
func knowStock(t *testing.T) {
	t.Helper()
	sum := SHA256([]byte(stockTable))
	KnownStockPumpTables[sum] = "test"
	t.Cleanup(func() { delete(KnownStockPumpTables, sum) })
}

func TestEditPumpTableRefusesStepsOutsideTheBox(t *testing.T) {
	bad := map[string]map[int]PumpStep{
		"entry 1":          {1: {200, 200, 40000}},
		"entry 6 (soak)":   {6: {200, 200, 9000}},
		"duty 0":           {3: {0, 200, 10000}},
		"duty above 200":   {3: {201, 200, 10000}},
		"squirt too short": {4: {200, 50, 10000}},
		"squirt too long":  {4: {200, 1500, 60000}},
		"pause too short":  {5: {200, 200, 5000}},
		"pause too long":   {5: {200, 200, 61000}},
		"too wet":          {5: {200, 1000, 6000}},
	}
	for name, edits := range bad {
		if _, err := EditPumpTable([]byte(stockTable), edits); err == nil {
			t.Errorf("%s: edit accepted", name)
		}
	}
	if _, err := EditPumpTable([]byte(stockTable), ExtraLevels); err != nil {
		t.Errorf("the extra levels were refused: %v", err)
	}
}

func TestOnlyKnownFilesAreTuned(t *testing.T) {
	if err := CheckPumpTableKnown([]byte(stockTable), nil); !errors.Is(err, ErrPumpUnknown) {
		t.Fatalf("an unknown stock file: %v, want ErrPumpUnknown", err)
	}
	knowStock(t)
	if err := CheckPumpTableKnown([]byte(stockTable), nil); err != nil {
		t.Fatalf("the known stock file, first change: %v", err)
	}
	ours, err := EditPumpTable([]byte(stockTable), ExtraLevels)
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckPumpTableKnown(ours, []byte(stockTable)); err != nil {
		t.Errorf("our own edit of the known stock file: %v", err)
	}
	custom, err := EditPumpTable(ours, map[int]PumpStep{CustomLevel: {200, 500, 9000}})
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckPumpTableKnown(custom, []byte(stockTable)); err != nil {
		t.Errorf("a later Custom change on top: %v", err)
	}
	// Any byte outside entries 3 - 5 differs: not our edit.
	other := strings.Replace(string(ours), `"device_name":"x"`, `"device_name":"y"`, 1)
	if err := CheckPumpTableKnown([]byte(other), []byte(stockTable)); !errors.Is(err, ErrPumpUnknown) {
		t.Errorf("a file changed outside 3 - 5: %v, want ErrPumpUnknown", err)
	}
	soak := strings.Replace(string(ours), `{"duty":200,"open_time":1200,"close_time":1200}`, `{"duty":200,"open_time":900,"close_time":1200}`, 1)
	if err := CheckPumpTableKnown([]byte(soak), []byte(stockTable)); !errors.Is(err, ErrPumpUnknown) {
		t.Errorf("a changed soak entry: %v, want ErrPumpUnknown", err)
	}
	// A saved stock copy we don't know proves nothing.
	if err := CheckPumpTableKnown(ours, []byte(other)); !errors.Is(err, ErrPumpUnknown) {
		t.Errorf("an unknown saved copy: %v, want ErrPumpUnknown", err)
	}
	if err := CheckPumpTableKnown([]byte("nope"), []byte(stockTable)); !errors.Is(err, ErrPumpUnknown) {
		t.Errorf("a broken file: %v, want ErrPumpUnknown", err)
	}
}

func TestAnInterruptedChangeTurnsTheExtraLevelsOff(t *testing.T) {
	path := writeTable(t, tunedTable())
	if err := CheckWaterLevel(CustomLevel, path); err != nil {
		t.Fatalf("tuned table: %v", err)
	}
	if err := os.WriteFile(PumpPendingPath(path), []byte("old=a\nnew=b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !PumpChangePending(path) {
		t.Fatal("the marker is not seen")
	}
	err := CheckWaterLevel(CustomLevel, path)
	if !errors.Is(err, ErrPumpTable) || !strings.Contains(err.Error(), "Restore original") {
		t.Errorf("with the marker: %v, want ErrPumpTable naming Restore original", err)
	}
	if err := CheckWaterLevel(3, path); err != nil {
		t.Errorf("High needs no extra levels: %v", err)
	}
}
