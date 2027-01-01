package homeassistant

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/bot"
)

func TestTheStateAsHomeAssistantGetsIt(t *testing.T) {
	r := newRig(t)
	b := r.hub()
	pub := connected(t, b).published()
	at := func(path string) sent { return pub["hbetterbot/switchbot_s20/"+path] }

	var state map[string]any
	json.Unmarshal([]byte(at("state").payload), &state)
	if state["battery_level"] != 87.0 || state["fan_speed"] != bot.FanSpeedLabel(3) || state["state"] == "" || at("state").retained {
		t.Errorf("state %s", at("state").payload)
	}
	if seg, _ := state["segments"].(map[string]any); seg["ROOM_001"] != "Kitchen" || seg["ROOM_002"] != "Hall" {
		t.Errorf("rooms %v", state["segments"])
	}
	if got := at("attributes").payload; got != `{"charging":true,"cloud_connected":true,"error_code":0,"run_state":"Idle","working_status":0}` {
		t.Errorf("attributes %s", got)
	}
	if got := at("faults").payload; got != `{"problem":"ON","description":"Main brush stuck","faults":["RollBrushStucked"],"error_codes":[12]}` {
		t.Errorf("faults %s", got)
	}
	for path, want := range map[string]string{
		"availability":             "online",
		"select/clean_type/state":  bot.CleanTypeLabel("sweep"),
		"select/water_level/state": bot.WaterLevelLabel(1),
		"select/passes/state":      "2",
		"switch/mop_drying/state":  "OFF",
	} {
		if s := at(path); s.payload != want || !s.retained || s.qos != 1 {
			t.Errorf("%s: %+v, want %q retained", path, s, want)
		}
	}
}

// Without a broker the robot isn't read for nothing and nothing waits to go out.
func TestNoBrokerNoState(t *testing.T) {
	r := newRig(t)
	b := r.hub()
	b.sendState()
	b.sendBurst()
	if r.count("/cc/brain/print") != 0 {
		t.Error("the robot was read with no broker to tell")
	}
}

func TestFaultsAsHomeAssistantShowsThem(t *testing.T) {
	none, _ := json.Marshal(faultReportOf(bot.State{}))
	if string(none) != `{"problem":"OFF","description":"None","faults":[],"error_codes":[]}` {
		t.Errorf("no fault: %s", none)
	}
	two := faultReportOf(bot.State{Faults: []string{"LeaveGround", "RollBrushStucked"}})
	if two.Problem != "ON" || two.Description != "Wheels off the ground, Main brush stuck" {
		t.Errorf("two faults: %+v", two)
	}
	noWay := faultReportOf(bot.State{ErrorCodes: []int{3051}})
	if noWay.Problem != "ON" || noWay.Description != "No way back to the dock" {
		t.Errorf("a code without a fault name: %+v", noWay)
	}
	many := make([]string, 30)
	for i := range many {
		many[i] = "UnknownFaultWithLongName" + strings.Repeat("a", i+1)
	}
	p := faultReportOf(bot.State{Faults: many})
	if len(p.Description) > stateMax || !strings.HasSuffix(p.Description, "…") || len(p.Faults) != 30 {
		t.Errorf("many faults: %d bytes, %d listed", len(p.Description), len(p.Faults))
	}
}

func TestFitStateCutsOnACharacter(t *testing.T) {
	if fitState("short") != "short" {
		t.Error("a short state was changed")
	}
	cut := fitState(strings.Repeat("ä", 200))
	if len(cut) > stateMax || !utf8.ValidString(cut) || !strings.HasSuffix(cut, "…") {
		t.Errorf("%d bytes, valid %v", len(cut), utf8.ValidString(cut))
	}
}

// Mop drying shows ON once asked for, before the robot reports it.
func TestMopDryingShowsAtOnce(t *testing.T) {
	b := newRig(t).hub()
	if b.dryingState(bot.StatusDryingMop) != "ON" || b.dryingState(0) != "OFF" {
		t.Fatal("the state does not follow the robot")
	}
	b.mopDrying(true)
	if b.dryingState(0) != "ON" {
		t.Error("asked for, not shown")
	}
}

// After a command the state goes out again a few times, and a second command meanwhile doesn't start another round.
func TestACommandShowsAgainSoon(t *testing.T) {
	burst = []time.Duration{time.Millisecond, time.Millisecond}
	defer func() { burst = nil }()
	r := newRig(t)
	b := r.hub()
	connected(t, b)
	before := r.count("/cc/brain/print")
	b.sendBurst()
	b.sendBurst()
	for deadline := time.Now().Add(5 * time.Second); b.burstOn.Load() && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
	if got := r.count("/cc/brain/print") - before; b.burstOn.Load() || got != 4 {
		t.Errorf("%d reads, still bursting %v; want 2 now and 2 after", got, b.burstOn.Load())
	}
}
