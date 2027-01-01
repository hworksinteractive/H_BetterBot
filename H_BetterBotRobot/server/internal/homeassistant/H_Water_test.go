package homeassistant

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/bot"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/passes"
)

// The pump table a robot comes with: entries 4 and 5 are not mopping levels.
const stockTable = `{"mcu_params":[{"peristaltic_pump":{"param":[
{"duty":0,"open_time":0,"close_time":0},
{"duty":200,"open_time":200,"close_time":40000},
{"duty":200,"open_time":200,"close_time":30000},
{"duty":200,"open_time":200,"close_time":50000},
{"duty":200,"open_time":200,"close_time":40000},
{"duty":200,"open_time":1200,"close_time":6000}]}}]}`

// wetRig is a robot set to mop at Very high, wired as H_Main does it. put writes its pump table.
func wetRig(t *testing.T) (r *rig, table string, put func(tuned bool)) {
	t.Helper()
	r = newRig(t)
	r.answer("/cc/db/print_clean_mode", `{"type":"mop","fan_level":3,"water_level":4,"times":2}`+"\r\n# ")
	table = filepath.Join(t.TempDir(), "pump.json")
	r.cfg.MCUParamPath = table
	r.api.Allow = func(m bot.CleanMode) error { return bot.CheckModeWater(m, table) }
	tunedTable, err := bot.EditPumpTable([]byte(stockTable), bot.ExtraLevels)
	if err != nil {
		t.Fatal(err)
	}
	return r, table, func(tuned bool) {
		data := []byte(stockTable)
		if tuned {
			data = tunedTable
		}
		if err := os.WriteFile(table, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// cleans counts the starts among the function API bodies.
func cleans(bodies []string) (n int) {
	for _, b := range bodies {
		if strings.Contains(b, `"functionID":1001`) {
			n++
		}
	}
	return n
}

// The robot is set to a level its pump table doesn't have: nothing Home Assistant can press starts a clean with it.
func TestHomeAssistantStartsKeepToThePumpTable(t *testing.T) {
	r, _, put := wetRig(t)
	starts := map[string]func(*Hub){
		"start":    func(h *Hub) { h.command("start") },
		"spot":     func(h *Hub) { h.command("clean_spot") },
		"segments": func(h *Hub) { h.cleanSegments([]byte(`["ROOM_001"]`)) },
		"area":     func(h *Hub) { h.sendCommand([]byte(`{"command":"clean_area","params":[[0,0],[1,0],[1,1]]}`)) },
	}
	for name, start := range starts {
		for _, tuned := range []bool{false, true} {
			put(tuned)
			start(r.hub())
			_, bodies := r.take()
			if n := cleans(bodies); (n == 1) != tuned {
				t.Errorf("%s with the extra levels installed %v: %d cleans went out", name, tuned, n)
			}
		}
	}
}

// Restore original while a plan waits at the dock: its next run would still ask for Very high.
func TestTheNextRunOfAPlanKeepsToThePumpTable(t *testing.T) {
	r, _, put := wetRig(t)
	put(true)
	now := time.Now()
	runner := &passes.Runner{
		API: r.api, Log: quiet(), Now: func() time.Time { return now },
		Read: func() (bot.State, error) {
			return bot.State{Docked: true, Battery: 100, FaultsRead: true, HAState: "docked"}, nil
		},
	}
	r.api.Watch(runner.Observe)
	if err := runner.Start(passes.Target{}, bot.CleanMode{Type: "mop", FanLevel: 3, WaterLevel: 4}, 4); err != nil {
		t.Fatal(err)
	}
	runner.RunStarted()
	runner.RunEnded(true)
	put(false)
	r.take()
	for range 5 {
		now = now.Add(4 * time.Minute)
		runner.Tick()
	}
	if _, bodies := r.take(); cleans(bodies) != 0 {
		t.Errorf("run 2 went out: %q", bodies)
	}
	if plan, note := runner.Status(); plan != nil || note == "" {
		t.Errorf("the plan goes on: %+v, note %q", plan, note)
	}
}

// A stored level the pump table can't be trusted with goes down to High; not while the table is only being changed.
func TestAStoredLevelTheTableDoesntHaveIsLowered(t *testing.T) {
	for _, c := range []struct {
		name    string
		tuned   bool
		noTable bool
		marker  time.Duration // how old the mark of a pending change is, 0 for none
		want    int
	}{
		{name: "the extra levels are there", tuned: true, want: 4},
		{name: "a change is loading", tuned: true, marker: time.Second, want: 4},
		{name: "a change was cut short", tuned: true, marker: time.Hour, want: 3},
		{name: "a change was cut short and the clock was wrong", tuned: true, marker: -time.Hour, want: 3},
		{name: "the stock table is back", want: 3},
		{name: "the table can't be read", noTable: true, want: 3},
	} {
		r, table, put := wetRig(t)
		if !c.noTable {
			put(c.tuned)
		}
		if c.marker != 0 {
			mark := bot.PumpPendingPath(table)
			if err := os.WriteFile(mark, nil, 0o644); err != nil {
				t.Fatal(err)
			}
			at := time.Now().Add(-c.marker)
			os.Chtimes(mark, at, at)
		}
		b := r.hub()
		b.syncMode()
		_, bodies := r.take()
		if got := b.CleanMode().WaterLevel; got != c.want || (len(bodies) == 1) != (c.want == 3) {
			t.Errorf("%s: level %d, want %d; sent %q", c.name, got, c.want, bodies)
		}
	}
}
