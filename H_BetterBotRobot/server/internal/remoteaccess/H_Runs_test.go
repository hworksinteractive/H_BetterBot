package remoteaccess

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/lastrun"
)

type fakeRuns map[string]lastrun.Run

func (f fakeRuns) List() []lastrun.Run {
	var out []lastrun.Run
	for _, r := range f {
		r.Points, r.Actions = nil, nil
		out = append(out, r)
	}
	return out
}

func (f fakeRuns) Get(id string) (*lastrun.Run, bool) {
	r, ok := f[id]
	return &r, ok
}

// fakeVPS is the relay's /agent/runs side: Basic auth, upsert by id.
type fakeVPS struct {
	mu     sync.Mutex
	stored map[string]lastrun.Run
	posts  int
}

func (v *fakeVPS) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if u, p, ok := r.BasicAuth(); !ok || u != "robot" || p != "right" {
		http.Error(w, `{"error":"robot login required"}`, http.StatusUnauthorized)
		return
	}
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/relay/agent/runs/known":
		out := []map[string]any{}
		for _, run := range v.stored {
			out = append(out, map[string]any{"id": run.ID, "ended": run.Ended})
		}
		json.NewEncoder(w).Encode(out)
	case r.Method == http.MethodPost && r.URL.Path == "/relay/agent/runs":
		var list []lastrun.Run
		if err := json.NewDecoder(r.Body).Decode(&list); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		v.posts++
		stored := 0
		errs := []map[string]any{}
		for _, run := range list {
			if run.MapID == "bad" {
				errs = append(errs, map[string]any{"id": run.ID, "error": "bad run"})
				continue
			}
			if old, ok := v.stored[run.ID]; !ok || run.Ended > old.Ended {
				v.stored[run.ID] = run
				stored++
			}
		}
		code := http.StatusOK
		if len(errs) > 0 && stored == 0 {
			code = http.StatusBadRequest // like the relay
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		json.NewEncoder(w).Encode(map[string]any{"stored": stored, "unchanged": len(list) - stored - len(errs), "errors": errs})
	default:
		http.NotFound(w, r)
	}
}

func TestRunsUploadOnlyNewOrGrown(t *testing.T) {
	vps := &fakeVPS{stored: map[string]lastrun.Run{
		"s20-1": {ID: "s20-1", Ended: 100},
		"s20-2": {ID: "s20-2", Ended: 200},
	}}
	srv := httptest.NewServer(vps)
	defer srv.Close()
	runs := fakeRuns{
		"s20-1": {ID: "s20-1", Ended: 100, Points: []float64{1, 2}, Actions: []int{2}}, // the VPS has it
		"s20-2": {ID: "s20-2", Ended: 250, Points: []float64{1, 2}, Actions: []int{2}}, // went on after it was closed
		"s20-3": {ID: "s20-3", Ended: 300, Points: []float64{3, 4}, Actions: []int{1}}, // new
	}
	a := &Agent{Runs: runs, Logger: quiet()}
	f := File{Base: srv.URL + "/relay", User: "robot", Password: "right"}
	sent, err := a.syncRuns(context.Background(), f)
	if err != nil || sent != 2 {
		t.Fatalf("sent %d, err %v", sent, err)
	}
	if got := vps.stored["s20-2"].Ended; got != 250 {
		t.Fatalf("grown run not replaced: ended %d", got)
	}
	if got := vps.stored["s20-3"]; len(got.Points) != 2 || len(got.Actions) != 1 {
		t.Fatalf("new run sent without its path: %+v", got)
	}
	// Everything is there now: nothing goes up again.
	if sent, err := a.syncRuns(context.Background(), f); err != nil || sent != 0 {
		t.Fatalf("second sync sent %d, err %v", sent, err)
	}
	if vps.posts != 1 {
		t.Fatalf("%d posts, want 1", vps.posts)
	}
	f.Password = "wrong"
	if _, err := a.syncRuns(context.Background(), f); err == nil {
		t.Fatal("wrong login accepted")
	}
}

// A run the VPS refuses is not sent again every sync, unless it changes.
func TestRefusedRunIsNotResent(t *testing.T) {
	vps := &fakeVPS{stored: map[string]lastrun.Run{}}
	srv := httptest.NewServer(vps)
	defer srv.Close()
	runs := fakeRuns{"s20-9": {ID: "s20-9", MapID: "bad", Ended: 900}}
	a := &Agent{Runs: runs, Logger: quiet()}
	f := File{Base: srv.URL + "/relay", User: "robot", Password: "right"}
	if sent, err := a.syncRuns(context.Background(), f); err != nil || sent != 0 {
		t.Fatalf("sent %d, err %v", sent, err)
	}
	if sent, err := a.syncRuns(context.Background(), f); err != nil || sent != 0 || vps.posts != 1 {
		t.Fatalf("resent: sent %d err %v posts %d", sent, err, vps.posts)
	}
	runs["s20-9"] = lastrun.Run{ID: "s20-9", MapID: "map", Ended: 950} // it grew: try again
	if sent, err := a.syncRuns(context.Background(), f); err != nil || sent != 1 {
		t.Fatalf("changed run: sent %d err %v", sent, err)
	}
}

// Without a robot password nothing leaves the robot, a login file or not.
func TestNoPasswordKeepsTheRunsHere(t *testing.T) {
	vps := &fakeVPS{stored: map[string]lastrun.Run{}}
	srv := httptest.NewServer(vps)
	defer srv.Close()
	f := kitFile()
	f.TunnelURL, f.Password = srv.URL+"/relay/tunnel", "right"
	path := filepath.Join(t.TempDir(), "tunnel.json")
	if err := Install(path, f); err != nil {
		t.Fatal(err)
	}
	asked, answer := make(chan struct{}), make(chan bool)
	a := &Agent{Path: path, Runs: fakeRuns{"s20-1": {ID: "s20-1", Ended: 100}}, Logger: quiet(),
		Ready: func() bool { asked <- struct{}{}; return <-answer }}
	a.init()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go a.syncLoop(ctx)
	for _, ready := range []bool{false, true} {
		a.Kick()
		select {
		case <-asked:
		case <-time.After(5 * time.Second):
			t.Fatal("the upload never asked for a password")
		}
		vps.mu.Lock()
		if len(vps.stored) != 0 {
			t.Error("a run went out without a password")
		}
		vps.mu.Unlock()
		answer <- ready
	}
	waitFor(t, "the upload with a password", func() bool { return a.Status().RunsSent == 1 })
}
