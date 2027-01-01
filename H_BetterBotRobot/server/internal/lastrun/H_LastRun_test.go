package lastrun

import (
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/bot"
)

func newRecorder(t *testing.T) *Recorder {
	dir := t.TempDir()
	return &Recorder{
		TrailFile: filepath.Join(dir, "current_task", "track.json"),
		Dir:       filepath.Join(dir, "hbetterbot", "runs"),
		Keep:      100,
		MapFolder: dir,
		Device:    "s20",
		Mode: func() bot.CleanMode {
			return bot.CleanMode{Type: "sweep_mop", FanLevel: 4, WaterLevel: 5, Times: 1}
		},
		Logger: slog.New(slog.DiscardHandler),
	}
}

// writeTrack writes the robot's track as it would at time at (the file time counts).
func writeTrack(t *testing.T, path, body string, at time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

func TestRunIsKeptAfterTheRobotDeletesTheTrack(t *testing.T) {
	r := newRecorder(t)
	t0 := time.UnixMilli(1_800_000_000_000)

	if run, _ := r.Live(); run != nil {
		t.Fatal("no run yet, but Live returned one")
	}
	// Mid-task the file is an open array; 20 s into the task.
	writeTrack(t, r.TrailFile, "[\n[0,0,0,1000,0,0],\n[0,0.5,0,5000,1,3],\n[0,1,0,10000,4,2],\n[1,1,0,20000,4,2],\n", t0)
	r.poll(t0)
	run, running := r.Live()
	if !running || run == nil || len(run.Actions) != 4 || run.Started != t0.UnixMilli()-20000 || run.Mode.WaterLevel != 5 {
		t.Fatalf("live run wrong: running=%v %+v", running, run)
	}

	// Later poll: more path, same run.
	writeTrack(t, r.TrailFile, "[\n[0,0,0,1000,0,0],\n[0,0.5,0,5000,1,3],\n[0,1,0,10000,4,2],\n[1,1,0,20000,4,2],\n[1,1.25,0,23000,4,2],\n[0,1.25,0,30000,4,2]\n]", t0.Add(10*time.Second))
	r.poll(t0.Add(10 * time.Second))
	if run, _ := r.Live(); run.ID != "s20-"+itoa(t0.UnixMilli()-20000) || len(run.Actions) != 6 {
		t.Fatalf("second poll: %+v", run)
	}

	// Task ends: the robot deletes the file.
	os.Remove(r.TrailFile)
	end := t0.Add(15 * time.Second)
	r.poll(end)
	run, running = r.Live()
	if running || run == nil || run.Ended != end.UnixMilli() || run.Seconds != 30 {
		t.Fatalf("finished run wrong: running=%v %+v", running, run)
	}
	// Two 1 m lines 25 cm apart plus the step between them: roughly 0.5-0.7 m^2.
	if run.AreaM2 < 0.45 || run.AreaM2 > 0.75 {
		t.Errorf("area %v m^2", run.AreaM2)
	}

	// A restart of the program loads it back.
	again := newRecorder(t)
	again.Dir = r.Dir
	again.Load()
	if got, _ := again.Live(); got == nil || got.ID != run.ID || len(got.Points) != len(run.Points) {
		t.Fatalf("reload: %+v", got)
	}
}

func TestDrivingIsNotCleaning(t *testing.T) {
	pts := []float64{0, 0, 0, 1, 0, 2}
	if a := CleanedArea(pts, []int{3, 3, 5}); a != 0 {
		t.Errorf("driving counted as %v m^2", a)
	}
	if a := CleanedArea(pts, []int{2, 2, 2}); a < 0.4 || a > 0.6 {
		t.Errorf("a 2 m line = %v m^2, want about 0.5", a)
	}
	// A jump in the trail is not a stroke.
	if a := CleanedArea([]float64{0, 0, 5, 5}, []int{2, 2}); a != 0 {
		t.Errorf("jump counted as %v m^2", a)
	}
}

func itoa(v int64) string { return strconv.FormatInt(v, 10) }

func TestKeepsOnlyTheNewestRuns(t *testing.T) {
	r := newRecorder(t)
	r.Keep = 10
	t0 := time.UnixMilli(1_800_000_000_000)
	for i := 0; i < 12; i++ {
		start := t0.Add(time.Duration(i) * time.Hour)
		writeTrack(t, r.TrailFile, "[[0,0,0,1000,4,2],[0,1,0,2000,4,2]]", start)
		r.poll(start)
		os.Remove(r.TrailFile)
		r.poll(start.Add(time.Minute))
	}
	runs := r.List()
	if len(runs) != 10 {
		t.Fatalf("kept %d runs, want 10", len(runs))
	}
	if runs[0].Started <= runs[9].Started || runs[0].Points != nil {
		t.Errorf("list not newest first or carries paths: %+v", runs[0])
	}
	if _, ok := r.Get(runs[0].ID); !ok {
		t.Error("newest run not loadable")
	}
	files, _ := filepath.Glob(filepath.Join(r.Dir, "*.json"))
	if len(files) != 10 {
		t.Errorf("%d files on disk, want 10", len(files))
	}
	// A restart rebuilds the same list from disk.
	again := newRecorder(t)
	again.Dir, again.Keep = r.Dir, 10
	again.Load()
	if l := again.List(); len(l) != 10 || l[0].ID != runs[0].ID {
		t.Errorf("reloaded list wrong: %d runs", len(l))
	}
	for _, bad := range []string{"", "../x", `..\x`, "a.b"} {
		if _, ok := r.Get(bad); ok {
			t.Errorf("Get(%q) should be refused", bad)
		}
	}
}

// A refill mid-task: the robot deletes its track, fills up at the station, and
// starts a new track file when it drives back out. That is still one run.
func TestStationTripStaysOneRun(t *testing.T) {
	r := newRecorder(t)
	state := "SweepingMopping"
	r.RunState = func() string { return state }
	t0 := time.UnixMilli(1_800_000_000_000)

	writeTrack(t, r.TrailFile, "[[0,0,0,1000,0,0],[0,1,0,60000,4,2],[1,1,0,120000,4,2]]", t0)
	r.poll(t0)
	os.Remove(r.TrailFile)
	state = "FillingWater"
	r.poll(t0.Add(30 * time.Second))
	if _, running := r.Live(); !running {
		t.Fatal("run closed during the refill")
	}
	// back out: a new file, its clock restarted
	state = "SweepingMopping"
	writeTrack(t, r.TrailFile, "[[1,1,0,9000,0,0],[1,2,0,20000,4,2]]", t0.Add(90*time.Second))
	r.poll(t0.Add(90 * time.Second))
	run, running := r.Live()
	if !running || len(run.Actions) != 5 || run.Points[0] != 0 || run.Points[9] != 2 {
		t.Fatalf("restarted track not appended: %+v", run)
	}
	writeTrack(t, r.TrailFile, "[[1,1,0,9000,0,0],[1,2,0,20000,4,2],[2,2,0,30000,4,2]]", t0.Add(100*time.Second))
	r.poll(t0.Add(100 * time.Second))
	if run, _ := r.Live(); len(run.Actions) != 6 {
		t.Fatalf("growing second file: %d points", len(run.Actions))
	}
	// the task ends: washing with the file still there, then it goes, then drying
	os.Remove(r.TrailFile)
	state = "DeeplyWashing"
	r.poll(t0.Add(200 * time.Second))
	if _, running := r.Live(); !running {
		t.Fatal("closed while still washing")
	}
	state = "Drying"
	r.poll(t0.Add(260 * time.Second))
	run, running = r.Live()
	if running || len(run.Actions) != 6 || len(r.List()) != 1 {
		t.Fatalf("want one finished run of 6 points, got running=%v %d points, %d runs", running, len(run.Actions), len(r.List()))
	}
}

func TestStuckBusyStateStillClosesTheRun(t *testing.T) {
	r := newRecorder(t)
	r.RunState = func() string { return "BackingToWash" }
	t0 := time.UnixMilli(1_800_000_000_000)
	writeTrack(t, r.TrailFile, "[[0,0,0,1000,4,2],[0,1,0,2000,4,2]]", t0)
	r.poll(t0)
	os.Remove(r.TrailFile)
	r.poll(t0.Add(time.Minute))
	if _, running := r.Live(); !running {
		t.Fatal("closed too early")
	}
	r.poll(t0.Add(17 * time.Minute))
	if _, running := r.Live(); running {
		t.Fatal("never closed although the track has been gone for 16 minutes")
	}
}

func TestRestingStates(t *testing.T) {
	for state, want := range map[string]bool{"Charging": true, "Drying": true, "Sleeping": true, "Idle": true,
		"BackingToCharge": false, "BackingToWash": false, "FillingWater": false, "DeeplyWashing": false, "": false} {
		if resting(state) != want {
			t.Errorf("resting(%q) = %v", state, !want)
		}
	}
}

// The robot keeps logging its (unmoving) pose while it washes at the end; that is not run time.
func TestSecondsCountMovingTimeOnly(t *testing.T) {
	r := newRecorder(t)
	r.RunState = func() string { return "Drying" }
	t0 := time.UnixMilli(1_800_000_000_000)
	writeTrack(t, r.TrailFile, "[[0,0,0,1000,4,2],[0,1,0,90000,4,2],[0,1,0,200000,6,6],[0,1,0,300000,6,6]]", t0)
	r.poll(t0)
	os.Remove(r.TrailFile)
	r.poll(t0.Add(time.Minute))
	run, _ := r.Live()
	if run.Seconds != 90 {
		t.Errorf("seconds = %d, want 90 (the wash at the station does not count)", run.Seconds)
	}
}

// A task cut off by a reboot or a flat battery leaves its track behind. The page
// must not show that as a robot cleaning now; if the task resumes, it is a run.
func TestLeftoverTrackIsNotARun(t *testing.T) {
	r := newRecorder(t)
	r.RunState = func() string { return "Charging" }
	t0 := time.UnixMilli(1_800_000_000_000)
	writeTrack(t, r.TrailFile, "[[0,0,0,1000,4,2],[0,1,0,60000,4,2]]", t0.Add(-time.Hour))
	r.poll(t0)
	if run, running := r.Live(); running || run != nil {
		t.Fatalf("an hour-old track became a run: %+v", run)
	}
	writeTrack(t, r.TrailFile, "[[0,0,0,1000,4,2],[0,1,0,60000,4,2],[1,1,0,70000,4,2]]", t0.Add(10*time.Second))
	r.poll(t0.Add(10 * time.Second))
	if _, running := r.Live(); !running {
		t.Fatal("the track grew again but no run opened")
	}
}

// A task that ends without the robot deleting its track: closed once the track
// has stopped changing for maxGap and the robot rests, never while it is paused.
// If the task then goes on, it is the same run, saved once.
func TestStaleTrackClosesWhenResting(t *testing.T) {
	r := newRecorder(t)
	state, asks := "Paused", 0
	r.RunState = func() string { asks++; return state }
	t0 := time.UnixMilli(1_800_000_000_000)
	writeTrack(t, r.TrailFile, "[[0,0,0,1000,4,2],[0,1,0,20000,4,2]]", t0)
	r.poll(t0)
	if asks != 0 {
		t.Fatalf("asked the controller %d times while the track was fresh", asks)
	}
	for i := 0; i <= 20; i++ { // a minute of polls every 3 s, 16 min after the last write
		r.poll(t0.Add(16*time.Minute + time.Duration(3*i)*time.Second))
	}
	if _, running := r.Live(); !running {
		t.Fatal("closed a paused task")
	}
	if asks > 3 {
		t.Errorf("asked the controller %d times in a minute, want at most every 30 s", asks)
	}
	state = "Charging"
	r.poll(t0.Add(18 * time.Minute))
	run, running := r.Live()
	if running || run == nil || len(r.List()) != 1 {
		t.Fatalf("stale track while charging not closed: running=%v %+v", running, run)
	}
	// it resumes: the same track grows; read on a later poll its start comes out
	// ~0.4 s off, still the same run
	state = "SweepingMopping"
	at := t0.Add(20 * time.Minute)
	writeTrack(t, r.TrailFile, "[[0,0,0,1000,4,2],[0,1,0,20000,4,2],[1,1,0,"+itoa((20*time.Minute+20*time.Second).Milliseconds()-400)+",4,2]]", at)
	r.poll(at)
	os.Remove(r.TrailFile)
	state = "Drying"
	r.poll(at.Add(time.Minute))
	l := r.List()
	if len(l) != 1 || l[0].ID != run.ID {
		t.Fatalf("resumed task saved as %d entries: %+v", len(l), l)
	}
	if got, _ := r.Get(run.ID); got == nil || len(got.Actions) != 3 {
		t.Fatalf("saved run not the longer path: %+v", got)
	}
}

// An RC session or a Dock press writes a track too (seen on a real robot: 13 s / 2 points, 24 s / 6 points).
// Without a cleaning stroke it is not a run: nothing saved, the last real run stays the last run.
func TestTripsWithoutCleaningAreNotRuns(t *testing.T) {
	r := newRecorder(t)
	r.RunState = func() string { return "Charging" }
	t0 := time.UnixMilli(1_800_000_000_000)
	writeTrack(t, r.TrailFile, "[[0,0,0,1000,4,2],[0,1,0,60000,4,2]]", t0)
	r.poll(t0)
	os.Remove(r.TrailFile)
	r.poll(t0.Add(time.Minute))
	real, _ := r.Live()
	for i, trip := range []string{"[[0,0,0,1000,0,0],[0,-0.5,0,13000,0,0]]", "[[0,-0.5,0,1000,0,5],[0,0,0,20000,0,6]]"} {
		at := t0.Add(time.Duration(10+i) * time.Hour)
		writeTrack(t, r.TrailFile, trip, at)
		r.poll(at)
		os.Remove(r.TrailFile)
		r.poll(at.Add(time.Minute))
	}
	if l := r.List(); len(l) != 1 || l[0].ID != real.ID {
		t.Fatalf("trips without cleaning were saved: %+v", l)
	}
	if last, running := r.Live(); running || last == nil || last.ID != real.ID {
		t.Fatalf("last run is not the real run any more: %+v", last)
	}
}
