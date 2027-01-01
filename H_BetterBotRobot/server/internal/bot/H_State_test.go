package bot

import (
	"slices"
	"strings"
	"testing"
)

func TestHAStateFromTheWorkingStatus(t *testing.T) {
	for ws, want := range map[int]string{
		2: "docked", 36: "docked", 4: "cleaning", 35: "cleaning", 11: "paused", 32: "paused",
		14: "returning", 37: "returning", 13: "error", 21: "idle", 99: "idle",
	} {
		if got := (State{WorkingStatus: ws}).haState(); got != want {
			t.Errorf("working status %d: %q, want %q", ws, got, want)
		}
	}
}

func TestHAStateFromTheRunStateName(t *testing.T) {
	for name, want := range map[string]string{
		"Sleeping":      "idle",
		"PauseCleaning": "paused",
		"BackToBase":    "returning",
		"Recharging":    "returning",
		"SweepRoom":     "cleaning",
		"Exploring":     "cleaning",
		"Charging":      "docked",
		"MotorFault":    "error",
	} {
		if got := (State{RunState: name}).haState(); got != want {
			t.Errorf("run state %q: %q, want %q", name, got, want)
		}
	}
}

func TestTheWorkingStatusBeatsTheRunStateName(t *testing.T) {
	if got := (State{WorkingStatus: 5, RunState: "Charging"}).haState(); got != "cleaning" {
		t.Fatalf("got %q", got)
	}
}

func TestAnIdleRobotOnItsBaseIsDocked(t *testing.T) {
	if got := (State{WorkingStatus: 21, Docked: true}).haState(); got != "docked" {
		t.Fatalf("got %q", got)
	}
	if got := (State{WorkingStatus: 5, Charging: true}).haState(); got != "cleaning" {
		t.Fatalf("cleaning while charging reported as %q", got)
	}
}

func TestFanSpeedNames(t *testing.T) {
	for level := 1; level <= 4; level++ {
		name := FanSpeedLabel(level)
		back, ok := FanSpeedFromLabel(name)
		if name == "" || !ok || back != level {
			t.Fatalf("level %d -> %q -> %d %v", level, name, back, ok)
		}
	}
	if FanSpeedLabel(0) != "" || FanSpeedLabel(5) != "" {
		t.Fatal("a level outside 1-4 got a name")
	}
	if _, ok := FanSpeedFromLabel("Turbo"); ok {
		t.Fatal("an unknown name got a level")
	}
}

func TestFaultsAndErrorCodesTolerateOddDumps(t *testing.T) {
	for _, dump := range []string{
		`{"status":{},"error_code_set":null}`,
		`{"status":{},"error_code_set":{"not":"a list"}}`,
		`{"status":{}}`,
	} {
		var d brainPrint
		if !FirstJSON(dump, &d) {
			t.Fatalf("%s didn't decode", dump)
		}
		var st State
		d.fill(&st)
		if !st.FaultsRead || len(st.Faults) != 0 || st.ErrorCodes != nil {
			t.Fatalf("%s: %+v", dump, st)
		}
	}
	var none brainPrint
	if FirstJSON("no json at all", &none) {
		t.Fatal("text without JSON decoded")
	}
}

func TestFaultsInPlainWords(t *testing.T) {
	if got := ProblemFor("RollBrushStucked"); got.Says != "Main brush stuck" || got.Help == "" {
		t.Fatalf("known fault: %+v", got)
	}
	if got := ProblemFor("SomeNewFault"); got != (Problem{Says: "Some new fault"}) {
		t.Fatalf("unknown fault: %+v", got)
	}
	for fault, p := range problems {
		if p.Says == "" || strings.HasSuffix(p.Says, ".") || (p.Help != "" && !strings.HasSuffix(p.Help, ".")) {
			t.Errorf("%s: %+v; want a title without a full stop and sentences as help", fault, p)
		}
		if strings.Contains(strings.ToLower(p.Says+p.Help), "station") {
			t.Errorf("%s: %+v; the apps say dock everywhere", fault, p)
		}
	}
}

// A robot that got stuck in a room and then refused to drive home: a real answer, with groups that are null.
func TestAStuckRobotSaysSo(t *testing.T) {
	var d brainPrint
	if !FirstJSON(`{"error_code_set":[2002],"faults":{"HandHeldFault":null,"HostFault":["StartOnCliff"],"SystemFault":null},
"status":{"battery_percent":91,"curr_running_state":"Standby","is_charging":false,"is_fan_fault":false}}`, &d) {
		t.Fatal("didn't decode")
	}
	var st State
	d.fill(&st)
	got := st.Problems()
	if len(got) != 1 || got[0].Says != "No floor under a sensor" || !strings.HasPrefix(got[0].Help, helpFlatFloor) {
		t.Fatalf("problems: %+v", got)
	}
	if state := st.haState(); state != "idle" || st.ErrorCode != 0 {
		t.Fatalf("state %s, error code %d: a problem must not change them, the apps' buttons go by the state", state, st.ErrorCode)
	}
}

// What a robot says that found no way home (a real answer: a code, no fault name), and with a number we have no words for.
func TestAnErrorCodeWithoutAFaultName(t *testing.T) {
	for _, c := range []struct {
		faults []string
		codes  []int
		want   []string
	}{
		{nil, []int{3051}, []string{"No way back to the dock"}},
		{[]string{"Trapped"}, []int{2009}, []string{"Stuck"}},
		{[]string{"Trapped"}, []int{2009, 3051}, []string{"Stuck", "No way back to the dock"}},
		{nil, []int{3017}, []string{"Problem number 3017"}},
		{nil, nil, nil},
	} {
		var said []string
		for _, p := range (State{Faults: c.faults, ErrorCodes: c.codes}).Problems() {
			said = append(said, p.Says)
		}
		if !slices.Equal(said, c.want) {
			t.Errorf("faults %v, codes %v: %q, want %q", c.faults, c.codes, said, c.want)
		}
	}
}

func TestAProblemWithTwoNamesIsSaidOnce(t *testing.T) {
	st := State{Faults: []string{"PoseLost", "TeLostPose", "Trapped"}}
	if got := st.Problems(); len(got) != 2 || got[0].Says != "Lost its place on the map" || got[1].Says != "Stuck" {
		t.Fatalf("problems: %+v", got)
	}
}
