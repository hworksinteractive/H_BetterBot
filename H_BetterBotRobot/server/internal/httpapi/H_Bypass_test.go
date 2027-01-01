package httpapi

import (
	"errors"
	"slices"
	"sync"
	"testing"
	"time"
)

// speed is one message to the motors: m/s forward, rad/s to the left.
type speed struct{ x, turn float32 }

type fakeWheels struct {
	mu   sync.Mutex
	sent []speed
	err  error
}

func (f *fakeWheels) Drive(x, turn float32) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, speed{x, turn})
	return f.err
}

func (f *fakeWheels) all() []speed {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.sent)
}

// stopped: the last messages stand still, and nothing came in the meantime.
func (f *fakeWheels) stopped(t *testing.T) {
	t.Helper()
	eventually(t, "the motors stopped", func() bool {
		sent := f.all()
		return len(sent) >= 3 && slices.Equal(sent[len(sent)-3:], make([]speed, 3))
	})
	n := len(f.all())
	time.Sleep(100 * time.Millisecond)
	if m := len(f.all()); m != n {
		t.Fatalf("%d more messages after the stop", m-n)
	}
}

func (f *fakeWheels) pushing(t *testing.T, want speed) {
	t.Helper()
	n := len(f.all())
	eventually(t, "messages to the motors", func() bool { return len(f.all()) > n+20 })
	if got := f.all(); got[len(got)-1] != want {
		t.Fatalf("speed %v, want %v", got[len(got)-1], want)
	}
}

func TestSensorsAreNotBypassedUnasked(t *testing.T) {
	w := &fakeWheels{}
	f, url := driveRigWith(t, time.Second, driveRobot{wheels: w}, nil)
	ws := dialArm(t, url, 0)
	defer ws.Close()
	send(t, ws, "forward")
	eventually(t, "moving", func() bool { return f.saw("remote_cmd 1") == 1 })
	time.Sleep(100 * time.Millisecond)
	send(t, ws, "idle")
	eventually(t, "stopped", func() bool { return f.saw("remote_cmd 0") == 1 })
	if sent := w.all(); len(sent) != 0 {
		t.Fatalf("%d messages past the sensors", len(sent))
	}
}

// The press itself still reaches the robot; ours go out beside it, far more often than the robot's own.
func TestBypassGoesPastTheSensorsWhileHeld(t *testing.T) {
	w := &fakeWheels{}
	f, url := driveRigWith(t, time.Second, driveRobot{wheels: w}, nil)
	ws := dialArm(t, url, 0)
	defer ws.Close()
	send(t, ws, "bypass-on")
	time.Sleep(50 * time.Millisecond)
	if len(w.all()) != 0 {
		t.Fatal("moved without a press")
	}
	send(t, ws, "forward")
	time.Sleep(300 * time.Millisecond)
	if n := len(w.all()); n < 75 { // 150 at best; the robot's own come 50 times a second
		t.Errorf("%d messages in 300 ms", n)
	}
	w.pushing(t, speed{pushForward, 0})
	send(t, ws, "left")
	eventually(t, "turning left", func() bool { return f.saw("remote_cmd 2") == 1 })
	w.pushing(t, speed{0, pushTurn})
	send(t, ws, "right")
	eventually(t, "turning right", func() bool { return f.saw("remote_cmd 3") == 1 })
	w.pushing(t, speed{0, -pushTurn})
	send(t, ws, "idle")
	w.stopped(t)

	send(t, ws, "forward")
	w.pushing(t, speed{pushForward, 0})
	send(t, ws, "bypass-off")
	w.stopped(t)
	send(t, ws, "forward")
	time.Sleep(100 * time.Millisecond)
	w.stopped(t)
	send(t, ws, "disarm")
	eventually(t, "manual mode left", func() bool { return f.saw("stop_remote") == 1 })
}

func TestBypassEndsWithThePress(t *testing.T) {
	for name, end := range map[string]func(ws interface{ Close() error }){
		"no more words":       func(interface{ Close() error }) {},
		"the line drops":      func(ws interface{ Close() error }) { ws.Close() },
		"the program is told": func(interface{ Close() error }) { StopDriving(); <-driveSlot },
	} {
		t.Run(name, func(t *testing.T) {
			w := &fakeWheels{}
			_, url := driveRigWith(t, 5*time.Second, driveRobot{wheels: w}, nil)
			ws := dialArm(t, url, 0)
			defer ws.Close()
			send(t, ws, "bypass-on")
			send(t, ws, "forward")
			w.pushing(t, speed{pushForward, 0})
			asked := time.Now()
			end(ws.UnderlyingConn())
			w.stopped(t)
			if took := time.Since(asked); took > stopAfter+400*time.Millisecond {
				t.Errorf("the motors ran on for %v", took)
			}
		})
	}
}

func TestBypassIsOffAfterAReconnect(t *testing.T) {
	w := &fakeWheels{}
	f, url := driveRigWith(t, 5*time.Second, driveRobot{wheels: w}, nil)
	ws := dialArm(t, url, 0)
	send(t, ws, "bypass-on")
	ws.UnderlyingConn().Close()
	ws = dialArm(t, url, 0)
	defer ws.Close()
	send(t, ws, "forward")
	eventually(t, "moving", func() bool { return f.saw("remote_cmd 1") == 1 })
	time.Sleep(100 * time.Millisecond)
	if n := len(w.all()); n != 0 {
		t.Fatalf("%d messages past the sensors", n)
	}
}

// One press gets past the sensors for pushFor only, however long it lasts; the next one does again.
func TestALongPressGivesTheSensorsBack(t *testing.T) {
	old := pushFor
	t.Cleanup(func() { pushFor = old })
	w := &fakeWheels{}
	f, url := driveRigWith(t, time.Second, driveRobot{wheels: w}, func() { pushFor = 200 * time.Millisecond })
	ws := dialArm(t, url, 0)
	defer ws.Close()
	send(t, ws, "bypass-on")
	for range 5 {
		send(t, ws, "forward")
		time.Sleep(100 * time.Millisecond)
	}
	n := len(w.all())
	send(t, ws, "forward")
	time.Sleep(100 * time.Millisecond)
	if m := len(w.all()); n == 0 || m != n {
		t.Fatalf("%d messages, then %d more after the limit", n, m-n)
	}
	if f.saw("remote_cmd 1") != 6 {
		t.Error("the press itself ended with it")
	}
	send(t, ws, "idle")
	w.stopped(t)
	send(t, ws, "forward")
	w.pushing(t, speed{pushForward, 0})
}

// Without the robot's bus, or while it is down, the drive goes on as it would without the switch.
func TestBypassWithoutTheBus(t *testing.T) {
	down := &fakeWheels{err: errors.New("bus down")}
	for name, rb := range map[string]driveRobot{"none": {}, "down": {wheels: down}} {
		t.Run(name, func(t *testing.T) {
			f, url := driveRigWith(t, time.Second, rb, nil)
			ws := dialArm(t, url, 0)
			defer ws.Close()
			send(t, ws, "bypass-on")
			for range 3 {
				send(t, ws, "forward")
				time.Sleep(50 * time.Millisecond)
			}
			eventually(t, "the press goes through", func() bool { return f.saw("remote_cmd 1") == 3 })
		})
	}
	tried := slices.DeleteFunc(down.all(), func(s speed) bool { return s == speed{} })
	if len(tried) != 1 {
		t.Errorf("tried %d times in one press; want once", len(tried))
	}
}
