package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/bot"
)

const stockPump = `{"mcu_params":[{"peristaltic_pump":{"param":[
{"duty":0,"open_time":0,"close_time":0},{"duty":200,"open_time":200,"close_time":40000},
{"duty":200,"open_time":200,"close_time":30000},{"duty":200,"open_time":200,"close_time":50000},
{"duty":200,"open_time":200,"close_time":40000},{"duty":200,"open_time":1200,"close_time":6000},
{"duty":200,"open_time":1200,"close_time":1200},{"duty":200,"open_time":1200,"close_time":1200}]}}]}`

const tunedPump = `{"mcu_params":[{"peristaltic_pump":{"param":[
{"duty":0,"open_time":0,"close_time":0},{"duty":200,"open_time":200,"close_time":40000},
{"duty":200,"open_time":200,"close_time":30000},{"duty":200,"open_time":300,"close_time":20000},
{"duty":200,"open_time":400,"close_time":15000},{"duty":200,"open_time":600,"close_time":11000},
{"duty":200,"open_time":1200,"close_time":1200},{"duty":200,"open_time":1200,"close_time":1200}]}}]}`

// gateMQTT stores the mode like the HA bridge and runs the same water check.
type gateMQTT struct {
	noBroker
	path string
	mode *bot.CleanMode
}

func (g gateMQTT) CleanMode() bot.CleanMode { return *g.mode }
func (g gateMQTT) SetCleanMode(m bot.CleanMode) error {
	if err := bot.CheckModeWater(m, g.path); err != nil {
		return err
	}
	*g.mode = m
	return nil
}
func (g gateMQTT) Passes() int { return g.mode.Times }
func (g gateMQTT) SetCleanModePasses(m bot.CleanMode, n int) error {
	m.Times = min(n, 2)
	return g.SetCleanMode(m)
}

func waterServer(t *testing.T, table string, stored bot.CleanMode) (http.Handler, string) {
	t.Helper()
	_, d := newRig(t)
	d.PumpTablePath = filepath.Join(t.TempDir(), "s20_mcu_param.json")
	if err := os.WriteFile(d.PumpTablePath, []byte(table), 0o644); err != nil {
		t.Fatal(err)
	}
	d.MQTT = gateMQTT{path: d.PumpTablePath, mode: &stored}
	token := signedIn(t, d)
	return New(d).Mux, token
}

func call(t *testing.T, h http.Handler, method, path, body, token string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	req := lanRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	h.ServeHTTP(rec, req)
	return rec
}

func TestWaterLevelsFollowThePumpTable(t *testing.T) {
	mop5 := bot.CleanMode{Type: "sweep_mop", FanLevel: 2, WaterLevel: 5, Times: 1}

	h, tok := waterServer(t, tunedPump, bot.DefaultMode())
	var w Water
	rec := call(t, h, "GET", "/api/water", "", tok)
	if err := json.Unmarshal(rec.Body.Bytes(), &w); err != nil || rec.Code != 200 {
		t.Fatalf("tuned GET: %d %s", rec.Code, rec.Body.String())
	}
	if !w.Tuned || len(w.Levels) != 5 || w.Levels[4] != (WaterLevel{5, "Custom", 600, 11000}) || w.Custom.Level != 5 || w.Custom.OnMs != 600 || w.Levels[1].OffMs != 30000 {
		t.Fatalf("tuned levels wrong: %+v", w)
	}
	if rec := call(t, h, "PUT", "/api/mode", `{"type":"sweep_mop","suction":2,"water":5,"passes":1}`, tok); rec.Code != 200 {
		t.Fatalf("tuned PUT water 5: %d %s", rec.Code, rec.Body.String())
	}

	h, tok = waterServer(t, stockPump, mop5)
	rec = call(t, h, "GET", "/api/water", "", tok)
	w = Water{}
	if err := json.Unmarshal(rec.Body.Bytes(), &w); err != nil || w.Tuned || len(w.Levels) != 3 {
		t.Fatalf("stock levels wrong: %d %+v", rec.Code, w)
	}
	if rec := call(t, h, "PUT", "/api/mode", `{"type":"sweep_mop","suction":2,"water":4,"passes":1}`, tok); rec.Code != 400 {
		t.Fatalf("stock PUT water 4: want 400, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := call(t, h, "PUT", "/api/mode", `{"type":"sweep_mop","suction":2,"water":3,"passes":1}`, tok); rec.Code != 200 {
		t.Fatalf("stock PUT water 3: %d %s", rec.Code, rec.Body.String())
	}
	if rec := call(t, h, "PUT", "/api/mode", `{"type":"sweep_mop","suction":2,"water":6,"passes":1}`, tok); rec.Code != 400 {
		t.Fatalf("PUT water 6: want 400, got %d", rec.Code)
	}
	// Stuck on a stored Custom after the stock table came back: vacuum only must still be selectable.
	h, tok = waterServer(t, stockPump, mop5)
	if rec := call(t, h, "PUT", "/api/mode", `{"type":"sweep","suction":2,"water":5,"passes":1}`, tok); rec.Code != 200 {
		t.Fatalf("stock PUT vacuum only with water 5 stored: %d %s", rec.Code, rec.Body.String())
	}

	// A stored Custom with the stock table back in place must not start a mop run.
	h, tok = waterServer(t, stockPump, mop5)
	for _, path := range []string{"/api/cleaning/rooms", "/api/cleaning/areas"} {
		body := `{}`
		if path == "/api/cleaning/areas" {
			body = `{"areas":[[1,1,2,1,2,2,1,2]]}`
		}
		rec := call(t, h, "POST", path, body, tok)
		if rec.Code != 400 || !strings.Contains(rec.Body.String(), "extra water levels") {
			t.Errorf("%s with stored water 5 on the stock table: want 400, got %d %s", path, rec.Code, rec.Body.String())
		}
	}

	// No table file: Low - High still listed, without timings.
	_, d := newRig(t)
	d.PumpTablePath = filepath.Join(t.TempDir(), "missing.json")
	tok2 := signedIn(t, d)
	rec = call(t, New(d).Mux, "GET", "/api/water", "", tok2)
	w = Water{}
	if err := json.Unmarshal(rec.Body.Bytes(), &w); err != nil || w.Tuned || len(w.Levels) != 3 || w.Levels[0].OnMs != 0 {
		t.Fatalf("missing table: %d %+v", rec.Code, w)
	}
}

// A clean request's own mode goes through the same checks as a saved one.
func TestCleanModeOverrideIsValidated(t *testing.T) {
	h, tok := waterServer(t, tunedPump, bot.DefaultMode())
	for _, body := range []string{
		`{"rooms":[],"mode":{"type":"mop","suction":2,"water":7,"passes":1}}`,
		`{"rooms":[],"mode":{"type":"mop","suction":2,"water":0,"passes":1}}`,
		`{"rooms":[],"mode":{"type":"scrub","suction":2,"water":2,"passes":1}}`,
	} {
		if rec := call(t, h, "POST", "/api/cleaning/rooms", body, tok); rec.Code != 400 {
			t.Errorf("%s: want 400, got %d %s", body, rec.Code, rec.Body.String())
		}
	}
	if rec := call(t, h, "POST", "/api/cleaning/areas", `{"areas":[[1,1,2,1,2,2,1,2]],"mode":{"type":"mop","suction":2,"water":6,"passes":1}}`, tok); rec.Code != 400 {
		t.Errorf("areas with water 6: want 400, got %d", rec.Code)
	}
}

// fakePump stands in for the robot: it "installs" a table by writing it and,
// like the real one after a verified load, clears a pending marker.
type fakePump struct {
	calls  *int
	stuck  bool
	notice string
}

func (f fakePump) InstallPumpTable(path string, content []byte, _ map[int]bot.PumpStep) error {
	*f.calls++
	if _, err := os.Stat(path + ".orig"); err != nil {
		if old, err := os.ReadFile(path); err == nil {
			_ = os.WriteFile(path+".orig", old, 0o644)
		}
	}
	if err := os.WriteFile(path, content, 0o644); err != nil {
		return err
	}
	os.Remove(bot.PumpPendingPath(path))
	return nil
}

func (f fakePump) PumpStuck(string) bool { return f.stuck }
func (f fakePump) PumpNotice() string    { return f.notice }

// knowPump makes the compact stockPump a known stock file for one test.
func knowPump(t *testing.T) {
	t.Helper()
	sum := bot.SHA256([]byte(stockPump))
	bot.KnownStockPumpTables[sum] = "test"
	t.Cleanup(func() { delete(bot.KnownStockPumpTables, sum) })
}

func pumpServer(t *testing.T, table string, docked bool) (http.Handler, string, *int, string) {
	t.Helper()
	calls := 0
	h, tok, path := pumpServerWith(t, table, docked, fakePump{calls: &calls})
	return h, tok, &calls, path
}

func pumpServerWith(t *testing.T, table string, docked bool, pump fakePump) (http.Handler, string, string) {
	t.Helper()
	knowPump(t)
	_, d := newRig(t)
	d.PumpTablePath = filepath.Join(t.TempDir(), "s20_mcu_param.json")
	if err := os.WriteFile(d.PumpTablePath, []byte(table), 0o644); err != nil {
		t.Fatal(err)
	}
	d.Pump = pump
	d.Docked = func() bool { return docked }
	token := signedIn(t, d)
	return New(d).Mux, token, d.PumpTablePath
}

func TestExtraLevelsAndCustomWater(t *testing.T) {
	// Away from the dock nothing is written.
	h, tok, calls, _ := pumpServer(t, stockPump, false)
	if rec := call(t, h, "POST", "/api/water/extra-levels", "", tok); rec.Code != 409 || *calls != 0 {
		t.Fatalf("undocked install: %d calls=%d %s", rec.Code, *calls, rec.Body.String())
	}

	// Docked: install the extra levels, then set Custom.
	h, tok, calls, path := pumpServer(t, stockPump, true)
	if rec := call(t, h, "PUT", "/api/water/custom", `{"onMs":300,"offMs":9000}`, tok); rec.Code != 409 {
		t.Fatalf("custom before install: want 409, got %d %s", rec.Code, rec.Body.String())
	}
	rec := call(t, h, "POST", "/api/water/extra-levels", "", tok)
	var w Water
	if err := json.Unmarshal(rec.Body.Bytes(), &w); err != nil || rec.Code != 200 || !w.Tuned || len(w.Levels) != 5 || *calls != 1 {
		t.Fatalf("install: %d calls=%d %s", rec.Code, *calls, rec.Body.String())
	}
	if w.Custom.OnMs != bot.DefaultCustomStep.OnMs || w.Custom.OffMs != bot.DefaultCustomStep.OffMs {
		t.Fatalf("custom default after install: %+v", w.Custom)
	}
	if rec := call(t, h, "POST", "/api/water/extra-levels", "", tok); rec.Code != 200 || *calls != 1 {
		t.Fatalf("second install should change nothing: %d calls=%d", rec.Code, *calls)
	}
	for _, body := range []string{`{"onMs":50,"offMs":9000}`, `{"onMs":2000,"offMs":5000}`, `{"onMs":300,"offMs":120000}`} {
		if rec := call(t, h, "PUT", "/api/water/custom", body, tok); rec.Code != 400 {
			t.Errorf("custom %s: want 400, got %d", body, rec.Code)
		}
	}
	rec = call(t, h, "PUT", "/api/water/custom", `{"onMs":300,"offMs":9000}`, tok)
	w = Water{}
	if err := json.Unmarshal(rec.Body.Bytes(), &w); err != nil || rec.Code != 200 || w.Custom.OnMs != 300 || w.Custom.OffMs != 9000 || *calls != 2 {
		t.Fatalf("custom: %d calls=%d %s", rec.Code, *calls, rec.Body.String())
	}
	steps, err := bot.ReadPumpTable(path)
	if err != nil || steps[5] != (bot.PumpStep{Duty: 200, OnMs: 300, OffMs: 9000}) || steps[4] != bot.ExtraLevels[4] || steps[6] != (bot.PumpStep{Duty: 200, OnMs: 1200, OffMs: 1200}) {
		t.Fatalf("table after custom: %v %+v", err, steps)
	}
}

func TestRestoreOriginalWater(t *testing.T) {
	h, tok, calls, path := pumpServer(t, stockPump, true)
	if rec := call(t, h, "POST", "/api/water/original", "", tok); rec.Code != 200 || *calls != 0 {
		t.Fatalf("restore with nothing changed: %d calls=%d", rec.Code, *calls)
	}
	if rec := call(t, h, "POST", "/api/water/extra-levels", "", tok); rec.Code != 200 {
		t.Fatalf("install: %d %s", rec.Code, rec.Body.String())
	}
	rec := call(t, h, "POST", "/api/water/original", "", tok)
	var w Water
	if err := json.Unmarshal(rec.Body.Bytes(), &w); err != nil || rec.Code != 200 || w.Tuned || *calls != 2 {
		t.Fatalf("restore: %d calls=%d %s", rec.Code, *calls, rec.Body.String())
	}
	if got, _ := os.ReadFile(path); string(got) != stockPump {
		t.Fatalf("table not back to stock: %s", got)
	}
}

func TestWaterChangesOnlyOnAKnownFile(t *testing.T) {
	h, tok, calls, path := pumpServer(t, stockPump, true)
	// Not a stock file we know and no saved stock copy: refused before anything is written.
	other := strings.Replace(stockPump, `{"duty":0,"open_time":0,"close_time":0}`, `{"duty":0,"open_time":0,"close_time":1}`, 1)
	if err := os.WriteFile(path, []byte(other), 0o644); err != nil {
		t.Fatal(err)
	}
	rec := call(t, h, "POST", "/api/water/extra-levels", "", tok)
	if rec.Code != 409 || *calls != 0 || !strings.Contains(rec.Body.String(), "not one this app knows") {
		t.Fatalf("unknown file: %d calls=%d %s", rec.Code, *calls, rec.Body.String())
	}
	// Back to the known stock file: the install goes through, then Custom on our own edit.
	if err := os.WriteFile(path, []byte(stockPump), 0o644); err != nil {
		t.Fatal(err)
	}
	if rec := call(t, h, "POST", "/api/water/extra-levels", "", tok); rec.Code != 200 || *calls != 1 {
		t.Fatalf("known file: %d calls=%d %s", rec.Code, *calls, rec.Body.String())
	}
	if rec := call(t, h, "PUT", "/api/water/custom", `{"onMs":300,"offMs":9000}`, tok); rec.Code != 200 || *calls != 2 {
		t.Fatalf("custom on our own edit: %d calls=%d %s", rec.Code, *calls, rec.Body.String())
	}
}

func TestInterruptedPumpChange(t *testing.T) {
	calls := 0
	h, tok, path := pumpServerWith(t, tunedPump, false, fakePump{calls: &calls, stuck: true, notice: "undone at start"})
	if err := os.WriteFile(path+".orig", []byte(stockPump), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bot.PumpPendingPath(path), []byte("old=a\nnew=b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var w Water
	rec := call(t, h, "GET", "/api/water", "", tok)
	if err := json.Unmarshal(rec.Body.Bytes(), &w); err != nil || w.Tuned || w.Notice != "undone at start" || len(w.Levels) != 3 {
		t.Fatalf("with the marker: %d %s", rec.Code, rec.Body.String())
	}
	if rec := call(t, h, "PUT", "/api/water/custom", `{"onMs":300,"offMs":9000}`, tok); rec.Code != 409 || calls != 0 {
		t.Fatalf("a change with the marker: %d calls=%d %s", rec.Code, calls, rec.Body.String())
	}
	// Away from the dock, but the robot is stuck: Restore original still works.
	if rec := call(t, h, "POST", "/api/water/original", "", tok); rec.Code != 200 || calls != 1 || bot.PumpChangePending(path) {
		t.Fatalf("restore while stuck: %d calls=%d %s", rec.Code, calls, rec.Body.String())
	}

	// Restore with the stock file already in place but the marker left: still installs, to clear it.
	calls = 0
	h, tok, path = pumpServerWith(t, stockPump, true, fakePump{calls: &calls})
	os.WriteFile(path+".orig", []byte(stockPump), 0o644)
	os.WriteFile(bot.PumpPendingPath(path), []byte("old=a\nnew=b\n"), 0o644)
	if rec := call(t, h, "POST", "/api/water/original", "", tok); rec.Code != 200 || calls != 1 || bot.PumpChangePending(path) {
		t.Fatalf("restore over stock with the marker: %d calls=%d", rec.Code, calls)
	}

	// Not stuck and away from the dock: refused.
	calls = 0
	h, tok, path = pumpServerWith(t, tunedPump, false, fakePump{calls: &calls})
	os.WriteFile(path+".orig", []byte(stockPump), 0o644)
	if rec := call(t, h, "POST", "/api/water/original", "", tok); rec.Code != 409 || calls != 0 {
		t.Fatalf("restore undocked: %d calls=%d", rec.Code, calls)
	}
}

// A water change may wait for the motor service twice, 30 s each: the web server must not cut its answer off before.
func TestAWaterChangeHasTimeToAnswer(t *testing.T) {
	if srv, _ := newRig(t); srv.WriteTimeout <= time.Minute {
		t.Errorf("an answer is cut off after %v", srv.WriteTimeout)
	}
}
