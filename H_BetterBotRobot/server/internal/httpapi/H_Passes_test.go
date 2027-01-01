package httpapi

import (
	"encoding/json"
	"io"
	"log/slog"
	"testing"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/bot"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/passes"
)

// passesMQTT keeps the mode and the custom passes the way the HA bridge does.
type passesMQTT struct {
	noBroker
	mode   *bot.CleanMode
	custom *int
}

func (p passesMQTT) CleanMode() bot.CleanMode { return *p.mode }
func (p passesMQTT) Passes() int {
	if *p.custom > 0 && p.mode.Times == 2 {
		return *p.custom
	}
	return p.mode.Times
}
func (p passesMQTT) SetCleanModePasses(m bot.CleanMode, n int) error {
	*p.mode, *p.custom = m, 0
	if n > 2 {
		*p.custom = n
	}
	return nil
}

type startLog struct{ modes []bot.CleanMode }

func (s *startLog) CleanWholeMap(m bot.CleanMode) error {
	s.modes = append(s.modes, m)
	return nil
}
func (s *startLog) CleanRooms(_ []string, m bot.CleanMode) error {
	s.modes = append(s.modes, m)
	return nil
}
func (s *startLog) CleanAreas(_ [][][2]float64, m bot.CleanMode) error {
	s.modes = append(s.modes, m)
	return nil
}

func TestCustomPassesThroughTheApi(t *testing.T) {
	mode, custom := bot.DefaultMode(), 0
	starts := &startLog{}
	runner := &passes.Runner{API: starts, Read: func() (bot.State, error) { return bot.State{}, nil }, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	_, d := newRigWith(t, func(d *Parts) {
		d.MQTT = passesMQTT{mode: &mode, custom: &custom}
		d.Passes = runner
	})
	h := New(d).Mux
	tok := signedIn(t, d)
	get := func() Mode {
		var m Mode
		rec := call(t, h, "GET", "/api/mode", "", tok)
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &m) != nil {
			t.Fatalf("GET clean-mode: %d %s", rec.Code, rec.Body.String())
		}
		return m
	}

	if m := get(); m.Passes != 1 || m.PassesMax != bot.PassesMax {
		t.Fatalf("a new robot says how many passes it can run: %+v", m)
	}
	// 4 passes = the robot's own Twice + 2 kept by us
	if rec := call(t, h, "PUT", "/api/mode", `{"type":"sweep_mop","suction":2,"water":1,"passes":4}`, tok); rec.Code != 200 {
		t.Fatalf("PUT 4 passes: %d %s", rec.Code, rec.Body.String())
	}
	if m := get(); m.Passes != 4 || mode.Times != 2 {
		t.Fatalf("after 4 passes: %+v (robot times %d)", m, mode.Times)
	}
	if rec := call(t, h, "PUT", "/api/mode", `{"type":"sweep_mop","suction":2,"water":1,"passes":6}`, tok); rec.Code != 400 {
		t.Fatalf("PUT 6 passes: want 400, got %d", rec.Code)
	}

	// a clean with the stored 4: the robot gets 2, the runner holds the rest
	if rec := call(t, h, "POST", "/api/cleaning/rooms", `{}`, tok); rec.Code != 200 {
		t.Fatalf("POST clean: %d %s", rec.Code, rec.Body.String())
	}
	if s, _ := runner.Status(); s == nil || s.Total != 4 || len(starts.modes) != 1 || starts.modes[0].Times != 2 {
		t.Fatalf("clean with 4 passes: plan %+v starts %+v", s, starts.modes)
	}
	if rec := call(t, h, "POST", "/api/cleaning/passes/cancel", ``, tok); rec.Code != 200 {
		t.Fatalf("cancel: %d", rec.Code)
	}
	if s, _ := runner.Status(); s != nil {
		t.Fatalf("plan after cancel: %+v", s)
	}
	// a one-off mode in the request
	if rec := call(t, h, "POST", "/api/cleaning/rooms", `{"rooms":["ROOM_001"],"mode":{"type":"sweep","suction":3,"water":1,"passes":3}}`, tok); rec.Code != 200 {
		t.Fatalf("POST clean with 3 passes: %d %s", rec.Code, rec.Body.String())
	}
	if s, _ := runner.Status(); s == nil || s.Total != 3 || starts.modes[1].Times != 2 {
		t.Fatalf("clean with 3 passes: plan %+v starts %+v", s, starts.modes)
	}

	// back to 2: nothing is left to repeat
	if rec := call(t, h, "PUT", "/api/mode", `{"type":"sweep_mop","suction":3,"water":1,"passes":2}`, tok); rec.Code != 200 {
		t.Fatalf("PUT 2 passes: %d %s", rec.Code, rec.Body.String())
	}
	if m := get(); m.Passes != 2 || custom != 0 {
		t.Fatalf("2 passes should clear the custom ones: %+v custom %d", m, custom)
	}
}

func TestModeFromDTO(t *testing.T) {
	for _, c := range []struct {
		in        Mode
		times, n  int
		wantError bool
	}{
		{Mode{Type: "sweep", FanLevel: 2, WaterLevel: 1, Passes: 1}, 1, 1, false},
		{Mode{Type: "sweep", FanLevel: 2, WaterLevel: 1, Passes: 2}, 2, 2, false},
		{Mode{Type: "sweep", FanLevel: 2, WaterLevel: 1, Passes: 5}, 2, 5, false},
		{Mode{Type: "sweep", FanLevel: 2, WaterLevel: 1, Passes: 6}, 0, 0, true},
		{Mode{Type: "sweep", FanLevel: 2, WaterLevel: 1}, 0, 0, true},
	} {
		m, n, err := modeFromDTO(c.in)
		if (err != nil) != c.wantError || !c.wantError && (m.Times != c.times || n != c.n) {
			t.Errorf("%+v: times %d passes %d err %v", c.in, m.Times, n, err)
		}
	}
}
