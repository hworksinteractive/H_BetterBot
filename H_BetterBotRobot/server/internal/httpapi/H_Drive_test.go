package httpapi

import (
	"bufio"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/bot"
)

// fakeControl stands in for the robot's control port and records every command.
type fakeControl struct {
	mu     sync.Mutex
	lines  []string
	addr   string
	hangUp bool // close the next connection once it has started manual mode
}

func (f *fakeControl) saw(cmd string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, l := range f.lines {
		if strings.HasSuffix(l, cmd) {
			n++
		}
	}
	return n
}

func driveRig(t *testing.T, hold time.Duration) (*fakeControl, string) {
	t.Helper()
	return driveRigWith(t, hold, driveRobot{}, nil)
}

// driveRigWith also gives the session a robot to read and dock, and runs setup (the
// timing vars, isRemoteCaller) before the server starts, so the handler sees them.
func driveRigWith(t *testing.T, hold time.Duration, rb driveRobot, setup func()) (*fakeControl, string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeControl{addr: ln.Addr().String()}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				sc := bufio.NewScanner(c)
				for sc.Scan() {
					f.mu.Lock()
					f.lines = append(f.lines, strings.TrimSpace(sc.Text()))
					gone := f.hangUp && strings.HasSuffix(sc.Text(), "start_remote")
					f.hangUp = f.hangUp && !gone
					f.mu.Unlock()
					if gone {
						c.Close()
						return
					}
				}
			}()
		}
	}()
	oldHold := holdFor
	oldIdle, oldCool, oldEvery, oldWait, oldMark := idleLimit, idleCooldown, homeEvery, stateWait, driveMark
	driveMark = filepath.Join(t.TempDir(), "driving")
	rb.control, holdFor = ln.Addr().String(), hold
	if setup != nil {
		setup()
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { remoteDrive(w, r, rb, quietLog()) }))
	t.Cleanup(func() {
		srv.Close()
		// wait for this test's session to finish (it frees the slot last), then drop
		// a held one, so nothing of it reaches the next test
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			select {
			case driveSlot <- struct{}{}:
				<-driveSlot
			default:
				continue
			}
			break
		}
		ln.Close()
		held.mu.Lock()
		if held.conn != nil {
			held.timer.Stop()
			held.conn.Close()
			held.conn = nil
		}
		if held.home != nil {
			held.home.Stop()
			held.home = nil
		}
		held.idleEnded = time.Time{}
		held.speaker = nil
		held.s = driveSession{}
		held.mu.Unlock()
		holdFor = oldHold
		idleLimit, idleCooldown, homeEvery, stateWait, driveMark = oldIdle, oldCool, oldEvery, oldWait, oldMark
		isRemoteCaller = remoteCaller
	})
	return f, "ws" + strings.TrimPrefix(srv.URL, "http")
}

func dialArm(t *testing.T, url string, delay time.Duration) *websocket.Conn {
	t.Helper()
	var ws *websocket.Conn
	var err error
	for i := 0; i < 50; i++ { // the previous session's slot frees a moment after it ends
		ws, _, err = websocket.DefaultDialer.Dial(url, nil)
		if err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(delay)
	if err := ws.WriteMessage(websocket.TextMessage, []byte("arm")); err != nil {
		t.Fatal(err)
	}
	_ = ws.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, msg, err := ws.ReadMessage()
	if err != nil || string(msg) != "armed" {
		t.Fatalf("not armed: %q %v", msg, err)
	}
	return ws
}

func send(t *testing.T, ws *websocket.Conn, word string) {
	t.Helper()
	if err := ws.WriteMessage(websocket.TextMessage, []byte(word)); err != nil {
		t.Fatal(err)
	}
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timed out: %s", what)
}

// Over the VPS the arm word can take far longer than the 650 ms it used to get.
func TestArmWaitsForASlowFirstWord(t *testing.T) {
	f, url := driveRig(t, time.Second)
	ws := dialArm(t, url, 1200*time.Millisecond)
	defer ws.Close()
	eventually(t, "start_remote", func() bool { return f.saw("start_remote") == 1 })
}

// A gap stops the wheels (the dead-man) but the session and manual mode go on;
// nothing moves again until the driver sends a direction again.
func TestLateWordsStopTheWheelsOnly(t *testing.T) {
	f, url := driveRig(t, time.Second)
	ws := dialArm(t, url, 0)
	defer ws.Close()
	time.Sleep(1200 * time.Millisecond) // armed but silent: no longer the end of the session
	send(t, ws, "forward")
	eventually(t, "moving", func() bool { return f.saw("remote_cmd 1") == 1 })
	eventually(t, "wheels stopped after the gap", func() bool { return f.saw("remote_cmd 0") == 1 })
	if f.saw("stop_remote") != 0 {
		t.Fatal("a gap ended manual mode")
	}
	send(t, ws, "left")
	eventually(t, "the same session drives again", func() bool { return f.saw("remote_cmd 2") == 1 })
	send(t, ws, "disarm")
	eventually(t, "disarm leaves manual mode at once", func() bool { return f.saw("stop_remote") == 1 })
}

// A dropped connection keeps manual mode (stopped); the driver's reconnect resumes
// it without a second start_remote, so a docked robot is not backed off again.
func TestDroppedConnectionResumes(t *testing.T) {
	f, url := driveRig(t, 2*time.Second)
	ws := dialArm(t, url, 0)
	send(t, ws, "forward")
	eventually(t, "moving", func() bool { return f.saw("remote_cmd 1") == 1 })
	ws.UnderlyingConn().Close() // no close frame: the line died
	eventually(t, "stopped at the drop", func() bool { return f.saw("remote_cmd 0") >= 1 })
	time.Sleep(200 * time.Millisecond)
	if f.saw("stop_remote") != 0 {
		t.Fatal("manual mode ended at the drop")
	}
	ws2 := dialArm(t, url, 0)
	defer ws2.Close()
	if n := f.saw("start_remote"); n != 1 {
		t.Fatalf("start_remote sent %d times, want 1 (resumed)", n)
	}
	send(t, ws2, "right")
	eventually(t, "drives after resuming", func() bool { return f.saw("remote_cmd 3") == 1 })
	send(t, ws2, "disarm")
	eventually(t, "disarm", func() bool { return f.saw("stop_remote") == 1 })
}

func TestHoldRunsOut(t *testing.T) {
	f, url := driveRig(t, 300*time.Millisecond)
	ws := dialArm(t, url, 0)
	ws.UnderlyingConn().Close()
	eventually(t, "manual mode left after the hold", func() bool { return f.saw("stop_remote") == 1 })
	// the next session starts afresh
	ws2 := dialArm(t, url, 0)
	defer ws2.Close()
	eventually(t, "a new start_remote", func() bool { return f.saw("start_remote") == 2 })
}

// The app's disarm is a clean close (no word): that ends manual mode at once.
func TestCleanCloseEndsAtOnce(t *testing.T) {
	f, url := driveRig(t, 5*time.Second)
	ws := dialArm(t, url, 0)
	_ = ws.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""))
	ws.Close()
	eventually(t, "stop_remote", func() bool { return f.saw("stop_remote") == 1 })
}

func TestUnknownWordEndsAtOnce(t *testing.T) {
	f, url := driveRig(t, 5*time.Second)
	ws := dialArm(t, url, 0)
	defer ws.Close()
	send(t, ws, "backward")
	eventually(t, "stop_remote", func() bool { return f.saw("stop_remote") == 1 })
}

// fakeRobot answers the session's state reads and counts its Dock calls.
type fakeRobot struct {
	mu    sync.Mutex
	state bot.State
	err   error
	delay time.Duration
	docks int
	// silent: the robot's terminal gives no answer, which the real read reports as no error
	silent bool
}

func (f *fakeRobot) set(st bot.State) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.state = st
}

func (f *fakeRobot) read() (bot.State, error) {
	f.mu.Lock()
	st, err, delay := f.state, f.err, f.delay
	st.FaultsRead = !f.silent
	f.mu.Unlock()
	time.Sleep(delay)
	return st, err
}

func (f *fakeRobot) dock() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.docks++
	return nil
}

func (f *fakeRobot) docked() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.docks
}

func (f *fakeRobot) rb() driveRobot { return driveRobot{read: f.read, dock: f.dock} }

func asLocal() { isRemoteCaller = func(*http.Request) bool { return false } }

// dialRefused expects the arm to be answered before the upgrade with a 403 and returns its words.
func dialRefused(t *testing.T, url string) string {
	t.Helper()
	var resp *http.Response
	var err error
	for i := 0; i < 50; i++ { // the previous session's slot frees a moment after it ends
		var ws *websocket.Conn
		ws, resp, err = websocket.DefaultDialer.Dial(url, nil)
		if err == nil {
			ws.Close()
			t.Fatal("upgraded, want a refusal")
		}
		if resp == nil || resp.StatusCode != http.StatusConflict {
			break
		}
		resp.Body.Close()
		time.Sleep(20 * time.Millisecond)
	}
	if resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("want 403, got %v %v", resp, err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	var msg struct{ Error string }
	if err := json.Unmarshal(body, &msg); err != nil || msg.Error == "" {
		t.Fatalf("refusal body %q: %v", body, err)
	}
	return msg.Error
}

// On the dock with a low battery nothing is sent to the robot: start_remote would back it off.
func TestLowBatteryOnTheDockIsRefused(t *testing.T) {
	fr := &fakeRobot{state: bot.State{Docked: true, Charging: true, Battery: 12, HAState: "docked"}}
	f, url := driveRigWith(t, time.Second, fr.rb(), nil)
	if msg := dialRefused(t, url); !strings.Contains(msg, "12%") || !strings.Contains(msg, "20%") {
		t.Fatalf("refusal words: %q", msg)
	}
	time.Sleep(100 * time.Millisecond)
	if f.saw("start_remote") != 0 {
		t.Fatal("start_remote sent despite the refusal")
	}
	fr.set(bot.State{Docked: true, Charging: true, Battery: 20, HAState: "docked"})
	ws := dialArm(t, url, 0)
	defer ws.Close()
	eventually(t, "arms from 20%", func() bool { return f.saw("start_remote") == 1 })
}

// Off the dock a low battery still drives: bringing a stuck robot home is the point.
// An unknown battery, a failed read or a read slower than stateWait never blocks either.
func TestLowBatteryOffTheDockOrUnknownArms(t *testing.T) {
	fr := &fakeRobot{state: bot.State{Battery: 8, HAState: "idle"}}
	f, url := driveRigWith(t, time.Second, fr.rb(), func() { stateWait = 150 * time.Millisecond })
	for i, st := range []bot.State{{Battery: 8, HAState: "idle"}, {Docked: true, Battery: -1}} {
		fr.set(st)
		ws := dialArm(t, url, 0)
		send(t, ws, "disarm")
		ws.Close()
		eventually(t, "armed", func() bool { return f.saw("start_remote") == i+1 })
	}
	fr.mu.Lock()
	fr.state, fr.err = bot.State{Docked: true, Battery: 5}, io.ErrUnexpectedEOF
	fr.mu.Unlock()
	ws := dialArm(t, url, 0)
	send(t, ws, "disarm")
	ws.Close()
	eventually(t, "armed after a failed read", func() bool { return f.saw("start_remote") == 3 })
	fr.mu.Lock()
	fr.err, fr.delay = nil, 600*time.Millisecond
	fr.mu.Unlock()
	start := time.Now()
	ws = dialArm(t, url, 0)
	defer ws.Close()
	if took := time.Since(start); took > 500*time.Millisecond {
		t.Fatalf("a slow read held the arm %v", took)
	}
	eventually(t, "armed after a slow read", func() bool { return f.saw("start_remote") == 4 })
}

// The robot's terminal gave no answer: that is no error, but no state either, so nothing is refused for it and a robot
// that may be cleaning is not sent home.
func TestASilentRobotIsUnknown(t *testing.T) {
	fr := &fakeRobot{silent: true, state: bot.State{Docked: true, Battery: 5, HAState: "idle"}}
	f, url := driveRigWith(t, time.Second, fr.rb(), func() { homeEvery = 50 * time.Millisecond })
	ws := dialArm(t, url, 0)
	fr.set(bot.State{Battery: 5, HAState: "idle"})
	send(t, ws, "disarm")
	ws.Close()
	eventually(t, "disarmed", func() bool { return f.saw("stop_remote") == 1 })
	time.Sleep(300 * time.Millisecond)
	if fr.docked() != 0 {
		t.Fatal("an unread robot was sent home")
	}
}

// A state read moments ago answers at once what a fresh read would only know after the arm has given up waiting.
func TestARecentStateCounts(t *testing.T) {
	low := bot.State{Docked: true, Charging: true, Battery: 12, HAState: "docked"}
	fr := &fakeRobot{delay: time.Second, state: low}
	rb := fr.rb()
	rb.recent = func(time.Duration) (bot.State, bool) { return low, true }
	_, url := driveRigWith(t, time.Second, rb, func() { stateWait = 50 * time.Millisecond })
	if msg := dialRefused(t, url); !strings.Contains(msg, "12%") {
		t.Fatalf("refusal words: %q", msg)
	}
}

// marked is what the drive mark says, "" without one.
func marked() string {
	mark, _ := os.ReadFile(driveMark)
	return string(mark)
}

// The mark says "driving" during a drive and "out" after it, until the robot is back on its dock.
func TestTheDriveMark(t *testing.T) {
	fr := &fakeRobot{state: bot.State{Docked: true, Battery: 100, HAState: "docked"}}
	_, url := driveRigWith(t, 100*time.Millisecond, fr.rb(), func() {
		asLocal()
		homeEvery = 200 * time.Millisecond
	})
	ws := dialArm(t, url, 0)
	if marked() != markDriving || using.now().Driving == nil || using.now().Driving.Away {
		t.Fatalf("armed: mark %q, driving %+v", marked(), using.now().Driving)
	}
	fr.set(bot.State{Battery: 100, HAState: "idle"})
	send(t, ws, "disarm")
	ws.Close()
	eventually(t, "left where it is", func() bool { return marked() == markOut && using.now().Driving == nil })
	time.Sleep(500 * time.Millisecond)
	if marked() != markOut || fr.docked() != 0 {
		t.Errorf("standing there: mark %q, docks %d", marked(), fr.docked())
	}
	fr.set(bot.State{Docked: true, Battery: 100, HAState: "docked"})
	eventually(t, "back on its dock", func() bool { return marked() == "" })
}

// The program died in the middle of a drive: the next one leaves manual mode. One that only left the robot somewhere
// has nothing to stop. Both go on watching its battery.
func TestABrokenDriveIsFinished(t *testing.T) {
	for mark, stops := range map[string]int{markDriving: 1, "home": 1 /* 1.7.1's word for it */, markOut: 0, "": 0} {
		t.Run("mark "+mark, func(t *testing.T) {
			fr := &fakeRobot{state: bot.State{Battery: 100, HAState: "idle"}}
			rb := fr.rb()
			f, _ := driveRigWith(t, time.Second, rb, func() { homeEvery = 50 * time.Millisecond })
			rb.control = f.addr
			after := ""
			if mark != "" {
				os.WriteFile(driveMark, []byte(mark), 0o600)
				after = markOut
			}
			finishBrokenDrive(rb, quietLog())
			time.Sleep(300 * time.Millisecond)
			if f.saw("remote_cmd 0") != stops || f.saw("stop_remote") != stops || fr.docked() != 0 || marked() != after {
				t.Errorf("stops %d / %d, docks %d, mark %q", f.saw("remote_cmd 0"), f.saw("stop_remote"), fr.docked(), marked())
			}
			fr.set(bot.State{Battery: homeBattery, HAState: "idle"})
			if mark != "" {
				eventually(t, "goes home at a low battery", func() bool { return fr.docked() > 0 })
			}
		})
	}
}

// The program is told to stop during a drive: the next one still knows that the robot is out.
func TestStoppedDuringADriveKeepsTheMark(t *testing.T) {
	fr := &fakeRobot{state: bot.State{Docked: true, Battery: 100, HAState: "docked"}}
	_, url := driveRigWith(t, time.Minute, fr.rb(), asLocal)
	ws := dialArm(t, url, 0)
	defer ws.Close()
	StopDriving()
	defer func() { <-driveSlot }()
	if marked() != markOut {
		t.Errorf("mark %q", marked())
	}
}

// While an update goes in nobody starts to drive: the restart would leave the wheels without their driver.
func TestNoDriveDuringAnUpdate(t *testing.T) {
	var updating atomic.Bool
	updating.Store(true)
	f, url := driveRigWith(t, time.Second, driveRobot{updating: updating.Load}, nil)
	if msg := dialRefused(t, url); !strings.Contains(msg, "update is being installed") {
		t.Fatalf("refusal words: %q", msg)
	}
	updating.Store(false)
	ws := dialArm(t, url, 0)
	defer ws.Close()
	eventually(t, "arms after it", func() bool { return f.saw("start_remote") == 1 })
}

// The program stops or is replaced: a drive under way and a held one are stopped first, and no new one starts.
func TestStopDriving(t *testing.T) {
	for name, drop := range map[string]bool{"under way": false, "held": true} {
		t.Run(name, func(t *testing.T) {
			f, url := driveRig(t, time.Minute)
			ws := dialArm(t, url, 0)
			defer ws.Close()
			send(t, ws, "forward")
			eventually(t, "moving", func() bool { return f.saw("remote_cmd 1") == 1 })
			if drop {
				ws.UnderlyingConn().Close()
				eventually(t, "held", func() bool { return len(driveSlot) == 0 && driving() })
			}
			asked := time.Now()
			StopDriving()
			if time.Since(asked) > time.Second {
				t.Fatal("the drive didn't end when told to")
			}
			defer func() { <-driveSlot }()
			eventually(t, "wheels stopped, manual mode left", func() bool { return f.saw("remote_cmd 0") > 0 && f.saw("stop_remote") == 1 })
			if _, resp, err := websocket.DefaultDialer.Dial(url, nil); err == nil || resp == nil || resp.StatusCode != http.StatusConflict {
				t.Fatalf("a new drive after it: %v %v", resp, err)
			}
		})
	}
}

// The driver's connection drops and the one to the robot is dead too: the wheels are stopped over a new one at once,
// not when the hold runs out.
func TestDropWithADeadRobotConnectionStopsTheWheels(t *testing.T) {
	f, url := driveRig(t, time.Minute)
	f.hangUp = true
	ws := dialArm(t, url, 0)
	send(t, ws, "forward")
	time.Sleep(100 * time.Millisecond)
	ws.UnderlyingConn().Close()
	eventually(t, "stopped over a new connection", func() bool { return f.saw("remote_cmd 0") == 1 && f.saw("stop_remote") == 1 })
}

// Words still in the pipe when a session ends don't keep its reader waiting for ever.
func TestTheReaderEndsWithItsSession(t *testing.T) {
	f, url := driveRig(t, time.Second)
	ws := dialArm(t, url, 0)
	defer ws.Close()
	burst := []byte{}
	for _, word := range append([]string{"backward"}, slices.Repeat([]string{"idle"}, 20)...) {
		burst = append(append(burst, 0x81, 0x80|byte(len(word)), 0, 0, 0, 0), word...) // a masked text frame
	}
	if _, err := ws.UnderlyingConn().Write(burst); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the unknown word ended it", func() bool { return f.saw("stop_remote") == 1 })
	eventually(t, "the reader is gone", func() bool {
		stacks := make([]byte, 1<<20)
		return !strings.Contains(string(stacks[:runtime.Stack(stacks, true)]), "remoteDrive.func")
	})
}

// Somebody with the old password loses the wheels at the next word after it changed.
func TestANewPasswordEndsTheDrive(t *testing.T) {
	var out atomic.Bool
	f, url := driveRigWith(t, time.Minute, driveRobot{signedOut: out.Load}, nil)
	ws := dialArm(t, url, 0)
	defer ws.Close()
	send(t, ws, "forward")
	eventually(t, "moving", func() bool { return f.saw("remote_cmd 1") == 1 })
	out.Store(true)
	send(t, ws, "left")
	eventually(t, "manual mode left", func() bool { return f.saw("stop_remote") == 1 })
	if f.saw("remote_cmd 2") != 0 {
		t.Fatal("drove on")
	}
}

// No drive word for idleLimit ends the session for good (the app is told, so it does
// not reconnect); "idle" heartbeats don't count, drive words do. A new arm right after
// is refused for idleCooldown, so an older app's automatic reconnect can't restart it.
func TestIdleLimitEndsTheSession(t *testing.T) {
	f, url := driveRigWith(t, 5*time.Second, driveRobot{}, func() {
		idleLimit, idleCooldown = 600*time.Millisecond, 700*time.Millisecond
	})
	ws := dialArm(t, url, 0)
	defer ws.Close()
	stopBeat := make(chan struct{})
	go func() { // the app's heartbeat (the only writer): "idle", and one drive word at 400 ms
		for i := 1; ; i++ {
			select {
			case <-stopBeat:
				return
			case <-time.After(100 * time.Millisecond):
				word := "idle"
				if i == 4 {
					word = "forward" // resets the limit
				}
				_ = ws.WriteMessage(websocket.TextMessage, []byte(word))
			}
		}
	}()
	time.Sleep(800 * time.Millisecond)
	if f.saw("stop_remote") != 0 {
		t.Fatal("ended although it drove 400 ms ago")
	}
	_ = ws.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, msg, err := ws.ReadMessage()
	close(stopBeat)
	if err != nil || !strings.HasPrefix(string(msg), "ended: ") {
		t.Fatalf("want the ended word, got %q %v", msg, err)
	}
	eventually(t, "manual mode left at once", func() bool { return f.saw("stop_remote") == 1 })
	if msg := dialRefused(t, url); !strings.Contains(msg, "Start again in a few seconds") {
		t.Fatalf("cool-down words: %q", msg)
	}
	time.Sleep(800 * time.Millisecond)
	ws2 := dialArm(t, url, 0)
	defer ws2.Close()
	eventually(t, "arms after the cool-down", func() bool { return f.saw("start_remote") == 2 })
}

// The idle clock survives a reconnect: dropping the line does not buy more time.
func TestIdleLimitCountsAcrossAResume(t *testing.T) {
	f, url := driveRigWith(t, 5*time.Second, driveRobot{}, func() { idleLimit = 900 * time.Millisecond })
	ws := dialArm(t, url, 0)
	time.Sleep(500 * time.Millisecond)
	ws.UnderlyingConn().Close()
	ws2 := dialArm(t, url, 0)
	defer ws2.Close()
	_ = ws2.SetReadDeadline(time.Now().Add(700 * time.Millisecond))
	_, msg, err := ws2.ReadMessage()
	if err != nil || !strings.HasPrefix(string(msg), "ended: ") {
		t.Fatalf("want the ended word within the old limit, got %q %v", msg, err)
	}
	if n := f.saw("start_remote"); n != 1 {
		t.Fatalf("start_remote %d times, want 1 (resumed)", n)
	}
}

// However a drive ends, at home or from away, the robot stays where it is.
func TestTheRobotStaysWhereItWasDriven(t *testing.T) {
	for name, end := range map[string]func(*testing.T, *websocket.Conn){
		"disarmed": func(t *testing.T, ws *websocket.Conn) { send(t, ws, "disarm") },
		"closed": func(_ *testing.T, ws *websocket.Conn) {
			_ = ws.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""))
		},
		"lost": func(_ *testing.T, ws *websocket.Conn) { ws.UnderlyingConn().Close() },
	} {
		for where, setup := range map[string]func(){"at home": asLocal, "from away": func() {}} {
			t.Run(name+" "+where, func(t *testing.T) {
				fr := &fakeRobot{state: bot.State{Docked: true, Battery: 80, HAState: "docked"}}
				f, url := driveRigWith(t, 50*time.Millisecond, fr.rb(), func() { setup(); homeEvery = 30 * time.Millisecond })
				ws := dialArm(t, url, 0)
				defer ws.Close()
				fr.set(bot.State{Battery: homeBattery + 1, HAState: "idle"}) // backed off the dock
				end(t, ws)
				eventually(t, "manual mode left", func() bool { return f.saw("stop_remote") == 1 })
				time.Sleep(200 * time.Millisecond)
				if fr.docked() != 0 {
					t.Fatal("sent home")
				}
			})
		}
	}
}

// Left somewhere, it goes home when its battery is low: not while somebody drives it or it is busy, three times at most,
// and no more once it is there.
func TestALowBatterySendsItHome(t *testing.T) {
	fr := &fakeRobot{state: bot.State{Docked: true, Battery: 80, HAState: "docked"}}
	_, url := driveRigWith(t, 50*time.Millisecond, fr.rb(), func() { homeEvery = 30 * time.Millisecond })
	low := bot.State{Battery: homeBattery, HAState: "idle"}
	stays := func(why string) {
		t.Helper()
		time.Sleep(150 * time.Millisecond)
		if fr.docked() != 0 {
			t.Fatal("sent home " + why)
		}
	}
	ws := dialArm(t, url, 0)
	fr.set(low)
	stays("under its driver")
	fr.set(bot.State{Battery: homeBattery, HAState: "cleaning"})
	send(t, ws, "disarm")
	ws.Close()
	stays("in the middle of a clean")
	fr.set(bot.State{Battery: -1, HAState: "idle"})
	stays("with an unknown battery")
	ws = dialArm(t, url, 0) // the watch goes on through a second drive
	fr.set(low)
	stays("under its second driver")
	send(t, ws, "disarm")
	ws.Close()
	eventually(t, "sent home", func() bool { return fr.docked() == homeTries })
	time.Sleep(200 * time.Millisecond)
	if n := fr.docked(); n != homeTries {
		t.Fatalf("Dock sent %d times", n)
	}
	fr.set(bot.State{Docked: true, Charging: true, Battery: homeBattery, HAState: "docked"})
	eventually(t, "the watch ends on the dock", func() bool { return marked() == "" })
}
