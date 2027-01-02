package httpapi

import (
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/bot"
)

const remoteNode = "/cc/iot/sim/"
const quietFan = "/cc/ll/set_fan_level 0\r\n"

// Confirmed against the official Manual Control buttons on the S20.
var directionCodes = map[string]int{"forward": 1, "left": 2, "right": 3}
var driveSlot = make(chan struct{}, 1)

// Lights is the headlight switch an RC session may use (bus.Publisher on the robot).
type Lights interface {
	Headlight(on bool) error
}

// Wheels is the way straight to the motors, past the robot's own sensors (bus.Publisher on the robot).
type Wheels interface {
	Drive(x, turn float32) error
}

// driveRobot is what an RC session uses. A nil field skips that part (tests, spec mode).
type driveRobot struct {
	control   string // address of the robot's control port, for the manual-mode socket
	lights    Lights
	wheels    Wheels
	speaker   Speaker
	recent    func(time.Duration) (bot.State, bool) // a state read moments ago, if there is one
	read      func() (bot.State, error)             // the state before arming, and before sending it home
	dock      func() error                          // for a robot left somewhere until its battery is low
	armed     func()                                // a session took over (ends the custom passes)
	updating  func() bool                           // an update is going in: no new session
	signedOut func() bool                           // the password changed since this driver connected
}

// readState reads the robot but gives up after wait; known is false then, or when the robot didn't answer.
func readState(rb driveRobot, wait time.Duration) (st bot.State, known bool) {
	if rb.read == nil {
		return bot.State{}, false
	}
	type result struct {
		st  bot.State
		err error
	}
	got := make(chan result, 1)
	go func() {
		st, err := rb.read()
		got <- result{st, err}
	}()
	select {
	case r := <-got:
		return r.st, r.err == nil && r.st.FaultsRead // a read that got nothing is no error
	case <-time.After(wait):
		return bot.State{}, false
	}
}

// stateToArm is the state somebody waits for before the controls are theirs: one from the last seconds when there is one.
func stateToArm(rb driveRobot) (st bot.State, known bool) {
	if rb.recent != nil {
		if st, ok := rb.recent(stateAge); ok {
			return st, true
		}
	}
	return readState(rb, stateWait)
}

// isRemoteCaller is remoteCaller; tests swap it (their loopback calls all look remote).
var isRemoteCaller = remoteCaller

// refuseDrive answers before the upgrade with a 403 the apps show as it is (the phone
// retries a 409 as "busy", and a word after the upgrade would only time out its arm).
func refuseDrive(w http.ResponseWriter, why string) { refuse(w, why, http.StatusForbidden) }

// rcLight is one RC session's headlight: off unless asked for, and switched off
// again when the session ends, however it ends.
type rcLight struct {
	lights Lights
	log    *slog.Logger
	on     bool
}

// word handles "light-on" / "light-off" and reports false for any other word.
func (l *rcLight) word(w string) bool {
	on := w == "light-on"
	if !on && w != "light-off" {
		return false
	}
	if l.lights == nil {
		return true
	}
	if err := l.lights.Headlight(on); err != nil {
		l.log.Warn("headlight", "on", on, "err", err)
		return true
	}
	l.on = on
	l.log.Info("headlight", "on", on)
	return true
}

func (l *rcLight) end() {
	if !l.on || l.lights == nil {
		return
	}
	if err := l.lights.Headlight(false); err != nil {
		l.log.Warn("headlight off at session end", "err", err)
		return
	}
	l.on = false
	l.log.Info("headlight", "on", false, "why", "session ended")
}

// Bypass sensors: when one of its edge or bumper sensors reports something, the robot backs off, about 50 messages a
// second to its motors. While a button is held, ours go out ten times as often, so the press wins.
const (
	pushEvery   = 2 * time.Millisecond
	pushForward = 0.28 // m/s
	pushTurn    = 0.8  // rad/s
)

// pushFor is how long one press gets past the sensors; after it the robot's own reactions count again.
var pushFor = 15 * time.Second

// rcBypass is one RC session's "Bypass sensors": off unless asked for, and off again after a reconnect.
type rcBypass struct {
	wheels  Wheels
	log     *slog.Logger
	on      bool
	ticker  *time.Ticker // runs only during a press
	pressed string       // the direction held, "" when none
	x, turn float32
	until   time.Time
}

func newBypass(wheels Wheels, log *slog.Logger) *rcBypass {
	b := &rcBypass{wheels: wheels, log: log, ticker: time.NewTicker(time.Hour)}
	b.ticker.Stop()
	return b
}

// word handles "bypass-on" / "bypass-off" and reports false for any other word.
func (b *rcBypass) word(w string) bool {
	if w != "bypass-on" && w != "bypass-off" {
		return false
	}
	b.release()
	b.on = w == "bypass-on" && b.wheels != nil
	b.log.Info("bypass sensors", "on", b.on)
	return true
}

// press is called with every drive word; only the first one of a press starts something.
func (b *rcBypass) press(direction string) {
	if !b.on || b.pressed == direction {
		return
	}
	b.pressed, b.x, b.turn, b.until = direction, 0, 0, time.Now().Add(pushFor)
	switch direction {
	case "forward":
		b.x = pushForward
	case "left":
		b.turn = pushTurn
	case "right":
		b.turn = -pushTurn
	}
	b.ticker.Reset(pushEvery)
}

// push sends the speed once more. Without the bus the robot still has the press itself.
func (b *rcBypass) push() {
	if b.pressed == "" {
		return // a tick that was already waiting when the press ended
	}
	if time.Now().After(b.until) {
		b.ticker.Stop()
		return
	}
	if err := b.wheels.Drive(b.x, b.turn); err != nil {
		b.ticker.Stop()
		b.log.Warn("bypass sensors", "err", err)
	}
}

// release stops the motors; the robot's own stop comes right after it.
func (b *rcBypass) release() {
	if b.pressed == "" {
		return
	}
	b.pressed = ""
	b.ticker.Stop()
	for range 3 {
		_ = b.wheels.Drive(0, 0)
	}
}

// Drive session timing. Over the internet (the VPS relay) words arrive in bursts
// and late, so a gap only stops the wheels; the session itself survives gaps and
// even a dropped connection for a while.
var (
	firstWordWait = 5 * time.Second        // for "arm" after the upgrade; nothing moves before it
	stopAfter     = 650 * time.Millisecond // no word this long while moving: wheels stop (the dead-man)
	lostAfter     = 15 * time.Second       // no word at all this long: the session is over
	holdFor       = 20 * time.Second       // manual mode kept (stopped) for a driver whose connection dropped

	armBatteryMin = 20                      // on the dock below this, driving off waits for the charge
	stateAge      = 12 * time.Second        // a state this young is good enough to arm on
	stateWait     = 1500 * time.Millisecond // for a read before arming; slower counts as unknown
	homeWait      = 10 * time.Second        // for the read before Dock, which nobody waits for
	homeBattery   = 15                      // a robot left where it was driven goes to its dock at this charge
	homeEvery     = time.Minute             // how often its battery is looked at
	homeTries     = 3                       // Dock is sent this often, then it stays (stuck, no way back)
	idleLimit     = 15 * time.Minute        // no drive word this long: the session ends
	idleCooldown  = 16 * time.Second        // arms refused after that end, or an older app's reconnect starts it again
)

// driveSession is what one drive session keeps across reconnects.
type driveSession struct {
	remote    bool      // driven from outside the home at some point
	lastDrive time.Time // the last drive word, for the idle limit
}

// held is manual mode kept after a dropped connection, the robot stopped, so the
// driver's reconnect resumes it without a new start_remote (which on the station
// backs it off again).
var held struct {
	mu        sync.Mutex
	conn      net.Conn
	timer     *time.Timer
	s         driveSession
	home      *time.Timer // looks at the battery of a robot left off its dock
	idleEnded time.Time   // when the idle limit last ended a session
	speaker   Speaker     // the one the last drive took
}

// driving reports a drive session now, or manual mode held for a driver who dropped. Both are read under the lock:
// a session that drops or resumes meanwhile goes from one to the other.
func driving() bool {
	held.mu.Lock()
	defer held.mu.Unlock()
	return held.conn != nil || len(driveSlot) > 0
}

// endDrive tells the session under way to end.
var endDrive = make(chan struct{})

// StopDriving ends a drive, held or not, before the program stops or is replaced: the robot goes on with its last
// command, and nobody would be left to stop it. The slot stays taken, so no new drive starts after it.
func StopDriving() {
	giveUp := time.After(2 * time.Second)
	for ended := false; !ended; {
		select {
		case endDrive <- struct{}{}:
		case driveSlot <- struct{}{}:
			ended = true
		case <-giveUp:
			ended = true
		}
	}
	held.mu.Lock()
	defer held.mu.Unlock()
	if held.conn != nil {
		stopRemote(held.conn)
		held.conn = nil
	}
	if held.speaker != nil {
		held.speaker.GiveBack()
	}
}

// driveMark stands while a drive is under way and as long as the robot is off its dock after one, so a program that finds
// it at its start knows what it has to go on with. In the robot's memory, not on its disk: a restart of the robot ends
// manual mode anyway.
var driveMark = filepath.Join(os.TempDir(), "hbetterbot-driving")

const markDriving, markOut = "driving", "out"

func setMark(mark string, log *slog.Logger) {
	if err := os.WriteFile(driveMark, []byte(mark), 0o600); err != nil {
		log.Warn("drive mark", "err", err)
	}
}

func clearMark() { _ = os.Remove(driveMark) }

// finishBrokenDrive ends a drive this program was stopped in the middle of (a crash, a kill): the robot stops its wheels
// by itself after two seconds without a driver, but it would stay in manual mode. A robot that was left somewhere before
// is only watched again.
func finishBrokenDrive(rb driveRobot, log *slog.Logger) {
	mark, err := os.ReadFile(driveMark)
	if err != nil {
		return
	}
	if string(mark) == markOut {
		held.mu.Lock()
		defer held.mu.Unlock()
		stayOutLocked(rb, log)
		return
	}
	ctl, err := net.DialTimeout("tcp", rb.control, time.Second)
	for tries := 0; err != nil && tries < 30; tries++ {
		time.Sleep(2 * time.Second) // the robot's own program may be starting too
		ctl, err = net.DialTimeout("tcp", rb.control, time.Second)
	}
	if err != nil {
		log.Warn("a broken drive could not be ended", "err", err)
		return
	}
	held.mu.Lock()
	defer held.mu.Unlock()
	if held.conn != nil || len(driveSlot) > 0 {
		ctl.Close()
		return // driven again already
	}
	stopRemote(ctl)
	log.Info("manual control ended", "why", "H Better Bot was stopped during a drive")
	stayOutLocked(rb, log)
}

// enterManual resumes held manual mode (with its session) or starts it with fresh.
// Under held.mu, so a hold that expires right now can never stop a session that has
// just started, and neither can a Dock for a low battery.
func enterManual(rb driveRobot, fresh driveSession, log *slog.Logger) (ctl net.Conn, resumed bool, s driveSession, err error) {
	held.mu.Lock()
	defer held.mu.Unlock()
	if held.conn != nil {
		ctl, s, held.conn = held.conn, held.s, nil
		held.timer.Stop()
		s.remote = s.remote || fresh.remote
		return ctl, true, s, nil
	}
	ctl, err = net.DialTimeout("tcp", rb.control, 150*time.Millisecond)
	if err != nil {
		return nil, false, fresh, err
	}
	go func() { _, _ = io.Copy(io.Discard, ctl) }()
	// before the start, which the robot would announce
	if rb.speaker != nil {
		held.speaker = rb.speaker
		if err := rb.speaker.Take(); err != nil {
			log.Warn("the robot keeps its own voice during this drive", "err", err)
		}
	}
	if err := writeRemote(ctl, remoteNode+"start_remote\r\n"); err != nil {
		ctl.Close()
		if rb.speaker != nil {
			rb.speaker.GiveBack()
		}
		return nil, false, fresh, err
	}
	return ctl, false, fresh, nil
}

// hold keeps manual mode for holdFor, then leaves it unless a session took it back.
func hold(ctl net.Conn, s driveSession, rb driveRobot, log *slog.Logger) {
	held.mu.Lock()
	defer held.mu.Unlock()
	held.conn, held.s = ctl, s
	held.timer = time.AfterFunc(holdFor, func() {
		held.mu.Lock()
		defer held.mu.Unlock()
		if held.conn != ctl {
			return // resumed
		}
		held.conn = nil
		stopRemote(ctl)
		log.Info("manual control ended", "why", "the driver did not come back")
		stayOutLocked(rb, log)
	})
}

// stayOutLocked is the end of a drive: the robot has its voice back and stays where it was driven to. Only a low battery
// sends it to its dock: looked at every homeEvery until it is back there, however it got there. The caller holds held.mu.
func stayOutLocked(rb driveRobot, log *slog.Logger) {
	if rb.speaker != nil {
		rb.speaker.GiveBack()
	}
	if rb.dock == nil {
		clearMark()
		return
	}
	setMark(markOut, log)
	if held.home != nil {
		return // watched already, from a drive before
	}
	tries := 0
	held.home = time.AfterFunc(homeEvery, func() {
		// read before the lock: a slow answer must not keep a new driver waiting
		st, known := readState(rb, homeWait)
		held.mu.Lock()
		defer held.mu.Unlock()
		if held.home == nil {
			return
		}
		if held.conn == nil && len(driveSlot) == 0 && known {
			if st.Docked {
				held.home = nil
				clearMark()
				return
			}
			// anything but idle: it cleans, or is on its way home already
			if st.HAState == "idle" && st.Battery >= 0 && st.Battery <= homeBattery && tries < homeTries {
				tries++
				err := rb.dock()
				log.Info("sent to the dock", "why", "low battery where it was left", "battery", st.Battery, "err", err)
			}
		}
		held.home.Reset(homeEvery)
	})
}

func remoteDrive(w http.ResponseWriter, r *http.Request, rb driveRobot, log *slog.Logger) {
	select {
	case driveSlot <- struct{}{}:
		defer func() { <-driveSlot }()
	default:
		http.Error(w, "Somebody else is driving the robot right now.", http.StatusConflict)
		return
	}
	// A resume is never refused: the driver is out there with the robot already off
	// the dock. A fresh start is, on the dock with a low battery (off the dock it is
	// allowed: driving a stuck robot home is the rescue), right after an idle end and
	// while an update goes in. The update asks driving() once it is marked as going in and
	// this asks after taking the slot, so one of the two always sees the other.
	held.mu.Lock()
	resumable, cooling := held.conn != nil, time.Since(held.idleEnded) < idleCooldown
	held.mu.Unlock()
	var st bot.State
	var known bool
	if !resumable {
		if cooling {
			refuseDrive(w, idleEndText+" Start again in a few seconds.")
			return
		}
		if rb.updating != nil && rb.updating() {
			refuseDrive(w, "An update is being installed. Drive again when it is done.")
			return
		}
		st, known = stateToArm(rb)
		if known && st.Docked && st.Battery >= 0 && st.Battery < armBatteryMin {
			refuseDrive(w, fmt.Sprintf("The battery is at %d%%. Driving off the dock waits until it has charged to %d%%.", st.Battery, armBatteryMin))
			log.Info("drive refused", "why", "low battery on the dock", "battery", st.Battery)
			return
		}
	}
	upgrader := websocket.Upgrader{}
	ws, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer ws.Close()
	ws.SetReadLimit(16)
	_ = ws.SetReadDeadline(time.Now().Add(firstWordWait))
	_, data, err := ws.ReadMessage()
	quiet := string(data) == "arm-quiet"
	if err != nil || (!quiet && string(data) != "arm") {
		return
	}
	ctl, resumed, sess, err := enterManual(rb, driveSession{remote: isRemoteCaller(r), lastDrive: time.Now()}, log)
	if err != nil {
		return
	}
	// A deliberate end (disarm word, clean close, a robot write failing) leaves manual
	// mode at once; a dropped connection holds it for the driver to come back. However it
	// ends, the robot stays where it is.
	setMark(markDriving, log)
	using.set(&using.driving, sess.remote)
	lost, idleEnd, why := false, false, "disarmed"
	defer func() {
		using.clear(&using.driving)
		// a stop that can't be written: nothing to hold, stopRemote tries over a new connection
		keep := lost && writeRemote(ctl, remoteNode+"remote_cmd 0\r\n") == nil
		if keep {
			hold(ctl, sess, rb, log)
		} else {
			stopRemote(ctl)
			held.mu.Lock()
			if idleEnd {
				held.idleEnded = time.Now()
			}
			stayOutLocked(rb, log)
			held.mu.Unlock()
		}
		log.Info("drive session ended", "why", why, "held", keep)
	}()
	if quiet && writeRemote(ctl, quietFan) != nil {
		why = "robot write failed"
		return
	}
	_ = ws.SetWriteDeadline(time.Now().Add(2 * time.Second))
	if err := ws.WriteMessage(websocket.TextMessage, []byte("armed")); err != nil {
		lost, why = true, "connection dropped"
		return
	}
	log.Info("drive session armed", "resumed", resumed, "remote", sess.remote, "docked", known && st.Docked)
	if rb.armed != nil {
		rb.armed()
	}
	light := &rcLight{lights: rb.lights, log: log}
	defer light.end() // runs before the stop / hold above
	bypass := newBypass(rb.wheels, log)
	defer bypass.release() // the same

	words := make(chan string, 4)
	readErr := make(chan error, 1)
	over := make(chan struct{})
	defer close(over)
	go func() {
		defer close(words)
		for {
			_ = ws.SetReadDeadline(time.Now().Add(lostAfter))
			_, data, err := ws.ReadMessage()
			if err != nil {
				readErr <- err
				return
			}
			select {
			case words <- string(data):
			case <-over:
				return
			}
		}
	}()
	deadman := time.NewTimer(stopAfter)
	deadman.Stop()
	// The idle limit counts from the last drive word, across reconnects; "idle" and the
	// light don't count. The timer re-arms itself to whatever is left when it fires.
	idle := time.NewTimer(time.Until(sess.lastDrive.Add(idleLimit)))
	defer idle.Stop()
	var moving bool
	var nextMute time.Time
	for {
		select {
		case <-endDrive:
			why = "H Better Bot is stopping"
			return
		case <-idle.C:
			if left := time.Until(sess.lastDrive.Add(idleLimit)); left > 0 {
				idle.Reset(left)
				continue
			}
			// "ended: <words>" tells the app this is not a drop to reconnect from.
			_ = ws.SetWriteDeadline(time.Now().Add(2 * time.Second))
			_ = ws.WriteMessage(websocket.TextMessage, []byte("ended: "+idleEndText))
			_ = ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
			idleEnd, why = true, "no drive word for "+idleLimit.String()
			return
		case <-bypass.ticker.C:
			bypass.push()
		case <-deadman.C:
			bypass.release()
			if moving {
				if writeRemote(ctl, remoteNode+"remote_cmd 0\r\n") != nil {
					why = "robot write failed"
					return
				}
				moving = false
				log.Info("drive words late, wheels stopped")
			}
			continue
		case direction, ok := <-words:
			if !ok {
				err := <-readErr
				if websocket.IsCloseError(err, websocket.CloseNormalClosure) {
					why = "closed by the driver"
				} else {
					lost, why = true, "connection dropped: "+err.Error()
				}
				return
			}
			if rb.signedOut != nil && rb.signedOut() {
				why = "the password was changed"
				return
			}
			if light.word(direction) || bypass.word(direction) {
				continue
			}
			if direction == "idle" {
				deadman.Stop()
				bypass.release()
				if moving && writeRemote(ctl, remoteNode+"remote_cmd 0\r\n") != nil {
					why = "robot write failed"
					return
				}
				moving = false
				continue
			}
			code, ok := directionCodes[direction]
			if !ok {
				if direction != "disarm" {
					why = "unknown word"
				}
				return
			}
			if !moving {
				nextMute = time.Time{} // mute the fan right as it starts moving
			}
			moving = true
			sess.lastDrive = time.Now()
			deadman.Reset(stopAfter)
			bypass.press(direction)
			if writeRemote(ctl, fmt.Sprintf("%sremote_cmd %d\r\n", remoteNode, code)) != nil {
				why = "robot write failed"
				return
			}
			if quiet && !time.Now().Before(nextMute) {
				if writeRemote(ctl, quietFan) != nil {
					why = "robot write failed"
					return
				}
				nextMute = time.Now().Add(500 * time.Millisecond)
			}
		}
	}
}

// idleEndText is shown by the apps when the idle limit ends a session.
var idleEndText = fmt.Sprintf("Stopped: %d minutes without a move.", int(idleLimit.Minutes()))

func writeRemote(conn net.Conn, command string) error {
	if err := conn.SetWriteDeadline(time.Now().Add(150 * time.Millisecond)); err != nil {
		return err
	}
	_, err := io.WriteString(conn, command)
	return err
}

// stopRemote stops the wheels, leaves manual mode and closes the connection; over a new one when this one is dead.
func stopRemote(conn net.Conn) {
	defer conn.Close()
	command := remoteNode + "remote_cmd 0\r\n" + remoteNode + "stop_remote\r\n"
	if writeRemote(conn, command) == nil {
		return
	}
	fallback, err := net.DialTimeout("tcp", conn.RemoteAddr().String(), 150*time.Millisecond)
	if err != nil {
		return
	}
	defer fallback.Close()
	_ = writeRemote(fallback, command)
}
