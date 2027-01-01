package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/software"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/startup"
)

// printed runs f and returns what it wrote to stdout.
func printed(t *testing.T, f func() int) (string, int) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	was := os.Stdout
	os.Stdout = w
	code := f()
	os.Stdout = was
	w.Close()
	out, _ := io.ReadAll(r)
	return string(out), code
}

// The updater switches to a new build only on this answer (update.runSelfTest reads it).
func TestTheSelfTestAnswersAsTheUpdaterReads(t *testing.T) {
	web, home := t.TempDir(), t.TempDir()
	cfg := startup.Settings{WebStatic: web, BinPath: filepath.Join(home, "hbetterbot")}
	exe := filepath.Join(home, "hbetterbot.b")
	out, code := printed(t, func() int { return selfTest(cfg, exe) })
	if code != 1 || !strings.HasPrefix(out, "selftest failed: no web page in") {
		t.Errorf("without a page: %d %q", code, out)
	}
	if err := os.WriteFile(filepath.Join(web, "index.html"), []byte("page"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, code = printed(t, func() int { return selfTest(cfg, exe) })
	if want := software.SelfTestAnswer(version, web) + "\n"; code != 0 || out != want {
		t.Errorf("with a page: %d %q, want %q", code, out, want)
	}
}

// An older robot's updater stages a new build in its own, older folder and asks it first: the build refuses, so
// that robot keeps running what it has until it is moved to the new folder.
func TestTheSelfTestRefusesABuildOutsideItsFolder(t *testing.T) {
	web, home, old := t.TempDir(), t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(web, "index.html"), []byte("page"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := startup.Settings{WebStatic: web, BinPath: filepath.Join(home, "hbetterbot")}
	out, code := printed(t, func() int { return selfTest(cfg, filepath.Join(old, "hbetterbot.b")) })
	if code != 1 || !strings.HasPrefix(out, "selftest failed: this build belongs in "+home) {
		t.Errorf("a build in the old folder: %d %q", code, out)
	}
}

// Every start moves the logs up one, and the oldest of the five drops off.
func TestTheLogsOfTheLastFiveStartsStay(t *testing.T) {
	dir := t.TempDir()
	for start := 1; start <= 7; start++ {
		log := openLog(dir)
		log.Info(fmt.Sprintf("start %d", start))
	}
	for age, want := range []string{"start 7", "start 6", "start 5", "start 4", "start 3"} {
		b, err := os.ReadFile(logFile(dir, age))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), `msg="`+want+`"`) {
			t.Errorf("%s holds %q, want %q", filepath.Base(logFile(dir, age)), b, want)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "hbetterbot.5.log")); err == nil {
		t.Error("a sixth log was kept")
	}
}

// A build is healthy only when its own version answers and the page loads: the previous build still running on
// the port, or a build without its page, isn't.
func TestOnlyTheNewBuildServingCountsAsHealthy(t *testing.T) {
	site := func(version string, page int) *httptest.Server {
		mux := http.NewServeMux()
		mux.HandleFunc("/api/robot", func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprintf(w, `{"version":%q}`, version)
		})
		mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(page) })
		s := httptest.NewServer(mux)
		t.Cleanup(s.Close)
		return s
	}
	client := &http.Client{Timeout: time.Second}
	for _, c := range []struct {
		name    string
		url     string
		healthy bool
	}{
		{"the new build", site("1.0.4", 200).URL, true},
		{"the previous build", site("1.0.3", 200).URL, false},
		{"no page", site("1.0.4", 404).URL, false},
		{"nothing listening", "http://127.0.0.1:1", false},
	} {
		if got := serves(client, c.url, "1.0.4"); got != c.healthy {
			t.Errorf("%s: healthy %v, want %v", c.name, got, c.healthy)
		}
	}
}

// The update check asks the address the web server listens on; one that is every address is asked on loopback.
func TestOwnAddress(t *testing.T) {
	for listen, want := range map[string]string{
		":8080":             "http://127.0.0.1:8080",
		"0.0.0.0:8080":      "http://127.0.0.1:8080",
		"[::]:8080":         "http://127.0.0.1:8080",
		"192.168.1.30:8081": "http://192.168.1.30:8081",
	} {
		if got, err := ownAddress(listen); err != nil || got != want {
			t.Errorf("%s: %q %v, want %q", listen, got, err, want)
		}
	}
	if _, err := ownAddress("8080"); err == nil {
		t.Error("an address without a port passed")
	}
}
