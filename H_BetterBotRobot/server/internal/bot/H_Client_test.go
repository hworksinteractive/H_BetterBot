package bot

import (
	"bufio"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeTerminal stands in for control_center's terminal: it greets every new
// connection and answers each command line from a table (no entry = silence).
type fakeTerminal struct {
	t       *testing.T
	ln      net.Listener
	answers map[string]string

	mu       sync.Mutex
	received []string
	conns    int
	dropNext bool // close the next connection right after its greeting
}

func newFakeTerminal(t *testing.T, answers map[string]string) *fakeTerminal {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeTerminal{t: t, ln: ln, answers: answers}
	t.Cleanup(func() { ln.Close() })
	go f.serve()
	return f
}

func (f *fakeTerminal) serve() {
	for {
		conn, err := f.ln.Accept()
		if err != nil {
			return
		}
		f.mu.Lock()
		f.conns++
		drop := f.dropNext
		f.dropNext = false
		f.mu.Unlock()
		go func() {
			defer conn.Close()
			conn.Write([]byte("welcome to the terminal\r\n"))
			if drop {
				time.Sleep(50 * time.Millisecond) // after the client has taken the greeting
				return
			}
			lines := bufio.NewScanner(conn)
			for lines.Scan() {
				cmd := strings.TrimSpace(lines.Text())
				f.mu.Lock()
				f.received = append(f.received, cmd)
				answer := f.answers[cmd]
				f.mu.Unlock()
				if answer != "" {
					conn.Write([]byte(answer))
				}
			}
		}()
	}
}

func (f *fakeTerminal) client() *Client {
	c := NewClient(f.ln.Addr().String(), time.Second, 30*time.Millisecond)
	f.t.Cleanup(func() { c.Close() })
	return c
}

func (f *fakeTerminal) sent(cmd string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, r := range f.received {
		if r == cmd {
			n++
		}
	}
	return n
}

func TestAskReturnsTheAnswerWithoutTheGreeting(t *testing.T) {
	f := newFakeTerminal(t, map[string]string{"/cc/ping": "pong\r\n"})
	c := f.client()
	for range 3 {
		out, err := c.Ask("/cc/ping")
		if err != nil || out != "pong\r\n" {
			t.Fatalf("Ask = %q, %v", out, err)
		}
	}
	f.mu.Lock()
	conns := f.conns
	f.mu.Unlock()
	if conns != 1 {
		t.Fatalf("%d connections for three commands, want one kept open", conns)
	}
}

func TestASilentCommandIsNeverSentTwice(t *testing.T) {
	f := newFakeTerminal(t, nil)
	c := f.client()
	if _, err := c.Ask("/cc/iot/sim/fill_hum"); !errors.Is(err, ErrNoAnswer) {
		t.Fatalf("a silent command: %v, want ErrNoAnswer", err)
	}
	time.Sleep(50 * time.Millisecond)
	if n := f.sent("/cc/iot/sim/fill_hum"); n != 1 {
		t.Fatalf("the command reached the robot %d times", n)
	}
}

func TestADeadConnectionIsReplacedAndTheCommandSentOnce(t *testing.T) {
	f := newFakeTerminal(t, map[string]string{"/cc/ping": "pong\r\n"})
	c := f.client()
	f.mu.Lock()
	f.dropNext = true
	f.mu.Unlock()
	// the first connection dies before the answer: the command goes again on a fresh one
	out, err := c.Ask("/cc/ping")
	if err != nil || out != "pong\r\n" {
		t.Fatalf("Ask after a dropped connection = %q, %v", out, err)
	}
	if n := f.sent("/cc/ping"); n != 1 {
		t.Fatalf("the robot got the command %d times, want 1", n)
	}
}

func TestNoTerminalIsAnError(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	c := NewClient(addr, 200*time.Millisecond, 30*time.Millisecond)
	if _, err := c.Ask("/cc/ping"); err == nil {
		t.Fatal("no terminal, but no error")
	}
}

const brainAnswer = `log line before
{"status":{"battery_percent":87,"fan_level":3,"curr_running_state":"Sleeping","is_charging":true,
"is_on_base":false,"is_on_charge_base":true,"is_fan_fault":false},
"faults":{"wheel":["LeaveGround"],"brush":["RollBrushStucked","SideBrushStucked"]},"error_code_set":[12,3]}
log line after
`

func TestPollReadsBothDumps(t *testing.T) {
	f := newFakeTerminal(t, map[string]string{
		nodePrintBrain: brainAnswer,
		nodePrintIot:   `{"srv":{"state":5},"cloud_conn":{"is_connected":true}}`,
	})
	r := New(f.client())
	if _, ok := r.Recent(time.Hour); ok {
		t.Error("a recent state before the first read")
	}
	st, err := r.Read()
	if err != nil {
		t.Fatal(err)
	}
	if last, ok := r.Recent(time.Minute); !ok || last.Battery != 87 {
		t.Errorf("the state just read isn't the recent one: %+v %v", last, ok)
	}
	if _, ok := r.Recent(0); ok {
		t.Error("an old state counts as recent")
	}
	if st.Battery != 87 || st.FanSpeed != "Strong" || st.RunState != "Sleeping" || !st.Charging || !st.Docked {
		t.Fatalf("status block read wrong: %+v", st)
	}
	if !st.FaultsRead || strings.Join(st.Faults, ",") != "LeaveGround,RollBrushStucked,SideBrushStucked" {
		t.Fatalf("faults: %v", st.Faults)
	}
	if len(st.ErrorCodes) != 2 || st.ErrorCodes[0] != 3 || st.ErrorCodes[1] != 12 {
		t.Fatalf("error codes: %v", st.ErrorCodes)
	}
	if st.WorkingStatus != 5 || !st.CloudConnected || st.HAState != "cleaning" {
		t.Fatalf("iot dump read wrong: %+v", st)
	}
	r.CloudOff = func() bool { return true }
	if off, _ := r.Read(); off.CloudConnected {
		t.Error("with the SwitchBot cloud off, the link to the local one reads as SwitchBot's")
	}
}

func TestPollWithoutAnswersKnowsNothing(t *testing.T) {
	f := newFakeTerminal(t, nil)
	r := New(f.client())
	st, err := r.Read()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := r.Recent(time.Hour); ok {
		t.Error("an unanswered poll counts as a state")
	}
	if st.Battery != -1 || st.FaultsRead || st.HAState != "idle" || st.FanSpeed != "" {
		t.Fatalf("an unanswered poll claims to know things: %+v", st)
	}
}

func TestCleanModeIsReadFromTheRobot(t *testing.T) {
	f := newFakeTerminal(t, map[string]string{
		nodePrintCleanMode: `{"type":"mop","fan_level":2,"water_level":4,"times":2}`,
	})
	m, err := New(f.client()).ReadMode()
	if err != nil || m != (CleanMode{Type: "mop", FanLevel: 2, WaterLevel: 4, Times: 2}) {
		t.Fatalf("CleanMode = %+v, %v", m, err)
	}
	empty := newFakeTerminal(t, map[string]string{nodePrintCleanMode: `{"type":""}`})
	if _, err := New(empty.client()).ReadMode(); err == nil {
		t.Fatal("a clean mode without a type was accepted")
	}
}

func TestRoomsComeFromTheLabelsFile(t *testing.T) {
	old := labelsPath
	t.Cleanup(func() { labelsPath = old })
	labelsPath = filepath.Join(t.TempDir(), "labels.json")
	os.WriteFile(labelsPath, []byte(`{"uuid":"x","data":[{"id":"ROOM_1","name":"Kitchen"},
		{"id":"ZONE_7","name":"not a room"},{"id":"ROOM_2","name":""}]}`), 0o600)
	f := newFakeTerminal(t, nil)
	rooms, err := New(f.client()).Rooms()
	if err != nil {
		t.Fatal(err)
	}
	if len(rooms) != 2 || rooms[0] != (Room{"ROOM_1", "Kitchen"}) || rooms[1] != (Room{"ROOM_2", "ROOM_2"}) {
		t.Fatalf("rooms: %+v", rooms)
	}
	if f.sent(nodePrintMap) != 0 {
		t.Fatal("asked the map database although the labels had rooms")
	}
}

func TestRoomsFallBackToTheMapDatabase(t *testing.T) {
	old := labelsPath
	t.Cleanup(func() { labelsPath = old })
	for _, labels := range []string{"", "{broken", `{"data":[{"id":"ZONE_1","name":"x"}]}`} {
		labelsPath = filepath.Join(t.TempDir(), "labels.json")
		if labels != "" {
			os.WriteFile(labelsPath, []byte(labels), 0o600)
		}
		f := newFakeTerminal(t, map[string]string{nodePrintMap: `{"uuid":"m","rooms_set":["ROOM_3","ROOM_9"]}`})
		rooms, err := New(f.client()).Rooms()
		if err != nil || len(rooms) != 2 || rooms[1] != (Room{"ROOM_9", "ROOM_9"}) {
			t.Fatalf("labels %q: rooms %+v, %v", labels, rooms, err)
		}
	}
}

// A line break would make two commands of one: the second answer would be read as the next command's.
func TestACommandWithALineBreakIsRefused(t *testing.T) {
	f := newFakeTerminal(t, map[string]string{"/cc/ping": "pong\r\n"})
	c := f.client()
	for _, two := range []string{"/cc/ping\r\n/cc/iot/sim/explore", "/cc/ping\n/cc/iot/sim/explore\n", "/cc/ping\r/cc/iot/sim/explore"} {
		if _, err := c.Ask(two); !errors.Is(err, errLineBreak) {
			t.Errorf("%q: %v", two, err)
		}
	}
	if out, err := c.Ask("/cc/ping\r\n"); err != nil || out != "pong\r\n" {
		t.Errorf("a line break at the end only: %q, %v", out, err)
	}
	if f.sent("/cc/ping") != 1 || f.sent("/cc/iot/sim/explore") != 0 {
		t.Error("part of a refused command reached the robot")
	}
}

// An answer that never goes quiet must not hold up every command after it.
func TestAnAnswerWithoutAnEndIsCutOff(t *testing.T) {
	saved := longestAnswer
	longestAnswer = 200 * time.Millisecond
	t.Cleanup(func() { longestAnswer = saved })
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				if _, err := bufio.NewReader(conn).ReadString('\n'); err != nil {
					return
				}
				for start := time.Now(); time.Since(start) < 2*time.Second; time.Sleep(5 * time.Millisecond) {
					if _, err := conn.Write([]byte("a log line\r\n")); err != nil {
						return
					}
				}
			}()
		}
	}()
	c := NewClient(ln.Addr().String(), time.Second, 50*time.Millisecond)
	defer c.Close()
	if _, err := c.Ask("/cc/log"); !errors.Is(err, errEndless) {
		t.Errorf("Ask: %v, want errEndless", err)
	}
}
