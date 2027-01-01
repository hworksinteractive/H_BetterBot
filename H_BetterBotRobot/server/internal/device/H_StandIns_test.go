//go:build linux

package device

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func makeFIFO(t *testing.T, path string) {
	t.Helper()
	if err := syscall.Mkfifo(path, 0o660); err != nil {
		t.Fatal(err)
	}
}

// writes reports whether a writer gets a request into the FIFO within a second, as control_center would.
func writes(path string) bool {
	done := make(chan error, 1)
	go func() {
		f, err := os.OpenFile(path, os.O_WRONLY, 0)
		if err == nil {
			_, err = f.Write([]byte(`{"request":"ota"}`))
			f.Close()
		}
		done <- err
	}()
	select {
	case err := <-done:
		return err == nil
	case <-time.After(time.Second):
		// let the stuck writer go so the test can end
		if f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0); err == nil {
			<-done
			f.Close()
		}
		return false
	}
}

func holdAt(t *testing.T, paths ...string) *fifoHold {
	t.Helper()
	old := otaFIFOs
	otaFIFOs = paths
	h := &fifoHold{lg: New(nil, nil).lg}
	t.Cleanup(func() { h.stop(); otaFIFOs = old })
	return h
}

// The robot's problem, and the stand-in's answer: with no reader a write hangs; held, writes go through again and
// again, writers coming and going; released, the next write hangs again (the FIFO is update-robotic's once more).
func TestHoldingTheOTAFIFOsLetsTheRobotWrite(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "upgrade_request")
	makeFIFO(t, fifo)
	if writes(fifo) {
		t.Fatal("a write with no reader went through: the test doesn't show the robot's problem")
	}
	h := holdAt(t, fifo)
	h.start()
	h.start() // a second start holds nothing twice
	if len(h.open) != 1 {
		t.Fatalf("holding %d", len(h.open))
	}
	for i := 0; i < 20; i++ {
		if !writes(fifo) {
			t.Fatalf("write %d hung while held", i)
		}
	}
	h.stop()
	h.stop()
	if writes(fifo) {
		t.Error("the FIFO is still held after stop")
	}
}

// Only FIFOs are held: a missing path is skipped and a plain file is left alone.
func TestOnlyFIFOsAreHeld(t *testing.T) {
	dir := t.TempDir()
	fifo, plain := filepath.Join(dir, "upgrade_request"), filepath.Join(dir, "bt_upgrade_request")
	makeFIFO(t, fifo)
	os.WriteFile(plain, []byte("keep"), 0o644)
	h := holdAt(t, filepath.Join(dir, "missing"), plain, fifo)
	h.start()
	if len(h.open) != 1 || h.open[0].Name() != fifo {
		t.Errorf("held %v", h.open)
	}
	if b, _ := os.ReadFile(plain); string(b) != "keep" {
		t.Error("the plain file was changed")
	}
}

func TestPruneKeepsTheNewestBagsAndNothingOld(t *testing.T) {
	dir := t.TempDir()
	old := bagDir
	bagDir = dir
	t.Cleanup(func() { bagDir = old })
	now := time.Now()
	put := func(name string, age time.Duration) {
		path := filepath.Join(dir, name)
		os.WriteFile(path, nil, 0o644)
		os.Chtimes(path, now.Add(-age), now.Add(-age))
	}
	for i := 0; i < 14; i++ {
		put(fmt.Sprintf("bag%02d.zip", i), time.Duration(i)*time.Hour) // bag00 newest
	}
	put("old.zip", 49*time.Hour)
	put("old.log", 49*time.Hour)
	put("new.log", time.Hour)
	os.Mkdir(filepath.Join(dir, "folder"), 0o755)
	os.Chtimes(filepath.Join(dir, "folder"), now.Add(-72*time.Hour), now.Add(-72*time.Hour))

	p := &bagPrune{lg: New(nil, nil).lg}
	p.prune(now)
	left, _ := os.ReadDir(dir)
	var names []string
	for _, e := range left {
		names = append(names, e.Name())
	}
	want := "[bag00.zip bag01.zip bag02.zip bag03.zip bag04.zip bag05.zip bag06.zip bag07.zip bag08.zip bag09.zip folder new.log]"
	if fmt.Sprint(names) != want {
		t.Errorf("left %v\nwant %s", names, want)
	}

	bagDir = filepath.Join(dir, "missing")
	p.prune(now) // no archive yet: nothing to do, no panic
	p.start()
	p.start()
	p.stop()
	p.stop()
}

// A robot that was never bound has no SwitchBot certificate, and SwitchBot's services run on it: a second reader would
// take its firmware requests. With the cloud switched off the stand-ins start again at every start.
func TestTheStandInsRunOnlyWithTheCloudSwitchedOff(t *testing.T) {
	p := newCloudProof(t, false)
	s := p.system()
	if err := s.SetCloudEnabled(false); err != nil {
		t.Fatal(err)
	}
	s.fifos.stop()
	next := p.system()
	next.SyncStandIns()
	if !writes(otaFIFOs[0]) {
		t.Error("cloud off: the OTA FIFO has no reader after a restart")
	}
	next.fifos.stop()
	if err := s.SetCloudEnabled(true); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(cloudFiles.Cert); err != nil {
		t.Fatal(err)
	}
	unbound := p.system()
	unbound.SyncStandIns()
	if len(unbound.fifos.open) != 0 || unbound.bags.quit != nil {
		t.Error("the stand-ins run on a robot that was never bound")
	}
}
