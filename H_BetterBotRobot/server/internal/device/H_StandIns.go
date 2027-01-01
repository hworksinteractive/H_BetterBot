package device

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// With the cloud off, two stopped SwitchBot services leave jobs the robot can't do without.
//
// update-robotic is the only reader of the OTA request FIFOs. control_center keeps writing requests, and opening a
// FIFO with no reader blocks for good: each request strands a worker of the pool control_center shares, and about a
// day later BackupMapBag, the first step of every clean, gets none and the robot stops cleaning, with no error code.
// fifoHold keeps a reader on them and drops what comes in.
//
// upload-recorder is the only one that deletes the recorder's bags. Without it /data fills, control_center can't
// save its state and a clean doesn't start. bagPrune deletes them by the uploader's limits.

var otaFIFOs = []string{"/data/upgrade/upgrade_request", "/data/upgrade/bt_upgrade_request"}

var bagDir = "/data/cache/recorder/archive"

var openFIFO = os.OpenFile // a var for the tests

const (
	bagExt     = ".zip"
	bagsKept   = 10
	bagMaxAge  = 48 * time.Hour // anything older goes, bag or not
	pruneEvery = 5 * time.Minute
)

// SyncStandIns starts or stops the stand-ins to match the cloud switch. This program restarts on its own (updates,
// a crash), so it runs at every start, not only when the switch moves.
func (s *System) SyncStandIns() {
	if !switchedOff() {
		s.fifos.stop()
		s.bags.stop()
		return
	}
	if err := s.fifos.start(); err != nil {
		s.lg.Error("the cloud is off and an OTA request FIFO has no reader: the robot stops cleaning in about a day", "err", err)
	}
	s.bags.start()
}

type fifoHold struct {
	lg *slog.Logger

	mu   sync.Mutex
	open []*os.File
}

// start opens every OTA FIFO this robot has. Read and write, not read only: a read-only open waits for a writer and
// sees the end of the file each time the last writer closes, which opens the gap again. An existing FIFO it can't
// open is an error: update-robotic must not stop then.
func (h *fifoHold) start() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.open) > 0 {
		return nil
	}
	var errs []error
	for _, path := range otaFIFOs {
		st, err := os.Stat(path)
		if err != nil {
			continue // which FIFOs exist depends on the model
		}
		if st.Mode()&os.ModeNamedPipe == 0 {
			h.lg.Warn("OTA request file is not a FIFO, left alone", "path", path)
			continue
		}
		f, err := openFIFO(path, os.O_RDWR, 0)
		if err != nil {
			errs = append(errs, fmt.Errorf("OTA request FIFO %s: %w", path, err))
			continue
		}
		h.open = append(h.open, f)
		go func() {
			if _, err := io.Copy(io.Discard, f); err != nil && !errors.Is(err, os.ErrClosed) {
				h.lg.Warn("OTA request FIFO reader stopped", "path", f.Name(), "err", err)
			}
		}()
	}
	if len(h.open) > 0 {
		h.lg.Info("holding the OTA request FIFOs", "count", len(h.open))
	}
	return errors.Join(errs...)
}

// stop lets go, for update-robotic to read them again.
func (h *fifoHold) stop() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, f := range h.open {
		f.Close()
	}
	if len(h.open) > 0 {
		h.lg.Info("OTA request FIFOs released", "count", len(h.open))
	}
	h.open = nil
}

type bagPrune struct {
	lg *slog.Logger

	mu      sync.Mutex
	quit    chan struct{}
	stopped chan struct{}
}

func (p *bagPrune) start() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.quit != nil {
		return
	}
	quit, stopped := make(chan struct{}), make(chan struct{})
	p.quit, p.stopped = quit, stopped
	go p.loop(quit, stopped)
	p.lg.Info("pruning the recorder archive", "dir", bagDir)
}

// loop prunes now and every pruneEvery until quit closes.
func (p *bagPrune) loop(quit, stopped chan struct{}) {
	defer close(stopped)
	every := time.NewTicker(pruneEvery)
	defer every.Stop()
	for now := time.Now(); ; now = time.Now() {
		p.prune(now)
		select {
		case <-quit:
			return
		case <-every.C:
		}
	}
}

// stop returns once no prune runs, so nothing of ours deletes bags after the uploader is back.
func (p *bagPrune) stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.quit != nil {
		close(p.quit)
		<-p.stopped
		p.quit, p.stopped = nil, nil
		p.lg.Info("recorder archive pruning stopped")
	}
}

// prune keeps the newest bags and removes every file past the age limit.
func (p *bagPrune) prune(now time.Time) {
	entries, err := os.ReadDir(bagDir)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil {
		p.lg.Warn("recorder archive unreadable", "err", err)
		return
	}
	type recording struct {
		path string
		at   time.Time
	}
	var kept []recording
	var old []string
	for _, e := range entries {
		fi, err := e.Info()
		if err != nil || !fi.Mode().IsRegular() {
			continue
		}
		path := filepath.Join(bagDir, e.Name())
		switch {
		case now.Sub(fi.ModTime()) > bagMaxAge:
			old = append(old, path)
		case strings.HasSuffix(e.Name(), bagExt):
			kept = append(kept, recording{path, fi.ModTime()})
		}
	}
	sort.Slice(kept, func(i, j int) bool { return kept[i].at.After(kept[j].at) })
	for i := bagsKept; i < len(kept); i++ {
		old = append(old, kept[i].path)
	}
	for _, path := range old {
		if err := os.Remove(path); err != nil {
			p.lg.Warn("recorder bag not removed", "path", path, "err", err)
		}
	}
	if len(old) > 0 {
		p.lg.Info("recorder archive pruned", "removed", len(old))
	}
}
