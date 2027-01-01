// Package passes cleans more often than the robot's firmware does in one task.
// The firmware takes 1 or 2 passes; for 3 and up the robot runs the same rooms or
// zones again (two passes a run, then the rest) once it is back on its dock, its
// mop washed and its battery charged enough. The plan lives in memory only, so
// after a restart or an update the robot never drives off by itself.
package passes

import (
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/bot"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/controller"
)

const (
	// NeedBattery is the charge the next run waits for. The firmware still goes
	// back to charge in the middle of a run on its own when it needs to.
	NeedBattery = 40

	washWait  = 3 * time.Minute // after a run the dock washes the mop first
	dockWait  = 5 * time.Minute // a run that ended away from the dock this long ago was stopped by hand or got stuck
	startWait = 3 * time.Minute // a start the robot took but never drove off on
	awayWait  = time.Minute     // off the dock this long, not one odd reading
	retryWait = time.Minute
	maxTries  = 3
	// A run that got this low may have gone home to charge in the middle of a pass
	// (the firmware goes on by itself after charging, Auto-Resume After Charge). It
	// stays open until the robot drives off again or sits full on its dock: a start
	// from us earlier would cut the rest of that pass off. High on purpose: too high
	// only waits longer.
	lowBattery = 30
	fullWait   = 10 * time.Minute // full and still on its dock: it isn't going on by itself
	chargeCap  = 8 * time.Hour
	// a run the robot begins this long after our last start isn't ours
	elsewhereGrace = 2 * time.Minute
	noteKeep       = 30 * time.Minute
)

// Target is what a clean covers: rooms, zones or (both empty) the whole home.
type Target struct {
	Rooms []string
	Areas [][][2]float64
}

// Starter is the part of controller.API the runner starts cleans with.
type Starter interface {
	CleanWholeMap(bot.CleanMode) error
	CleanRooms([]string, bot.CleanMode) error
	CleanAreas([][][2]float64, bot.CleanMode) error
}

// Progress is a plan in progress, for the apps.
type Progress struct {
	Total int `json:"total"`
	Done  int `json:"done"`
	// Running is the passes of the run now; 0 = at the dock, waiting for the next.
	Running int `json:"running"`
	// Waiting says what the next run waits for: dock, wash, battery or start ("" while
	// running), or charge: the run now got the battery low and the robot charges first.
	Waiting     string `json:"waiting,omitempty"`
	NeedBattery int    `json:"need_battery,omitempty"`
}

type plan struct {
	target    Target
	mode      bot.CleanMode
	total     int
	done      int
	running   int
	seen      bool // the recorder saw the run we started
	sentAt    time.Time
	endedAt   time.Time
	lowest    int // the lowest battery since the robot last left its dock (101 = none yet)
	wasDocked bool
	charging  bool // the run got low and the robot charges; it goes on by itself or we start the next once full
	fullSince time.Time
	backAt    time.Time // first seen on the dock after the run ended
	awaySince time.Time // first seen off it since
	holdUntil time.Time // a mop wash or bin emptying asked for at the dock
	retryAt   time.Time
	tries     int
	waiting   string
}

// Runner holds at most one plan. Start it with Run; hand it every robot command
// (controller.API.Watch -> Observe) and the recorder's run starts and ends.
type Runner struct {
	API  Starter
	Read func() (bot.State, error)
	Log  *slog.Logger
	Now  func() time.Time // nil = time.Now

	// sendMu is held from the decision to start a run until its start is answered, so the robot gets the starts in
	// the order the plans were made. Taken before mu.
	sendMu sync.Mutex
	self   atomic.Bool // set while the runner sends its own start (only that start is skipped)
	mu     sync.Mutex
	plan   *plan
	note   string
	noteAt time.Time
}

func (r *Runner) clock() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

// Start begins a clean of n passes: the first run at once, a plan for the rest.
// It replaces any plan.
func (r *Runner) Start(t Target, mode bot.CleanMode, n int) error {
	n = max(1, min(n, bot.PassesMax))
	first := min(n, bot.RobotPassesMax)
	mode.Times = first
	r.sendMu.Lock()
	defer r.sendMu.Unlock()
	r.mu.Lock()
	r.plan, r.note = nil, ""
	var p *plan
	if n > first {
		p = &plan{target: t, mode: mode, total: n, running: first, sentAt: r.clock(), lowest: 101}
		r.plan = p
	}
	r.mu.Unlock()
	err := r.send(t, mode)
	r.mu.Lock()
	defer r.mu.Unlock()
	if err != nil {
		if r.plan == p {
			r.plan = nil
		}
		return err
	}
	if p != nil && r.plan == p {
		r.Log.Info("passes: plan started", "total", n, "first_run", first)
	}
	return nil
}

func (r *Runner) send(t Target, mode bot.CleanMode) error {
	r.self.Store(true)
	defer r.self.Store(false)
	switch {
	case len(t.Rooms) > 0:
		return r.API.CleanRooms(t.Rooms, mode)
	case len(t.Areas) > 0:
		return r.API.CleanAreas(t.Areas, mode)
	default:
		return r.API.CleanWholeMap(mode)
	}
}

// Observe sees every robot command before it goes out. Pause, Resume, Find and
// settings keep the plan; a mop wash or bin emptying makes the next run wait for
// it; anything else (Stop, Dock, drying the mop, another clean) ends it.
func (r *Runner) Observe(c controller.Command) {
	// only our own start is skipped: a Stop or Dock someone sends at that moment still counts
	if r.self.Load() && c.FuncID == controller.FuncStartTask {
		return
	}
	switch c.FuncID {
	case controller.FuncTaskControl:
		if c.Action == "stop" {
			r.end("", "stopped")
		}
	case controller.FuncStartTask:
		r.end("", "another clean started")
	case controller.FuncRecharge:
		r.end("", "sent to the dock")
	case controller.FuncSelfClean:
		switch c.Action {
		case fmt.Sprint(controller.StationWashMop), fmt.Sprint(controller.StationEmptyDust):
			r.mu.Lock()
			if r.plan != nil {
				r.plan.holdUntil = r.clock().Add(washWait)
			}
			r.mu.Unlock()
		case fmt.Sprint(controller.StationDryOn):
			r.end("", "mop drying started")
		}
	}
}

// Cancel ends the plan at the user's word (no note: they know).
func (r *Runner) Cancel(why string) { r.end("", why) }

// end drops the plan; note is the sentence the apps show for a while ("" = none).
func (r *Runner) end(note, why string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.plan == nil {
		return
	}
	r.Log.Info("passes: plan ended early", "why", why, "done", r.plan.done, "total", r.plan.total)
	r.plan = nil
	r.note, r.noteAt = note, r.clock()
}

// RunStarted is the recorder seeing a new task. While we wait at the dock, a task
// we didn't start (the robot's button, the vendor app, a schedule, RC) ends the plan.
func (r *Runner) RunStarted() {
	r.mu.Lock()
	p := r.plan
	if p == nil {
		r.mu.Unlock()
		return
	}
	switch {
	case p.running > 0:
		// while charging: the robot going on by itself (or a clean started meanwhile; we can't tell them apart)
		p.seen, p.tries, p.charging = true, 0, false
		r.mu.Unlock()
		return
	case !p.sentAt.IsZero() && r.clock().Sub(p.sentAt) < elsewhereGrace:
		// our own start that reported an error but went through after all
		p.running, p.seen, p.tries, p.waiting = min(bot.RobotPassesMax, p.total-p.done), true, 0, ""
		r.mu.Unlock()
		return
	}
	r.mu.Unlock()
	r.end("Another clean started, so the other passes won't run.", "a task started elsewhere")
}

// RunEnded is the recorder closing a task; cleaned is false for a trip that
// cleaned nothing (then the plan ends: something went wrong out there).
func (r *Runner) RunEnded(cleaned bool) {
	r.mu.Lock()
	p := r.plan
	if p == nil || p.running == 0 || p.charging {
		r.mu.Unlock()
		return
	}
	if !cleaned {
		r.mu.Unlock()
		r.end("The last pass didn't clean anything, so the other passes won't run.", "a run without cleaning")
		return
	}
	p.endedAt, p.backAt, p.awaySince = r.clock(), time.Time{}, time.Time{}
	if p.lowest <= lowBattery {
		p.charging, p.seen, p.fullSince = true, true, time.Time{}
		r.Log.Info("passes: the battery got low, the run stays open while the robot charges", "lowest", p.lowest)
		r.mu.Unlock()
		return
	}
	p.done += p.running
	p.running, p.seen, p.tries = 0, false, 0
	if p.done >= p.total {
		r.Log.Info("passes: all done", "total", p.total)
		r.plan = nil
	}
	r.mu.Unlock()
}

// Tick decides about the next run. The robot is read before any lock: that can take seconds.
func (r *Runner) Tick() {
	r.mu.Lock()
	p := r.plan
	r.mu.Unlock()
	if p == nil {
		return
	}
	st, err := r.Read()
	known := err == nil && st.FaultsRead // a failed brain probe says nothing about dock or battery
	r.sendMu.Lock()
	defer r.sendMu.Unlock()
	r.mu.Lock()
	if r.plan != p {
		r.mu.Unlock()
		return
	}
	now := r.clock()
	if p.running > 0 && p.charging {
		if !known {
			r.mu.Unlock()
			return
		}
		if st.Docked {
			p.awaySince = time.Time{}
			if p.backAt.IsZero() {
				p.backAt = now
			}
		} else if p.awaySince.IsZero() {
			p.awaySince = now
		}
		away := !st.Docked && now.Sub(p.awaySince) >= awayWait
		// full: the robot says 100% or ChargeDone (it still reports charging on the dock when full)
		if st.Docked && (st.Battery >= 100 || strings.Contains(st.RunState, "ChargeDone")) {
			if p.fullSince.IsZero() {
				p.fullSince = now
			}
		} else {
			p.fullSince = time.Time{}
		}
		switch {
		case st.HAState == "error" || st.ErrorCode != 0 || len(st.Faults) > 0:
			r.mu.Unlock()
			r.end("The robot reports a problem, so the other passes won't run.", "fault while charging")
			return
		case away && !p.backAt.IsZero():
			// charged and off again by itself: its own Auto-Resume going on with the run
			p.charging, p.lowest, p.wasDocked = false, 101, false
			r.Log.Info("passes: the robot went on after charging", "done", p.done, "total", p.total)
		case away && now.Sub(p.endedAt) > dockWait:
			r.mu.Unlock()
			r.end("The robot didn't get back to its dock, so the other passes won't run.", "not docked")
			return
		case !p.fullSince.IsZero() && now.Sub(p.fullSince) >= fullWait:
			// full and still on its dock: that run is over, the next starts the usual way
			p.done += p.running
			p.running, p.charging, p.seen, p.tries = 0, false, false, 0
			if p.done >= p.total {
				r.Log.Info("passes: all done", "total", p.total)
				r.plan = nil
			}
		case now.Sub(p.endedAt) > chargeCap:
			r.mu.Unlock()
			r.end("The robot didn't finish charging, so the other passes won't run.", "charge took too long")
			return
		}
		r.mu.Unlock()
		return
	}
	if p.running > 0 {
		if known {
			// the lowest since it last left the dock, so a charge in the middle of a run doesn't count
			if !st.Docked && p.wasDocked {
				p.lowest = 101
			}
			p.wasDocked = st.Docked
			if st.Battery >= 0 {
				p.lowest = min(p.lowest, st.Battery)
			}
		}
		// the robot took the start but never drove off
		if known && !p.seen && now.Sub(p.sentAt) > startWait && st.Docked && st.HAState != "cleaning" {
			p.running = 0
			first := p.done == 0
			r.mu.Unlock()
			if first {
				// the user's own start: never started again by us
				r.end("The robot didn't start, so the other passes won't run.", "first run never drove off")
				return
			}
			r.failed(p, now, fmt.Errorf("it stayed on its dock"))
			return
		}
		r.mu.Unlock()
		return
	}
	if !known {
		r.mu.Unlock()
		return
	}
	if st.Docked {
		p.awaySince = time.Time{}
		if p.backAt.IsZero() {
			p.backAt = now
		}
	} else if p.awaySince.IsZero() {
		p.awaySince = now
	}
	away := !st.Docked && now.Sub(p.awaySince) >= awayWait
	switch {
	case st.HAState == "error" || st.ErrorCode != 0 || len(st.Faults) > 0:
		r.mu.Unlock()
		r.end("The robot reports a problem, so the other passes won't run.", "fault")
		return
	case !st.Docked:
		p.waiting = "dock"
		switch {
		case away && !p.backAt.IsZero():
			// back home after the run, then off again by itself (its button, the vendor app, RC)
			r.mu.Unlock()
			r.end("The robot left its dock, so the other passes won't run.", "left the dock")
			return
		case away && now.Sub(p.endedAt) > dockWait:
			r.mu.Unlock()
			r.end("The robot didn't get back to its dock, so the other passes won't run.", "not docked")
			return
		}
	case now.Sub(p.endedAt) > chargeCap:
		// never days later: nobody expects the robot to drive off by then
		r.mu.Unlock()
		r.end("The robot didn't charge enough in time, so the other passes won't run.", "waited too long at the dock")
		return
	case now.Sub(p.endedAt) < washWait || now.Before(p.holdUntil):
		p.waiting = "wash"
	case st.Battery < NeedBattery:
		p.waiting = "battery"
	case now.Before(p.retryAt):
		p.waiting = "start"
	default:
		n := min(bot.RobotPassesMax, p.total-p.done)
		mode := p.mode
		mode.Times = n
		p.running, p.sentAt, p.seen, p.waiting, p.lowest = n, now, false, "", 101
		target, done, total := p.target, p.done, p.total
		r.mu.Unlock()
		if err := r.send(target, mode); err != nil {
			r.mu.Lock()
			// the recorder saw it drive off before the answer came: the start went through
			took := r.plan == p && p.seen
			if r.plan == p && !took {
				p.running = 0
			}
			r.mu.Unlock()
			if !took {
				r.failed(p, now, err)
				return
			}
			r.Log.Warn("passes: the start answered with an error, but the robot drove off", "err", err)
		}
		r.Log.Info("passes: next run started", "passes", n, "done", done, "total", total)
		return
	}
	r.mu.Unlock()
}

// failed counts a start that didn't take; after maxTries the plan ends with the reason.
func (r *Runner) failed(p *plan, now time.Time, err error) {
	r.mu.Lock()
	if r.plan != p {
		r.mu.Unlock()
		return
	}
	p.tries++
	p.retryAt = now.Add(retryWait)
	p.waiting = "start"
	tries := p.tries
	r.mu.Unlock()
	r.Log.Warn("passes: next run didn't start", "try", tries, "err", err)
	if tries >= maxTries {
		r.end("The robot didn't start the next pass, so the other passes won't run.", "start refused")
	}
}

// Status is the plan in progress (nil = none) and the note about the last one
// that ended early ("" = none, kept for 30 minutes).
func (r *Runner) Status() (*Progress, string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.note != "" && r.clock().Sub(r.noteAt) > noteKeep {
		r.note = ""
	}
	if r.plan == nil {
		return nil, r.note
	}
	p := r.plan
	s := &Progress{Total: p.total, Done: p.done, Running: p.running}
	if p.charging {
		s.Waiting = "charge"
	} else if p.running == 0 {
		s.Waiting = p.waiting
		if s.Waiting == "" {
			s.Waiting = "wash"
		}
		if s.Waiting == "battery" {
			s.NeedBattery = NeedBattery
		}
	}
	return s, ""
}

// Run ticks until stop closes.
func (r *Runner) Run(stop <-chan struct{}) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			r.Tick()
		}
	}
}
