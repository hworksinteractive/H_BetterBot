package remoteaccess

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/lastrun"
)

// RunSource is the run recorder: summaries newest first, and one run in full.
type RunSource interface {
	List() []lastrun.Run
	Get(id string) (*lastrun.Run, bool)
}

const (
	syncEvery = 15 * time.Minute // also retries a failed upload
	batchMax  = 4 << 20          // bytes per POST (the VPS takes up to 16 MB)
)

var httpClient = &http.Client{Timeout: time.Minute}

// syncLoop uploads runs when the tunnel connects, when a run finishes, and every
// syncEvery. It runs on its own: a slow VPS never holds up the recorder.
func (a *Agent) syncLoop(ctx context.Context) {
	t := time.NewTicker(syncEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-a.kick:
		case <-t.C:
		}
		if a.Ready != nil && !a.Ready() {
			continue
		}
		f, _, err := Load(a.Path)
		if errors.Is(err, ErrNoFile) {
			continue
		}
		if err == nil {
			var sent int
			sent, err = a.syncRuns(ctx, f)
			a.set(func(s *Tunnel) { s.RunsSent += sent })
			if sent > 0 {
				a.Logger.Info("runs uploaded to the VPS", "runs", sent)
			}
		}
		var he *httpError
		if errors.As(err, &he) && he.status == http.StatusNotFound {
			// A relay without a run history (the public relay kit) answers 404.
			a.set(func(s *Tunnel) { s.RunsOff, s.RunsError = true, "" })
			if !a.runsOffLogged {
				a.runsOffLogged = true
				a.Logger.Info("the relay keeps no run history: run upload off")
			}
			continue
		}
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			a.set(func(s *Tunnel) { s.RunsError = err.Error() })
			a.Logger.Warn("run upload failed", "err", err)
			continue
		}
		a.runsOffLogged = false
		a.set(func(s *Tunnel) { s.RunsSynced, s.RunsError, s.RunsOff = time.Now(), "", false })
	}
}

// syncRuns asks the VPS which runs it has and sends the ones it lacks or holds
// an older copy of (a task closed as hanging that then went on keeps its id).
func (a *Agent) syncRuns(ctx context.Context, f File) (int, error) {
	a.init()
	var known []struct {
		ID    string `json:"id"`
		Ended int64  `json:"ended"`
	}
	if err := call(ctx, f, http.MethodGet, "/agent/runs/known", nil, &known); err != nil {
		return 0, err
	}
	have := make(map[string]int64, len(known))
	for _, k := range known {
		have[k.ID] = k.Ended
	}
	sent := 0
	ended := map[string]int64{} // the ended of each run in the batch, to remember rejections by
	var batch []json.RawMessage
	size := 0
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		body, err := json.Marshal(batch)
		if err != nil {
			return err
		}
		var res struct {
			Stored int `json:"stored"`
			Errors []struct {
				ID    string `json:"id"`
				Error string `json:"error"`
			} `json:"errors"`
		}
		if err := call(ctx, f, http.MethodPost, "/agent/runs", body, &res); err != nil {
			// a batch with nothing stored comes back 400, still listing what was wrong
			var he *httpError
			if !errors.As(err, &he) || he.status != http.StatusBadRequest || json.Unmarshal(he.body, &res) != nil || len(res.Errors) == 0 {
				return err
			}
		}
		for _, e := range res.Errors {
			a.Logger.Warn("the VPS rejected a run", "id", e.ID, "err", e.Error)
			a.rejected[e.ID] = ended[e.ID]
		}
		sent += res.Stored
		batch, size = batch[:0], 0
		return nil
	}
	for _, s := range a.Runs.List() {
		if e, ok := have[s.ID]; ok && e >= s.Ended {
			continue
		}
		if e, ok := a.rejected[s.ID]; ok && e == s.Ended {
			continue // refused before and unchanged since: sending it again would only be refused again
		}
		run, ok := a.Runs.Get(s.ID)
		if !ok {
			continue
		}
		data, err := json.Marshal(run)
		if err != nil {
			return sent, err
		}
		if size+len(data) > batchMax {
			if err := flush(); err != nil {
				return sent, err
			}
		}
		batch = append(batch, data)
		size += len(data)
		ended[s.ID] = s.Ended
	}
	return sent, flush()
}

// call is one request to the VPS with the robot's login (HTTP Basic).
func call(ctx context.Context, f File, method, path string, body []byte, out any) error {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, f.Base+path, rd)
	if err != nil {
		return err
	}
	req.SetBasicAuth(f.User, f.Password)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return &httpError{status: resp.StatusCode, text: fmt.Sprintf("%s %s: %s", method, path, resp.Status), body: data}
	}
	return json.Unmarshal(data, out)
}

type httpError struct {
	status int
	text   string
	body   []byte
}

func (e *httpError) Error() string {
	msg := bytes.TrimSpace(e.body)
	if len(msg) > 200 {
		msg = msg[:200]
	}
	return e.text + " " + string(msg)
}
