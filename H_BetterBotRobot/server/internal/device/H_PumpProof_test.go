//go:build linux

package device

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/bot"
)

// The pump proof drives the real InstallPumpTable / RecoverPumpTable against
// fake sudo, systemctl and pidof. The fake systemctl is this test binary
// (TestFakeSweepbot): on each restart it takes the next mode from a list and
// writes sweepbot's pump lines for the table on disk, writes them late, or
// writes nothing. A child process (TestPumpChild) is stopped at each step of a
// change to stand in for a crash or power cut. Linux and root only (install -o
// root), so it runs in the golang container with the rest of the tests.

const proofStock = `{"mcu_params":[{"device_name":"x","peristaltic_pump":{"control_mode":1,"param":[
{"duty":0,"open_time":0,"close_time":0},
{"duty":200,"open_time":200,"close_time":40000},
{"duty":200,"open_time":200,"close_time":30000},
{"duty":200,"open_time":200,"close_time":50000},
{"duty":200,"open_time":200,"close_time":40000},
{"duty":200,"open_time":1200,"close_time":6000},
{"duty":200,"open_time":1200,"close_time":1200},
{"duty":200,"open_time":1200,"close_time":1200}]}}]}`

func TestDecidePumpRecovery(t *testing.T) {
	cases := []struct {
		name                     string
		before, after, cur, prev string
		want                     pumpRecovery
	}{
		{"never reached the file", "A", "B", "A", "A", pumpClear},
		{"new file in, prev saved", "A", "B", "B", "A", pumpRestore},
		{"new file in, prev lost", "A", "B", "B", "", pumpLeave},
		{"new file in, prev is something else", "A", "B", "B", "C", pumpLeave},
		{"a third file", "A", "B", "C", "A", pumpLeave},
		{"table missing", "A", "B", "", "A", pumpLeave},
		{"broken marker", "", "", "A", "A", pumpLeave},
		{"marker without new", "A", "", "A", "A", pumpLeave},
	}
	for _, c := range cases {
		if got := decidePumpRecovery(c.before, c.after, c.cur, c.prev); got != c.want {
			t.Errorf("%s: got %d, want %d", c.name, got, c.want)
		}
	}
	if b, a := parsePumpMarker([]byte("old=abc\nnew=def\n")); b != "abc" || a != "def" {
		t.Errorf("marker read as %q %q", b, a)
	}
}

// TestFakeSweepbot is the fake "systemctl restart" (a helper, skipped otherwise).
func TestFakeSweepbot(t *testing.T) {
	if os.Getenv("HBB_FAKE_SWEEPBOT") == "" {
		t.Skip("helper process for the pump proof")
	}
	dir := os.Getenv("HBB_FAKE_DIR")
	modes, _ := os.ReadFile(filepath.Join(dir, "modes"))
	list := strings.Split(strings.TrimSpace(string(modes)), ",")
	mode := list[0]
	if len(list) > 1 {
		os.WriteFile(filepath.Join(dir, "modes"), []byte(strings.Join(list[1:], ",")), 0o644)
	}
	table := os.Getenv("HBB_FAKE_TABLE")
	lines := ""
	if steps, err := bot.ReadPumpTable(table); err == nil {
		for i, s := range steps {
			lines += fmt.Sprintf("[info] 蠕动泵 %d 档 duty: %d, open_time: %d, close_time: %d\n", i, s.Duty, s.OnMs, s.OffMs)
		}
	}
	logPath := filepath.Join(dir, "sweepbot.log")
	switch mode {
	case "load":
		f, _ := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		f.WriteString(lines)
		f.Close()
	case "late":
		late := filepath.Join(dir, "late.txt")
		os.WriteFile(late, []byte(lines), 0o644)
		exec.Command("sh", "-c", fmt.Sprintf("(sleep 5; cat '%s' >> '%s') >/dev/null 2>&1 &", late, logPath)).Run()
	case "never-noprev":
		os.Remove(filepath.Join(filepath.Dir(table), "."+filepath.Base(table)+".prev"))
	}
	os.Exit(0)
}

// TestPumpChild runs one change and is stopped at HBB_PUMP_DIE_AT (a helper).
func TestPumpChild(t *testing.T) {
	if os.Getenv("HBB_PUMP_CHILD") == "" {
		t.Skip("helper process for the pump proof")
	}
	sweepbotLog = filepath.Join(os.Getenv("HBB_FAKE_DIR"), "sweepbot.log")
	pumpLoadWait = 3 * time.Second
	die := os.Getenv("HBB_PUMP_DIE_AT")
	pumpStep = func(name string) {
		if name == die {
			os.Exit(7)
		}
	}
	next, _ := os.ReadFile(os.Getenv("HBB_PUMP_NEW"))
	asProgram(func() { New(nil, nil).InstallPumpTable(os.Getenv("HBB_FAKE_TABLE"), next, bot.ExtraLevels) })
	os.Exit(0)
}

// asProgram runs f with the file rights of wlab, the user the program has on the robot: the table's folder is root's,
// so only what goes through sudo may write there. Just this thread's own file access changes; a command it starts
// (the fake sudo) is root again.
func asProgram(f func()) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	syscall.Setfsuid(1000)
	defer syscall.Setfsuid(0)
	f()
}

func install(s *System, table string, next []byte, want map[int]bot.PumpStep) (err error) {
	asProgram(func() { err = s.InstallPumpTable(table, next, want) })
	return err
}

func recoverTable(s *System, table string) { asProgram(func() { s.RecoverPumpTable(table) }) }

type pumpProof struct {
	t          *testing.T
	dir, table string
	old, next  []byte
}

func newPumpProof(t *testing.T) *pumpProof {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skip("the pump proof needs root (the golang container)")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	os.Chmod(filepath.Dir(dir), 0o755) // wlab has to get in to read
	bin := filepath.Join(dir, "bin")
	os.Mkdir(bin, 0o755)
	fakes := map[string]string{
		"sudo":      "#!/bin/sh\nexec \"$@\"\n",
		"systemctl": "#!/bin/sh\nHBB_FAKE_SWEEPBOT=1 exec \"$HBB_TEST_BIN\" -test.run='^TestFakeSweepbot$' -- \"$@\"\n",
		"pidof":     "#!/bin/sh\n[ -f \"$HBB_FAKE_DIR/down\" ] && exit 1\nexit 0\n",
	}
	for name, body := range fakes {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mcu := filepath.Join(dir, "mcu")
	os.Mkdir(mcu, 0o755)
	p := &pumpProof{t: t, dir: dir, table: filepath.Join(mcu, "s20_mcu_param.json"), old: []byte(proofStock)}
	p.next, err = bot.EditPumpTable(p.old, bot.ExtraLevels)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.table, p.old, 0o644); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "next.json"), p.next, 0o644)
	os.WriteFile(filepath.Join(dir, "sweepbot.log"), nil, 0o644)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("HBB_TEST_BIN", self)
	t.Setenv("HBB_FAKE_DIR", dir)
	t.Setenv("HBB_FAKE_TABLE", p.table)
	t.Setenv("HBB_PUMP_NEW", filepath.Join(dir, "next.json"))

	oldLog, oldWait := sweepbotLog, pumpLoadWait
	sweepbotLog, pumpLoadWait = filepath.Join(dir, "sweepbot.log"), 3*time.Second
	t.Cleanup(func() { sweepbotLog, pumpLoadWait = oldLog, oldWait })
	return p
}

func (p *pumpProof) modes(m string) {
	os.WriteFile(filepath.Join(p.dir, "modes"), []byte(m), 0o644)
}

func (p *pumpProof) tableIs(want []byte, what string) {
	p.t.Helper()
	if got, _ := os.ReadFile(p.table); !bytes.Equal(got, want) {
		p.t.Errorf("%s: the table is not the expected one:\n%s", what, got)
	}
}

func (p *pumpProof) pending() bool { return bot.PumpChangePending(p.table) }

func TestPumpProofChanges(t *testing.T) {
	p := newPumpProof(t)
	s := New(nil, nil)

	p.modes("load")
	if err := install(s, p.table, p.next, bot.ExtraLevels); err != nil {
		t.Fatalf("loads: %v", err)
	}
	p.tableIs(p.next, "loads")
	if orig, _ := os.ReadFile(p.table + ".orig"); !bytes.Equal(orig, p.old) || p.pending() || s.PumpNotice() != "" {
		t.Fatalf("loads: stock copy kept %v, marker %v, notice %q", bytes.Equal(orig, p.old), p.pending(), s.PumpNotice())
	}
	// Back to the old table for the next cases (the stock copy stays the first file).
	if err := install(s, p.table, p.old, nil); err != nil {
		t.Fatalf("back to stock: %v", err)
	}

	for _, c := range []struct{ modes string }{{"never,load"}, {"late,load"}} {
		p.modes(c.modes)
		err := install(s, p.table, p.next, bot.ExtraLevels)
		if !errors.Is(err, ErrPumpReload) {
			t.Errorf("%s: %v, want ErrPumpReload", c.modes, err)
		}
		p.tableIs(p.old, c.modes)
		if p.pending() {
			t.Errorf("%s: the marker stayed after the old table was seen loaded", c.modes)
		}
	}
	time.Sleep(3 * time.Second) // the late lines land before the next case reads the log

	// Neither table is ever seen: the old file is back, the marker stays, Restore original needs no dock.
	p.modes("never,never")
	if err := install(s, p.table, p.next, bot.ExtraLevels); !errors.Is(err, ErrPumpUnconfirmed) {
		t.Errorf("never loads: %v, want ErrPumpUnconfirmed", err)
	}
	p.tableIs(p.old, "never loads")
	if !p.pending() || !s.PumpStuck(p.table) {
		t.Errorf("never loads: marker %v, stuck %v; want both", p.pending(), s.PumpStuck(p.table))
	}
	recoverTable(s, p.table)
	p.tableIs(p.old, "never loads, after the next start")
	if p.pending() || s.PumpNotice() != "" {
		t.Errorf("never loads, next start: marker %v notice %q; the file was already the old one", p.pending(), s.PumpNotice())
	}

	// sweepbot down (a crash loop): nothing is seen running, same as above.
	os.WriteFile(filepath.Join(p.dir, "down"), nil, 0o644)
	p.modes("load,load")
	if err := install(s, p.table, p.next, bot.ExtraLevels); !errors.Is(err, ErrPumpUnconfirmed) {
		t.Errorf("sweepbot down: %v, want ErrPumpUnconfirmed", err)
	}
	p.tableIs(p.old, "sweepbot down")
	os.Remove(filepath.Join(p.dir, "down"))
	recoverTable(s, p.table)
	if s.PumpStuck(p.table) {
		t.Error("sweepbot back and no marker: still stuck")
	}

	// The saved previous table is gone when it is needed: the other message, marker kept.
	p.modes("never-noprev,load")
	err := install(s, p.table, p.next, bot.ExtraLevels)
	if !errors.Is(err, ErrPumpRestore) || strings.Contains(err.Error(), "are back") {
		t.Errorf("no previous table: %v, want ErrPumpRestore", err)
	}
	if !p.pending() {
		t.Error("no previous table: the marker went")
	}
	// Start: the new file is in but the previous one is missing: left alone, the user is told.
	recoverTable(s, p.table)
	p.tableIs(p.next, "no previous table, next start")
	if !p.pending() || s.PumpNotice() != pumpNoticeLeft {
		t.Errorf("no previous table, next start: marker %v notice %q", p.pending(), s.PumpNotice())
	}
}

func TestPumpProofStoppedAtEachStep(t *testing.T) {
	p := newPumpProof(t)
	self, _ := os.Executable()
	cases := []struct {
		step, modes string
		notice      string
	}{
		{"orig copy", "load", ""},
		{"orig sync", "load", ""},
		{"orig", "load", ""},
		{"prev", "load", ""},
		{"new", "load", ""},
		{"sync", "load", ""},
		{"marker", "load", ""},
		{"mv", "load", pumpNoticeRestored},
		{"loaded", "load", pumpNoticeRestored},
		{"back-copy", "never,load", pumpNoticeRestored},
		{"back-mv", "never,load", ""},
	}
	for _, c := range cases {
		os.WriteFile(p.table, p.old, 0o644)
		for _, f := range []string{p.table + ".orig", bot.PumpPendingPath(p.table)} {
			os.Remove(f)
		}
		p.modes(c.modes)
		cmd := exec.Command(self, "-test.run=^TestPumpChild$")
		cmd.Env = append(os.Environ(), "HBB_PUMP_CHILD=1", "HBB_PUMP_DIE_AT="+c.step)
		out, err := cmd.CombinedOutput()
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 7 {
			t.Errorf("%s: the child did not stop at the step (%v): %s", c.step, err, out)
			continue
		}
		// What the next start does: the table is whole, the old one, and nothing is pending.
		s := New(nil, nil)
		recoverTable(s, p.table)
		p.tableIs(p.old, "stopped at "+c.step)
		if p.pending() {
			t.Errorf("%s: a marker is left after the start", c.step)
		}
		if s.PumpNotice() != c.notice {
			t.Errorf("%s: notice %q, want %q", c.step, s.PumpNotice(), c.notice)
		}
		// Restore original needs the stock copy: it has its name only once it is whole on the disk.
		orig, err := os.ReadFile(p.table + ".orig")
		if early := c.step == "orig copy" || c.step == "orig sync"; early != os.IsNotExist(err) || !early && !bytes.Equal(orig, p.old) {
			t.Errorf("%s: the stock copy: %v, %d bytes", c.step, err, len(orig))
		}
	}

	// A marker beside a file that is neither side: written to by nobody, marker kept.
	os.WriteFile(p.table, []byte(strings.Replace(proofStock, `"x"`, `"y"`, 1)), 0o644)
	os.WriteFile(bot.PumpPendingPath(p.table), []byte("old=a\nnew=b\n"), 0o644)
	s := New(nil, nil)
	recoverTable(s, p.table)
	if got, _ := os.ReadFile(p.table); !strings.Contains(string(got), `"y"`) || !p.pending() || s.PumpNotice() != pumpNoticeLeft {
		t.Errorf("unknown file: changed %v, marker %v, notice %q", !strings.Contains(string(got), `"y"`), p.pending(), s.PumpNotice())
	}
}
