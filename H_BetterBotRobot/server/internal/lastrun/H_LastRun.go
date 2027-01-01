// Package lastrun follows the robot's path while a task runs and keeps the last
// finished runs (Keep of them, one JSON file each). The robot deletes its own
// track when a task ends, so without this the path is gone once it docks.
package lastrun

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/bot"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/controller"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/safefile"
)

// Run is one cleaning task as recorded on the robot. It is self-contained (map
// id, device, times, mode, path) so a server can store it as is.
type Run struct {
	ID      string        `json:"id"`      // "<device>-<started unix ms>"
	Device  string        `json:"device"`  // config deviceId
	MapID   string        `json:"map_id"`  // the robot's map uuid the path belongs to
	Started int64         `json:"started"` // unix ms
	Ended   int64         `json:"ended"`   // unix ms, 0 while running
	Seconds int           `json:"seconds"` // driving + cleaning time by the robot's own track clock (no station wash)
	AreaM2  float64       `json:"area_m2"` // estimated from the cleaning strokes
	Mode    bot.CleanMode `json:"mode"`    // the clean mode when the task started
	Points  []float64     `json:"points"`  // flat x,y in map metres
	Actions []int         `json:"actions"` // one per point, see controller.Track
}

type Recorder struct {
	TrailFile string
	Dir       string // one <id>.json per finished run
	Keep      int    // how many finished runs to keep
	MapFolder string
	Device    string
	Mode      func() bot.CleanMode
	// RunState is the controller's curr_running_state ("" if unknown). The robot
	// deletes and restarts its track on a mid-task station trip (refill, wash), so a
	// missing track only ends the run once the robot is resting.
	RunState func() string
	// OnSaved runs after a finished run is saved, with the lock held: it must not block.
	OnSaved func()
	// OnStarted runs when a new task's track appears, OnEnded when a task closes
	// (cleaned = false for a trip without cleaning). Lock held: they must not block.
	OnStarted func()
	OnEnded   func(cleaned bool)
	Logger    *slog.Logger

	mu      sync.Mutex
	cur     *Run
	last    *Run
	index   []Run     // summaries of the saved runs, newest first
	prePts  []float64 // path of the run's earlier track files (before a station trip)
	preActs []int
	segLen  int   // points in the current track file
	segMs   int64 // its newest entry's time
	preMove int64 // moving time of the earlier track files
	segMove int64 // moving time of the current one
	goneAt  time.Time
	askedAt time.Time // last state check for a track that stopped changing
}

const (
	// A run is closed after this long without a track even if the state stays busy.
	maxGap = 15 * time.Minute
	// Only a track written this recently starts a run. A task cut off by a reboot
	// or a flat battery leaves its file behind; that is not a robot cleaning now.
	freshTrack = 2 * time.Minute
)

// resting: the task is over. An unknown state ("" = the controller did not
// answer) is not resting; maxGap still closes the run in the end.
func resting(state string) bool {
	l := strings.ToLower(state)
	for _, w := range []string{"charging", "drying", "sleep", "idle", "standby"} {
		if strings.Contains(l, w) {
			return true
		}
	}
	return false
}

// Load reads the saved runs' summaries once and picks up the newest run.
// Call once before Run.
func (r *Recorder) Load() {
	files, _ := filepath.Glob(filepath.Join(r.Dir, "*.json"))
	r.index = r.index[:0]
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var run Run
		if json.Unmarshal(data, &run) != nil || run.ID == "" {
			continue
		}
		run.Points, run.Actions = nil, nil
		r.index = append(r.index, run)
	}
	sort.Slice(r.index, func(i, j int) bool { return r.index[i].Started > r.index[j].Started })
	if len(r.index) > 0 {
		r.last, _ = r.Get(r.index[0].ID)
	}
}

func (r *Recorder) Run(stop <-chan struct{}) {
	t := time.NewTicker(3 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			r.poll(time.Now())
		}
	}
}

func (r *Recorder) poll(now time.Time) {
	tr, err := controller.ReadTrack(r.TrailFile)
	if err != nil {
		r.Logger.Debug("track unreadable this tick", "err", err)
		return
	}
	var age time.Duration
	if fi, err := os.Stat(r.TrailFile); err == nil {
		age = now.Sub(fi.ModTime())
	}
	has := len(tr.Points) > 0
	// Ask the controller (a terminal round trip) before taking the lock, and only
	// when a run is open and its track has gone, or has stopped changing for long
	// (then at most every 30 s).
	state, asked := "", false
	if r.RunState != nil {
		r.mu.Lock()
		need := r.cur != nil && (!has || (age >= maxGap && now.Sub(r.askedAt) >= 30*time.Second))
		if need && has {
			r.askedAt = now
		}
		r.mu.Unlock()
		if need {
			state, asked = r.RunState(), true
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if has && r.cur != nil && age >= maxGap && asked && resting(state) {
		r.finish(now, "track stopped changing")
		return
	}
	if has {
		if r.cur == nil {
			if age >= freshTrack {
				return // a leftover from a task that never finished
			}
			started := now.UnixMilli() - tr.LastMs // right even if we started mid-task
			id := fmt.Sprintf("%s-%d", r.Device, started)
			// The last run closed as hanging and its track goes on: same task, so keep its
			// id (the start comes out a little different with every poll).
			resumed := r.last != nil && abs(started-r.last.Started) < 10_000
			if resumed {
				started, id = r.last.Started, r.last.ID
			}
			if !resumed && r.OnStarted != nil {
				r.OnStarted()
			}
			mapID, _ := controller.LoadMapID(r.MapFolder)
			r.cur = &Run{ID: id, Device: r.Device, MapID: mapID, Started: started, Mode: r.Mode()}
			r.prePts, r.preActs, r.segLen, r.segMs, r.preMove, r.segMove = nil, nil, 0, 0, 0, 0
		} else if tr.LastMs+2000 < r.segMs || len(tr.Actions) < r.segLen/2 {
			// a new track file within the same task (after a station trip): keep what came before
			r.prePts = append(r.prePts, r.cur.Points[len(r.prePts):]...)
			r.preActs = append(r.preActs, r.cur.Actions[len(r.preActs):]...)
			r.preMove += r.segMove
		}
		r.segLen, r.segMs, r.segMove = len(tr.Actions), tr.LastMs, tr.MoveMs
		r.cur.Points = append(append([]float64{}, r.prePts...), tr.Points...)
		r.cur.Actions = append(append([]int{}, r.preActs...), tr.Actions...)
		r.cur.Seconds = int((r.preMove + r.segMove) / 1000)
		r.goneAt = time.Time{}
		return
	}
	if r.cur == nil {
		return
	}
	if r.goneAt.IsZero() {
		r.goneAt = now
	}
	if asked && now.Sub(r.goneAt) < maxGap && !resting(state) {
		return // at the station mid-task; the track comes back when it drives out again
	}
	r.finish(now, "track gone")
}

// finish closes the open run and saves it. Called with mu held.
func (r *Recorder) finish(now time.Time, why string) {
	done := r.cur
	r.cur = nil
	r.prePts, r.preActs = nil, nil
	done.Ended = now.UnixMilli()
	// An RC session or a Dock press also leaves a track; with no cleaning in it,
	// it is not a run (the history and the last-run path keep the real one).
	cleaned := slices.ContainsFunc(done.Actions, Cleaning)
	if r.OnEnded != nil {
		r.OnEnded(cleaned)
	}
	if !cleaned {
		r.Logger.Info("trip without cleaning not kept", "why", why, "seconds", done.Seconds, "points", len(done.Actions))
		return
	}
	done.AreaM2 = CleanedArea(done.Points, done.Actions)
	r.last = done
	if err := r.save(done); err != nil {
		r.Logger.Error("save run", "err", err)
	} else {
		r.Logger.Info("run finished", "id", done.ID, "why", why, "seconds", done.Seconds, "area_m2", done.AreaM2, "points", len(done.Actions))
		if r.OnSaved != nil {
			r.OnSaved()
		}
	}
}

// Live is the running task, or else the last finished one (nil if none yet).
func (r *Recorder) Live() (run *Run, running bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cur != nil {
		c := *r.cur
		return &c, true
	}
	if r.last != nil {
		c := *r.last
		return &c, false
	}
	return nil, false
}

// List is the saved runs without their paths, newest first.
func (r *Recorder) List() []Run {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Run{}, r.index...)
}

// Get loads one saved run with its path.
func (r *Recorder) Get(id string) (*Run, bool) {
	if id == "" || strings.ContainsAny(id, `/\.`) {
		return nil, false
	}
	data, err := os.ReadFile(filepath.Join(r.Dir, id+".json"))
	if err != nil {
		return nil, false
	}
	var run Run
	if json.Unmarshal(data, &run) != nil {
		return nil, false
	}
	return &run, true
}

// save writes the run and drops the oldest beyond Keep.
// Called with mu held.
func (r *Recorder) save(run *Run) error {
	if err := os.MkdirAll(r.Dir, 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(run)
	if err != nil {
		return err
	}
	if err := safefile.Write(filepath.Join(r.Dir, run.ID+".json"), data, 0o644); err != nil {
		return err
	}
	sum := *run
	sum.Points, sum.Actions = nil, nil
	// the same task saved again (it resumed after being closed) replaces its entry
	kept := []Run{sum}
	for _, old := range r.index {
		if old.ID != run.ID {
			kept = append(kept, old)
		}
	}
	r.index = kept
	for len(r.index) > r.Keep {
		old := r.index[len(r.index)-1]
		os.Remove(filepath.Join(r.Dir, old.ID+".json"))
		r.index = r.index[:len(r.index)-1]
	}
	return nil
}

func abs(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// Cleaning reports whether an action code is the robot actually cleaning
// (edge lap or lines) rather than driving somewhere.
func Cleaning(action int) bool { return action == 1 || action == 2 }

// CleanedArea estimates the floor the cleaning strokes covered, on a 5 cm grid
// with a 25 cm cleaning width. Jumps over 1 m are gaps in the trail, not strokes.
func CleanedArea(points []float64, actions []int) float64 {
	const cell, half = 0.05, 0.125
	seen := map[[2]int32]struct{}{}
	mark := func(x, y float64) {
		for dx := -half; dx <= half+1e-9; dx += cell {
			for dy := -half; dy <= half+1e-9; dy += cell {
				if dx*dx+dy*dy <= half*half+1e-9 {
					seen[[2]int32{int32(math.Floor((x + dx) / cell)), int32(math.Floor((y + dy) / cell))}] = struct{}{}
				}
			}
		}
	}
	for i := 1; i < len(actions) && 2*i+1 < len(points); i++ {
		if !Cleaning(actions[i]) || !Cleaning(actions[i-1]) {
			continue
		}
		x0, y0, x1, y1 := points[2*i-2], points[2*i-1], points[2*i], points[2*i+1]
		d := math.Hypot(x1-x0, y1-y0)
		if d > 1 {
			continue
		}
		steps := int(d/cell) + 1
		for s := 0; s <= steps; s++ {
			f := float64(s) / float64(steps)
			mark(x0+(x1-x0)*f, y0+(y1-y0)*f)
		}
	}
	return math.Round(float64(len(seen))*cell*cell*10) / 10
}
