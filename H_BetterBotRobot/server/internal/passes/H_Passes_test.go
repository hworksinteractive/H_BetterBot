package passes

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/bot"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/controller"
)

// fakeRobot answers starts like controller.API does: the watcher sees each one first.
type fakeRobot struct {
	r      *Runner
	starts []bot.CleanMode
	rooms  [][]string
	fail   error
	state  bot.State
	during func() // runs while a start is on its way (someone else's command, the recorder)
}

func (f *fakeRobot) start(rooms []string, m bot.CleanMode) error {
	f.r.Observe(controller.Command{FuncID: controller.FuncStartTask, Action: "clean_all"})
	if f.during != nil {
		f.during()
	}
	if f.fail != nil {
		return f.fail
	}
	f.starts = append(f.starts, m)
	f.rooms = append(f.rooms, rooms)
	return nil
}
func (f *fakeRobot) CleanWholeMap(m bot.CleanMode) error            { return f.start(nil, m) }
func (f *fakeRobot) CleanRooms(ids []string, m bot.CleanMode) error { return f.start(ids, m) }
func (f *fakeRobot) CleanAreas(_ [][][2]float64, m bot.CleanMode) error {
	return f.start([]string{"area"}, m)
}

type rig struct {
	*testing.T
	r   *Runner
	bot *fakeRobot
	now time.Time
}

func newRig(t *testing.T) *rig {
	g := &rig{T: t, now: time.Date(2026, 12, 30, 15, 0, 0, 0, time.UTC)}
	g.bot = &fakeRobot{state: bot.State{Docked: true, Battery: 100, FaultsRead: true, HAState: "docked"}}
	g.r = &Runner{
		API:  g.bot,
		Read: func() (bot.State, error) { return g.bot.state, nil },
		Log:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now:  func() time.Time { return g.now },
	}
	g.bot.r = g.r
	return g
}

func (g *rig) wait(d time.Duration) { g.now = g.now.Add(d); g.r.Tick() }

// a run of ours: the recorder sees it start, the robot leaves and comes back
func (g *rig) runOnce() {
	g.r.RunStarted()
	g.bot.state.Docked, g.bot.state.HAState = false, "cleaning"
	g.wait(10 * time.Minute)
	g.bot.state.Docked, g.bot.state.HAState = true, "docked"
	g.r.RunEnded(true)
}

func (g *rig) status() *Progress { s, _ := g.r.Status(); return s }

func (g *rig) note() string { _, n := g.r.Status(); return n }

func TestOneOrTwoPassesGoStraightToTheRobot(t *testing.T) {
	for _, n := range []int{1, 2} {
		g := newRig(t)
		if err := g.r.Start(Target{}, bot.CleanMode{Type: "sweep"}, n); err != nil {
			t.Fatal(err)
		}
		if len(g.bot.starts) != 1 || g.bot.starts[0].Times != n || g.status() != nil {
			t.Fatalf("%d passes: starts %+v, plan %+v", n, g.bot.starts, g.status())
		}
	}
}

func TestFivePassesAreTwoTwoOne(t *testing.T) {
	g := newRig(t)
	if err := g.r.Start(Target{Rooms: []string{"ROOM_001"}}, bot.CleanMode{Type: "sweep_mop"}, 5); err != nil {
		t.Fatal(err)
	}
	if s := g.status(); s == nil || s.Total != 5 || s.Running != 2 || s.Done != 0 {
		t.Fatalf("after start: %+v", s)
	}
	g.runOnce()
	if s := g.status(); s.Done != 2 || s.Running != 0 || s.Waiting != "wash" {
		t.Fatalf("after run 1: %+v", s)
	}
	// the mop wash first, then the battery
	g.bot.state.Battery = NeedBattery - 1
	g.wait(time.Minute)
	if len(g.bot.starts) != 1 || g.status().Waiting != "wash" {
		t.Fatalf("started during the wash: %d starts, %+v", len(g.bot.starts), g.status())
	}
	g.wait(3 * time.Minute)
	if s := g.status(); len(g.bot.starts) != 1 || s.Waiting != "battery" || s.NeedBattery != NeedBattery {
		t.Fatalf("started on a low battery: %d starts, %+v", len(g.bot.starts), s)
	}
	g.bot.state.Battery = NeedBattery
	g.wait(5 * time.Second)
	if len(g.bot.starts) != 2 || g.bot.starts[1].Times != 2 || g.bot.rooms[1][0] != "ROOM_001" {
		t.Fatalf("run 2: %+v rooms %v", g.bot.starts, g.bot.rooms)
	}
	g.runOnce()
	g.wait(4 * time.Minute)
	if len(g.bot.starts) != 3 || g.bot.starts[2].Times != 1 {
		t.Fatalf("run 3 should be one pass: %+v", g.bot.starts)
	}
	g.runOnce()
	if g.status() != nil || g.note() != "" {
		t.Fatalf("all 5 done, still a plan: %+v / %q", g.status(), g.note())
	}
	g.wait(time.Hour)
	if len(g.bot.starts) != 3 {
		t.Fatalf("%d starts for 5 passes, want 3 (2 of them by the runner)", len(g.bot.starts))
	}
	for _, s := range g.bot.starts {
		if s.Times > bot.RobotPassesMax {
			t.Fatalf("the firmware got %d passes", s.Times)
		}
	}
}

func TestStopDockDryingOrAnotherCleanEndThePlan(t *testing.T) {
	for _, c := range []controller.Command{
		{FuncID: controller.FuncTaskControl, Action: "stop"},
		{FuncID: controller.FuncRecharge},
		{FuncID: controller.FuncStartTask, Action: "clean_here"},
		{FuncID: controller.FuncSelfClean, Action: "2"},
	} {
		g := newRig(t)
		_ = g.r.Start(Target{}, bot.CleanMode{}, 3)
		g.runOnce()
		g.r.Observe(c)
		if g.status() != nil || g.note() != "" {
			t.Fatalf("%+v: plan %+v note %q", c, g.status(), g.note())
		}
		g.wait(time.Hour)
		if len(g.bot.starts) != 1 {
			t.Fatalf("%+v: the robot was started again", c)
		}
	}
}

func TestPauseResumeFindAndSettingsKeepThePlan(t *testing.T) {
	g := newRig(t)
	_ = g.r.Start(Target{}, bot.CleanMode{}, 4)
	for _, c := range []controller.Command{
		{FuncID: controller.FuncTaskControl, Action: "pause"},
		{FuncID: controller.FuncTaskControl, Action: "resume"},
		{FuncID: controller.FuncFindDevice},
		{FuncID: controller.FuncUpdateMode},
		{FuncID: controller.FuncUpdateLabels},
	} {
		g.r.Observe(c)
	}
	if g.status() == nil {
		t.Fatal("the plan went")
	}
}

func TestAWashAtTheDockPushesTheNextRun(t *testing.T) {
	g := newRig(t)
	_ = g.r.Start(Target{}, bot.CleanMode{}, 3)
	g.runOnce()
	g.wait(150 * time.Second)
	g.r.Observe(controller.Command{FuncID: controller.FuncSelfClean, Action: "1"})
	g.wait(2 * time.Minute) // 4.5 min after the run: past the usual wait, inside the new one
	if len(g.bot.starts) != 1 {
		t.Fatal("started while the mop was being washed")
	}
	g.wait(time.Minute + 5*time.Second)
	if len(g.bot.starts) != 2 {
		t.Fatal("never started after the wash")
	}
}

func TestOwnStartsDontCancelThePlan(t *testing.T) {
	g := newRig(t)
	_ = g.r.Start(Target{}, bot.CleanMode{}, 5)
	g.runOnce()
	g.wait(4 * time.Minute)
	if s := g.status(); s == nil || s.Running != 2 {
		t.Fatalf("the runner's own start ended its plan: %+v", s)
	}
}

func TestAProblemAtTheDockEndsThePlanWithANote(t *testing.T) {
	g := newRig(t)
	_ = g.r.Start(Target{}, bot.CleanMode{}, 3)
	g.runOnce()
	g.bot.state.Faults = []string{"RollBrushStucked"}
	g.wait(4 * time.Minute)
	if g.status() != nil || g.note() == "" || len(g.bot.starts) != 1 {
		t.Fatalf("plan %+v note %q starts %d", g.status(), g.note(), len(g.bot.starts))
	}
	g.now = g.now.Add(31 * time.Minute)
	if g.note() != "" {
		t.Fatal("the note should go after 30 minutes")
	}
}

func TestEndingAwayFromTheDockEndsThePlan(t *testing.T) {
	g := newRig(t)
	_ = g.r.Start(Target{}, bot.CleanMode{}, 3)
	g.r.RunStarted()
	g.bot.state.Docked, g.bot.state.HAState = false, "idle"
	g.r.RunEnded(true) // stopped with the robot's button, out in the room
	g.wait(time.Minute)
	if s := g.status(); s == nil || s.Waiting != "dock" {
		t.Fatalf("should wait for the dock first: %+v", s)
	}
	g.wait(5 * time.Minute)
	if g.status() != nil || g.note() == "" || len(g.bot.starts) != 1 {
		t.Fatalf("plan %+v note %q starts %d", g.status(), g.note(), len(g.bot.starts))
	}
}

func TestAnUnknownStateNeverCountsAsAway(t *testing.T) {
	g := newRig(t)
	_ = g.r.Start(Target{}, bot.CleanMode{}, 3)
	g.runOnce()
	g.bot.state = bot.State{Battery: -1, HAState: "idle"} // the brain probe failed
	g.wait(20 * time.Minute)
	if g.status() == nil || len(g.bot.starts) != 1 {
		t.Fatalf("plan %+v starts %d", g.status(), len(g.bot.starts))
	}
}

func TestACleanStartedElsewhereWhileWaitingEndsThePlan(t *testing.T) {
	g := newRig(t)
	_ = g.r.Start(Target{}, bot.CleanMode{}, 3)
	g.runOnce()
	g.wait(time.Minute)
	g.r.RunStarted() // the robot's own button, the vendor app, a schedule or RC
	if g.status() != nil || g.note() == "" {
		t.Fatalf("plan %+v note %q", g.status(), g.note())
	}
}

func TestARunWithoutCleaningEndsThePlan(t *testing.T) {
	g := newRig(t)
	_ = g.r.Start(Target{}, bot.CleanMode{}, 3)
	g.r.RunStarted()
	g.r.RunEnded(false)
	if g.status() != nil || g.note() == "" {
		t.Fatalf("plan %+v note %q", g.status(), g.note())
	}
}

func TestRefusedStartsGiveUpAfterThreeTries(t *testing.T) {
	g := newRig(t)
	_ = g.r.Start(Target{}, bot.CleanMode{}, 4)
	g.runOnce()
	g.bot.fail = errors.New("busy")
	g.wait(3*time.Minute + time.Second)
	for i := 0; i < 5; i++ {
		g.wait(61 * time.Second)
	}
	if g.status() != nil || g.note() == "" {
		t.Fatalf("plan %+v note %q", g.status(), g.note())
	}
}

func TestAFailedFirstStartLeavesNoPlan(t *testing.T) {
	g := newRig(t)
	g.bot.fail = errors.New("not ready")
	if err := g.r.Start(Target{}, bot.CleanMode{}, 5); err == nil || g.status() != nil {
		t.Fatalf("err %v plan %+v", err, g.status())
	}
}

func TestAFirstRunThatNeverLeavesIsNotStartedAgain(t *testing.T) {
	g := newRig(t)
	_ = g.r.Start(Target{}, bot.CleanMode{}, 3)
	g.wait(4 * time.Minute) // still docked, the recorder saw nothing
	if g.status() != nil || g.note() == "" || len(g.bot.starts) != 1 {
		t.Fatalf("plan %+v note %q starts %d", g.status(), g.note(), len(g.bot.starts))
	}
}

func TestANewCleanReplacesThePlan(t *testing.T) {
	g := newRig(t)
	_ = g.r.Start(Target{}, bot.CleanMode{}, 5)
	_ = g.r.Start(Target{Rooms: []string{"ROOM_002"}}, bot.CleanMode{}, 3)
	if s := g.status(); s == nil || s.Total != 3 {
		t.Fatalf("%+v", s)
	}
	_ = g.r.Start(Target{}, bot.CleanMode{}, 1)
	if g.status() != nil {
		t.Fatal("a one-pass clean should leave no plan")
	}
}

func TestTheFirmwareNeverGetsMoreThanTwo(t *testing.T) {
	g := newRig(t)
	_ = g.r.Start(Target{}, bot.CleanMode{Times: 9}, 9)
	if g.bot.starts[0].Times != 2 || g.status().Total != bot.PassesMax {
		t.Fatalf("starts %+v plan %+v", g.bot.starts, g.status())
	}
}

// lowRun: a run of ours that gets low, goes home to charge in the middle of a pass and
// sits there charging. early = the recorder closes it there (it looks like an end).
func (g *rig) lowRun(early bool) {
	g.r.RunStarted()
	g.bot.state.Docked, g.bot.state.HAState, g.bot.state.Battery = false, "cleaning", 60
	g.wait(10 * time.Minute)
	g.bot.state.Battery = 18
	g.wait(5 * time.Second)
	g.bot.state.Docked, g.bot.state.HAState, g.bot.state.Battery, g.bot.state.RunState = true, "docked", 20, "Charging"
	g.wait(5 * time.Second)
	if early {
		g.r.RunEnded(true)
	}
	g.bot.state.Battery = 85 // past the robot's own resume point, still no start from us
	g.wait(2 * time.Hour)
	if len(g.bot.starts) != 1 {
		g.Fatalf("started while the robot charges: %d starts", len(g.bot.starts))
	}
}

// the robot goes on after charging and comes home again, its run done
func (g *rig) goesOn(newTrack bool) {
	if newTrack {
		g.r.RunStarted()
	}
	g.bot.state.Docked, g.bot.state.HAState, g.bot.state.RunState = false, "cleaning", "Cleaning"
	g.wait(5 * time.Second)
	g.wait(awayWait)
	g.bot.state.Battery = 50
	g.wait(10 * time.Minute)
	g.bot.state.Docked, g.bot.state.HAState, g.bot.state.RunState = true, "docked", "Charging"
	g.r.RunEnded(true)
}

func TestALowRunWaitsAndTheRobotGoesOnByItselfOnANewTrack(t *testing.T) {
	g := newRig(t)
	_ = g.r.Start(Target{}, bot.CleanMode{}, 4)
	g.lowRun(true)
	if s := g.status(); s == nil || s.Waiting != "charge" || s.Running != 2 || s.Done != 0 {
		t.Fatalf("while charging: %+v", s)
	}
	g.goesOn(true)
	if s := g.status(); s == nil || s.Done != 2 || s.Running != 0 {
		t.Fatalf("after the run went on and ended: %+v", s)
	}
	g.bot.state.Battery = 100
	g.wait(washWait + time.Second)
	if len(g.bot.starts) != 2 || g.status().Running != 2 {
		t.Fatalf("starts %d plan %+v", len(g.bot.starts), g.status())
	}
}

func TestALowRunWaitsAndTheRobotGoesOnByItselfSilently(t *testing.T) {
	g := newRig(t)
	_ = g.r.Start(Target{}, bot.CleanMode{}, 4)
	g.lowRun(true)
	g.goesOn(false) // the recorder keeps the same run: no RunStarted, only the end
	if s := g.status(); s == nil || s.Done != 2 || s.Running != 0 {
		t.Fatalf("after the run went on and ended: %+v note %q", s, g.note())
	}
	g.bot.state.Battery = 100
	g.wait(washWait + time.Second)
	if len(g.bot.starts) != 2 {
		t.Fatalf("starts %d plan %+v", len(g.bot.starts), g.status())
	}
}

func TestAChargeInTheMiddleOfARunTheRecorderNeverClosed(t *testing.T) {
	g := newRig(t)
	_ = g.r.Start(Target{}, bot.CleanMode{}, 4)
	g.lowRun(false)
	g.goesOn(false) // its real end: the low point was before the charge
	if s := g.status(); s == nil || s.Done != 2 || s.Waiting == "charge" {
		t.Fatalf("plan %+v", s)
	}
	g.bot.state.Battery = 100
	g.wait(washWait + time.Second)
	if len(g.bot.starts) != 2 {
		t.Fatalf("starts %d plan %+v", len(g.bot.starts), g.status())
	}
}

func TestALowRunThatDoesntGoOnStartsTheNextOnceFull(t *testing.T) {
	g := newRig(t)
	_ = g.r.Start(Target{}, bot.CleanMode{}, 4)
	g.lowRun(true)
	g.bot.state.Battery, g.bot.state.RunState = 100, "ChargeDone"
	g.wait(time.Second) // seen full
	g.wait(fullWait - time.Minute)
	if len(g.bot.starts) != 1 || g.status().Waiting != "charge" {
		t.Fatalf("started before the grace: starts %d plan %+v", len(g.bot.starts), g.status())
	}
	g.wait(2 * time.Minute) // counted
	g.wait(5 * time.Second) // and the next run goes
	if len(g.bot.starts) != 2 || g.status().Done != 2 || g.status().Running != 2 {
		t.Fatalf("starts %d plan %+v", len(g.bot.starts), g.status())
	}
}

func TestChargeDoneCountsAsFullBelowAHundred(t *testing.T) {
	g := newRig(t)
	_ = g.r.Start(Target{}, bot.CleanMode{}, 3)
	g.lowRun(true)
	g.bot.state.Battery, g.bot.state.RunState = 98, "ChargeDone"
	g.wait(time.Second)
	g.wait(fullWait + time.Second)
	g.wait(5 * time.Second)
	if len(g.bot.starts) != 2 {
		t.Fatalf("starts %d plan %+v", len(g.bot.starts), g.status())
	}
}

func TestAnOddReadingWhileChargingIsNotGoingOn(t *testing.T) {
	g := newRig(t)
	_ = g.r.Start(Target{}, bot.CleanMode{}, 3)
	g.lowRun(true)
	g.bot.state.Docked = false
	g.wait(5 * time.Second)
	g.bot.state.Docked = true
	g.wait(5 * time.Second)
	if s := g.status(); s == nil || s.Waiting != "charge" {
		t.Fatalf("plan %+v", s)
	}
}

func TestALowRunAwayFromTheDockEndsThePlan(t *testing.T) {
	g := newRig(t)
	_ = g.r.Start(Target{}, bot.CleanMode{}, 3)
	g.r.RunStarted()
	g.bot.state.Docked, g.bot.state.HAState, g.bot.state.Battery = false, "idle", 5
	g.wait(time.Minute)
	g.r.RunEnded(true) // flat out in the room
	g.wait(time.Minute)
	g.wait(dockWait)
	if g.status() != nil || g.note() != "The robot didn't get back to its dock, so the other passes won't run." || len(g.bot.starts) != 1 {
		t.Fatalf("plan %+v note %q starts %d", g.status(), g.note(), len(g.bot.starts))
	}
}

func TestStopWhileChargingEndsThePlan(t *testing.T) {
	g := newRig(t)
	_ = g.r.Start(Target{}, bot.CleanMode{}, 3)
	g.lowRun(true)
	g.r.Observe(controller.Command{FuncID: controller.FuncTaskControl, Action: "stop"})
	if g.status() != nil {
		t.Fatalf("Stop kept the plan: %+v", g.status())
	}
}

func TestARunThatStayedAboveTheLowMarkGoesOn(t *testing.T) {
	g := newRig(t)
	_ = g.r.Start(Target{}, bot.CleanMode{}, 4)
	g.r.RunStarted()
	g.bot.state.Docked, g.bot.state.HAState, g.bot.state.Battery = false, "cleaning", lowBattery+1
	g.wait(10 * time.Minute)
	g.bot.state.Docked, g.bot.state.HAState, g.bot.state.Battery = true, "docked", 100
	g.r.RunEnded(true)
	g.wait(washWait + time.Second)
	g.wait(5 * time.Second)
	if len(g.bot.starts) != 2 || g.status() == nil || g.status().Running != 2 {
		t.Fatalf("starts %d plan %+v", len(g.bot.starts), g.status())
	}
}

func TestOneOddReadingOffTheDockKeepsThePlan(t *testing.T) {
	g := newRig(t)
	_ = g.r.Start(Target{}, bot.CleanMode{}, 3)
	g.runOnce()
	g.bot.state.Battery = 20 // waits for the battery
	g.wait(10 * time.Minute)
	g.bot.state.Docked = false
	g.wait(5 * time.Second)
	g.bot.state.Docked = true
	g.wait(5 * time.Second)
	if s := g.status(); s == nil || s.Waiting != "battery" {
		t.Fatalf("one odd reading ended the plan: %+v note %q", s, g.note())
	}
}

func TestLeavingTheDockAfterComingBackEndsThePlan(t *testing.T) {
	g := newRig(t)
	_ = g.r.Start(Target{}, bot.CleanMode{}, 3)
	g.runOnce()
	g.bot.state.Battery = 20
	g.wait(time.Minute)
	g.bot.state.Docked, g.bot.state.HAState = false, "cleaning" // its own button, the vendor app or RC
	g.wait(5 * time.Second)
	if s := g.status(); s == nil || s.Waiting != "dock" {
		t.Fatalf("should wait a moment first: %+v", s)
	}
	g.wait(awayWait)
	if g.status() != nil || g.note() != "The robot left its dock, so the other passes won't run." || len(g.bot.starts) != 1 {
		t.Fatalf("plan %+v note %q starts %d", g.status(), g.note(), len(g.bot.starts))
	}
}

func TestAStopSentWhileWeStartStillEndsThePlan(t *testing.T) {
	g := newRig(t)
	g.bot.during = func() { g.r.Observe(controller.Command{FuncID: controller.FuncTaskControl, Action: "stop"}) }
	if err := g.r.Start(Target{}, bot.CleanMode{Type: "sweep"}, 4); err != nil {
		t.Fatal(err)
	}
	if g.status() != nil {
		t.Fatalf("a Stop sent during our start was missed: %+v", g.status())
	}
}

func TestAnErrorAfterTheRobotDroveOffKeepsTheRun(t *testing.T) {
	g := newRig(t)
	if err := g.r.Start(Target{}, bot.CleanMode{Type: "sweep"}, 4); err != nil {
		t.Fatal(err)
	}
	g.runOnce()
	// the next start times out, but the recorder already saw the robot leave
	g.bot.fail = errors.New("timeout")
	g.bot.during = func() { g.r.RunStarted() }
	g.wait(washWait + time.Second)
	if s := g.status(); s == nil || s.Running != 2 || s.Done != 2 {
		t.Fatalf("a start that went through was counted as failed: %+v", s)
	}
	g.bot.fail, g.bot.during = nil, nil
	g.bot.state.Docked, g.bot.state.HAState = false, "cleaning"
	g.wait(10 * time.Minute)
	g.bot.state.Docked, g.bot.state.HAState = true, "docked"
	g.r.RunEnded(true)
	if g.status() != nil || g.note() != "" {
		t.Fatalf("not done after the second run: %+v %q", g.status(), g.note())
	}
}

func TestAPlanNeverWaitsDaysAtTheDock(t *testing.T) {
	g := newRig(t)
	if err := g.r.Start(Target{}, bot.CleanMode{Type: "sweep"}, 3); err != nil {
		t.Fatal(err)
	}
	g.runOnce()
	g.bot.state.Battery = NeedBattery - 1
	g.wait(washWait + time.Second)
	if s := g.status(); s == nil || s.Waiting != "battery" {
		t.Fatalf("not waiting for the battery: %+v", s)
	}
	g.wait(chargeCap)
	g.bot.state.Battery = 100
	g.wait(5 * time.Second)
	if g.status() != nil || len(g.bot.starts) != 1 || g.note() == "" {
		t.Fatalf("a plan drove off after %v at the dock: %+v, %d starts, note %q", chargeCap, g.status(), len(g.bot.starts), g.note())
	}
}

// A clean someone starts while our next run is on its way reaches the robot after it: the robot ends up with the
// newest clean, not with a run of the plan it replaced.
func TestANewCleanDuringOurStartReachesTheRobotLast(t *testing.T) {
	g := newRig(t)
	_ = g.r.Start(Target{Rooms: []string{"old"}}, bot.CleanMode{}, 4)
	g.runOnce()
	started := make(chan error, 1)
	g.bot.during = func() {
		g.bot.during = nil
		go func() { started <- g.r.Start(Target{Rooms: []string{"new"}}, bot.CleanMode{}, 1) }()
		time.Sleep(50 * time.Millisecond) // time enough for it to go first
	}
	g.wait(washWait + time.Second)
	if err := <-started; err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(g.bot.rooms); got != "[[old] [old] [new]]" || g.status() != nil {
		t.Errorf("the robot got %s, plan %+v", got, g.status())
	}
}
